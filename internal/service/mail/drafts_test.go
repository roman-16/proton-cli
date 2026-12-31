package mail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/roman-16/proton-cli/internal/account/keys"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/proton"
)

func TestDraftPayloadCarriesTheSenderIdentity(t *testing.T) {
	c := Content{
		From: &Sender{Address: keys.Address{
			ID: "addr-1", Email: "jane@proton.me", DisplayName: "Jane Roe",
		}},
		To:      ParseRecipients([]string{"bob@example.com"}),
		CC:      ParseRecipients([]string{"cc@example.com"}),
		Subject: "Hi",
	}
	msg := draftPayload(c, "-----BEGIN PGP MESSAGE-----")

	sender, ok := msg["Sender"].(map[string]string)
	if !ok {
		t.Fatalf("Sender is %T, want map[string]string", msg["Sender"])
	}
	if sender["Address"] != "jane@proton.me" || sender["Name"] != "Jane Roe" {
		t.Errorf("Sender = %v, want the address paired with its display name", sender)
	}
	if msg["AddressID"] != "addr-1" {
		t.Errorf("AddressID = %v, want addr-1", msg["AddressID"])
	}
	if msg["Subject"] != "Hi" || msg["MIMEType"] != mimeTypePlain {
		t.Errorf("Subject/MIMEType = %v/%v", msg["Subject"], msg["MIMEType"])
	}
	if len(msg["ToList"].([]map[string]string)) != 1 {
		t.Errorf("ToList = %v", msg["ToList"])
	}
	if len(msg["BCCList"].([]map[string]string)) != 0 {
		t.Errorf("BCCList should be present but empty, got %v", msg["BCCList"])
	}
}

func TestDraftPayloadFallsBackToTheAddressForTheName(t *testing.T) {
	c := Content{From: &Sender{Address: keys.Address{Email: "jane@proton.me"}}, HTML: true}
	msg := draftPayload(c, "")
	if got := msg["Sender"].(map[string]string)["Name"]; got != "jane@proton.me" {
		t.Errorf("Sender name = %q, want the address", got)
	}
	if msg["MIMEType"] != mimeTypeHTML {
		t.Errorf("MIMEType = %v, want %s", msg["MIMEType"], mimeTypeHTML)
	}
}

