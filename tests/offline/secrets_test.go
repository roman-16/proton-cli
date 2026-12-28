package offline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestASecretFileIsJudgedBeforeTheNetwork(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	refuses(t, 1, []string{
		"pass", "items", "create", "--name", "GitHub",
		"--secret-file", "/run/secrets/github",
	}, "NAME=FILE")
	refuses(t, 1, []string{
		"pass", "items", "create", "--name", "GitHub",
		"--secret-file", "password=" + filepath.Join(dir, "nope"),
	}, "Could not read")
	refuses(t, 1, []string{
		"pass", "items", "create", "--name", "GitHub",
		"--secret-file", "password=" + empty,
	}, "is empty")
}

func TestAPasswordIsEitherMadeOrGiven(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "pw")
	if err := os.WriteFile(file, []byte("hunter2"), 0o600); err != nil {
		t.Fatal(err)
	}
	refuses(t, 1, []string{
		"pass", "items", "create", "--name", "GitHub",
		"--generate-password", "--secret-file", "password=" + file,
	}, "both set the password")
}

func TestAnItemsFieldsAreJudgedBeforeTheNetwork(t *testing.T) {
	file := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(file, []byte("hunter2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	create := []string{"pass", "items", "create", "--name", "Recovery codes"}
	refuses(t, 1, append(create, "--type", "note", "--secret-file", "password="+file),
		"A note item has no password.", "--type login and --type wifi have one")
	refuses(t, 1, append(create, "--type", "note", "--username", "roman", "--generate-password"),
		"A note item has no password or username.")
	refuses(t, 1, append(create, "--ssid", "home"), "A login item has no network name.", "--type wifi has one")
	refuses(t, 1, append(create, "--note", "hi", "--secret-file", "note="+file),
		"--note and --secret-file note both set the note.")

	update := []string{"pass", "items", "update", "Recovery codes"}
	refuses(t, 1, append(update, "--note", ""), "--note needs some text.", "--clear-note takes it off")
	refuses(t, 1, append(update, "--name", " "), "--name needs some text.")
	refuses(t, 1, append(update, "--note", "hi", "--clear-note"), "--note and --clear-note contradict each other.")
	refuses(t, 1, append(update, "--clear-password", "--secret-file", "password="+file),
		"--clear-password and --secret-file password contradict each other.")
	refuses(t, 1, append(update, "--clear-password", "--generate-password"), "contradict each other")
	refuses(t, 1, append(update, "--clear-field", "Hint", "--field", "Hint=x"),
		"--clear-field Hint and --field Hint contradict each other.")
}

func TestASecretIsNotAFlagValue(t *testing.T) {
	for _, flag := range []string{
		"--password", "--cvv", "--pin", "--number", "--private-key",
		"--totp-uri", "--hidden", "--totp-field",
	} {
		_, stderr, code := run(t, "pass", "items", "create", "--name", "GitHub", flag, "hunter2")
		if code != 1 {
			t.Errorf("%s: exit %d, want 1", flag, code)
		}
		if !strings.Contains(stderr, "Unknown flag: "+flag) {
			t.Errorf("%s: stderr says %q", flag, truncate(stderr))
		}
	}
	refuses(t, 1, []string{"drive", "links", "create", "/Documents", "--password", "hunter2"},
		"Unknown flag: --password")
	refuses(t, 1, []string{
		"mail", "messages", "send", "--to", "jane@example.com",
		"--subject", "Hi", "--body", "text", "--eo-password", "hunter2",
	},
		"Unknown flag: --eo-password")
}

// The password a stranger types is judged where every other value is: against
// the bounds Proton's own clients hold it to, before a request goes anywhere.
func TestAPasswordSetOnSomethingIsJudgedBeforeTheNetwork(t *testing.T) {
	dir := t.TempDir()
	write := func(name, contents string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	empty := write("empty", "\n")
	tooLong := write("long", strings.Repeat("x", 51))
	tooShort := write("short", "secret7")

	link := []string{"drive", "links", "create", "/Documents"}
	refuses(t, 1, append(link, "--link-password-file", filepath.Join(dir, "nope")), "Could not read")
	refuses(t, 1, append(link, "--link-password-file", empty), "is empty")
	refuses(t, 1, append(link, "--link-password-file", tooLong), "at most 50 characters")
	refuses(t, 1, append(link, "--clear-link-password", "--link-password-file", tooLong),
		"--link-password-file and --clear-link-password contradict each other.")
	refuses(t, 1, append(link, "--expires", "0s"), "longer than nothing", "--expires never")
	refuses(t, 1, append(link, "--expires", "soon"), "--expires", "--expires never")

	send := []string{
		"mail", "messages", "send", "--to", "jane@example.com", "--subject", "Hi",
		"--body", "text",
	}
	refuses(t, 1, append(send, "--eo-password-file", tooShort), "at least 8 characters")
	refuses(t, 1, append(send, "--eo-password-file", empty), "is empty")

	enable := []string{"pass", "settings", "extra-password", "enable"}
	refuses(t, 1, append(enable, "--extra-password-file", filepath.Join(dir, "nope")), "Could not read")
	refuses(t, 1, append(enable, "--extra-password-file", empty), "is empty")
	refuses(t, 1, append(enable, "--extra-password-file", tooShort), "at least eight characters")
}

func TestAStdinCollisionNamesTheFlagThatMovesOffTheStream(t *testing.T) {
	_, stderr, code := runWithStdin(t, "long enough to be a password",
		"mail", "messages", "send", "--to", "jane@example.com",
		"--subject", "Hi", "--body", "-", "--eo-password-file", "-")
	if code != 1 {
		t.Errorf("exit %d, want 1\nstderr: %s", code, truncate(stderr))
	}
	for _, phrase := range []string{"both read standard input", "--eo-password-file FILE"} {
		if !strings.Contains(stderr, phrase) {
			t.Errorf("stderr does not say %q: %s", phrase, truncate(stderr))
		}
	}
}

func TestAGeneratedPasswordIsShapedLikeAnyOther(t *testing.T) {
	stdout, _, code := run(t, "pass", "generate", "--words", "4", "--separator", "space", "--no-digits")
	if code != 0 {
		t.Fatalf("generate --words: exit %d", code)
	}
	_, made, ok := strings.Cut(strings.TrimSpace(stdout), ":")
	if !ok {
		t.Fatalf("generate --words printed %q", strings.TrimSpace(stdout))
	}
	if words := strings.Fields(made); len(words) != 4 {
		t.Errorf("--words 4 made %q", strings.TrimSpace(made))
	}
	if strings.ContainsAny(made, "0123456789") {
		t.Errorf("--no-digits made %q", strings.TrimSpace(made))
	}
	refuses(t, 1, []string{"pass", "generate", "--separator", "dots"}, "separator", "hyphen")
}
