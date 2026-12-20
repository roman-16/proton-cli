//go:build !windows

package localfile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAWrittenFileGetsTheFoldersUsualPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.txt")
	if err := Publish(path, []byte("x"), time.Time{}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fi.Mode().Perm(), fresh(dir); got != want || got == 0o600 && want != 0o600 {
		t.Errorf("a new file is %v, want %v", got, want)
	}
}

func TestAReplacedFileKeepsItsPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "run.sh")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := Publish(path, []byte("new"), time.Time{}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o750 {
		t.Errorf("the replaced file is %v, want -rwxr-x---", fi.Mode().Perm())
	}
}
