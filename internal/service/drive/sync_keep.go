package drive

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/roman-16/proton-cli/internal/gitignore"
	"github.com/roman-16/proton-cli/internal/localfile"
	"github.com/roman-16/proton-cli/internal/localwatch"
	"github.com/roman-16/proton-cli/internal/syncs"
)

// The pace a watch keeps.
const (
	// quiet is how long a folder has to stop changing before its changes are
	// synced, so a file being written is sent once it is whole.
	quiet = 5 * time.Second
	// pollDrive is how often Drive is asked what changed, the interval
	// Proton's own apps ask about your own files at.
	pollDrive = 30 * time.Second
	// rescan reads every folder in full now and then, for whatever the
	// operating system's notices missed.
	rescan = time.Hour
	// unwatched is how often a folder the operating system cannot watch is read.
	unwatched = time.Minute
	// reread is how often the list of syncs is checked for changes.
	reread = 2 * time.Second
	// firstRetry and lastRetry bound the wait after a failure.
	firstRetry = 30 * time.Second
	lastRetry  = 10 * time.Minute
)

// ErrWatching is a second watch, which would sync every folder twice.
var ErrWatching = errors.New("another watch is keeping the syncs")

// ApplySyncs runs each sync once. A sync another run holds is left to it.
func (s *Service) ApplySyncs(ctx context.Context, store *syncs.Store, chosen []syncs.Sync, dryRun bool, report func(syncs.Change)) ([]syncs.Outcome, error) {
	all, err := store.List()
	if err != nil {
		return nil, err
	}
	dc, err := s.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	host := syncs.Host()
	var outcomes []syncs.Outcome
	for _, sy := range chosen {
		var lock *localfile.Lock
		if !dryRun {
			lock, err = store.Claim(sy.ID)
			if errors.Is(err, localfile.ErrBusy) {
				outcomes = append(outcomes, syncs.Outcome{ID: sy.ID, Folder: sy.Folder, Outcome: syncs.EndedBusy, Changes: []syncs.Change{}})
				continue
			}
			if err != nil {
				return outcomes, err
			}
		}
		out, err := s.passOnce(ctx, store, dc, sy, all, PassOptions{DryRun: dryRun, Host: host, Report: report})
		lock.Release()
		if err != nil {
			return outcomes, err
		}
		outcomes = append(outcomes, out)
	}
	return outcomes, nil
}

func (s *Service) passOnce(ctx context.Context, store *syncs.Store, dc *Context, sy syncs.Sync, all []syncs.Sync, opts PassOptions) (syncs.Outcome, error) {
	rec, err := store.Record(sy.ID)
	if err != nil {
		return syncs.Outcome{}, err
	}
	opts.Others = all
	out, err := s.Pass(ctx, dc, sy, rec, opts)
	if err != nil {
		return out, err
	}
	if !opts.DryRun {
		s.noteStatus(ctx, store, sy, out)
	}
	return out, nil
}

// noteStatus writes down how a run ended, which `sync list` reads.
func (s *Service) noteStatus(ctx context.Context, store *syncs.Store, sy syncs.Sync, out syncs.Outcome) {
	st := store.Status(sy.ID)
	if out.Path != "" {
		st.Path = out.Path
	}
	st.Reason = out.Reason
	switch out.Outcome {
	case syncs.EndedInSync:
		st.State, st.Files, st.Synced = syncs.InSync, out.Files, time.Now().Unix()
	case syncs.EndedFailed:
		st.State = syncs.Failing
	case syncs.EndedStopped:
		st.State = syncs.Stopped
	default:
		return
	}
	if err := store.SetStatus(sy.ID, st); err != nil {
		slog.DebugContext(ctx, "drive: how a sync ended could not be written down", "error", err)
	}
}

// KeepSyncs keeps every sync current until ctx ends: a folder's changes once it
// has been quiet a moment, Drive's once its event feed reports them. Syncs
// created, changed or deleted meanwhile are taken up as they are.
func (s *Service) KeepSyncs(ctx context.Context, store *syncs.Store, emit func(syncs.Change) error) error {
	lock, err := localfile.Claim(filepath.Join(store.Dir(), "watch.lock"))
	if errors.Is(err, localfile.ErrBusy) {
		return ErrWatching
	}
	if err != nil {
		return err
	}
	defer lock.Release()

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	k := &keeping{s: s, store: store, host: syncs.Host(), stop: cancel, running: map[string]*keeper{}}
	var emitting sync.Mutex
	k.emit = func(c syncs.Change) {
		emitting.Lock()
		defer emitting.Unlock()
		if err := emit(c); err != nil {
			cancel(err)
		}
	}

	var changed time.Time
	tick := time.NewTicker(reread)
	defer tick.Stop()
	for {
		if at := store.Changed(); !at.Equal(changed) || changed.IsZero() {
			changed = at
			if err := k.take(ctx); err != nil {
				cancel(err)
			}
		}
		select {
		case <-ctx.Done():
			k.wait()
			if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
				return cause
			}
			return nil
		case <-tick.C:
		}
	}
}