func TestNormalizeContentIDStripsBrackets(t *testing.T) {
	for in, want := range map[string]string{
		"<abc@proton.me>": "abc@proton.me",
		"abc@proton.me":   "abc@proton.me",
		"":                "",
	} {
		if got := normalizeContentID(in); got != want {
			t.Errorf("normalizeContentID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCarriedAttachmentCarriesIdentityAndKeyOnly(t *testing.T) {
	got := carriedFrom(&rawMessage{Attachments: []rawAttachment{
		{ID: "att-1", Name: "report.pdf", KeyPackets: "cGFja2V0", MIMEType: "application/pdf", Size: 99},
	}})
	if len(got) != 1 {
		t.Fatalf("got %d carried attachments", len(got))
	}
	if got[0].ID != "att-1" || got[0].Name != "report.pdf" || got[0].KeyPackets != "cGFja2V0" {
		t.Errorf("carried = %+v", got[0])
	}
}

func TestDraftAttachmentListExposesInlineState(t *testing.T) {
	d := &Draft{Attachments: []*draftAttachment{
		{ID: "a1", Name: "logo.png", Size: 10, MIMEType: "image/png", ContentID: "cid1"},
		{ID: "a2", Name: "report.pdf", Size: 20, MIMEType: "application/pdf"},
	}}
	got := d.AttachmentList()
	if len(got) != 2 {
		t.Fatalf("got %d attachments", len(got))
	}
	if !got[0].Inline || got[1].Inline {
		t.Errorf("inline flags = %v / %v", got[0].Inline, got[1].Inline)
	}
	if got[1].Name != "report.pdf" || got[1].Size != 20 {
		t.Errorf("attachment = %+v", got[1])
	}
}

func TestAFullIDResolvesAsADraftOnlyWhenItIsOne(t *testing.T) {
	draft := strings.Repeat("d", 86) + "=="
	sent := strings.Repeat("s", 86) + "=="
	s := New(answers{
		"GET /mail/v4/messages/" + draft: `{"Message":{"ID":"` + draft + `","LabelIDs":["1","5","8"]}}`,
		"GET /mail/v4/messages/" + sent:  `{"Message":{"ID":"` + sent + `","LabelIDs":["2","5","7"]}}`,
	}, testKeys(nil))
	if got, err := s.ResolveDraft(context.Background(), draft); err != nil || got != draft {
		t.Errorf("a draft resolved to %q, %v", got, err)
	}
	_, err := s.ResolveDraft(context.Background(), sent)
	var missing *errs.NotFound
	if !errors.As(err, &missing) || missing.Kind != "draft" {
		t.Errorf("a sent message resolved as a draft: %v", err)
	}
	_, err = s.ResolveScheduled(context.Background(), draft)
	if !errors.As(err, &missing) || missing.Kind != "scheduled message" {
		t.Errorf("a draft resolved as a scheduled message: %v", err)
	}
}

type draftDoer struct {
	drafts []string
	posts  int
	refuse error
}

func (d *draftDoer) Do(context.Context, proton.Request) (*proton.Response, error) {
	return nil, errors.New("draftDoer only decodes")
}

func (d *draftDoer) Decode(_ context.Context, r proton.Request, out any) error {
	switch {
	case r.Method == "GET" && r.Path == "/mail/v4/messages/draft-1":
		body := d.drafts[0]
		if len(d.drafts) > 1 {
			d.drafts = d.drafts[1:]
		}
		return json.Unmarshal([]byte(body), out)
	case r.Method == "POST" && r.Path == "/mail/v4/messages/draft-1":
		d.posts++
		return d.refuse
	case r.Path == "/core/v4/keys/all", r.Path == "/mail/v4/settings":
		return json.Unmarshal([]byte(`{}`), out)
	}
	return fmt.Errorf("unexpected request %s %s", r.Method, r.Path)
}

type draftText struct {
	to, subject, body, attachment string
	flags                         int64
	labels                        []string
}

func draftKeys(t *testing.T) (*keys.Unlocked, func(draftText) string) {
	t.Helper()
	key, err := pgphelper.GenerateKey("me", "me@proton.me")
	if err != nil {
		t.Fatal(err)
	}
	kr, err := pgp.NewKeyRing(key)
	if err != nil {
		t.Fatal(err)
	}
	u := &keys.Unlocked{
		AddrKRs:   map[string]keys.Rings{"addr-1": {Read: kr, Write: kr}},
		Addresses: []keys.Address{{ID: "addr-1", Email: "me@proton.me", Status: 1, Send: 1, Receive: 1}},
	}
	return u, func(d draftText) string {
		enc, err := pgphelper.EncryptText(kr, kr, d.body)
		if err != nil {
			t.Fatal(err)
		}
		armored, err := enc.Armor()
		if err != nil {
			t.Fatal(err)
		}
		message := map[string]any{
			"ID": "draft-1", "AddressID": "addr-1", "Subject": d.subject, "Body": armored, "MIMEType": "text/plain",
			"Sender": map[string]any{"Address": "me@proton.me", "Name": "Me"},
			"ToList": []map[string]any{{"Address": d.to}}, "Flags": d.flags, "LabelIDs": d.labels,
		}
		if d.attachment != "" {
			message["Attachments"] = []map[string]any{{"ID": d.attachment, "Name": "report.pdf", "Size": 9}}
		}
		raw, err := json.Marshal(map[string]any{"Message": message})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
}

var approved = draftText{to: "jane@example.com", subject: "Numbers", body: "At ten.", labels: []string{"1", "5", "8"}}

func TestADraftsVersionFollowsWhatWouldBeSent(t *testing.T) {
	u, stored := draftKeys(t)
	version := func(d draftText) string {
		s := New(&draftDoer{drafts: []string{stored(d)}}, testKeys(u))
		draft, err := s.DraftLoad(t.Context(), "draft-1")
		if err != nil {
			t.Fatal(err)
		}
		if !IsVersion(draft.Version) {
			t.Fatalf("version = %q", draft.Version)
		}
		full, err := s.Read(t.Context(), "draft-1")
		if err != nil || full.Version != draft.Version {
			t.Errorf("reading the draft shows %q, %v; sending it checks %q", full.Version, err, draft.Version)
		}
		return draft.Version
	}
	before := version(approved)
	if again := version(approved); again != before {
		t.Errorf("saving the same draft again moved it from %s to %s", before, again)
	}
	for name, change := range map[string]func(*draftText){
		"recipient":  func(d *draftText) { d.to = "mallory@example.com" },
		"subject":    func(d *draftText) { d.subject = "Figures" },
		"text":       func(d *draftText) { d.body = "At twelve." },
		"attachment": func(d *draftText) { d.attachment = "att-1" },
		"receipt":    func(d *draftText) { d.flags = flagReceiptRequest },
	} {
		changed := approved
		change(&changed)
		if version(changed) == before {
			t.Errorf("a changed %s left the version alone", name)
		}
	}
}

func TestOnlyADraftHasAVersion(t *testing.T) {
	u, stored := draftKeys(t)
	sent := approved
	sent.labels, sent.flags = []string{"2", "5", "7"}, flagSent
	full, err := New(&draftDoer{drafts: []string{stored(sent)}}, testKeys(u)).Read(t.Context(), "draft-1")
	if err != nil || full.Version != "" {
		t.Errorf("version = %q, %v; want none on a sent message", full.Version, err)
	}
}

func TestOnlyTheApprovedVersionIsSent(t *testing.T) {
	u, stored := draftKeys(t)
	edited, sent := approved, approved
	edited.body = "At twelve."
	sent.labels, sent.flags = []string{"2", "5", "7"}, flagSent
	var changed *DraftChanged
	var already *AlreadySent
	for _, tc := range []struct {
		name  string
		then  draftText
		posts int
		want  any
	}{
		{"unchanged", approved, 1, nil},
		{"edited meanwhile", edited, 0, &changed},
		{"sent meanwhile", sent, 0, &already},
	} {
		d := &draftDoer{drafts: []string{stored(approved), stored(tc.then)}}
		s := New(d, testKeys(u))
		draft, err := s.DraftLoad(t.Context(), "draft-1")
		if err != nil {
			t.Fatal(err)
		}
		err = s.SendDraft(t.Context(), draft, Delivery{Version: draft.Version})
		if d.posts != tc.posts || (tc.want == nil && err != nil) || (tc.want != nil && !errors.As(err, tc.want)) {
			t.Errorf("%s: sent %d times, %v", tc.name, d.posts, err)
		}
	}
}

func TestASecondSendSaysTheFirstOneWentOut(t *testing.T) {
	id := strings.Repeat("d", 86) + "=="
	for _, tc := range []struct {
		name, labels string
		flags, code  int
		says         string
	}{
		{"a draft", `"1","5","8"`, 0, 0, ""},
		{"a sent message", `"2","5","7"`, flagSent, 4, "already sent, on "},
		{"a scheduled one", `"5","12"`, 0, 4, "already scheduled"},
		{"somebody else's", `"0","5"`, 0, 3, "No draft"},
	} {
		s := New(answers{"GET /mail/v4/messages/" + id: fmt.Sprintf(
			`{"Message":{"ID":%q,"LabelIDs":[%s],"Flags":%d,"Time":1798714380}}`, id, tc.labels, tc.flags)}, testKeys(nil))
		_, err := s.ResolveUnsent(t.Context(), id)
		var coder errs.ExitCoder
		if tc.code == 0 {
			if err != nil {
				t.Errorf("%s: %v", tc.name, err)
			}
			continue
		}
		if !errors.As(err, &coder) || coder.ExitCode() != tc.code || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: %v, want exit %d saying %q", tc.name, err, tc.code, tc.says)
		}
	}
}

func TestProtonSayingAMessageWentOutIsNotAFailure(t *testing.T) {
	u, stored := draftKeys(t)
	for _, code := range []int{2500, 15034} {
		d := &draftDoer{drafts: []string{stored(approved)}, refuse: &proton.APIError{HTTPStatus: 422, Code: code}}
		s := New(d, testKeys(u))
		draft, err := s.DraftLoad(t.Context(), "draft-1")
		if err != nil {
			t.Fatal(err)
		}
		var already *AlreadySent
		if err := s.SendDraft(t.Context(), draft, Delivery{}); !errors.As(err, &already) {
			t.Errorf("code %d: %v, want it reported as already sent", code, err)
		}
	}
}
