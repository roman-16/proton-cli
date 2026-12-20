// Package syncs is what this computer knows about the folders it keeps in sync
// with Drive: which they are, what each side held when they last agreed, and
// what a sync of them has to do now.
package syncs

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/roman-16/proton-cli/internal/localfile"
)

// Sync is one folder on this computer tied to one folder in Drive. The Drive
// folder is held by its link, so it stays tied wherever it is moved.
type Sync struct {
	ID       string   `json:"id"`
	Folder   string   `json:"folder"`
	LinkID   string   `json:"link_id"`
	VolumeID string   `json:"volume_id"`
	Excludes []string `json:"excludes"`
}

// The states a sync is in, as the last run of it left it.
const (
	NotSynced = "not_synced"
	InSync    = "in_sync"
	Failing   = "failing"
	Stopped   = "stopped"
)

// Status is what the last run of a sync found.
type Status struct {
	Path   string `json:"path"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	Files  int    `json:"files"`
	Synced int64  `json:"synced,omitempty"`
}

type Store struct{ dir string }

func Open(dir string) *Store { return &Store{dir: dir} }

func (s *Store) Dir() string { return s.dir }

func (s *Store) listPath() string { return filepath.Join(s.dir, "syncs.json") }

func (s *Store) List() ([]Sync, error) {
	b, err := os.ReadFile(s.listPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Sync
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("read the list of syncs: %w", err)
	}
	return list, nil
}

// Changed is when the list was last written, which is how a running watch
// learns of a sync created, changed or deleted by another command.
func (s *Store) Changed() time.Time {
	fi, err := os.Stat(s.listPath())
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

// Edit changes the list under a lock, so two commands editing it at once both
// land.
func (s *Store) Edit(change func([]Sync) ([]Sync, error)) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	lock, err := claimWaiting(filepath.Join(s.dir, "syncs.lock"))
	if err != nil {
		return err
	}
	defer lock.Release()
	list, err := s.List()
	if err != nil {
		return err
	}
	list, err = change(list)
	if err != nil {
		return err
	}
	slices.SortFunc(list, func(a, b Sync) int { return strings.Compare(a.Folder, b.Folder) })
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return localfile.Publish(s.listPath(), append(b, '\n'), time.Time{})
}

func claimWaiting(path string) (*localfile.Lock, error) {
	for range 100 {
		lock, err := localfile.Claim(path)
		if !errors.Is(err, localfile.ErrBusy) {
			return lock, err
		}
		time.Sleep(50 * time.Millisecond)
	}
	return localfile.Claim(path)
}

// NewID makes an ID for a sync, in the shape the rest of the CLI shortens.
// One starting with a dash would read as a flag where it is typed.
func NewID() (string, error) {
	for {
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return "", err
		}
		if id := base64.RawURLEncoding.EncodeToString(raw[:]); id[0] != '-' {
			return id, nil
		}
	}
}

func (s *Store) statusPath(id string) string { return filepath.Join(s.dir, id+".status.json") }

func (s *Store) Status(id string) Status {
	b, err := os.ReadFile(s.statusPath(id))
	if err != nil {
		return Status{State: NotSynced}
	}
	var st Status
	if json.Unmarshal(b, &st) != nil || st.State == "" {
		return Status{State: NotSynced}
	}
	return st
}

func (s *Store) SetStatus(id string, st Status) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return localfile.Publish(s.statusPath(id), b, time.Time{})
}

// Claim takes a sync for one run, so two never work on one folder at once.
func (s *Store) Claim(id string) (*localfile.Lock, error) {
	return s.claim(id + ".lock")
}

// ClaimWatch takes every sync for one watch, so a second watch never syncs a
// folder twice.
func (s *Store) ClaimWatch() (*localfile.Lock, error) {
	return s.claim("watch.lock")
}

func (s *Store) claim(name string) (*localfile.Lock, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	return localfile.Claim(filepath.Join(s.dir, name))
}

// Forget removes everything kept about a sync. The folders it kept are not
// touched.
func (s *Store) Forget(id string) error {
	var failed error
	for _, name := range []string{id + ".status.json", id + ".jsonl", id + ".lock"} {
		if err := os.Remove(filepath.Join(s.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

func (s *Store) Record(id string) (*Record, error) {
	return loadRecord(filepath.Join(s.dir, id+".jsonl"))
}