type keeping struct {
	s     *Service
	store *syncs.Store
	host  string
	emit  func(syncs.Change)
	stop  context.CancelCauseFunc

	mu      sync.Mutex
	dc      *Context
	all     []syncs.Sync
	running map[string]*keeper
	wg      sync.WaitGroup
}

// take brings the keepers in line with the list: one for each sync, started
// again for one whose settings changed, and none for one that was deleted.
func (k *keeping) take(ctx context.Context) error {
	list, err := k.store.List()
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.all = list
	wanted := map[string]syncs.Sync{}
	for _, sy := range list {
		wanted[sy.ID] = sy
	}
	for id, running := range k.running {
		if sy, ok := wanted[id]; !ok || !same(sy, running.sync) {
			running.cancel()
			delete(k.running, id)
		}
	}
	for _, sy := range list {
		if _, ok := k.running[sy.ID]; ok {
			continue
		}
		kctx, cancel := context.WithCancel(ctx)
		kp := &keeper{k: k, sync: sy, cancel: cancel, reported: map[string]bool{}, state: k.store.Status(sy.ID).State}
		k.running[sy.ID] = kp
		k.wg.Add(1)
		go func() {
			defer k.wg.Done()
			kp.run(kctx)
		}()
	}
	return nil
}

func same(a, b syncs.Sync) bool {
	return a.Folder == b.Folder && a.LinkID == b.LinkID && a.VolumeID == b.VolumeID && slices.Equal(a.Excludes, b.Excludes)
}

func (k *keeping) wait() { k.wg.Wait() }

func (k *keeping) others() []syncs.Sync {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.all)
}

func (k *keeping) context(ctx context.Context) (*Context, error) {
	k.mu.Lock()
	dc := k.dc
	k.mu.Unlock()
	if dc != nil {
		return dc, nil
	}
	dc, err := k.s.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	k.mu.Lock()
	k.dc = dc
	k.mu.Unlock()
	return dc, nil
}

func (k *keeping) forgetContext() {
	k.mu.Lock()
	k.dc = nil
	k.mu.Unlock()
}

// keeper keeps one sync current.
type keeper struct {
	k      *keeping
	sync   syncs.Sync
	cancel context.CancelFunc

	state    string
	reported map[string]bool
	backoff  time.Duration
}

func (kp *keeper) run(ctx context.Context) {
	lock, err := kp.claim(ctx)
	if err != nil {
		return
	}
	defer lock.Release()
	rec, err := kp.k.store.Record(kp.sync.ID)
	if err != nil {
		kp.k.stop(err)
		return
	}

	changes := make(chan struct{}, 1)
	watching := false
	watchDone := make(chan struct{}, 1)
	startWatching := func() {
		if watching {
			return
		}
		w, err := localwatch.Start(kp.sync.Folder, kp.skipper(), func() {
			select {
			case changes <- struct{}{}:
			default:
			}
		})
		if err != nil {
			// Recorded and not counted: the folder is read on a timer instead,
			// so nothing goes unsynced, only later.
			slog.DebugContext(ctx, "drive: a synced folder cannot be watched and is read on a timer",
				"reason", "watch", "error", err)
			return
		}
		watching = true
		go func() {
			if err := w.Wait(ctx); err != nil {
				slog.DebugContext(ctx, "drive: watching a synced folder stopped, and it is read on a timer until it starts again",
					"reason", "watch", "error", err)
			}
			watchDone <- struct{}{}
		}()
	}

	poll := time.NewTicker(pollDrive)
	defer poll.Stop()
	full := time.NewTicker(rescan)
	defer full.Stop()
	slow := time.NewTicker(unwatched)
	defer slow.Stop()
	settle := time.NewTimer(time.Hour)
	settle.Stop()
	retry := time.NewTimer(time.Hour)
	retry.Stop()

	pass := func(always bool) {
		if !always && !kp.driveHasNews(ctx, rec) {
			return
		}
		kp.pass(ctx, rec)
		if kp.state != syncs.Stopped {
			startWatching()
		}
		if kp.state == syncs.Failing {
			retry.Reset(kp.backoff)
		}
	}

	startWatching()
	pass(true)
	for {
		select {
		case <-ctx.Done():
			return
		case <-changes:
			settle.Reset(quiet)
		case <-settle.C:
			pass(true)
		case <-poll.C:
			switch kp.state {
			case syncs.InSync:
				pass(false)
			case syncs.Stopped, syncs.NotSynced, "":
				pass(true)
			}
		case <-full.C:
			pass(true)
		case <-slow.C:
			if !watching {
				pass(true)
			}
		case <-retry.C:
			pass(true)
		case <-watchDone:
			watching = false
		}
	}
}

