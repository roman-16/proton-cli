package syncs

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestScanReadsFilesAndFoldersAndSetsAsideTheRest(t *testing.T) {
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(root, "sub", "skip-me"), 0o755))
	must(os.WriteFile(filepath.Join(root, "a.txt"), []byte("abc"), 0o644))
	must(os.WriteFile(filepath.Join(root, "sub", "b.txt"), []byte("de"), 0o644))
	must(os.WriteFile(filepath.Join(root, "sub", "skip-me", "c.txt"), []byte("f"), 0o644))
	must(os.WriteFile(filepath.Join(root, ".proton-cli  half"), []byte("x"), 0o600))
	if runtime.GOOS != "windows" {
		must(os.Symlink("a.txt", filepath.Join(root, "link")))
	}

	scanned, err := Scan(root, func(rel string, dir bool) bool { return rel == "sub/skip-me" })
	if err != nil {
		t.Fatal(err)
	}
	if got := scanned.Items["a.txt"]; got.Dir || got.Size != 3 || got.Mtime == 0 {
		t.Errorf("a.txt = %+v", got)
	}
	if got := scanned.Items["sub"]; !got.Dir {
		t.Errorf("sub = %+v", got)
	}
	if _, ok := scanned.Items["sub/skip-me/c.txt"]; ok {
		t.Error("a folder left out was read")
	}
	if len(scanned.Leftovers) != 1 || scanned.Leftovers[0] != ".proton-cli  half" {
		t.Errorf("leftovers = %v", scanned.Leftovers)
	}
	if runtime.GOOS != "windows" && (len(scanned.Skipped) != 1 || scanned.Skipped[0] != (Skip{Path: "link", Reason: SkipSymlink})) {
		t.Errorf("skipped = %v", scanned.Skipped)
	}
}

func TestAMissingFolderIsSaidToBeMissing(t *testing.T) {
	if _, err := Scan(filepath.Join(t.TempDir(), "not-there"), nil); err != ErrFolderMissing {
		t.Errorf("Scan answered %v", err)
	}
}
