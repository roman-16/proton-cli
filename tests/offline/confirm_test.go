package offline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withPolicy(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestADeniedCommandExitsSix(t *testing.T) {
	refuses(t, 6, []string{"--confirm", "deletions=deny", "mail", "messages", "delete", "5bH2mQxK"},
		"Deleting is turned off by your confirmation policy")
}

func TestYesDoesNotAnswerADeny(t *testing.T) {
	refuses(t, 6, []string{"--confirm", "deletions=deny", "--yes", "mail", "messages", "delete", "5bH2mQxK"},
		"turned off by your confirmation policy")
}

func TestDryRunDoesNotEscapeADeny(t *testing.T) {
	refuses(t, 6, []string{"--confirm", "drive:all=deny", "--dry-run", "drive", "items", "delete", "/x"},
		"turned off by your confirmation policy")
}

func TestADenialOffersNoWayAroundItself(t *testing.T) {
	_, stderr, _ := run(t, "--confirm", "deletions=deny", "mail", "messages", "delete", "5bH2mQxK")
	for _, leak := range []string{"Try:", "config.yaml", "--yes", "deny"} {
		if strings.Contains(stderr, leak) {
			t.Errorf("the refusal mentions %q, which is a way around it:\n%s", leak, stderr)
		}
	}
}

func TestAReadIsStoppedWhenThePolicyAsksAboutReads(t *testing.T) {
	refuses(t, 1, []string{"--confirm", "reads", "mail", "messages", "list"},
		"Running proton mail messages list needs confirmation",
		"Your confirmation policy asks about reads",
		"--yes to confirm")
}

func TestYesAnswersAPolicyAsk(t *testing.T) {
	_, stderr, code := run(t, "--confirm", "reads", "--yes", "mail", "messages", "list")
	if strings.Contains(stderr, "needs confirmation") {
		t.Errorf("--yes should have answered the policy:\n%s", stderr)
	}
	if code == 6 {
		t.Errorf("an ask is not a deny:\n%s", stderr)
	}
}

func TestAMutationAsksWhereItCanSayWhatItWouldDo(t *testing.T) {
	_, stderr, _ := run(t, "--confirm", "mutations", "mail", "messages", "list")
	if strings.Contains(stderr, "needs confirmation") {
		t.Errorf("a read is not a mutation:\n%s", stderr)
	}
}

func TestAScopedExceptionHoldsBesideItsRule(t *testing.T) {
	refuses(t, 1, []string{"--confirm", "reads, mail:default", "pass", "items", "list"},
		"needs confirmation")

	_, stderr, _ := run(t, "--confirm", "reads, mail:default", "mail", "messages", "list")
	if strings.Contains(stderr, "needs confirmation") {
		t.Errorf("the exception should have left mail alone:\n%s", stderr)
	}
}

func TestAFlagCannotLoosenTheFile(t *testing.T) {
	path := withPolicy(t, "confirm:\n  deny:\n    \"*\": deletions\n")
	refuses(t, 6, []string{"--config", path, "--confirm", "default", "mail", "messages", "delete", "5bH2mQxK"},
		"turned off by your confirmation policy")
}

func TestAScopeThatIsNotACommandIsRefused(t *testing.T) {
	refuses(t, 1, []string{"--confirm", "mail lettuce:all", "mail", "messages", "list"},
		"is not a command, so it cannot be a confirmation scope")
}

func TestABadClassNamesTheRealOnes(t *testing.T) {
	refuses(t, 1, []string{"--confirm", "everything", "mail", "messages", "list"},
		"default", "deletions", "mutations", "reads", "all")
}

func TestAMalformedConfigStopsEverything(t *testing.T) {
	path := withPolicy(t, "loglevel: warn\n")
	refuses(t, 1, []string{"--config", path, "mail", "messages", "list"}, "unknown field", path)
}

func TestANamedConfigThatIsMissingIsRefused(t *testing.T) {
	refuses(t, 1, []string{"--config", "/nonexistent/config.yaml", "mail", "messages", "list"},
		"/nonexistent/config.yaml")
}

func TestAProfileInsideItsOwnSectionIsRefused(t *testing.T) {
	path := withPolicy(t, "per-profile:\n  work:\n    profile: other\n")
	refuses(t, 1, []string{"--config", path, "mail", "messages", "list"}, "unknown field", "profile")
}

func TestAPerProfileSectionAppliesOnlyToThatProfile(t *testing.T) {
	path := withPolicy(t, "per-profile:\n  work:\n    confirm:\n      deny:\n        \"*\": deletions\n")
	refuses(t, 6, []string{"--config", path, "--profile", "work", "mail", "messages", "delete", "5bH2mQxK"},
		"turned off by your confirmation policy")

	_, stderr, code := run(t, "--config", path, "--profile", "other", "mail", "messages", "delete", "5bH2mQxK", "--yes")
	if code == 6 || strings.Contains(stderr, "confirmation policy") {
		t.Errorf("another profile should be unaffected: exit %d\n%s", code, stderr)
	}
}

func TestNoPolicyChangesNothing(t *testing.T) {
	_, stderr, code := run(t, "mail", "messages", "list")
	if code == 6 || strings.Contains(stderr, "confirmation policy") {
		t.Errorf("an unconfigured install must not consult a policy: exit %d\n%s", code, stderr)
	}
}

func TestADenyReachesWhatACommandDoesInAnotherApp(t *testing.T) {
	refuses(t, 6, []string{"--confirm", "meet:all=deny", "calendar", "events", "create", "--title", "Review", "--start", "2026-11-03T10:00", "--meet"},
		"Running proton meet meetings create is turned off by your confirmation policy")
	refuses(t, 6, []string{"--confirm", "drive:all=deny", "account", "export", "drive", "--dest-dir", t.TempDir()},
		"Running proton drive items download is turned off by your confirmation policy")
	refuses(t, 6, []string{"--confirm", "mail:reads=deny", "index", "create", "mail"},
		"Running proton mail messages get is turned off by your confirmation policy")
}

func TestABlockedAppIsLeftOutOfWhatCoversThemAll(t *testing.T) {
	_, stderr, code := run(t, "--confirm", "drive:all=deny", "account", "export", "--dest-dir", t.TempDir())
	if code != 2 || !strings.Contains(stderr, "Drive is not in the copy: running proton drive items download is turned off") {
		t.Errorf("exit %d, want the export to go on without Drive as far as signing in:\n%s", code, truncate(stderr))
	}
}

func TestAPolicyThatAsksDoesSoBeforeTheWork(t *testing.T) {
	for _, tc := range []struct {
		args []string
		says string
	}{
		{[]string{"index", "create", "mail"}, "Would index mail. Your confirmation policy asks about mutations."},
		{[]string{"index", "create", "mail", "drive"}, "Would index mail and drive."},
		{[]string{"account", "login", "--user", "you@proton.me"}, "Would sign in as you@proton.me (profile"},
		{[]string{"drive", "sync", "watch"}, "Running proton drive sync watch needs confirmation"},
	} {
		refuses(t, 1, append([]string{"--confirm", "mutations"}, tc.args...), tc.says, "--yes to confirm")
	}
	refuses(t, 2, []string{"--confirm", "mutations", "--yes", "index", "create", "mail"}, "not signed in")
	refuses(t, 2, []string{"--confirm", "mutations", "--yes", "drive", "sync", "watch"}, "not signed in")
}

func TestUpdatingWithNothingIndexedAsksNothing(t *testing.T) {
	_, stderr, code := run(t, "--confirm", "mutations", "index", "update")
	if code != 0 || strings.Contains(stderr, "Would index") {
		t.Errorf("exit %d\nstderr: %s", code, truncate(stderr))
	}
}