// claim takes the sync for this watch, waiting while a one-off run has it.
func (kp *keeper) claim(ctx context.Context) (*localfile.Lock, error) {
	for {
		lock, err := kp.k.store.Claim(kp.sync.ID)
		if !errors.Is(err, localfile.ErrBusy) {
			return lock, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(reread):
		}
	}
}

func (kp *keeper) skipper() func(string) bool {
	excluded, err := gitignore.New(kp.sync.Excludes)
	if err != nil {
		return nil
	}
	return func(rel string) bool { return excluded.Excluded(rel, true) }
}

// driveHasNews asks Proton's event feed whether anything happened since the
// sync last caught up, which is one small request when nothing did.
func (kp *keeper) driveHasNews(ctx context.Context, rec *syncs.Record) bool {
	meta := rec.Meta()
	if meta.Cursor == "" || !meta.Complete {
		return true
	}
	page, err := kp.k.s.volumeEventPage(ctx, kp.sync.VolumeID, meta.Cursor)
	if err != nil {
		return true
	}
	return page.Refresh != 0 || len(page.Events) > 0
}

func (kp *keeper) pass(ctx context.Context, rec *syncs.Record) {
	dc, err := kp.k.context(ctx)
	if err != nil {
		kp.settled(ctx, syncs.Outcome{Outcome: syncs.EndedFailed, Reason: failureReason(err), Error: err.Error()}, err)
		return
	}
	seen := map[string]bool{}
	out, err := kp.k.s.Pass(ctx, dc, kp.sync, rec, PassOptions{
		Others: kp.k.others(), Host: kp.k.host,
		Report: func(c syncs.Change) {
			switch c.Event {
			case syncs.Failed, syncs.Halted:
				return
			case syncs.Skipped:
				key := c.Reason + "\x00" + c.Path
				seen[key] = true
				if kp.reported[key] {
					return
				}
				kp.reported[key] = true
			}
			kp.k.emit(c)
		},
	})
	if err != nil {
		kp.settled(ctx, out, err)
		return
	}
	for key := range kp.reported {
		if !seen[key] {
			delete(kp.reported, key)
		}
	}
	kp.settled(ctx, out, nil)
}

// settled turns how a run ended into what the watch says: a stop or a failure
// once when it begins, and being in sync once when it ends.
func (kp *keeper) settled(ctx context.Context, out syncs.Outcome, err error) {
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		if fatal(ctx, err) {
			kp.k.stop(err)
			return
		}
		out = syncs.Outcome{Outcome: syncs.EndedFailed, Reason: failureReason(err), Error: err.Error()}
	}
	before := kp.state
	base := syncs.Change{ID: kp.sync.ID, Folder: kp.sync.Folder}
	switch out.Outcome {
	case syncs.EndedInSync:
		kp.backoff = 0
		kp.state = syncs.InSync
		if before != syncs.InSync {
			c := base
			c.Event, c.Files, c.First = syncs.Caught, out.Files, before == syncs.NotSynced || before == ""
			kp.k.emit(c)
		}
	case syncs.EndedFailed:
		kp.k.forgetContext()
		kp.backoff = min(max(kp.backoff*2, firstRetry), lastRetry)
		kp.state = syncs.Failing
		if before != syncs.Failing {
			c := base
			c.Event, c.Reason, c.Error, c.Retrying = syncs.Failed, out.Reason, out.Error, true
			kp.k.emit(c)
		}
	case syncs.EndedStopped:
		kp.state = syncs.Stopped
		if before != syncs.Stopped {
			c := base
			c.Event, c.Reason = syncs.Halted, out.Reason
			kp.k.emit(c)
		}
	}
	kp.k.s.noteStatus(ctx, kp.k.store, kp.sync, out)
}
