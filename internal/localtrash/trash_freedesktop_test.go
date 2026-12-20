//go:build !darwin && !windows

package localtrash

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrashMovesIntoTheHomeTrashWithItsOrigin(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	for range 2 {
		victim := filepath.Join(root, "notes", "old file.md")
		if err := os.MkdirAll(filepath.Dir(victim), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(victim, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := Trash(victim); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(victim); !os.IsNotExist(err) {
			t.Fatalf("%s is still there", victim)
		}
	}
	trash := filepath.Join(root, "data", "Trash")
	for _, name := range []string{"old file.md", "old file.md.2"} {
		if _, err := os.Stat(filepath.Join(trash, "files", name)); err != nil {
			t.Errorf("files/%s: %v", name, err)
		}
		info, err := os.ReadFile(filepath.Join(trash, "info", name+".trashinfo"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(info), "Path="+escape(filepath.Join(root, "notes", "old file.md"))) ||
			!strings.HasPrefix(string(info), "[Trash Info]\n") || !strings.Contains(string(info), "DeletionDate=") {
			t.Errorf("%s.trashinfo:\n%s", name, info)
		}
	}
}

func TestEscapeKeepsTheSeparators(t *testing.T) {
	if got := escape("/home/a b/ü%.md"); got != "/home/a%20b/%C3%BC%25.md" {
		t.Errorf("escape = %q", got)
	}
}
