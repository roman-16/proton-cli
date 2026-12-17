package search

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/roman-16/proton-cli/internal/crypto/aead"
)

const (
	frameLen       = 4
	maxRecord      = 64 << 20
	compactAtWaste = 0.5
)

type Record struct {
	ID   string          `json:"id,omitempty"`
	Gone bool            `json:"gone,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

// State is what an index knows about itself, and the one part of it that is not
// sealed: counts, timestamps and the cursor into Proton's change feed. It names
// nothing in the account.
type State struct {
	Account    string            `json:"account,omitempty"`
	Cursor     string            `json:"cursor,omitempty"`
	Volume     string            `json:"volume,omitempty"`
	Cursors    map[string]string `json:"cursors"`
	Indexed    int               `json:"indexed"`
	Total      int               `json:"total"`
	Unreadable int               `json:"unreadable,omitempty"`
	Bodies     int               `json:"bodies,omitempty"`
	Texts      int               `json:"texts,omitempty"`
	Complete   bool              `json:"complete"`
	// Stale says what is in the index can no longer be trusted to be what the
	// account holds: Proton could not describe what has happened since it was
	// last brought up to date, or a record of it would not read back. It is
	// settled by reading the account again rather than by following the feed,
	// which is why it is the build that clears it.
	Stale   bool  `json:"stale,omitempty"`
	Shape   int   `json:"shape,omitempty"`
	Oldest  int64 `json:"oldest,omitempty"`
	Updated int64 `json:"updated"`
}

type Log struct {
	ctx   context.Context
	store *Store
	app   App
	key   []byte

	State State

	recs    []Record
	at      map[string]int
	parsed  int64
	dead    int
	lost    int64
	corrupt int
}

func (s *Store) Load(ctx context.Context, app App) (*Log, error) {
	st, err := s.state(app)
	if err != nil && !errors.Is(err, ErrNotIndexed) {
		return nil, err
	}
	key, err := s.indexKey(ctx)
	if err != nil {
		return nil, err
	}
	l := &Log{ctx: ctx, store: s, app: app, key: key, State: st, at: map[string]int{}}
	if err := l.read(); err != nil {
		return nil, err
	}
	l.note(ctx)

	if l.State.Account == "" {
		l.State.Account = s.account()
	}
	l.State.Indexed = len(l.recs)
	return l, nil
}

func (l *Log) Records() []Record { return l.recs }

func (l *Log) Status() Status { return statusOf(l.app, l.State, l.store.bytes(l.app)) }

func (l *Log) Has(id string) bool { _, ok := l.at[id]; return ok }

func (l *Log) Get(id string) (Record, bool) {
	i, ok := l.at[id]
	if !ok {
		return Record{}, false
	}
	return l.recs[i], true
}

func (l *Log) note(ctx context.Context) {
	if l.lost > 0 {
		// Recorded and not counted: the records are written again by the run that
		// carries on, and what is in the index is what `index list` reports.
		slog.DebugContext(ctx, "search: the end of the index did not read back", "bytes", l.lost)
	}
	if l.corrupt > 0 {
		slog.WarnContext(ctx, fmt.Sprintf("%d of the %s index's records would not open, so it will be read from Proton again.", l.corrupt, l.app),
			"count", l.corrupt)
	}
}

func (l *Log) Append(recs ...Record) error {
	if len(recs) == 0 {
		return nil
	}
	if err := l.mend(); err != nil {
		return err
	}
	buf, recs, err := l.frames(recs)
	if err != nil {
		return err
	}
	if err := l.store.ensureDir(); err != nil {
		return err
	}
	f, err := os.OpenFile(l.store.logPath(l.app), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if size, err := f.Seek(0, 2); err == nil && size > l.parsed {
		if err := f.Truncate(l.parsed); err != nil {
			return err
		}
	}
	if _, err := f.Write(buf); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	l.parsed += int64(len(buf))
	for _, r := range recs {
		l.remember(r)
	}
	l.State.Indexed = len(l.recs)
	if l.worthCompacting() {
		return l.compact()
	}
	return nil
}

func (l *Log) Save(now int64) error {
	if err := l.mend(); err != nil {
		return err
	}
	l.State.Updated = now
	l.State.Indexed = len(l.recs)
	if err := l.store.ensureDir(); err != nil {
		return err
	}
	data, err := json.Marshal(l.State)
	if err != nil {
		return err
	}
	return writeFile(l.store.statePath(l.app), data)
}

func (l *Log) remember(r Record) {
	if r.ID == "" {
		return
	}
	if i, ok := l.at[r.ID]; ok {
		l.dead++
		if r.Gone {
			l.drop(i)
			return
		}
		l.recs[i] = r
		return
	}
	if r.Gone {
		l.dead++
		return
	}
	l.at[r.ID] = len(l.recs)
	l.recs = append(l.recs, r)
}

func (l *Log) drop(i int) {
	delete(l.at, l.recs[i].ID)
	l.recs = append(l.recs[:i], l.recs[i+1:]...)
	for id, j := range l.at {
		if j > i {
			l.at[id] = j - 1
		}
	}
}

func (l *Log) read() error {
	data, err := os.ReadFile(l.store.logPath(l.app))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for at := 0; at+frameLen <= len(data); {
		size := int(binary.BigEndian.Uint32(data[at : at+frameLen]))
		end := at + frameLen + size
		if size <= 0 || size > maxRecord {
			if !zeros(data[at:]) {
				l.corrupt++
			}
			break
		}
		if end > len(data) {
			break
		}
		r, err := l.open(data[at+frameLen : end])
		at = end
		l.parsed = int64(at)
		if err != nil {
			l.corrupt++
			continue
		}
		l.remember(r)
	}
	l.lost = int64(len(data)) - l.parsed
	if l.corrupt > 0 {
		l.State.Stale = true
	}
	return nil
}

func zeros(tail []byte) bool { return len(bytes.Trim(tail, "\x00")) == 0 }

func (l *Log) frames(recs []Record) ([]byte, []Record, error) {
	var buf []byte
	kept := recs[:0:0]
	for _, r := range recs {
		sealed, err := l.seal(r)
		if err != nil {
			return nil, nil, err
		}
		if len(sealed) > maxRecord {
			slog.WarnContext(l.ctx, fmt.Sprintf("One entry is too large for the %s index, so a search will not find it.", l.app),
				"app", string(l.app), "ref", r.ID, "bytes", len(sealed))
			continue
		}
		kept = append(kept, r)
		frame := make([]byte, frameLen)
		binary.BigEndian.PutUint32(frame, uint32(len(sealed)))
		buf = append(append(buf, frame...), sealed...)
	}
	return buf, kept, nil
}

func (l *Log) seal(r Record) ([]byte, error) {
	plain, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return aead.Encrypt(l.key, plain, l.store.aad(l.app))
}

func (l *Log) open(sealed []byte) (Record, error) {
	plain, err := aead.Decrypt(l.key, sealed, l.store.aad(l.app))
	if err != nil {
		return Record{}, err
	}
	var r Record
	if err := json.Unmarshal(plain, &r); err != nil {
		return Record{}, err
	}
	return r, nil
}

func (l *Log) worthCompacting() bool {
	total := len(l.recs) + l.dead
	return total > 64 && float64(l.dead) > float64(total)*compactAtWaste
}

func (l *Log) mend() error {
	if l.corrupt == 0 {
		return nil
	}
	return l.compact()
}

func (l *Log) compact() error {
	buf, _, err := l.frames(l.recs)
	if err != nil {
		return err
	}
	if err := writeFile(l.store.logPath(l.app), buf); err != nil {
		return err
	}
	l.parsed, l.dead, l.lost, l.corrupt = int64(len(buf)), 0, 0, 0
	return nil
}

func (s *Store) state(app App) (State, error) {
	data, err := os.ReadFile(s.statePath(app))
	if errors.Is(err, os.ErrNotExist) {
		return State{}, ErrNotIndexed
	}
	if err != nil {
		return State{}, err
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil {
		return State{}, fmt.Errorf("search: read %s: %w", s.statePath(app), err)
	}
	if err := s.mine(st); err != nil {
		return State{}, err
	}
	return st, nil
}

func writeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }()
	if err := f.Chmod(0600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
