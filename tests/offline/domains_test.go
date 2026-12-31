package offline

import (
	"strings"
	"testing"
)

// A value the interface declares a domain for is judged against that domain
// before anything is sent, and the refusal names the whole domain: somebody who
// guessed wrong needs the list, not the news that they were wrong.

func TestSettingValueOutsideItsDomainIsRefused(t *testing.T) {
	for _, tt := range []struct {
		args    []string
		phrases []string
	}{
		{[]string{"mail", "settings", "set", "view-mode", "threads"}, []string{"conversations", "messages"}},
		{[]string{"mail", "settings", "set", "view-mode", "7"}, []string{"conversations", "messages"}},
		{[]string{"mail", "settings", "set", "delay-send", "999"}, []string{"0-20 (seconds)"}},
		{[]string{"mail", "settings", "set", "page-size", "3"}, []string{"50", "100", "200"}},
		{[]string{"mail", "settings", "set", "draft-type", "text/markdown"}, []string{"text/html", "text/plain"}},
		{
			[]string{"mail", "settings", "set", "font-face", "comic-sans"},
			[]string{"font-face accepts:", "arial", "monospace", "times-new-roman", "verdana"},
		},
		{[]string{"mail", "settings", "set", "font-size", "15"}, []string{"10, 12, 14, 16, 18, 20, 22, 24, 26"}},
		{[]string{"mail", "settings", "set", "image-proxy", "3"}, []string{"image-proxy accepts: off, on"}},
		{
			[]string{"mail", "settings", "set", "block-sender-confirmation", "0"},
			[]string{"block-sender-confirmation accepts: off, on"},
		},
		{[]string{"mail", "settings", "set", "category-view", "1"}, []string{"category-view accepts: off, on"}},
		{
			[]string{"mail", "settings", "set", "remove-image-metadata", "1"},
			[]string{"remove-image-metadata accepts: off, on"},
		},
		{
			[]string{"mail", "settings", "set", "spam-action", "sometimes"},
			[]string{"just-move", "move-and-unsubscribe", "ask"},
		},
		{
			[]string{"account", "settings", "set", "week-start", "funday"},
			[]string{"week-start accepts", "monday", "sunday"},
		},
	} {
		refuses(t, 1, tt.args, tt.phrases...)
	}
}

// A key that does not exist is a reference that matched nothing, so it exits 3
// like every other miss and points at the list of the ones that do.
func TestUnknownSettingKeyIsRefusedAndPointsAtTheList(t *testing.T) {
	refuses(t, 3, []string{"mail", "settings", "set", "no-such-key", "1"},
		"no mail setting called", "mail settings list")
	refuses(t, 3, []string{"account", "settings", "set", "no-such-key", "on"},
		"no account setting called", "settings list")
	refuses(t, 3, []string{"calendar", "settings", "set", "no-such-key", "on"},
		"no calendar setting called", "calendar settings list")
	refuses(t, 3, []string{"drive", "settings", "set", "no-such-key", "on"},
		"no drive setting called", "drive settings list")
	refuses(t, 3, []string{"mail", "settings", "set", "message-buttons", "unread-read"},
		"no mail setting called", "mail settings list")
}

func TestPrimaryIsRefusedWhatNoCategoryChangeMayDoToIt(t *testing.T) {
	refuses(t, 1, []string{"mail", "settings", "categories", "disable", "social", "primary"},
		"Primary is always shown")
	refuses(t, 1, []string{"mail", "settings", "categories", "update", "24", "--notify=false"},
		"Primary's notifications cannot be changed")
}

func TestSettingSomethingNeedsAKeyAndAValue(t *testing.T) {
	refuses(t, 1, []string{"account", "settings", "set"},
		"needs KEY: a setting key", "account settings set --help")
	refuses(t, 1, []string{"account", "settings", "set", "locale"},
		"needs VALUE: a setting value", "account settings set --help")
}

