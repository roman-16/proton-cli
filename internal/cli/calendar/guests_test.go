package calendar

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/roman-16/proton-cli/internal/account/keys"
	"github.com/roman-16/proton-cli/internal/app"
	"github.com/roman-16/proton-cli/internal/cli/kit"
	"github.com/roman-16/proton-cli/internal/confirm"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/ical"
	"github.com/roman-16/proton-cli/internal/proton"
	calsvc "github.com/roman-16/proton-cli/internal/service/calendar"
	mailsvc "github.com/roman-16/proton-cli/internal/service/mail"
	"github.com/roman-16/proton-cli/internal/ui"
	"github.com/spf13/cobra"
)

const (
	theCalendar = "calendarcalendarcalend"
	theEvent    = "eventeventeventeventev"
	theRef      = theCalendar + "/" + theEvent
)

type account struct {
	t         *testing.T
	addr      *pgp.KeyRing
	bootstrap map[string]any
	publicKey string
	event     map[string]any
	edits     []map[string]any
	delivers  int
	fails     int
	saveDown  bool
	did       []string
	senders   []string
}

const everything = 1 << 10

func newAccount(t *testing.T) *account {
	t.Helper()
	vienna, err := time.LoadLocation("Europe/Vienna")
	fatal(t, err)
	saved := time.Local
	time.Local = vienna
	t.Cleanup(func() { time.Local = saved })
	key, err := pgphelper.GenerateKey("me", "me@proton.me")
	fatal(t, err)
	addr, err := pgp.NewKeyRing(key)
	fatal(t, err)
	public, err := key.GetArmoredPublicKey()
	fatal(t, err)
	passphrase := []byte("calendar passphrase")
	calendarKey, err := pgphelper.GenerateKey("calendar", "calendar@proton.me")
	fatal(t, err)
	locked, err := pgphelper.LockKey(calendarKey, passphrase)
	fatal(t, err)
	private, err := locked.Armor()
	fatal(t, err)
	sealed, err := pgphelper.EncryptBinary(addr, nil, passphrase)
	fatal(t, err)
	armored, err := sealed.Armor()
	fatal(t, err)
	signature, err := pgphelper.SignBinaryArmored(addr, passphrase)
	fatal(t, err)
	member := map[string]any{"ID": "member", "Email": "me@proton.me", "AddressID": "address", "Name": "Mine", "Flags": 1, "Permissions": 127}
	return &account{t: t, delivers: everything, addr: addr, publicKey: public, bootstrap: map[string]any{
		"Keys":       []any{map[string]any{"PrivateKey": private, "Flags": 3}},
		"Members":    []any{member},
		"Passphrase": map[string]any{"ID": "p", "MemberPassphrases": []any{map[string]any{"MemberID": "member", "Passphrase": armored, "Signature": signature}}},
	}}
}

