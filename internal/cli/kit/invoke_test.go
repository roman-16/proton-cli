package kit

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/roman-16/proton-cli/internal/app"
	"github.com/roman-16/proton-cli/internal/idcache"
)

// A reference is a pair only when both halves are IDs, and an ID a listing showed
// as the second half of a pair gets its first half back. A short ID works on
// either side of the slash, which StepExpand cannot do: a slash is not part of
// an ID, so the whole token never looks short to it.
func TestExpandPair(t *testing.T) {
	full := func(seed string) string {
		return seed + strings.Repeat("A", 86-len(seed)) + "=="
	}
	share, item, unseen := full("shareAB1"), full("itemXY23"), full("unseen12")

	dir := t.TempDir()
	a := &app.App{IDCache: idcache.New(filepath.Join(dir, "ids.json"))}
	if err := a.IDCache.Save(idcache.Entry{Collection: "pass items", Ref: JoinPair(share, item)}); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name          string
		ref           string
		first, second string
	}{
		{"both halves short", "shareAB1/itemXY23", share, item},
		{"only the second short", share + "/itemXY23", share, item},
		{"only the first short", "shareAB1/" + item, share, item},
		{"already full", share + "/" + item, share, item},
		{"an occurrence rides along", share + "/" + item + "@2026-04-22T09:00", share, item + "@2026-04-22T09:00"},
		{"a bare ID gets its first half back", item, share, item},
		{"a bare short ID gets its first half back", "itemXY23@2026-04-22", share, item + "@2026-04-22"},
		{"a bare ID nothing showed", unseen, "", unseen},
		{"an uncached half makes it a name", "shareAB1/notcache", "", "shareAB1/notcache"},
		{"a name with a slash", "Q3/Q4 review", "", "Q3/Q4 review"},
		{"a handle is not a pair", "GitHub", "", "GitHub"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first, second, err := ExpandPair(a, tc.ref)
			if err != nil {
				t.Fatalf("ExpandPair(%q): %v", tc.ref, err)
			}
			if first != tc.first || second != tc.second {
				t.Errorf("ExpandPair(%q) = (%q, %q), want (%q, %q)", tc.ref, first, second, tc.first, tc.second)
			}
		})
	}
}

func TestDedupePreservesOrder(t *testing.T) {
	got := Dedupe([]string{"c", "a", "c", "b", "a"})
	want := []string{"c", "a", "b"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("Dedupe = %v, want %v", got, want)
	}
}

// The verb vocabulary is closed, and the mutating subset has to be a subset of it:
// a verb that changes state but is not listed as a verb could never be reached.
func TestMutatingVerbsAreDeclaredVerbs(t *testing.T) {
	for verb := range Mutating {
		if _, ok := Verbs[verb]; !ok {
			t.Errorf("%q is marked mutating but is not in the vocabulary", verb)
		}
	}
}

// Every verb has to say what it means, or the vocabulary is just a list of words.
func TestEveryVerbIsExplained(t *testing.T) {
	for verb, meaning := range Verbs {
		if strings.TrimSpace(meaning) == "" {
			t.Errorf("%q has no meaning recorded", verb)
		}
		if verb != strings.ToLower(verb) {
			t.Errorf("%q should be lower case", verb)
		}
	}
}

func TestEveryPlaceholderIsExplained(t *testing.T) {
	for name, p := range Placeholders {
		if strings.TrimSpace(p.Means) == "" {
			t.Errorf("%q has no meaning recorded", name)
		}
		if name != strings.ToUpper(name) {
			t.Errorf("%q should be upper case", name)
		}
	}
}

func TestHintList(t *testing.T) {
	for _, tc := range []struct {
		in   []string
		want string
	}{
		{nil, ""},
		{[]string{"unread"}, "--unread"},
		{[]string{"unread", "from"}, "--unread or --from"},
		{[]string{"unread", "from", "older-than"}, "--unread, --from or --older-than"},
		{[]string{"--unread", "from"}, "--unread or --from"},
	} {
		if got := HintList(tc.in...); got != tc.want {
			t.Errorf("HintList(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// What to do about a short answer depends on why it is short: a thing sealed to
// a key a password reset locked is opened by reactivating the key, and anything
// else is a bug to report. Both are said when both happened.
func TestTheRemedyFollowsTheReason(t *testing.T) {
	for _, tc := range []struct {
		count, locked int
		want          []string
		never         []string
	}{
		{count: 3, locked: 0, want: []string{"proton report"}, never: []string{"reactivate"}},
		{count: 1, locked: 1, want: []string{"It is sealed", "proton account keys reactivate", "opens it"}, never: []string{"proton report"}},
		{count: 3, locked: 3, want: []string{"They are sealed", "opens them"}, never: []string{"proton report"}},
		{count: 3, locked: 1, want: []string{"1 of them is", "opens those", "proton report"}},
		{count: 5, locked: 2, want: []string{"2 of them are", "opens those", "proton report"}},
	} {
		got := remedy(tc.count, tc.locked, 0)
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("remedy(%d, %d) = %q, want it to say %q", tc.count, tc.locked, got, w)
			}
		}
		for _, n := range tc.never {
			if strings.Contains(got, n) {
				t.Errorf("remedy(%d, %d) = %q, which must not say %q", tc.count, tc.locked, got, n)
			}
		}
	}
}

func TestARecordsJSONIDIsTheReferenceItsScreenShows(t *testing.T) {
	type record struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	type numbered struct {
		ID int `json:"id"`
	}
	type wrapped struct {
		Conversation record   `json:"conversation"`
		Messages     []record `json:"messages"`
	}
	type halved struct {
		ItemID string `json:"item_id"`
	}
	for _, tc := range []struct {
		name   string
		object any
		shown  string
		agrees bool
	}{
		{"the same token", record{ID: "share/item"}, "share/item", true},
		{"a number", numbered{ID: 42}, "42", true},
		{"wrapped under its own name", wrapped{Conversation: record{ID: "c1"}}, "c1", true},
		{"half of the reference", record{ID: "item"}, "share/item", false},
		{"under another key", halved{ItemID: "item"}, "item", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := &showing{in: "things"}
			row.cell(true, "", false, tc.shown)
			if err := row.agrees(tc.object); (err == nil) != tc.agrees {
				t.Errorf("agrees = %v, want agreement %v", err, tc.agrees)
			}
		})
	}
}