func TestFlagValueOutsideItsDomainIsRefused(t *testing.T) {
	for _, tt := range []struct {
		args    []string
		phrases []string
	}{
		{
			[]string{"mail", "messages", "get", "--render", "wut", "any-ref"},
			[]string{"--render accepts:", "text", "html", "raw"},
		},
		{
			[]string{"calendar", "events", "respond", "--answer", "maybe", "any-ref"},
			[]string{"--answer accepts:", "accept", "tentative", "decline"},
		},
		{
			[]string{"drive", "photos", "list", "--tag", "bogus"},
			[]string{"--tag accepts:", "favorites"},
		},
		{
			[]string{"--output", "xml", "mail", "messages", "list"},
			[]string{"--output accepts:", "text", "json", "yaml"},
		},
		// A collection can only be ordered by a key it has, and which keys those
		// are differs, so each listing names its own.
		{
			[]string{"contacts", "list", "--sort", "nope"},
			[]string{"--sort accepts:", "name", "email"},
		},
		{
			[]string{"drive", "items", "list", "--sort", "nope"},
			[]string{"--sort accepts:", "name", "size", "modified"},
		},
		{
			[]string{"pass", "items", "list", "--sort", "nope"},
			[]string{"--sort accepts:", "name", "type", "modified", "created"},
		},
		{
			[]string{"pass", "items", "list", "--risk", "nope"},
			[]string{"--risk accepts:", "compromised", "missing-2fa", "reused", "weak"},
		},
	} {
		refuses(t, 1, tt.args, tt.phrases...)
	}
}

// A password check looks at logins, so asking for weak notes is asking for
// nothing - and it is the command line alone that says so.
func TestARiskOnSomethingWithNoPasswordIsRefused(t *testing.T) {
	refuses(t, 1, []string{"pass", "items", "list", "--risk", "weak", "--type", "note"},
		"--risk looks at logins")
	refuses(t, 1, []string{"pass", "items", "list", "--excluded", "--type", "note"},
		"--excluded looks at logins")
}

// An excluded login fails no check, so asking for both is asking for nothing.
func TestExcludedAndARiskAreRefusedTogether(t *testing.T) {
	refuses(t, 1, []string{"pass", "items", "list", "--excluded", "--risk", "weak"},
		"--excluded and --risk contradict each other.")
}

// A name and a note are taken off with the flag beside them, so an empty one
// and one given together with its clearing flag are both refused before
// anything is read.
func TestAnAliasFieldIsClearedByItsOwnFlag(t *testing.T) {
	refuses(t, 1, []string{"pass", "items", "update", "shop", "--display-name", ""},
		"--display-name needs a name.", "--clear-display-name")
	refuses(t, 1, []string{"pass", "items", "update", "shop", "--simplelogin-note", " "},
		"--simplelogin-note needs some text.", "--clear-simplelogin-note")
	refuses(t, 1, []string{"pass", "items", "update", "shop", "--display-name", "Jane R", "--clear-display-name"},
		"--display-name and --clear-display-name contradict each other.")
	refuses(t, 1, []string{"pass", "items", "update", "shop", "--simplelogin-note", "x", "--clear-simplelogin-note"},
		"--simplelogin-note and --clear-simplelogin-note contradict each other.")
}

// A tag is referenced by name only, so Proton's own number for it is refused
// too: the CLI neither accepts nor emits a raw enum.
func TestPhotoTagIsRefusedAsANumber(t *testing.T) {
	refuses(t, 1, []string{"drive", "photos", "list", "--tag", "2"}, "--tag accepts:")
}

// Proton allows only its own accent colours for a label, folder, calendar,
// contact group or event, so anything else is refused here rather than by the
// server.
func TestColourOffProtonsPaletteIsRefused(t *testing.T) {
	for _, args := range [][]string{
		{"mail", "settings", "labels", "create", "--name", "x", "--color", "#FFF000"},
		{"mail", "settings", "folders", "create", "--name", "x", "--color", "not-a-colour"},
		{"calendar", "settings", "calendars", "create", "--name", "x", "--color", "#123456"},
		{
			"calendar", "events", "create", "--title", "x", "--start", "2027-07-03T09:00",
			"--color", "#123456",
		},
		{"calendar", "events", "update", "x", "--color", "tomato"},
	} {
		refuses(t, 1, args, "not a Proton accent color")
	}
}

// The usage line says how many arguments a command takes, so the refusal is
// written from the same names it shows: what is missing, what it stands for, and
// a command line that works.
func TestWrongNumberOfArgumentsIsRefused(t *testing.T) {
	refuses(t, 1, []string{"api"}, "`proton api` needs METHOD: an HTTP method.", "proton api GET ")
	refuses(t, 1, []string{"api", "GET"}, "needs ENDPOINT: a Proton API path")
	refuses(t, 1, []string{"mail", "messages", "get"},
		"needs REF: a full ID, a short ID, or a human handle")
	refuses(t, 1, []string{"mail", "messages", "list", "inbox"},
		"takes no arguments, but 1 argument was given")
}

