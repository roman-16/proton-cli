package syncs

import (
	"strings"
	"testing"
	"time"
)

func TestConflictName(t *testing.T) {
	day := time.Date(2026, 12, 20, 14, 35, 0, 0, time.UTC)
	cases := []struct {
		name string
		n    int
		want string
	}{
		{"song.py", 1, "song (roman-work 2026-12-20).py"},
		{"song.py", 2, "song (roman-work 2026-12-20 2).py"},
		{"Makefile", 1, "Makefile (roman-work 2026-12-20)"},
		{".bashrc", 1, ".bashrc (roman-work 2026-12-20)"},
		{"archive.tar.gz", 1, "archive.tar (roman-work 2026-12-20).gz"},
		{"odd.", 1, "odd. (roman-work 2026-12-20)"},
	}
	for _, c := range cases {
		if got := ConflictName(c.name, "roman-work", day, c.n); got != c.want {
			t.Errorf("ConflictName(%q, %d) = %q, want %q", c.name, c.n, got, c.want)
		}
	}
}

func TestUsable(t *testing.T) {
	for _, name := range []string{"", ".", "..", "a/b", "a\x00"} {
		if usableOn("linux", name) || usableOn("windows", name) {
			t.Errorf("%q passed", name)
		}
	}
	if !usableOn("linux", "a:b?") {
		t.Error("Linux refused a name it can hold")
	}
	for _, name := range []string{"a:b", "q?", "CON", "con.txt", "LPT1", "trailing.", "trailing ", "tab\t"} {
		if usableOn("windows", name) {
			t.Errorf("Windows took %q", name)
		}
	}
	for _, name := range []string{"COM10", "console.txt", "normal name.txt"} {
		if !usableOn("windows", name) {
			t.Errorf("Windows refused %q", name)
		}
	}
	if usableOn("linux", strings.Repeat("ü", 128)) {
		t.Error("Linux took a name over 255 bytes")
	}
}

func TestFold(t *testing.T) {
	if foldOn("linux", "A.txt") == foldOn("linux", "a.txt") {
		t.Error("Linux folded case")
	}
	if foldOn("darwin", "A.txt") != foldOn("darwin", "a.txt") {
		t.Error("macOS kept case apart")
	}
	if foldOn("windows", "caf\u00e9") != foldOn("windows", "cafe\u0301") {
		t.Error("Windows kept Unicode forms apart")
	}
}
