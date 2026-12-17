package export

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/roman-16/proton-cli/internal/localfile"
)

func openTest(t *testing.T) (*Copy, *Ledger) {
	t.Helper()
	c, err := Open(filepath.Join(t.TempDir(), "copy"), "user-1", "you@proton.me")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	l, err := c.Ledger(context.Background(), AppDrive)
	if err != nil {
		t.Fatal(err)
	}
	return c, l
}

func TestALedgerReadsBackWhatItRecorded(t *testing.T) {
	c, l := openTest(t)
	if err := l.Put(Entry{ID: "a", Version: "1", Path: "drive/a.txt", Want: "drive/a.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Put(Entry{ID: "b", Version: "1"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Forget("b"); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := c.Ledger(context.Background(), AppDrive)
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := again.Get("a"); !ok || e.Version != "1" || e.Path != "drive/a.txt" {
		t.Errorf("a = %+v, %v", e, ok)
	}
	if _, ok := again.Get("b"); ok {
		t.Error("a forgotten entry came back")
	}
}

func TestALineCutShortIsPassedOver(t *testing.T) {
	c, l := openTest(t)
	if err := l.Put(Entry{ID: "a", Version: "1"}); err != nil {
		t.Fatal(err)
	}
	_ = l.file.Close()
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"id":"b","vers`); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	again, err := c.Ledger(context.Background(), AppDrive)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := again.Get("a"); !ok {
		t.Error("the whole line before the cut was lost")
	}
	if _, ok := again.Get("b"); ok {
		t.Error("a torn line was read as an entry")
	}
	if err := again.Put(Entry{ID: "c", Version: "1"}); err != nil {
		t.Fatal(err)
	}
	_ = again.file.Close()
	third, err := c.Ledger(context.Background(), AppDrive)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := third.Get("c"); !ok {
		t.Error("the entry written after the cut was lost")
	}
}

func TestALongLineHidesNothingAfterIt(t *testing.T) {
	c, l := openTest(t)
	_ = l.file.Close()
	junk := `{"id":"junk","path":"` + strings.Repeat("x", 2<<20) + "\"}\n"
	if err := os.WriteFile(l.path, []byte(junk+`{"id":"after","version":"1"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := c.Ledger(context.Background(), AppDrive)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := again.Get("after"); !ok {
		t.Error("an entry after a long line was lost")
	}
}

func TestPlaceKeepsTwoThingsApartWhoseNamesDifferOnlyInCase(t *testing.T) {
	_, l := openTest(t)
	first, err := l.Place("a", "drive/Report.pdf")
	if err != nil {
		t.Fatal(err)
	}
	second, err := l.Place("b", "drive/report.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if first != "drive/Report.pdf" || second != "drive/report (2).pdf" {
		t.Errorf("placed at %q and %q", first, second)
	}
	again, err := l.Place("b", "drive/report.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if again != second {
		t.Errorf("a second run moved b to %q", again)
	}
}

func TestPlaceLeavesAFileOfYoursAlone(t *testing.T) {
	c, l := openTest(t)
	mine := c.Path("drive/notes.txt")
	if err := os.MkdirAll(filepath.Dir(mine), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := l.Place("a", "drive/notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got != "drive/notes (2).txt" {
		t.Errorf("placed at %q, over a file the export did not write", got)
	}
}

func TestPlaceCarriesTheCopyToItsNewPlace(t *testing.T) {
	c, l := openTest(t)
	now, err := l.Place("a", "drive/old/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(c.Path(now)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.Path(now), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.Put(Entry{ID: "a", Version: "r1", Path: now, Want: "drive/old/a.txt"}); err != nil {
		t.Fatal(err)
	}
	moved, err := l.Place("a", "drive/new/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if moved != "drive/new/a.txt" {
		t.Errorf("Place = %q", moved)
	}
	if localfile.Exists(c.Path("drive/old/a.txt")) || !localfile.Exists(c.Path(moved)) {
		t.Error("the copy stayed where it was")
	}
	if e, _ := l.Get("a"); e.Version != "r1" || e.Path != moved {
		t.Errorf("the move was not recorded: %+v", e)
	}
}

func TestPlaceCarriesEveryFileOfAThing(t *testing.T) {
	c, l := openTest(t)
	if err := os.MkdirAll(c.Path("mail"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".eml", ".json"} {
		if err := os.WriteFile(c.Path("mail/old"+suffix), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(c.Path("mail/mine"+suffix), []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Put(Entry{ID: "m", Version: "v1", Path: "mail/old", Want: "mail/old"}); err != nil {
		t.Fatal(err)
	}
	moved, err := l.Place("m", "mail/mine", ".eml", ".json")
	if err != nil {
		t.Fatal(err)
	}
	if moved != "mail/mine (2)" {
		t.Errorf("placed at %q, over files the export did not write", moved)
	}
	for _, suffix := range []string{".eml", ".json"} {
		if localfile.Exists(c.Path("mail/old"+suffix)) || !localfile.Exists(c.Path(moved+suffix)) {
			t.Errorf("the %s file stayed where it was", suffix)
		}
	}
}

func TestPlaceCarriesWhatIsLeftOfAThing(t *testing.T) {
	c, l := openTest(t)
	if err := os.MkdirAll(c.Path("mail"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.Path("mail/old.eml"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.Put(Entry{ID: "m", Version: "v1", Path: "mail/old", Want: "mail/old"}); err != nil {
		t.Fatal(err)
	}
	moved, err := l.Place("m", "mail/new", ".eml", ".json")
	if err != nil {
		t.Fatal(err)
	}
	if localfile.Exists(c.Path("mail/old.eml")) || !localfile.Exists(c.Path(moved+".eml")) {
		t.Error("the half that was there stayed behind")
	}
	if e, _ := l.Get("m"); e.Done() {
		t.Errorf("a thing missing half of itself was recorded as copied: %+v", e)
	}
}