func fatal(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (a *account) Do(_ context.Context, r proton.Request) (*proton.Response, error) {
	if strings.HasPrefix(r.Path, "/mail/v4/attachments") {
		packet := base64.StdEncoding.EncodeToString([]byte("packet"))
		return &proton.Response{Status: 200, Body: []byte(`{"Code":1000,"Attachment":{"ID":"attachment","KeyPackets":"` + packet + `"}}`)}, nil
	}
	return nil, errors.New("unexpected request " + r.Method + " " + r.Path)
}

func (a *account) Decode(_ context.Context, r proton.Request, out any) error {
	answer := func(v any) error {
		raw, err := json.Marshal(v)
		if err != nil || out == nil {
			return err
		}
		return json.Unmarshal(raw, out)
	}
	switch {
	case r.Path == "/calendar/v1":
		return answer(map[string]any{"Calendars": []any{map[string]any{
			"ID": theCalendar, "Owner": map[string]any{"Email": "me@proton.me"}, "Members": a.bootstrap["Members"],
		}}})
	case r.Path == "/calendar/v2/"+theCalendar+"/bootstrap":
		return answer(a.bootstrap)
	case r.Path == "/calendar/v1/user-settings":
		return answer(map[string]any{"CalendarUserSettings": map[string]any{"PrimaryTimezone": "Europe/Vienna"}})
	case r.Path == "/calendar/v1/"+theCalendar+"/events/"+theEvent:
		return answer(map[string]any{"Event": a.event})
	case r.Path == "/calendar/v1/events":
		return answer(map[string]any{"Events": append([]map[string]any{a.event}, a.edits...)})
	case r.Path == "/calendar/v1/"+theCalendar+"/events/sync":
		if a.saveDown {
			return errors.New("the calendar is down")
		}
		return answer(a.saved(r))
	case r.Path == "/core/v4/addresses/canonical":
		var responses []any
		for _, email := range r.Query["Emails[]"] {
			responses = append(responses, map[string]any{"Email": email, "Response": map[string]any{"CanonicalEmail": email}})
		}
		return answer(map[string]any{"Responses": responses})
	case r.Path == "/core/v4/keys/all" && strings.HasSuffix(r.Query.Get("Email"), "@proton.me"):
		published := []any{map[string]any{"PublicKey": a.publicKey, "Primary": 1, "Flags": 3}}
		return answer(map[string]any{"Keys": published, "Address": map[string]any{"Keys": published}})
	case r.Path == "/core/v4/keys/all":
		return answer(map[string]any{"Address": map[string]any{"Keys": []any{}}})
	case strings.HasPrefix(r.Path, "/mail/") && r.Method == "POST":
		if a.delivers == 0 {
			return errors.New("the mail server is down")
		}
		if r.Path == "/mail/v4/messages" {
			if a.fails--; a.fails == 0 {
				return errors.New("the mail server hiccupped")
			}
		}
		switch r.Path {
		case "/mail/v4/messages":
			a.did = append(a.did, "mail")
			a.senders = append(a.senders, senderOf(a.t, r.Body))
		case "/mail/v4/messages/draft":
			a.delivers--
		}
		return answer(map[string]any{"Message": map[string]any{"ID": "draft"}, "Sent": map[string]any{"ID": "draft"}})
	}
	return answer(map[string]any{})
}

func (a *account) saved(r proton.Request) map[string]any {
	raw, err := json.Marshal(r.Body)
	fatal(a.t, err)
	var body struct{ Events []map[string]any }
	fatal(a.t, json.Unmarshal(raw, &body))
	var responses []any
	for i, op := range body.Events {
		id, _ := op["ID"].(string)
		event, writes := op["Event"].(map[string]any)
		if !writes {
			a.did = append(a.did, "delete")
			a.edits = slices.DeleteFunc(a.edits, func(e map[string]any) bool { return e["ID"] == id })
			responses = append(responses, map[string]any{"Index": i, "Response": map[string]any{"Code": 1000}})
			continue
		}
		a.did = append(a.did, "save")
		stored := a.held(id)
		delete(stored, "CalendarEvents")
		for k, v := range event {
			stored[strings.Replace(k, "EventContent", "Events", 1)] = v
		}
		responses = append(responses, map[string]any{"Index": i, "Response": map[string]any{"Code": 1000, "Event": map[string]any{"ID": stored["ID"]}}})
	}
	return map[string]any{"Responses": responses}
}

func (a *account) held(id string) map[string]any {
	fresh := func(id string) map[string]any {
		return map[string]any{"ID": id, "CalendarID": theCalendar, "UID": "uid", "IsOrganizer": 1}
	}
	if a.event == nil {
		a.event = fresh(theEvent)
	}
	if id == theEvent || len(a.event) == 4 {
		return a.event
	}
	for _, edit := range a.edits {
		if edit["ID"] == id {
			return edit
		}
	}
	a.edits = append(a.edits, fresh(fmt.Sprintf("edit-%d", len(a.edits)+1)))
	return a.edits[len(a.edits)-1]
}

func senderOf(t *testing.T, body any) string {
	t.Helper()
	raw, err := json.Marshal(body)
	fatal(t, err)
	var draft struct {
		Message struct{ Sender struct{ Address string } }
	}
	fatal(t, json.Unmarshal(raw, &draft))
	return draft.Message.Sender.Address
}

func (a *account) unlocked(context.Context) (*keys.Unlocked, error) {
	rings := keys.Rings{Read: a.addr, Write: a.addr}
	return &keys.Unlocked{
		AddrKRs: map[string]keys.Rings{"address": rings, "first": rings},
		Addresses: []keys.Address{
			{ID: "first", Email: "first@proton.me", Order: 1, Status: 1, Send: 1, Receive: 1},
			{ID: "address", Email: "me@proton.me", Order: 2, Status: 1, Send: 1, Receive: 1},
		},
	}, nil
}

func (a *account) holds(rule string, guests ...string) {
	a.t.Helper()
	start := ical.Timed(time.Date(2026, 5, 4, 7, 0, 0, 0, time.UTC), "Europe/Vienna")
	_, err := calsvc.New(a, a.unlocked).EventCreate(a.t.Context(), theCalendar, calsvc.EventInput{
		Title: "Standup", Start: start, Duration: 15 * time.Minute, RRule: rule, Attendees: guests,
	})
	fatal(a.t, err)
	a.did = nil
}

type ran struct {
	stdout, stderr string
	err            error
}

func (a *account) run(policy string, format ui.Format, args ...string) ran {
	a.t.Helper()
	source, err := confirm.Parse(policy)
	fatal(a.t, err)
	var out, errb bytes.Buffer
	api := proton.New(proton.Options{})
	api.SetTokens("uid", "access", "refresh")
	application := &app.App{
		API: api, Calendar: calsvc.New(a, a.unlocked), Mail: mailsvc.New(a, a.unlocked),
		Confirm: confirm.Policy{source},
		DryRun:  slices.Contains(args, "--dry-run"), Yes: true,
		UI: ui.New(ui.Options{Format: format, Out: &out, Err: &errb, NoInput: true}),
	}
	root := &cobra.Command{Use: kit.Program, SilenceErrors: true, SilenceUsage: true}
	root.PersistentFlags().Bool("dry-run", false, "")
	root.AddCommand(New())
	root.SetArgs(append([]string{"calendar", "events"}, args...))
	err = root.ExecuteContext(app.WithApp(a.t.Context(), application))
	return ran{out.String(), errb.String(), err}
}

func exitOf(err error) int {
	var coder errs.ExitCoder
	if !errors.As(err, &coder) {
		return 0
	}
	return coder.ExitCode()
}

func hintsOf(err error) string {
	var hinter errs.Hinter
	if !errors.As(err, &hinter) {
		return ""
	}
	return strings.Join(hinter.Hints(), "\n")
}

func TestGuestsAreToldAndTheOutputSaysWho(t *testing.T) {
	for _, tc := range []struct {
		name   string
		guests []string
		args   []string
		says   string
		did    []string
	}{
		{
			"a new title",
			[]string{"jane@example.com", "carol@proton.me"},
			[]string{"update", theRef, "--title", "Daily"},
			`Updated event "Daily", telling jane@example.com.`,
			[]string{"save", "mail"},
		},
		{
			"a new time",
			[]string{"jane@example.com"},
			[]string{"update", theRef, "--start", "2026-05-04T10:00"},
			`Updated event "Standup" now 2026-05-04 10:00 Europe/Vienna, telling jane@example.com.`,
			[]string{"save", "mail"},
		},
		{
			"a colour",
			[]string{"jane@example.com"},
			[]string{"update", theRef, "--color", "enzian"},
			`Updated event "Standup".`,
			[]string{"save"},
		},
		{
			"a deletion",
			[]string{"jane@example.com", "carol@proton.me"},
			[]string{"delete", theRef},
			`Deleted event "Standup", telling jane@example.com.`,
			[]string{"mail", "delete"},
		},
		{
			"a deletion, with guests at Proton alone",
			[]string{"carol@proton.me"},
			[]string{"delete", theRef},
			`Deleted event "Standup".`,
			[]string{"delete"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAccount(t)
			a.holds("", tc.guests...)
			got := a.run("", ui.FormatText, tc.args...)
			if got.err != nil || !strings.Contains(got.stderr, tc.says) || !slices.Equal(a.did, tc.did) {
				t.Errorf("did %v, said %q, err %v; want %v and %q", a.did, got.stderr, got.err, tc.did, tc.says)
			}
			for _, sender := range a.senders {
				if sender != "me@proton.me" {
					t.Errorf("written from %s, want the address the calendar belongs to", sender)
				}
			}
		})
	}
}

func TestAnEventStaysWhenItsCancellationCannotBeSent(t *testing.T) {
	a := newAccount(t)
	a.holds("", "jane@example.com")
	a.delivers = 0
	got := a.run("", ui.FormatText, "delete", theRef)
	if got.err == nil || !strings.Contains(got.err.Error(), `event "Standup" was not deleted`) || len(a.did) != 0 {
		t.Errorf("did %v, err %v; want the event left where it is", a.did, got.err)
	}
}

func TestAnEmailThatWentOutBeforeAFailedDeletionIsSentAgainOnTheRetry(t *testing.T) {
	a := newAccount(t)
	a.holds("", "jane@example.com")
	a.saveDown = true
	if got := a.run("", ui.FormatText, "delete", theRef); got.err == nil || !slices.Equal(a.did, []string{"mail"}) {
		t.Errorf("did %v, err %v; want the failure after the email", a.did, got.err)
	}
	a.saveDown = false
	if got := a.run("", ui.FormatText, "delete", theRef); got.err != nil || !slices.Equal(a.did, []string{"mail", "mail", "delete"}) {
		t.Errorf("did %v, err %v; want the retry to go through", a.did, got.err)
	}
}

func TestADeletionThatStopsHalfwayNamesWhatIsGone(t *testing.T) {
	a := newAccount(t)
	a.holds("FREQ=WEEKLY", "jane@example.com")
	a.delivers = 1
	got := a.run("", ui.FormatText, "delete", theRef+"@2026-05-11T09:00", theRef+"@2026-05-18T09:00")
	if got.err == nil || !slices.Equal(a.did, []string{"mail", "save"}) || !strings.Contains(got.stderr, "1 event already deleted: "+theRef+"@2026-05-11T09:00.") {
		t.Errorf("did %v, said %q, err %v", a.did, got.stderr, got.err)
	}
}

func TestASeriesThatOnlyEndsElsewhereNeitherAsksNorDropsAnything(t *testing.T) {
	a := newAccount(t)
	a.holds("FREQ=WEEKLY;COUNT=10", "jane@example.com")
	if got := a.run("", ui.FormatText, "delete", theRef+"@2026-05-18T09:00"); got.err != nil {
		t.Fatal(got.err)
	}
	for _, tc := range []struct{ rule, says string }{
		{"FREQ=WEEKLY;COUNT=4", `Updated event "Standup" and all 9 occurrences of it, telling jane@example.com.`},
		{"FREQ=WEEKLY;COUNT=2", `Updated event "Standup" and all 3 occurrences of it, telling jane@example.com.`},
		{"FREQ=WEEKLY;COUNT=20", `Updated event "Standup" and all 2 occurrences of it, telling jane@example.com.`},
		{"FREQ=WEEKLY;COUNT=20", `Updated event "Standup" and all 19 occurrences of it.`},
	} {
		if got := a.run("", ui.FormatText, "update", theRef, "--rrule", tc.rule); got.err != nil || !strings.Contains(got.stderr, tc.says) {
			t.Errorf("%s: said %q, err %v; want %q", tc.rule, got.stderr, got.err, tc.says)
		}
	}
	got := a.run("", ui.FormatText, "update", theRef, "--rrule", "FREQ=WEEKLY;BYDAY=TU;COUNT=20")
	if got.err != nil || !strings.Contains(got.stderr, "dropping the changes made to 1 single occurrence, telling jane@example.com") {
		t.Errorf("another weekday: said %q, err %v", got.stderr, got.err)
	}
}

func TestADateThatFallsAwayIsCancelledBeforeTheSeriesMoves(t *testing.T) {
	const moves = "2026-05-04T10:00"
	edited := func() *account {
		a := newAccount(t)
		a.holds("FREQ=WEEKLY;COUNT=10", "jane@example.com")
		if got := a.run("", ui.FormatText, "update", theRef+"@2026-05-11T09:00", "--start", "2026-05-11T14:00"); got.err != nil {
			t.Fatal(got.err)
		}
		a.did = nil
		return a
	}
	a := edited()
	if got := a.run("", ui.FormatText, "update", theRef, "--start", moves); got.err != nil || !slices.Equal(a.did, []string{"mail", "delete", "save", "mail"}) {
		t.Errorf("did %v, err %v; want the cancellation first and the update last", a.did, got.err)
	}
	a = edited()
	a.delivers = 0
	if got := a.run("", ui.FormatText, "update", theRef, "--start", moves); got.err == nil || !strings.Contains(got.err.Error(), `event "Standup" was not changed`) || len(a.did) != 0 {
		t.Errorf("did %v, err %v; want nothing changed", a.did, got.err)
	}
	a = edited()
	if got := a.run("", ui.FormatText, "update", theRef, "--start", moves, "--dry-run"); got.err != nil || len(a.did) != 0 {
		t.Errorf("a preview did %v, err %v", a.did, got.err)
	}
}

func TestASeriesIsCalledByItsOwnTitle(t *testing.T) {
	a := newAccount(t)
	a.holds("FREQ=WEEKLY;COUNT=10", "jane@example.com")
	if got := a.run("", ui.FormatText, "update", theRef+"@2026-05-04T09:00", "--title", "Kickoff"); got.err != nil {
		t.Fatal(got.err)
	}
	if got := a.run("", ui.FormatText, "update", theRef, "--location", "Room 3"); got.err != nil || !strings.Contains(got.stderr, `Updated event "Standup" and all 10 occurrences of it`) {
		t.Errorf("said %q, err %v", got.stderr, got.err)
	}
	a.delivers = 0
	got := a.run("", ui.FormatText, "update", theRef, "--start", "2026-05-04T10:00")
	if got.err == nil || !strings.Contains(got.err.Error(), `event "Standup" was not changed`) || strings.Contains(errs.Withheld(got.err), "Standup") {
		t.Errorf("err %v, logged as %q", got.err, errs.Withheld(got.err))
	}
}

func TestADateLeftOutOfAChangeIsNamed(t *testing.T) {
	a := newAccount(t)
	a.holds("FREQ=WEEKLY;COUNT=10", "jane@example.com")
	if got := a.run("", ui.FormatText, "update", theRef+"@2026-05-11T09:00", "--start", "2026-05-11T14:00"); got.err != nil {
		t.Fatal(got.err)
	}
	a.edits[0]["AttendeesEvents"] = []any{map[string]any{"Type": 3, "Data": "bm90IGEgbWVzc2FnZQ=="}}
	if got := a.run("", ui.FormatText, "update", theRef, "--title", "Daily"); got.err != nil || !strings.Contains(got.stderr, "The occurrence on 2026-05-11T09:00 could not be changed with the series, so it stays as it was.") {
		t.Errorf("said %q, err %v", got.stderr, got.err)
	}
}

func TestARefusedChangeSendsNoCancellation(t *testing.T) {
	a := newAccount(t)
	a.holds("FREQ=WEEKLY;COUNT=10", "jane@example.com")
	if got := a.run("", ui.FormatText, "update", theRef+"@2026-05-11T09:00", "--start", "2026-05-11T14:00"); got.err != nil {
		t.Fatal(got.err)
	}
	a.did = nil
	if got := a.run("", ui.FormatText, "update", theRef, "--start", "2026-05-04T10:00", "--remind", "soon"); got.err == nil || len(a.did) != 0 {
		t.Errorf("did %v, err %v", a.did, got.err)
	}
}

func TestEveryDateChangedWithTheSeriesIsMailedEvenAfterOneFails(t *testing.T) {
	a := newAccount(t)
	a.holds("FREQ=WEEKLY;COUNT=10", "jane@example.com")
	for _, at := range []string{"2026-05-11", "2026-05-18"} {
		if got := a.run("", ui.FormatText, "update", theRef+"@"+at+"T09:00", "--start", at+"T14:00"); got.err != nil {
			t.Fatal(got.err)
		}
	}
	a.did, a.fails = nil, 2
	got := a.run("", ui.FormatText, "update", theRef, "--title", "Daily")
	if got.err != nil || !slices.Equal(a.did, []string{"save", "save", "save", "mail", "mail"}) || strings.Contains(got.stderr, "telling") {
		t.Errorf("did %v, said %q, err %v; want the series and both dates saved, two of three emails out, and nobody named as told", a.did, got.stderr, got.err)
	}
}

func TestAChangeWhoseEmailFailsNamesNobodyAsTold(t *testing.T) {
	var warned bytes.Buffer
	saved := slog.Default()
	t.Cleanup(func() { slog.SetDefault(saved) })
	slog.SetDefault(slog.New(slog.NewTextHandler(&warned, nil)))
	a := newAccount(t)
	a.holds("", "jane@example.com")
	a.delivers = 0
	if got := a.run("", ui.FormatText, "update", theRef, "--title", "Daily"); got.err != nil || !strings.Contains(got.stderr, `Updated event "Daily".`) {
		t.Errorf("said %q, err %v", got.stderr, got.err)
	}
	if !strings.Contains(warned.String(), "The change was saved, but telling jane@example.com failed") {
		t.Errorf("warned %q", warned.String())
	}
	if got := a.run("", ui.FormatJSON, "update", theRef, "--title", "Weekly"); got.err != nil || !slices.Equal(emailed(t, got.stdout), []string{}) {
		t.Errorf("answered %s, err %v", got.stdout, got.err)
	}
}

func emailed(t *testing.T, document string) []string {
	t.Helper()
	var answer struct {
		Emailed []string `json:"emailed"`
	}
	if err := json.Unmarshal([]byte(document), &answer); err != nil {
		t.Fatalf("%v in %q", err, document)
	}
	return answer.Emailed
}

func TestTheAnswerListsWhoWasEmailed(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"a change", []string{"update", theRef, "--location", "Room 3"}, []string{"jane@example.com"}},
		{"a change nobody is told about", []string{"update", theRef, "--remind", "15m"}, []string{}},
		{"a deletion previewed", []string{"delete", theRef, "--dry-run"}, []string{"jane@example.com"}},
		{"a change previewed", []string{"update", theRef, "--title", "Daily", "--dry-run"}, []string{"jane@example.com"}},
		{"a deletion", []string{"delete", theRef}, []string{"jane@example.com"}},
	} {
		a := newAccount(t)
		a.holds("", "jane@example.com")
		got := a.run("", ui.FormatJSON, tc.args...)
		if got.err != nil {
			t.Errorf("%s: %v", tc.name, got.err)
			continue
		}
		told := emailed(t, got.stdout)
		if told == nil || !slices.Equal(told, tc.want) {
			t.Errorf("%s: emailed %v in %s, want %v", tc.name, told, got.stdout, tc.want)
		}
		if previews := slices.Contains(tc.args, "--dry-run"); previews && len(a.did) != 0 {
			t.Errorf("%s: did %v", tc.name, a.did)
		}
	}
}

