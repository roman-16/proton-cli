package export

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/roman-16/proton-cli/internal/localfile"
)

type Entry struct {
	ID      string `json:"id"`
	Version string `json:"version,omitempty"`
	Path    string `json:"path,omitempty"`
	Want    string `json:"want,omitempty"`
	Gone    bool   `json:"gone,omitempty"`
}

func (e Entry) Done() bool { return e.Version != "" }

type Ledger struct {
	mu      sync.Mutex
	path    string
	copy    *Copy
	file    *os.File
	entries map[string]Entry
	taken   map[string]string
}

func openLedger(ctx context.Context, app App, at string, c *Copy) (*Ledger, error) {
	l := &Ledger{path: at, copy: c, entries: map[string]Entry{}, taken: map[string]string{}}
	raw, err := os.ReadFile(at)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	whole := raw[:bytes.LastIndexByte(raw, '\n')+1]
	unreadable := 0
	for line := range bytes.Lines(whole) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var e Entry
		if json.Unmarshal(line, &e) != nil || e.ID == "" {
			unreadable++
			continue
		}
		l.apply(e)
	}
	torn := len(raw) - len(whole)
	if torn > 0 {
		if err := os.Truncate(at, int64(len(whole))); err != nil {
			return nil, err
		}
	}
	if unreadable > 0 || torn > 0 {
		slog.DebugContext(ctx, "export: the ledger had lines it could not read", "app", string(app), "count", unreadable, "bytes", torn)
	}
	if err := l.reopen(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *Ledger) reopen() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	l.file = f
	return nil
}

func (l *Ledger) apply(e Entry) {
	if was, ok := l.entries[e.ID]; ok && was.Path != "" {
		delete(l.taken, localfile.Fold(was.Path))
	}
	if e.Gone {
		delete(l.entries, e.ID)
		return
	}
	l.entries[e.ID] = e
	if e.Path != "" {
		l.taken[localfile.Fold(e.Path)] = e.ID
	}
}

func (l *Ledger) Get(id string) (Entry, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[id]
	return e, ok
}

func (l *Ledger) Put(e Entry) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.put(e)
}

func (l *Ledger) put(e Entry) error {
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if _, err := l.file.Write(append(line, '\n')); err != nil {
		return err
	}
	l.apply(e)
	return nil
}

func (l *Ledger) Forget(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.entries[id]; !ok {
		return nil
	}
	return l.put(Entry{ID: id, Gone: true})
}

func (l *Ledger) Retain(keep func(id string) bool) error {
	for _, id := range l.IDs() {
		if keep(id) {
			continue
		}
		if err := l.Forget(id); err != nil {
			return err
		}
	}
	return nil
}

func (l *Ledger) IDs() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, 0, len(l.entries))
	for id := range l.entries {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func (l *Ledger) Place(id, want string, suffixes ...string) (string, error) {
	if len(suffixes) == 0 {
		suffixes = []string{""}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[id]
	if ok && e.Want == want && e.Path != "" {
		return e.Path, nil
	}
	taken := func(candidate string) bool {
		candidate = filepath.ToSlash(candidate)
		if owner, held := l.taken[localfile.Fold(candidate)]; held && owner != id {
			return true
		}
		return candidate != e.Path && l.anyOf(candidate, suffixes)
	}
	free, err := localfile.FreeOf(want, taken)
	if err != nil {
		return "", err
	}
	free = filepath.ToSlash(free)
	version := ""
	if ok && e.Path != "" && l.anyOf(e.Path, suffixes) {
		if l.allOf(e.Path, suffixes) {
			version = e.Version
		}
		if err := l.move(e.Path, free, suffixes); err != nil {
			return "", err
		}
	}
	if err := l.put(Entry{ID: id, Version: version, Path: free, Want: want}); err != nil {
		return "", err
	}
	return free, nil
}

func (l *Ledger) anyOf(path string, suffixes []string) bool {
	return slices.ContainsFunc(suffixes, func(suffix string) bool {
		return localfile.Exists(l.copy.Path(path + suffix))
	})
}

func (l *Ledger) allOf(path string, suffixes []string) bool {
	return !slices.ContainsFunc(suffixes, func(suffix string) bool {
		return !localfile.Exists(l.copy.Path(path + suffix))
	})
}

func (l *Ledger) move(from, to string, suffixes []string) error {
	if from == to {
		return nil
	}
	if err := localfile.EnsureDir(filepath.Dir(l.copy.Path(to))); err != nil {
		return err
	}
	var moved []string
	for _, suffix := range suffixes {
		if !localfile.Exists(l.copy.Path(from + suffix)) {
			continue
		}
		if err := os.Rename(l.copy.Path(from+suffix), l.copy.Path(to+suffix)); err != nil {
			for _, back := range moved {
				_ = os.Rename(l.copy.Path(to+back), l.copy.Path(from+back))
			}
			return err
		}
		moved = append(moved, suffix)
	}
	return nil
}

func (l *Ledger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.file.Close(); err != nil {
		return err
	}
	ids := make([]string, 0, len(l.entries))
	for id := range l.entries {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var doc bytes.Buffer
	for _, id := range ids {
		line, err := json.Marshal(l.entries[id])
		if err != nil {
			return err
		}
		doc.Write(line)
		doc.WriteByte('\n')
	}
	return localfile.Publish(l.path, doc.Bytes(), time.Time{})
}
