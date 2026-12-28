package gitignore

import "testing"

func TestExcluded(t *testing.T) {
	type check struct {
		path  string
		dir   bool
		wants bool
	}
	cases := []struct {
		patterns []string
		checks   []check
	}{
		{[]string{"*.tmp"}, []check{
			{"a.tmp", false, true}, {"deep/down/b.tmp", false, true}, {"a.tmpx", false, false}, {"tmp", false, false},
		}},
		{[]string{"build/"}, []check{
			{"build", true, true}, {"build", false, false}, {"src/build", true, true}, {"build/out.o", false, true},
		}},
		{[]string{"/build"}, []check{
			{"build", true, true}, {"src/build", true, false},
		}},
		{[]string{"docs/*.md"}, []check{
			{"docs/a.md", false, true}, {"docs/deep/a.md", false, false}, {"x/docs/a.md", false, false},
		}},
		{[]string{"**/cache"}, []check{
			{"cache", true, true}, {"a/b/cache", true, true}, {"a/b/cache/x", false, true},
		}},
		{[]string{"renders/**"}, []check{
			{"renders/a.wav", false, true}, {"renders/x/y.wav", false, true}, {"renders", true, false},
		}},
		{[]string{"a/**/b"}, []check{
			{"a/b", false, true}, {"a/x/b", false, true}, {"a/x/y/b", false, true}, {"x/a/b", false, false},
		}},
		{[]string{"*.log", "!keep.log"}, []check{
			{"a.log", false, true}, {"keep.log", false, false}, {"sub/keep.log", false, false},
		}},
		{[]string{"logs/", "!logs/keep.log"}, []check{
			{"logs/keep.log", false, true},
		}},
		{[]string{"logs/*", "!logs/keep.log"}, []check{
			{"logs/keep.log", false, false}, {"logs/other.log", false, true},
		}},
		{[]string{"file?.txt", "[abc].md", "[!x]y"}, []check{
			{"file1.txt", false, true},
			{"file12.txt", false, false},
			{"b.md", false, true},
			{"d.md", false, false},
			{"ay", false, true},
			{"xy", false, false},
		}},
		{[]string{"# comment", "", `\#hash`, `\!bang`, "trail   "}, []check{
			{"# comment", false, false}, {"#hash", false, true}, {"!bang", false, true}, {"trail", false, true},
		}},
		{[]string{"*.proton-cli"}, []check{{"a b.proton-cli", false, true}}},
	}
	for _, c := range cases {
		m, err := New(c.patterns)
		if err != nil {
			t.Fatalf("%q: %v", c.patterns, err)
		}
		for _, ch := range c.checks {
			if got := m.Excluded(ch.path, ch.dir); got != ch.wants {
				t.Errorf("%q excludes %q (dir %v) = %v, want %v", c.patterns, ch.path, ch.dir, got, ch.wants)
			}
		}
	}
}

func TestCheck(t *testing.T) {
	if err := Check(`trailing\`); err == nil {
		t.Error("a lone trailing backslash passed")
	}
	if err := Check("*.tmp"); err != nil {
		t.Error(err)
	}
}

func TestNoPatternsExcludeNothing(t *testing.T) {
	var m *Matcher
	if m.Excluded("a", false) {
		t.Error("a nil matcher excluded something")
	}
}