func TestWithMailOffNothingIsDoneThatWouldTellAGuest(t *testing.T) {
	for _, tc := range []struct {
		name    string
		guest   string
		args    []string
		refused bool
	}{
		{"deleting", "jane@example.com", []string{"delete", theRef}, true},
		{"renaming", "jane@example.com", []string{"update", theRef, "--title", "Daily"}, true},
		{"recolouring", "jane@example.com", []string{"update", theRef, "--color", "enzian"}, false},
		{"deleting, with guests at Proton alone", "carol@proton.me", []string{"delete", theRef}, false},
	} {
		a := newAccount(t)
		a.holds("", tc.guest)
		got := a.run("mail:all=deny", ui.FormatText, tc.args...)
		if refused := exitOf(got.err) == kit.ExitRefused; refused != tc.refused || refused != (len(a.did) == 0) {
			t.Errorf("%s: did %v, err %v", tc.name, a.did, got.err)
		}
	}
}

func TestASeriesWithGuestsIsNotSplitFromTheCommandLine(t *testing.T) {
	const at = "@2026-05-11T09:00"
	for _, tc := range []struct {
		name  string
		args  []string
		hints []string
	}{
		{
			"an update",
			[]string{"update", theRef + at, "--start", "2026-05-11T09:30", "--onwards"},
			[]string{"leave out --onwards to change this one date", "drop the " + at + " to change the whole series"},
		},
		{
			"an update's preview",
			[]string{"update", theRef + at, "--title", "Daily", "--onwards", "--dry-run"},
			[]string{"leave out --onwards to change this one date"},
		},
		{
			"a new rule",
			[]string{"update", theRef + at, "--rrule", "FREQ=DAILY", "--onwards"},
			[]string{"drop the " + at + " to change the whole series"},
		},
		{
			"a deletion",
			[]string{"delete", theRef + at, "--onwards"},
			[]string{"leave out --onwards to delete this one date", `end the series before it: proton calendar events update ` + theRef + ` --rrule "FREQ=WEEKLY;UNTIL=20260510T215959Z"`},
		},
		{
			"a deletion from the first date",
			[]string{"delete", theRef + "@2026-05-04T09:00", "--onwards"},
			[]string{"drop the @2026-05-04T09:00 to delete the whole series"},
		},
	} {
		a := newAccount(t)
		a.holds("FREQ=WEEKLY", "carol@proton.me")
		got := a.run("", ui.FormatText, tc.args...)
		if exitOf(got.err) != 1 || got.err.Error() != `"Standup" has guests, so --onwards cannot split it.` || len(a.did) != 0 {
			t.Errorf("%s: did %v, err %v", tc.name, a.did, got.err)
			continue
		}
		for _, hint := range tc.hints {
			if !strings.Contains(hintsOf(got.err), hint) {
				t.Errorf("%s: %q is not among\n%s", tc.name, hint, hintsOf(got.err))
			}
		}
	}

	a := newAccount(t)
	a.holds("FREQ=WEEKLY")
	if got := a.run("", ui.FormatText, "delete", theRef+at, "--onwards"); got.err != nil || !slices.Equal(a.did, []string{"save"}) {
		t.Errorf("a series without guests: did %v, err %v", a.did, got.err)
	}
}
