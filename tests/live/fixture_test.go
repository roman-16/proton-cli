package live

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/roman-16/proton-cli/tests/account"
	"github.com/roman-16/proton-cli/tests/fixture"
)

var suiteRunner fixture.Runner = func(profile string, args ...string) (string, error) {
	out, stderr, code, err := runAs(profile, nil, args...)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", fmt.Errorf("exit %d: %s", code, truncateOutput(stderr))
	}
	return out, nil
}

var (
	fixturesMu sync.Mutex
	fixtures   = map[string]*sync.Once{}
	fixtureRow = map[string]map[string]any{}
	fixtureErr = map[string]error{}
)

func pinned(t *testing.T, profile, what, name string) map[string]any {
	t.Helper()
	row, err := ensurePinned(profile, what, name)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return row
}

func ensurePinned(profile, what, name string) (map[string]any, error) {
	c, p, ok := declaredPin(profile, what, name)
	if !ok {
		return nil, fmt.Errorf("the %s account's fixture declares no %s called %q", profile, what, name)
	}
	key := profile + "/" + what + "/" + name

	fixturesMu.Lock()
	once, seen := fixtures[key]
	if !seen {
		once = &sync.Once{}
		fixtures[key] = once
	}
	fixturesMu.Unlock()

	once.Do(func() {
		list, err := fixture.Rows(suiteRunner, profile, c.List...)
		if err == nil {
			fixture.Sweep(suiteRunner, profile, c, list)
		}
		var row map[string]any
		if err == nil {
			row, err = fixture.Ensure(suiteRunner, profile, c, p, list)
		}
		fixturesMu.Lock()
		fixtureRow[key], fixtureErr[key] = row, err
		fixturesMu.Unlock()
	})

	fixturesMu.Lock()
	defer fixturesMu.Unlock()
	return fixtureRow[key], fixtureErr[key]
}

func requirePaidFixtures() {
	for _, c := range fixture.Paid(paidHome()) {
		for _, p := range c.Pins {
			if _, err := ensurePinned(account.Paid, c.What, p.ID); err != nil {
				fmt.Fprintf(os.Stderr, "%v\n", err)
				os.Exit(1)
			}
		}
	}
	sweepForwardings()
}

func sweepLeftoverEvents() {
	events, ok := freeCollection("event")
	if !ok {
		fmt.Fprintln(os.Stderr, "the fixture declares no events, so nothing sweeps the calendars")
		os.Exit(1)
	}
	var jobs []func()
	for _, a := range account.Free() {
		profile := a.Profile
		jobs = append(jobs, func() {
			rows, err := fixture.Rows(suiteRunner, profile,
				"calendar", "events", "list", "--keyword", fixture.TestPrefix, "--limit", "0")
			if err != nil {
				fmt.Fprintf(os.Stderr, "could not look for events an earlier run left on the %s account: %v\n", profile, err)
				return
			}
			fixture.Sweep(suiteRunner, profile, events, rows)
		})
	}
	atOnce(jobs)
}

func freeCollection(what string) (fixture.Collection, bool) {
	for _, c := range fixture.Free("") {
		if c.What == what {
			return c, true
		}
	}
	return fixture.Collection{}, false
}

