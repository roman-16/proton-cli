package idcache

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/roman-16/proton-cli/internal/localfile"
	"github.com/roman-16/proton-cli/internal/ref"
)

const MaxEntries = 10000

const (
	claimPoll = 10 * time.Millisecond
	claimWait = time.Second
)

var ErrNotFound = errors.New("idcache: prefix not found")

type AmbiguousError struct {
	Prefix     string
	Candidates []string
}

func (e *AmbiguousError) Error() string {
	return fmt.Sprintf("idcache: %d IDs match prefix %q", len(e.Candidates), e.Prefix)
}

type Entry struct {
	Collection string   `json:"collection"`
	Ref        string   `json:"ref"`
	Handles    []string `json:"handles"`
}

func (e Entry) key() string { return e.Collection + "\x00" + e.Ref }

type Candidate struct {
	Value string
	About string
}

type Cache struct {
	path string
	mu   sync.Mutex

	entries []Entry
	loaded  bool
}

func New(path string) *Cache { return &Cache{path: path} }

func (c *Cache) Path() string { return c.path }

func (c *Cache) Save(entries ...Entry) error {
	if len(entries) == 0 {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	release, err := c.claim()
	if err != nil {
		return err
	}
	defer release()

	c.loaded = false
	seen := append(c.load(), entries...)
	out := make([]Entry, 0, len(seen))
	kept := make(map[string]bool, len(seen))
	for i := len(seen) - 1; i >= 0; i-- {
		e := seen[i]
		if e.Ref == "" || e.Collection == "" || kept[e.key()] {
			continue
		}
		kept[e.key()] = true
		out = append(out, e)
	}
	slices.Reverse(out)
	if len(out) > MaxEntries {
		out = out[len(out)-MaxEntries:]
	}
	c.entries = out
	return c.writeAtomic(out)
}

func (c *Cache) Resolve(prefix string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var hits []string
	seen := make(map[string]struct{})
	for _, e := range c.load() {
		parts, occurrence := ref.Split(e.Ref)
		if occurrence != "" && !ref.IsOccurrence(occurrence) {
			continue
		}
		for _, id := range parts {
			if _, ok := seen[id]; ok || !ref.Matches(id, prefix) {
				continue
			}
			seen[id] = struct{}{}
			hits = append(hits, id)
		}
	}
	switch len(hits) {
	case 0:
		return "", ErrNotFound
	case 1:
		return hits[0], nil
	default:
		return "", &AmbiguousError{Prefix: prefix, Candidates: hits}
	}
}

func (c *Cache) Container(id string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	first := ""
	for _, e := range c.load() {
		parts, _ := ref.Split(e.Ref)
		if len(parts) != 2 || parts[1] != id {
			continue
		}
		if first != "" && first != parts[0] {
			return "", false
		}
		first = parts[0]
	}
	return first, first != ""
}

func (c *Cache) Candidates(collection, prefix string) []Candidate {
	c.mu.Lock()
	defer c.mu.Unlock()

	var out []Candidate
	seen := make(map[string]struct{})
	add := func(value, about string) {
		if value == "" || !strings.HasPrefix(strings.ToLower(value), strings.ToLower(prefix)) {
			return
		}
		if _, ok := seen[value]; ok {
			return
		}
		seen[value] = struct{}{}
		out = append(out, Candidate{Value: value, About: about})
	}
	entries := c.load()
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Collection != collection {
			continue
		}
		var about string
		if len(e.Handles) > 0 {
			about = e.Handles[0]
		}
		if short := ref.Shorten(e.Ref); len(prefix) > len(short) {
			add(e.Ref, about)
		} else {
			add(short, about)
		}
		for _, h := range e.Handles {
			add(h, "")
		}
	}
	return out
}

func (c *Cache) Clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries, c.loaded = nil, true
	if err := os.Remove(c.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (c *Cache) claim() (func(), error) {
	if err := os.MkdirAll(filepath.Dir(c.path), 0700); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(claimWait)
	for {
		lock, err := localfile.Claim(c.path + ".lock")
		if err == nil {
			return lock.Release, nil
		}
		if !errors.Is(err, localfile.ErrBusy) || time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(claimPoll)
	}
}

func (c *Cache) load() []Entry {
	if c.loaded {
		return c.entries
	}
	c.loaded = true
	data, err := os.ReadFile(c.path)
	if err != nil {
		return nil
	}
	if err := json.Unmarshal(data, &c.entries); err != nil {
		c.entries = nil
	}
	return c.entries
}

func (c *Cache) writeAtomic(entries []Entry) error {
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".cache-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	enc := json.NewEncoder(tmp)
	if err := enc.Encode(entries); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0600); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, c.path)
}
