package syncs

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/roman-16/proton-cli/internal/localfile"
)

// Base is one file or folder as both sides held it when they last agreed.
type Base struct {
	Path     string `json:"p"`
	Dir      bool   `json:"d,omitempty"`
	Link     string `json:"l"`
	Revision string `json:"r,omitempty"`
	Size     int64  `json:"s,omitempty"`
	SHA1     string `json:"h,omitempty"`
	Mtime    int64  `json:"m,omitempty"`
	FileID   string `json:"i,omitempty"`
}

// Remote is one item of the Drive folder as Proton last described it.
type Remote struct {
	Link     string `json:"l"`
	Parent   string `json:"a"`
	Name     string `json:"n"`
	Dir      bool   `json:"d,omitempty"`
	Revision string `json:"r,omitempty"`
	Size     int64  `json:"s,omitempty"`
	SHA1     string `json:"h,omitempty"`
	Mtime    int64  `json:"m,omitempty"`
	Document bool   `json:"o,omitempty"`
	Unread   bool   `json:"u,omitempty"`
}

// Meta is where the record stands against Proton's event feed and the disk.
type Meta struct {
	Cursor   string `json:"cursor,omitempty"`
	Complete bool   `json:"complete,omitempty"`
	Mounted  bool   `json:"mounted,omitempty"`
}

type line struct {
	Base       *Base   `json:"b,omitempty"`
	BaseGone   string  `json:"b-,omitempty"`
	Remote     *Remote `json:"r,omitempty"`
	RemoteGone string  `json:"r-,omitempty"`
	Meta       *Meta   `json:"m,omitempty"`
}

// Record is a sync's memory: what both sides held when they last agreed, and
// the Drive folder as Proton last described it. It is written a line at a time
// as work finishes, so whatever stops a run loses only the line being written.
type Record struct {
	path    string
	existed bool

	mu      sync.Mutex
	base    map[string]Base
	remote  map[string]Remote
	meta    Meta
	pending []line
	lines   int
}

func loadRecord(path string) (*Record, error) {
	r := &Record{path: path, base: map[string]Base{}, remote: map[string]Remote{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	r.existed = true
	if len(b) > 0 && b[len(b)-1] != '\n' {
		whole := bytes.LastIndexByte(b, '\n') + 1
		slog.Debug("syncs: a record's last line was cut short and is dropped", "count", 1)
		if err := os.Truncate(path, int64(whole)); err != nil {
			return nil, err
		}
		b = b[:whole]
	}
	scanner := bufio.NewScanner(bytes.NewReader(b))
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	unreadable := 0
	for scanner.Scan() {
		var l line
		if json.Unmarshal(scanner.Bytes(), &l) != nil {
			unreadable++
			continue
		}
		r.apply(l)
		r.lines++
	}
	if unreadable > 0 {
		// Recorded and not counted: what the line said is read from both sides
		// again on the next run, which compares rather than assumes.
		slog.Debug("syncs: lines of a record could not be read and are dropped", "count", unreadable)
	}
	return r, scanner.Err()
}

func (r *Record) apply(l line) {
	switch {
	case l.Base != nil:
		r.base[l.Base.Path] = *l.Base
	case l.BaseGone != "":
		delete(r.base, l.BaseGone)
	case l.Remote != nil:
		r.remote[l.Remote.Link] = *l.Remote
	case l.RemoteGone != "":
		delete(r.remote, l.RemoteGone)
	case l.Meta != nil:
		r.meta = *l.Meta
	}
}

func (r *Record) write(l line) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.apply(l)
	r.pending = append(r.pending, l)
}

func (r *Record) SetBase(b Base)     { r.write(line{Base: &b}) }
func (r *Record) DropBase(p string)  { r.write(line{BaseGone: p}) }
func (r *Record) SetRemote(x Remote) { r.write(line{Remote: &x}) }
func (r *Record) DropRemote(l string) {
	r.write(line{RemoteGone: l})
}
func (r *Record) SetMeta(m Meta) { r.write(line{Meta: &m}) }

func (r *Record) Meta() Meta {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.meta
}

// Base is a copy of what both sides held when they last agreed, by path.
func (r *Record) Base() map[string]Base {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]Base, len(r.base))
	for k, v := range r.base {
		out[k] = v
	}
	return out
}

// Remote is a copy of the Drive folder as Proton last described it, by link.
func (r *Record) Remote() map[string]Remote {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]Remote, len(r.remote))
	for k, v := range r.remote {
		out[k] = v
	}
	return out
}

func (r *Record) RemoteItem(link string) (Remote, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	x, ok := r.remote[link]
	return x, ok
}

// Files is how many files both sides agreed on.
func (r *Record) Files() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, b := range r.base {
		if !b.Dir {
			n++
		}
	}
	return n
}

// Discard drops what has not been written yet, which is what a dry run does
// with everything it learned.
func (r *Record) Discard() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pending = nil
}

// Flush writes what has changed since the last flush, and rewrites the record
// whole once most of its lines say something later lines took back.
func (r *Record) Flush() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.pending) == 0 {
		return nil
	}
	if _, err := os.Stat(r.path); r.existed && errors.Is(err, os.ErrNotExist) {
		r.pending = nil
		return nil
	}
	live := len(r.base) + len(r.remote) + 1
	if r.lines+len(r.pending) > 2*live+1024 {
		return r.compact()
	}
	var buf bytes.Buffer
	for _, l := range r.pending {
		b, err := json.Marshal(l)
		if err != nil {
			return err
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	if err := os.MkdirAll(dirOf(r.path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	r.existed = true
	_, werr := f.Write(buf.Bytes())
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		return err
	}
	r.lines += len(r.pending)
	r.pending = nil
	return nil
}

func (r *Record) compact() error {
	var buf bytes.Buffer
	lines := 0
	add := func(l line) error {
		b, err := json.Marshal(l)
		if err != nil {
			return err
		}
		buf.Write(b)
		buf.WriteByte('\n')
		lines++
		return nil
	}
	meta := r.meta
	if err := add(line{Meta: &meta}); err != nil {
		return err
	}
	for _, b := range r.base {
		if err := add(line{Base: &b}); err != nil {
			return err
		}
	}
	for _, x := range r.remote {
		if err := add(line{Remote: &x}); err != nil {
			return err
		}
	}
	if err := localfile.Publish(r.path, buf.Bytes(), time.Time{}); err != nil {
		return err
	}
	r.existed = true
	r.lines = lines
	r.pending = nil
	return nil
}

func dirOf(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if os.IsPathSeparator(path[i]) {
			return path[:i]
		}
	}
	return "."
}