// A forwarding carries no name, so no prefix finds one a stopped run left. Deleting
// the last one to somewhere outside Proton turns the address's encryption back on.
func sweepForwardings() {
	forwarder, err := ensurePinned(account.Paid, "address", fixture.PaidForwarder)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	address := fixture.Str(forwarder["email"])
	list, err := fixture.Rows(suiteRunner, account.Paid, "mail", "settings", "forwarding", "list")
	if err != nil {
		fmt.Fprintf(os.Stderr, "could not read the paid account's forwardings: %v\n", err)
		os.Exit(1)
	}
	for _, row := range list {
		if fixture.Str(row["direction"]) != "outgoing" || fixture.Str(row["from"]) != address {
			continue
		}
		id := fixture.Str(row["id"])
		if _, err := suiteRunner(account.Paid,
			"--yes", "mail", "settings", "forwarding", "delete", "--", id); err != nil {
			fmt.Fprintf(os.Stderr, "a forwarding an earlier run left from %s could not be taken down: %v\n",
				address, err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "took down the forwarding an earlier run left from %s\n", address)
	}
}

// Proton allows one address deletion a year on its own domains, and any number on a
// custom one.
var paidHome = sync.OnceValue(func() string {
	rows, err := fixture.Rows(suiteRunner, account.Paid, "mail", "settings", "addresses", "list")
	if err != nil {
		fmt.Fprintf(os.Stderr, "could not read the paid account's addresses: %v\n", err)
		os.Exit(1)
	}
	// Proton's own ADDRESS_TYPE numbers, which a listing carries as they are:
	// an address on a domain the account added, and the account's first address.
	const customDomain, original = "3", "1"
	var fallback string
	for _, row := range rows {
		switch fixture.Str(row["type"]) {
		case customDomain:
			return fixture.Str(row["email"])
		case original:
			fallback = fixture.Str(row["email"])
		}
	}
	if fallback != "" {
		return fallback
	}
	fmt.Fprintln(os.Stderr, "the paid account holds no address to make another beside")
	os.Exit(1)
	return ""
})

func declaredPin(profile, what, name string) (fixture.Collection, fixture.Pin, bool) {
	declared := fixture.Free("")
	if profile == account.Paid {
		declared = fixture.Paid(paidHome())
	}
	for _, c := range declared {
		if c.What != what {
			continue
		}
		if p, ok := c.Pin(name); ok {
			return c, p, true
		}
	}
	return fixture.Collection{}, fixture.Pin{}, false
}

// Proton allows a handful of new aliases an hour.
func alias(t *testing.T) (ref, address string) {
	t.Helper()
	row := pinned(t, account.Primary, "pass item", fixture.AliasName)
	ref, _ = row["id"].(string)
	address, _ = row["alias"].(string)
	return ref, address
}

// Alias contacts need a subscription, and an alias address cannot be un-minted.
func paidAlias(t *testing.T) (ref, address string) {
	t.Helper()
	row := pinned(t, account.Paid, "Pass alias", fixture.PaidAlias)
	ref, _ = row["id"].(string)
	address, _ = row["alias"].(string)
	return ref, address
}

// A forwarding redirects every message arriving at its address, and Proton allows
// one address deletion a year.
func paidForwarder(t *testing.T) string {
	t.Helper()
	row := pinned(t, account.Paid, "address", fixture.PaidForwarder)
	email, _ := row["email"].(string)
	if email == "" {
		t.Fatalf("the paid account's %q address has no email address", fixture.PaidForwarder)
	}
	return email
}

// An address on a custom domain is the only kind Proton lets a token send from.
func paidCustomAddress(t *testing.T) string {
	t.Helper()
	// Proton's own ADDRESS_TYPE and ADDRESS_STATUS numbers, which a listing
	// carries as they are: an address on a domain the account added, turned on.
	const customDomain, enabled = "3", "1"
	for _, row := range runJSONArrayPaid(t, "mail", "settings", "addresses", "list") {
		a, _ := row.(map[string]interface{})
		if fixture.Str(a["type"]) == customDomain && fixture.Str(a["status"]) == enabled {
			return fixture.Str(a["email"])
		}
	}
	t.Fatal("the paid account has no address on a domain it added, and the suite never " +
		"makes one. Add one once, by hand, in Proton's Identity and addresses settings.")
	return ""
}

// Proton allows a free account fifty messages an hour.

type seeded struct {
	msgID   string
	convID  string
	subject string
	attID   string
	attName string
}

func findMail(m fixture.Mail) (seeded, error) {
	id := messageIDInFolder("inbox", m.Subject)
	if id == "" {
		if err := deliver(m); err != nil {
			return seeded{}, err
		}
		id = messageIDInFolder("inbox", m.Subject)
	}
	if id == "" {
		return seeded{}, fmt.Errorf("the inbox holds no message subject %q and one could not be sent", m.Subject)
	}
	s := seeded{msgID: id, subject: m.Subject, convID: conversationIDOf(id)}
	if m.Attach == "" {
		return s, nil
	}
	out, _, code, err := runArgs(nil, "--output", "json", "mail", "messages", "attachments", "list", id)
	if err != nil || code != 0 {
		return seeded{}, fmt.Errorf("list the attachments of %q (exit %d): %v", m.Subject, code, err)
	}
	var env struct {
		Attachments []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"attachments"`
	}
	if json.Unmarshal([]byte(out), &env) != nil || len(env.Attachments) == 0 {
		return seeded{}, fmt.Errorf("the fixture message %q carries no attachment", m.Subject)
	}
	s.attID, s.attName = env.Attachments[0].ID, env.Attachments[0].Name
	return s, nil
}

func deliver(m fixture.Mail) error {
	send := []string{"mail", "messages", "send", "--to", selfEmail(), "--subject", m.Subject, "--body", m.Body}
	if m.HTML {
		send = append(send, "--html")
	}
	for flag, name := range map[string]string{"--attach": m.Attach, "--attach-inline": m.Inline} {
		if name == "" {
			continue
		}
		path, err := fixtureFile(name)
		if err != nil {
			return err
		}
		send = append(send, flag, path)
	}
	if _, stderr, code, err := runArgs(nil, send...); err != nil || code != 0 {
		return fmt.Errorf("send the %q fixture (exit %d): %v: %s", m.Subject, code, err, stderr)
	}
	if !waitFor(90*time.Second, 3*time.Second, func() bool { return messageIDInFolder("inbox", m.Subject) != "" }) {
		return fmt.Errorf("the %q fixture was sent and has not arrived", m.Subject)
	}
	return nil
}

var fixtureDir = sync.OnceValues(func() (string, error) { return os.MkdirTemp("", "proton-cli-fixture-*") })

func fixtureFile(name string) (string, error) {
	dir, err := fixtureDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	body := fixture.Files()[name]
	if body == "" {
		body = strings.Repeat("proton-cli\n", 4000)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

var (
	plainFixture       = sync.OnceValues(func() (seeded, error) { return findMail(fixture.Plain) })
	quotedFixture      = sync.OnceValues(func() (seeded, error) { return findMail(fixture.Quoted) })
	attachmentsFixture = sync.OnceValues(func() (seeded, error) { return findMail(fixture.Attachments) })
	trackedFixture     = sync.OnceValues(func() (seeded, error) { return findMail(fixture.Tracked) })
)

func fixtureOr(t *testing.T, load func() (seeded, error)) seeded {
	t.Helper()
	s, err := load()
	if err != nil {
		t.Fatalf("mail fixture: %v", err)
	}
	return s
}

func plainMail(t *testing.T) (msgID, convID, subject string) {
	t.Helper()
	s := fixtureOr(t, plainFixture)
	return s.msgID, s.convID, s.subject
}

func quotedMail(t *testing.T) (msgID, subject string) {
	t.Helper()
	s := fixtureOr(t, quotedFixture)
	return s.msgID, s.subject
}

func attachedMail(t *testing.T) (msgID, convID, attID, attName string) {
	t.Helper()
	s := fixtureOr(t, attachmentsFixture)
	return s.msgID, s.convID, s.attID, s.attName
}

func trackedMail(t *testing.T) (msgID, subject string) {
	t.Helper()
	s := fixtureOr(t, trackedFixture)
	return s.msgID, s.subject
}

var mutablePool = func() chan fixture.Mail {
	pool := make(chan fixture.Mail, len(fixture.Mutable))
	for _, m := range fixture.Mutable {
		pool <- m
	}
	return pool
}()

func mutableMail(t *testing.T) string {
	t.Helper()
	m := <-mutablePool
	id := messageIDInFolder("inbox", m.Subject)
	if id == "" {
		if err := deliver(m); err != nil {
			mutablePool <- m
			t.Fatalf("mail fixture: %v", err)
		}
		id = messageIDInFolder("inbox", m.Subject)
	}
	t.Cleanup(func() {
		if t.Failed() && id != "" {
			for _, args := range [][]string{
				{"mail", "messages", "move", "--into", "inbox", "--", id},
				{"mail", "messages", "unstar", "--", id},
				{"mail", "messages", "mark", "read", "--", id},
			} {
				_, _, _, _ = runArgs(nil, consenting(args)...)
			}
		}
		mutablePool <- m
	})
	if id == "" {
		t.Fatalf("the inbox holds no message subject %q", m.Subject)
	}
	return id
}

func messageIDInFolder(folder, subject string) string {
	return messageIDInFolderAs(account.Primary, folder, subject)
}

// Proton has a message in the mailbox before its search index can find it.
func messageIDInFolderAs(profile, folder, subject string) string {
	stdout, _, code, err := runAs(profile, nil, "--output", "json", "mail", "messages", "list",
		"--folder", folder, "--limit", "0")
	if err != nil || code != 0 {
		return ""
	}
	var data struct {
		Messages []struct {
			ID      string `json:"id"`
			Subject string `json:"subject"`
		} `json:"messages"`
	}
	if json.Unmarshal([]byte(stdout), &data) != nil {
		return ""
	}
	for _, m := range data.Messages {
		if m.Subject == subject {
			return m.ID
		}
	}
	return ""
}

func conversationIDOf(msgID string) string {
	stdout, _, code, err := runArgs(nil, "--output", "json", "mail", "messages", "get", msgID)
	if err != nil || code != 0 {
		return ""
	}
	var v struct {
		ConversationID string `json:"conversation_id"`
	}
	if json.Unmarshal([]byte(stdout), &v) != nil {
		return ""
	}
	return v.ConversationID
}

func findMessage(t *testing.T, folder, subject string) string {
	t.Helper()
	return findMessageAs(t, account.Primary, folder, subject)
}

func findMessageAs(t *testing.T, profile, folder, subject string) string {
	t.Helper()
	var id string
	waitFor(25*time.Second, 750*time.Millisecond, func() bool {
		id = messageIDInFolderAs(profile, folder, subject)
		return id != ""
	})
	return id
}

func sendTestMail(t *testing.T, subject string) string {
	t.Helper()
	return sentToSelf(t, account.Primary, subject)
}

func sentToSelfPaid(t *testing.T, subject string, flags ...string) string {
	t.Helper()
	return sentToSelf(t, account.Paid, subject, flags...)
}

func sentToSelf(t *testing.T, profile, subject string, flags ...string) string {
	t.Helper()
	address := accounts[profile].Address()
	runOKProfile(t, profile, append([]string{
		"mail", "messages", "send",
		"--to", address, "--subject", subject, "--body", "Integration test body: " + subject,
	}, flags...)...)
	inboxID := findMessageAs(t, profile, "inbox", subject)
	if sentID := findMessageAs(t, profile, "sent", subject); sentID != "" && sentID != inboxID {
		cleanupAs(t, profile, "Delete sent mail: proton mail messages delete "+sentID,
			"mail", "messages", "delete", "--", sentID)
	}
	if inboxID == "" {
		t.Fatalf("mail %q was not delivered to the %s account", subject, profile)
	}
	cleanupAs(t, profile, "Delete inbox mail: proton mail messages delete "+inboxID,
		"mail", "messages", "delete", "--", inboxID)
	return inboxID
}

func sendTestMailSecondary(t *testing.T, subject string) string {
	t.Helper()
	runOKSecondary(t, "mail", "messages", "send",
		"--to", selfEmail(), "--subject", subject, "--body", "Integration test body: "+subject)
	inboxID := findMessage(t, "inbox", subject)
	if inboxID == "" {
		t.Fatalf("secondary send %q never reached the primary's inbox", subject)
	}
	cleanupRun(t, "Delete inbox mail: proton mail messages delete "+inboxID,
		"mail", "messages", "delete", "--", inboxID)
	return inboxID
}

func secondaryMailContaining(t *testing.T, from, needle string) string {
	t.Helper()
	list := runJSONSecondary(t, "mail", "messages", "list", "--folder", "inbox", "--limit", "20")
	msgs, _ := list["messages"].([]interface{})
	for _, m := range msgs {
		mm := m.(map[string]interface{})
		if addr, _ := mm["from_address"].(string); addr != from {
			continue
		}
		id, _ := mm["id"].(string)
		if body, _, code := runSecondary(t, "mail", "messages", "get", "--body-only", id); code == 0 &&
			strings.Contains(body, needle) {
			return id
		}
	}
	return ""
}
