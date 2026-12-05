package idcache

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func newTestCache(t *testing.T) *Cache {
	t.Helper()
	return New(filepath.Join(t.TempDir(), "cache.json"))
}

func mail(refs ...string) []Entry {
	out := make([]Entry, 0, len(refs))
	for _, r := range refs {
		out = append(out, Entry{Collection: "mail messages", Ref: r})
	}
	return out
}

func refs(entries []Entry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Ref)
	}
	return out
}

func values(cands []Candidate) []string {
	out := make([]string, 0, len(cands))
	for _, c := range cands {
		out = append(out, c.Value)
	}
	return out
}

func TestSaveLoadRoundTrip(t *testing.T) {
	c := newTestCache(t)
	if err := c.Save(mail("a", "b", "c")...); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got := refs(c.load())
	want := []string{"a", "b", "c"}
	if !equalSlice(got, want) {
		t.Errorf("load: got %v, want %v", got, want)
	}
}

func TestSaveKeepsOneEntryPerThing(t *testing.T) {
	c := newTestCache(t)
	if err := c.Save(mail("a", "b")...); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(mail("b", "c", "a")...); err != nil {
		t.Fatal(err)
	}
	got := refs(c.load())
	want := []string{"b", "c", "a"}
	if !equalSlice(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestAReferenceShownAgainOutlivesThePrune(t *testing.T) {
	c := newTestCache(t)
	if err := c.Save(mail("shown-again")...); err != nil {
		t.Fatal(err)
	}
	seed := make([]Entry, MaxEntries-1)
	for i := range seed {
		seed[i] = Entry{Collection: "mail messages", Ref: fmt.Sprintf("seed-%05d", i)}
	}
	if err := c.Save(seed...); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(mail("shown-again", "new-entry")...); err != nil {
		t.Fatal(err)
	}
	if got, err := c.Resolve("shown-again"); err != nil || got != "shown-again" {
		t.Errorf("Resolve = %q, %v; want the reference just shown", got, err)
	}
	if got := c.Candidates("mail messages", "shown"); len(got) == 0 || !strings.HasPrefix("shown-again", got[0].Value) {
		t.Errorf("Candidates = %v, want the reference just shown first", values(got))
	}
}

func TestSaveKeepsTheSameRefInTwoCollections(t *testing.T) {
	c := newTestCache(t)
	if err := c.Save(
		Entry{Collection: "mail messages", Ref: "a"},
		Entry{Collection: "mail conversations", Ref: "a"},
	); err != nil {
		t.Fatal(err)
	}
	if got := len(c.load()); got != 2 {
		t.Errorf("got %d entries, want 2", got)
	}
}

func TestSavePrefersTheNewestReading(t *testing.T) {
	c := newTestCache(t)
	_ = c.Save(Entry{Collection: "mail messages", Ref: "a"})
	_ = c.Save(Entry{Collection: "mail messages", Ref: "a", Handles: []string{"Invoice"}})
	got := c.load()
	if len(got) != 1 || len(got[0].Handles) != 1 || got[0].Handles[0] != "Invoice" {
		t.Errorf("got %+v, want one entry handled Invoice", got)
	}
}

func TestSaveDropsWhatNamesNothing(t *testing.T) {
	c := newTestCache(t)
	if err := c.Save(
		Entry{Collection: "mail messages", Ref: ""},
		Entry{Collection: "mail messages", Ref: "a"},
		Entry{Collection: "", Ref: "b"},
	); err != nil {
		t.Fatal(err)
	}
	if got := refs(c.load()); !equalSlice(got, []string{"a"}) {
		t.Errorf("entries with nothing to file were kept: %v", got)
	}
}

func TestSavePrunesAtMaxEntries(t *testing.T) {
	c := newTestCache(t)
	seed := make([]Entry, MaxEntries)
	for i := range seed {
		seed[i] = Entry{Collection: "mail messages", Ref: fmt.Sprintf("seed-%05d", i)}
	}
	if err := c.Save(seed...); err != nil {
		t.Fatal(err)
	}
	if got := len(c.load()); got != MaxEntries {
		t.Fatalf("expected %d entries after seed, got %d", MaxEntries, got)
	}
	if err := c.Save(mail("new-entry")...); err != nil {
		t.Fatal(err)
	}
	loaded := c.load()
	if got := len(loaded); got != MaxEntries {
		t.Errorf("expected %d entries after prune, got %d", MaxEntries, got)
	}
	if loaded[0].Ref == "seed-00000" {
		t.Errorf("oldest entry should have been pruned; head=%q", loaded[0].Ref)
	}
	if loaded[len(loaded)-1].Ref != "new-entry" {
		t.Errorf("newest entry not at tail; tail=%q", loaded[len(loaded)-1].Ref)
	}
}

func TestResolveExactMatch(t *testing.T) {
	c := newTestCache(t)
	_ = c.Save(mail("abc12345xyz", "def67890qwerty")...)
	got, err := c.Resolve("abc12345")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != "abc12345xyz" {
		t.Errorf("got %q, want abc12345xyz", got)
	}
}

func TestResolveFindsEitherHalfOfACompoundReference(t *testing.T) {
	c := newTestCache(t)
	_ = c.Save(Entry{Collection: "calendar events", Ref: "cal12345xyz/evt67890abc"})
	for short, want := range map[string]string{
		"cal12345": "cal12345xyz",
		"evt67890": "evt67890abc",
	} {
		got, err := c.Resolve(short)
		if err != nil {
			t.Fatalf("Resolve(%q): %v", short, err)
		}
		if got != want {
			t.Errorf("Resolve(%q) = %q, want %q", short, got, want)
		}
	}
}

func TestResolveDoesNotCallARepeatedHalfAmbiguous(t *testing.T) {
	c := newTestCache(t)
	_ = c.Save(
		Entry{Collection: "calendar events", Ref: "cal12345xyz/evt00000one"},
		Entry{Collection: "calendar events", Ref: "cal12345xyz/evt11111two"},
	)
	got, err := c.Resolve("cal12345")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != "cal12345xyz" {
		t.Errorf("got %q, want cal12345xyz", got)
	}
}

func TestResolveNotFound(t *testing.T) {
	c := newTestCache(t)
	_ = c.Save(mail("abc12345xyz")...)
	_, err := c.Resolve("nope")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestResolveAmbiguous(t *testing.T) {
	c := newTestCache(t)
	_ = c.Save(mail("abc12345first", "abc12345second", "def67890other")...)
	_, err := c.Resolve("abc12345")
	var amb *AmbiguousError
	if !errors.As(err, &amb) {
		t.Fatalf("expected *AmbiguousError, got %v", err)
	}
	if amb.Prefix != "abc12345" {
		t.Errorf("Prefix = %q, want abc12345", amb.Prefix)
	}
	sort.Strings(amb.Candidates)
	want := []string{"abc12345first", "abc12345second"}
	if !equalSlice(amb.Candidates, want) {
		t.Errorf("Candidates = %v, want %v", amb.Candidates, want)
	}
}

func TestCandidatesOfferTheShortFormAndEveryHandle(t *testing.T) {
	c := newTestCache(t)
	_ = c.Save(Entry{
		Collection: "contacts", Ref: "QmxLp2RtAAAAAAAA",
		Handles: []string{"Jane Doe", "jane@example.com"},
	})
	got := values(c.Candidates("contacts", ""))
	want := []string{"QmxLp2Rt", "Jane Doe", "jane@example.com"}
	if !equalSlice(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestCandidatesAreFilteredByWhatWasTyped(t *testing.T) {
	c := newTestCache(t)
	_ = c.Save(Entry{
		Collection: "contacts", Ref: "QmxLp2RtAAAAAAAA",
		Handles: []string{"Jane Doe", "jane@example.com"},
	})
	for typed, want := range map[string][]string{
		"Qmx":  {"QmxLp2Rt"},
		"jane": {"Jane Doe", "jane@example.com"},
		"zz":   {},
	} {
		if got := values(c.Candidates("contacts", typed)); !equalSlice(got, want) {
			t.Errorf("Candidates(%q) = %v, want %v", typed, got, want)
		}
	}
}

func TestCandidatesOfferTheWholeRefOnceMoreThanEightIsTyped(t *testing.T) {
	c := newTestCache(t)
	_ = c.Save(mail("abc12345xyzlonger")...)
	if got := values(c.Candidates("mail messages", "abc12345x")); !equalSlice(got, []string{"abc12345xyzlonger"}) {
		t.Errorf("got %v, want the whole reference", got)
	}
}

func TestCandidatesSeeOnlyTheirOwnCollection(t *testing.T) {
	c := newTestCache(t)
	_ = c.Save(
		Entry{Collection: "mail messages", Ref: "aaaa1111bbbb"},
		Entry{Collection: "pass items", Ref: "aaaa2222cccc"},
	)
	if got := values(c.Candidates("pass items", "aaaa")); !equalSlice(got, []string{"aaaa2222"}) {
		t.Errorf("got %v, want only the Pass item", got)
	}
}

func TestCandidatesAreNewestFirst(t *testing.T) {
	c := newTestCache(t)
	_ = c.Save(mail("aaaa1111older")...)
	_ = c.Save(mail("aaaa2222newer")...)
	if got := values(c.Candidates("mail messages", "aaaa")); !equalSlice(got, []string{"aaaa2222", "aaaa1111"}) {
		t.Errorf("got %v, want the newest first", got)
	}
}

func TestLoadMissingFileIsEmpty(t *testing.T) {
	c := newTestCache(t)
	if got := c.load(); len(got) != 0 {
		t.Errorf("expected empty slice on missing file, got %v", got)
	}
}

func TestLoadUnreadableFileIsEmpty(t *testing.T) {
	c := newTestCache(t)
	if err := os.MkdirAll(filepath.Dir(c.path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.path, []byte("not json"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := c.load(); len(got) != 0 {
		t.Errorf("expected empty slice on unreadable file, got %v", got)
	}
	if err := c.Save(mail("a")...); err != nil {
		t.Errorf("Save on unreadable file failed: %v", err)
	}
	if got := refs(c.load()); !equalSlice(got, []string{"a"}) {
		t.Errorf("Save did not overwrite an unreadable file: %v", got)
	}
}

func TestSaveAtomicWrite(t *testing.T) {
	c := newTestCache(t)
	_ = c.Save(Entry{Collection: "mail messages", Ref: "a", Handles: []string{"Invoice"}})
	data, err := os.ReadFile(c.path)
	if err != nil {
		t.Fatal(err)
	}
	var got []Entry
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("on-disk format is not a JSON array: %v\n%s", err, string(data))
	}
	if len(got) != 1 || got[0].Collection != "mail messages" || got[0].Ref != "a" {
		t.Errorf("got %+v, want the entry that was saved", got)
	}
}

func TestClear(t *testing.T) {
	c := newTestCache(t)
	_ = c.Save(mail("a")...)
	if err := c.Clear(); err != nil {
		t.Fatal(err)
	}
	if got := c.load(); len(got) != 0 {
		t.Errorf("expected empty after Clear, got %v", got)
	}
	if err := c.Clear(); err != nil {
		t.Errorf("Clear on missing file errored: %v", err)
	}
}

func equalSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestContainerGivesAnIDOnItsOwnItsFirstHalfBack(t *testing.T) {
	c := newTestCache(t)
	if err := c.Save(
		Entry{Collection: "calendar events", Ref: "cal/ev@2026-04-16"},
		Entry{Collection: "calendar events", Ref: "cal/ev@2026-04-23"},
		Entry{Collection: "pass items", Ref: "one/twice"},
		Entry{Collection: "pass items", Ref: "two/twice"},
	); err != nil {
		t.Fatal(err)
	}
	if got, ok := c.Container("ev"); !ok || got != "cal" {
		t.Errorf("Container(ev) = %q, %v; want cal", got, ok)
	}
	if got, ok := c.Container("twice"); ok {
		t.Errorf("an ID two pairs hold gave %q, want nothing", got)
	}
	if got, ok := c.Container("cal"); ok {
		t.Errorf("a first half gave %q, want nothing", got)
	}
}

func TestTwoCommandsSavingKeepWhatEachSaw(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.json")
	first, second := New(path), New(path)
	first.load()
	second.load()
	if err := first.Save(mail("a")...); err != nil {
		t.Fatal(err)
	}
	if err := second.Save(mail("b")...); err != nil {
		t.Fatal(err)
	}
	got := refs(New(path).load())
	if !equalSlice(got, []string{"a", "b"}) {
		t.Errorf("after two commands saved, the cache holds %v, want [a b]", got)
	}
}
