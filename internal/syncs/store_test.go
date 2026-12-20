package syncs

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/roman-16/proton-cli/internal/localfile"
)

func TestTheListKeepsWhatEachEditWrote(t *testing.T) {
	s := Open(t.TempDir())
	for _, folder := range []string{"/b", "/a"} {
		err := s.Edit(func(list []Sync) ([]Sync, error) {
			id, err := NewID()
			return append(list, Sync{ID: id, Folder: folder, LinkID: "L" + folder}), err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Folder != "/a" || list[1].Folder != "/b" {
		t.Errorf("list = %v", list)
	}
}

func TestAStatusNeverWrittenIsNotSyncedYet(t *testing.T) {
	s := Open(t.TempDir())
	if st := s.Status("nobody"); st.State != NotSynced {
		t.Errorf("status = %v", st)
	}
	if err := s.SetStatus("x", Status{State: InSync, Files: 3}); err != nil {
		t.Fatal(err)
	}
	if st := s.Status("x"); st.State != InSync || st.Files != 3 {
		t.Errorf("status = %v", st)
	}
}

func TestOneRunHoldsASyncAtATime(t *testing.T) {
	s := Open(t.TempDir())
	lock, err := s.Claim("x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Claim("x"); !errors.Is(err, localfile.ErrBusy) {
		t.Errorf("a second claim answered %v", err)
	}
	lock.Release()
	again, err := s.Claim("x")
	if err != nil {
		t.Fatal(err)
	}
	again.Release()
}

func TestAnIDNeverReadsAsAFlag(t *testing.T) {
	for range 500 {
		id, err := NewID()
		if err != nil {
			t.Fatal(err)
		}
		if id[0] == '-' || len(id) != 22 {
			t.Fatalf("NewID = %q", id)
		}
	}
}

func TestAWatchCanStartBeforeAnySyncExists(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "sync", "default"))
	lock, err := s.ClaimWatch()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimWatch(); !errors.Is(err, localfile.ErrBusy) {
		t.Errorf("a second watch answered %v", err)
	}
	lock.Release()
}