// An event's length can be said as an end or as a duration, and saying it both
// ways is a command line that means something its author did not check. Saying
// it with no start to hang off is the same mistake in the other direction. Both
// are decided by the flags alone, so neither costs a request to discover.
func TestAnEventsLengthIsStatedOnce(t *testing.T) {
	refuses(t, 1, []string{
		"calendar", "events", "create",
		"--title", "X", "--start", "2026-04-16T14:00",
		"--end", "2026-04-16T15:00", "--duration", "1h",
	},
		"--end and --duration", "pass one of them")

	for _, flag := range [][]string{{"--end", "2026-04-16T15:00"}, {"--duration", "1h"}} {
		refuses(t, 1, append([]string{"calendar", "events", "update", "any-ref"}, flag...),
			"needs --start")
	}
}

// Making a password reaches no account and needs no session: it happens on this
// machine and may never leave it.
func TestGeneratingAPasswordNeedsNoAccount(t *testing.T) {
	stdout, _, code := run(t, "pass", "generate", "--length", "24")
	if code != 0 {
		t.Fatalf("exit %d, want 0 - generating a password should not need a session", code)
	}
	if !strings.Contains(stdout, "Password:") {
		t.Errorf("expected a password, got: %s", stdout)
	}
}

// A password too short to hold one of every kind asked for is refused rather
// than silently dropping a kind.
func TestAPasswordTooShortForItsKindsIsRefused(t *testing.T) {
	refuses(t, 1, []string{"pass", "generate", "--length", "2"}, "cannot hold one of each")
}

// A filter is described on the command line, so everything wrong with the
// description is answerable there - and worth answering there, because the
// alternative is a filter that silently moves the wrong mail.
func TestAFilterDescribedWronglyIsRefused(t *testing.T) {
	create := func(rest ...string) []string {
		return append([]string{"mail", "settings", "filters", "create", "--name", "X"}, rest...)
	}
	for _, tt := range []struct {
		args    []string
		phrases []string
	}{
		{create("--star"), []string{"needs something to match", "--if"}},
		{create("--if", "subject contains x"), []string{"does nothing with it", "--into", "--star"}},
		{
			create("--if", "topic contains x", "--star"),
			[]string{"nothing called \"topic\"", "attachments", "recipient", "sender", "subject"},
		},
		{
			create("--if", "subject holds x", "--star"),
			[]string{"no way to match called \"holds\"", "contains", "is", "matches", "starts", "ends"},
		},
		{create("--if", "subject contains", "--star"), []string{"but not what to match"}},
		{create("--if", "attachments contains nope", "--star"), []string{"takes no value"}},
		{create("--if", "subject contains x", "--match", "either", "--star"), []string{"all", "any"}},
	} {
		refuses(t, 1, tt.args, tt.phrases...)
	}
}

// The two ways to write a filter are not two halves of one.
func TestAFilterIsEitherDescribedOrWritten(t *testing.T) {
	refuses(t, 1, []string{
		"mail", "settings", "filters", "create", "--name", "X",
		"--if", "subject contains x", "--sieve", "keep;",
	}, "if", "sieve")
}

// The same description, judged the same way, whichever command takes it.
func TestARewrittenFilterIsDescribedByTheSameRules(t *testing.T) {
	update := func(rest ...string) []string {
		return append([]string{"mail", "settings", "filters", "update", "X"}, rest...)
	}
	for _, tt := range []struct {
		args    []string
		phrases []string
	}{
		{update("--if", "topic contains x", "--star"), []string{"nothing called \"topic\""}},
		{update("--if", "subject contains x"), []string{"does nothing with it"}},
		{update("--if", "subject contains x", "--sieve", "keep;"), []string{"if", "sieve"}},
		{update(), []string{"Nothing to change", "--name", "--if"}},
	} {
		refuses(t, 1, tt.args, tt.phrases...)
	}
}

func TestADraftVersionIsJudgedBeforeAnythingIsSent(t *testing.T) {
	for _, version := range []string{"", "latest", "3F9A1C7E5B2D8046", "3f9a1c7e"} {
		refuses(t, 1, []string{"mail", "drafts", "send", "5bH2mQxK", "--if-version", version},
			"is not a draft version", "proton mail messages get 5bH2mQxK")
	}
}
