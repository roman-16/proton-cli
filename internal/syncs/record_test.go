package syncs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestARecordReadsBackWhatWasWritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	r, err := loadRecord(path)
	if err != nil {
		t.Fatal(err)
	}
	r.SetBase(Base{Path: "a.txt", Link: "L1", Revision: "r1", Size: 3})
	r.SetBase(Base{Path: "gone.txt", Link: "L2"})
	r.DropBase("gone.txt")
	r.SetRemote(Remote{Link: "L1", Parent: "root", Name: "a.txt"})
	r.SetMeta(Meta{Cursor: "c9", Complete: true})
	if err := r.Flush(); err != nil {
		t.Fatal(err)
	}

	again, err := loadRecord(path)
	if err != nil {
		t.Fatal(err)
	}
	if b := again.Base(); len(b) != 1 || b["a.txt"].Link != "L1" {
		t.Errorf("base read back as %v", b)
	}
	if x, ok := again.RemoteItem("L1"); !ok || x.Name != "a.txt" {
		t.Errorf("remote read back as %v", again.Remote())
	}
	if m := again.Meta(); m.Cursor != "c9" || !m.Complete {
		t.Errorf("meta read back as %v", m)
	}
	if again.Files() != 1 {
		t.Errorf("files = %d", again.Files())
	}
}

func TestARecordCutShortLosesOnlyTheLastLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	r, _ := loadRecord(path)
	r.SetBase(Base{Path: "kept.txt", Link: "L1"})
	if err := r.Flush(); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"b":{"p":"torn`)
	_ = f.Close()
	again, err := loadRecord(path)
	if err != nil {
		t.Fatal(err)
	}
	if b := again.Base(); len(b) != 1 || b["kept.txt"].Link != "L1" {
		t.Errorf("base after a torn line = %v", b)
	}
	again.SetBase(Base{Path: "after.txt", Link: "L2"})
	if err := again.Flush(); err != nil {
		t.Fatal(err)
	}
	third, err := loadRecord(path)
	if err != nil {
		t.Fatal(err)
	}
	if b := third.Base(); len(b) != 2 || b["after.txt"].Link != "L2" {
		t.Errorf("a line written after a torn one was lost: %v", b)
	}
}

func TestARecordForgottenMeanwhileIsNotWrittenAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	r, _ := loadRecord(path)
	r.SetBase(Base{Path: "a", Link: "L"})
	if err := r.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	r.SetBase(Base{Path: "b", Link: "M"})
	if err := r.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a forgotten record was written again")
	}
}

func TestARecordIsRewrittenWholeOnceMostOfItIsStale(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	r, _ := loadRecord(path)
	for i := range 3000 {
		r.SetBase(Base{Path: "same.txt", Link: "L", Size: int64(i)})
		if err := r.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	again, err := loadRecord(path)
	if err != nil {
		t.Fatal(err)
	}
	if again.lines > 1100 {
		t.Errorf("the record kept %d lines for one file", again.lines)
	}
	if again.Base()["same.txt"].Size != 2999 {
		t.Errorf("the last write was lost: %v", again.Base())
	}
}

func TestDiscardWritesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	r, _ := loadRecord(path)
	r.SetBase(Base{Path: "a", Link: "L"})
	r.Discard()
	if err := r.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a discarded record was written")
	}
}
