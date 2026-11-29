package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestASecretLosesOneLineBreakAndNothingElse(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"s3cret\n", "s3cret"},
		{"s3cret", "s3cret"},
		{"s3cret\r\n", "s3cret"},
		{" s3cret \n", " s3cret "},
		{"line 1\nline 2\n\n", "line 1\nline 2\n"},
		{"\tindented", "\tindented"},
	} {
		path := filepath.Join(t.TempDir(), "secret")
		if err := os.WriteFile(path, []byte(tc.in), 0o600); err != nil {
			t.Fatal(err)
		}
		fromFile, err := ReadSecretFile(path)
		if err != nil || fromFile != tc.want {
			t.Errorf("file %q = %q, %v, want %q", tc.in, fromFile, err, tc.want)
		}
		fromStdin, err := ReadSecretStdin(strings.NewReader(tc.in))
		if err != nil || fromStdin != tc.want {
			t.Errorf("stdin %q = %q, %v, want %q", tc.in, fromStdin, err, tc.want)
		}
	}
}

func TestABlankSecretIsRefused(t *testing.T) {
	for _, in := range []string{"", "\n", "  \n", "\r\n\n"} {
		path := filepath.Join(t.TempDir(), "secret")
		if err := os.WriteFile(path, []byte(in), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadSecretFile(path); err == nil || !strings.Contains(err.Error(), "is empty") {
			t.Errorf("file %q: %v, want it refused as empty", in, err)
		}
		if _, err := ReadSecretStdin(strings.NewReader(in)); err == nil || !strings.Contains(err.Error(), "Nothing arrived") {
			t.Errorf("stdin %q: %v, want it refused as empty", in, err)
		}
	}
}
