package drive

import (
	"context"
	"crypto/sha1" //nolint:gosec // Proton records a file's digest as SHA-1
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/gitignore"
	"github.com/roman-16/proton-cli/internal/localfile"
	"github.com/roman-16/proton-cli/internal/localtrash"
	"github.com/roman-16/proton-cli/internal/proton"
	"github.com/roman-16/proton-cli/internal/syncs"
)

// PassOptions is what one run of a sync is told besides the sync itself.
type PassOptions struct {
	// DryRun works out what the run would do, and does none of it.
	DryRun bool
	// Others is every other sync, whose folders on either side this one leaves
	// out.
	Others []syncs.Sync
	// Host names this computer in the name a conflict copy takes.
	Host string
	// Report is told of each change as it happens.
	Report func(syncs.Change)
}

// transfers is how many files one run moves at once. Many small files are
// what a folder mostly holds, and each costs a few requests before its bytes.
const transfers = 4

// Pass brings one sync up to date: it reads what changed on either side since
// the last run and carries each change over. It answers an error only for
// what stops every sync - a session that ended, a stop - and says everything
// else in the outcome.
func (s *Service) Pass(ctx context.Context, dc *Context, sy syncs.Sync, rec *syncs.Record, opts PassOptions) (syncs.Outcome, error) {
	out := syncs.Outcome{ID: sy.ID, Folder: sy.Folder, Changes: []syncs.Change{}}
	var reporting sync.Mutex
	report := func(c syncs.Change) {
		reporting.Lock()
		defer reporting.Unlock()
		out.Changes = append(out.Changes, c)
		if opts.Report != nil {
			c.ID, c.Folder = sy.ID, sy.Folder
			opts.Report(c)
		}
	}
	stop := func(reason string) (syncs.Outcome, error) {
		out.Outcome, out.Reason = syncs.EndedStopped, reason
		report(syncs.Change{Event: syncs.Halted, Reason: reason})
		return out, nil
	}
	failed := func(err error) (syncs.Outcome, error) {
		if fatal(ctx, err) {
			return out, err
		}
		out.Outcome, out.Reason, out.Error = syncs.EndedFailed, failureReason(err), err.Error()
		report(syncs.Change{Event: syncs.Failed, Reason: out.Reason, Error: out.Error})
		return out, nil
	}

	if dc.VolumeID != sy.VolumeID {
		return stop(syncs.DriveFolderGone)
	}
	meta := rec.Meta()
	if _, err := os.Stat(sy.Folder); err != nil {
		return stop(syncs.FolderMissing)
	}
	mounted := syncs.Mounted(sy.Folder)
	if meta.Mounted && !mounted {
		return stop(syncs.NotMounted)
	}

	t, drivePath, err := s.openTree(ctx, dc, sy.LinkID, rec)
	if errors.Is(err, errFolderGone) {
		return stop(syncs.DriveFolderGone)
	}
	if err != nil {
		return failed(err)
	}
	out.Path = drivePath
	err = t.catchUp(ctx)
	if errors.Is(err, errFolderGone) {
		return stop(syncs.DriveFolderGone)
	}
	if err != nil {
		return failed(err)
	}

	r, err := s.prepare(ctx, dc, t, sy, rec, opts, report)
	if err != nil {
		return failed(err)
	}
	if errors.Is(r.scanErr, syncs.ErrFolderMissing) {
		return stop(syncs.FolderMissing)
	}
	if r.scanErr != nil {
		return failed(r.scanErr)
	}
	actions := syncs.Order(syncs.Plan(rec.Base(), r.local, r.remote, r.untouched))
	if opts.DryRun {
		for _, a := range actions {
			if c, ok := foreseen(a); ok {
				report(c)
			}
		}
		rec.Discard()
		out.Outcome, out.Files = syncs.EndedInSync, rec.Files()
		return out, nil
	}
	if err := r.carryOut(ctx, actions); err != nil {
		if flushErr := rec.Flush(); flushErr != nil {
			slog.DebugContext(ctx, "drive: a sync's record could not be written", "error", flushErr)
		}
		return failed(err)
	}
	m := rec.Meta()
	m.Mounted = mounted
	rec.SetMeta(m)
	if err := rec.Flush(); err != nil {
		return failed(err)
	}
	out.Outcome, out.Files = syncs.EndedInSync, rec.Files()
	return out, nil
}

// fatal is a failure no sync can get past: a stop, or a session that ended.
func fatal(ctx context.Context, err error) bool {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return true
	}
	return exitOf(err) == 2
}

func exitOf(err error) int {
	var coder errs.ExitCoder
	if errors.As(err, &coder) {
		return coder.ExitCode()
	}
	return 0
}

func failureReason(err error) string {
	var network *proton.NetworkError
	if errors.As(err, &network) {
		return syncs.Network
	}
	return syncs.Proton
}

// passing is the request failing in a way the next run may not: the network or
// Proton, rather than the one item.
func passing(err error) bool {
	return exitOf(err) == 5
}

// foreseen is how a dry run says what an action would do.
func foreseen(a syncs.Action) (syncs.Change, bool) {
	switch a.Kind {
	case syncs.Upload:
		return syncs.Change{Event: syncs.Uploaded, Path: a.Path, Bytes: a.Local.Size}, true
	case syncs.Download:
		return syncs.Change{Event: syncs.Downloaded, Path: a.Path, Bytes: max(a.Remote.Size, 0)}, true
	case syncs.MoveLocal:
		return syncs.Change{Event: syncs.Moved, Side: syncs.Here, From: a.From, Path: a.Path}, true
	case syncs.MoveRemote:
		return syncs.Change{Event: syncs.Moved, Side: syncs.Drive, From: a.From, Path: a.Path}, true
	case syncs.TrashLocal:
		return syncs.Change{Event: syncs.Trashed, Side: syncs.Here, Path: a.Path}, true
	case syncs.TrashRemote:
		return syncs.Change{Event: syncs.Trashed, Side: syncs.Drive, Path: a.Path}, true
	case syncs.Compare:
		return syncs.Change{Event: syncs.Compared, Path: a.Path}, true
	case syncs.Clash:
		return syncs.Change{Event: syncs.Conflicted, Path: a.Path}, true
	}
	return syncs.Change{}, false
}

// run is one run of one sync, past reading both sides.
type run struct {
	s      *Service
	dc     *Context
	t      *syncTree
	rec    *syncs.Record
	root   string
	host   string
	today  time.Time
	report func(syncs.Change)
	by     author

	local     map[string]syncs.Local
	remote    map[string]syncs.Item
	untouched func(string) bool
	scanErr   error

	mu      sync.Mutex
	folders map[string]*folder
	trash   []bound
}

// bound is something on its way to Drive's trash, and the paths the record
// forgets with it once it is there.
type bound struct {
	link   string
	path   string
	dir    bool
	covers []string
}

func (s *Service) prepare(ctx context.Context, dc *Context, t *syncTree, sy syncs.Sync, rec *syncs.Record,
	opts PassOptions, report func(syncs.Change),
) (*run, error) {
	by, err := s.author(ctx, dc)
	if err != nil {
		return nil, err
	}
	excluded, err := gitignore.New(sy.Excludes)
	if err != nil {
		return nil, err
	}
	nestedHere := map[string]bool{}
	nestedThere := map[string]bool{}
	for _, other := range opts.Others {
		if other.ID == sy.ID {
			continue
		}
		if rel, err := filepath.Rel(sy.Folder, other.Folder); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			nestedHere[filepath.ToSlash(rel)] = true
		}
		nestedThere[other.LinkID] = true
	}
	inNested := func(rel string) bool {
		for q := rel; q != ""; q = syncs.Parent(q) {
			if nestedHere[q] {
				return true
			}
		}
		return false
	}
	leave := func(rel string, dir bool) bool {
		return inNested(rel) || excluded.Excluded(rel, dir)
	}

	r := &run{
		s: s, dc: dc, t: t, rec: rec, root: sy.Folder, host: opts.Host, by: by,
		today: time.Now(), report: report, folders: map[string]*folder{},
	}
	if r.host == "" {
		r.host = syncs.Host()
	}
	scanned, err := syncs.Scan(sy.Folder, leave)
	if err != nil {
		r.scanErr = err
		return r, nil
	}
	if !opts.DryRun {
		for _, leftover := range scanned.Leftovers {
			if err := os.Remove(r.abs(leftover)); err != nil {
				slog.DebugContext(ctx, "drive: what an earlier run left half written could not be cleared", "error", err)
			}
		}
	}
	base := rec.Base()
	for p, b := range base {
		if leave(p, b.Dir) {
			rec.DropBase(p)
			delete(base, p)
		}
	}
	local, localSkips := scanned.Items, scanned.Skipped
	there := t.items()
	remote, heldLinks := there.items, there.unplaced
	held := map[string]string{}
	for _, sk := range localSkips {
		held[sk.Path] = sk.Reason
	}
	for p, reason := range there.documents {
		held[p] = reason
	}
	for p, item := range remote {
		if nestedThere[item.Link] {
			held[p] = ""
			heldLinks[item.Link] = true
			continue
		}
		if leave(p, item.Dir) {
			delete(remote, p)
			continue
		}
		if !usablePath(p) {
			held[p] = syncs.SkipNameInvalid
			heldLinks[item.Link] = true
		}
	}
	remote = r.spelledAsHere(remote, local, held, heldLinks)
	reported := make([]string, 0, len(held))
	for p, reason := range held {
		if reason != "" {
			reported = append(reported, p)
		}
	}
	sort.Strings(reported)
	for _, p := range reported {
		report(syncs.Change{Event: syncs.Skipped, Path: p, Reason: held[p]})
	}
	r.local, r.remote = local, remote
	r.untouched = func(p string) bool {
		if excluded.Excluded(p, false) || inNested(p) {
			return true
		}
		for q := p; q != ""; q = syncs.Parent(q) {
			if _, ok := held[q]; ok {
				return true
			}
			if b, ok := base[q]; ok && heldLinks[b.Link] {
				return true
			}
		}
		return false
	}
	return r, nil
}

func usablePath(p string) bool {
	for _, name := range strings.Split(p, "/") {
		if !syncs.Usable(name) {
			return false
		}
	}
	return true
}

// spelledAsHere keys each Drive path the way this computer's disk spells it,
// where the disk cannot tell two spellings apart, and sets aside a second Drive
// name the disk would take for the first.
func (r *run) spelledAsHere(remote map[string]syncs.Item, local map[string]syncs.Local, held map[string]string, heldLinks map[string]bool) map[string]syncs.Item {
	here := map[string]string{}
	for p := range local {
		here[syncs.Fold(p)] = p
	}
	paths := make([]string, 0, len(remote))
	for p := range remote {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	out := map[string]syncs.Item{}
	taken := map[string]bool{}
	for _, p := range paths {
		fold := syncs.Fold(p)
		if taken[fold] {
			held[p] = syncs.SkipNameClash
			heldLinks[remote[p].Link] = true
			continue
		}
		taken[fold] = true
		key := p
		if spelled, ok := here[fold]; ok {
			key = spelled
		}
		out[key] = remote[p]
	}
	return out
}

func (r *run) abs(rel string) string { return filepath.Join(r.root, filepath.FromSlash(rel)) }

// carryOut does what the plan says, in order: one action at a time, and the
// transfers several at a time. A failure of the network or of Proton ends the
// run, and what finished stays done.
func (r *run) carryOut(ctx context.Context, actions []syncs.Action) error {
	var transfersQueue []syncs.Action
	flushTransfers := func() error {
		err := r.transferAll(ctx, transfersQueue)
		transfersQueue = nil
		return err
	}
	for _, a := range actions {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch a.Kind {
		case syncs.Upload, syncs.Download, syncs.Compare:
			transfersQueue = append(transfersQueue, a)
			continue
		}
		if err := flushTransfers(); err != nil {
			return err
		}
		if err := r.settle(ctx, a, r.act(ctx, a)); err != nil {
			return err
		}
	}
	if err := flushTransfers(); err != nil {
		return err
	}
	return r.emptyTrash(ctx)
}

func (r *run) transferAll(ctx context.Context, queue []syncs.Action) error {
	if len(queue) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	work := make(chan syncs.Action)
	var wg sync.WaitGroup
	var once sync.Once
	var stopped error
	for range transfers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for a := range work {
				if err := r.settle(ctx, a, r.act(ctx, a)); err != nil {
					once.Do(func() { stopped = err; cancel(err) })
				}
			}
		}()
	}
	for _, a := range queue {
		select {
		case work <- a:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
	}
	close(work)
	wg.Wait()
	if stopped != nil {
		return stopped
	}
	return context.Cause(ctx)
}

// settle decides what a failed action means: the run ends for a failure of
// the network or Proton, and the one item is set aside for anything else.
func (r *run) settle(ctx context.Context, a syncs.Action, err error) error {
	if err == nil {
		return r.flush()
	}
	if ctx.Err() != nil || passing(err) || exitOf(err) == 2 {
		return err
	}
	var exists *errs.Exists
	if errors.As(err, &exists) {
		// Recorded and not counted: Drive gained the name since it was read, and
		// the next run sees what it holds and compares.
		slog.DebugContext(ctx, "drive: a synced name was taken in Drive meanwhile", "reason", string(a.Kind))
		return r.flush()
	}
	reason := syncs.SkipUnwritable
	var api *proton.APIError
	if errors.As(err, &api) {
		reason = syncs.SkipRefused
	}
	slog.DebugContext(ctx, "drive: a synced item was set aside", "reason", reason, "kind", string(a.Kind), "error", err)
	r.report(syncs.Change{Event: syncs.Skipped, Path: a.Path, Reason: reason, Error: err.Error()})
	return r.flush()
}

func (r *run) flush() error {
	return r.rec.Flush()
}

func (r *run) act(ctx context.Context, a syncs.Action) error {
	switch a.Kind {
	case syncs.MoveLocal:
		return r.moveHere(a)
	case syncs.MoveRemote:
		return r.moveThere(ctx, a)
	case syncs.MkdirLocal:
		return r.mkdirHere(a)
	case syncs.MkdirRemote:
		return r.mkdirThere(ctx, a)
	case syncs.Adopt:
		r.agree(a.Path, a.Remote, true)
		return nil
	case syncs.Upload:
		return r.upload(ctx, a)
	case syncs.Download:
		return r.download(ctx, a)
	case syncs.Compare:
		return r.compare(ctx, a)
	case syncs.Clash:
		return r.clash(ctx, a)
	case syncs.TrashLocal:
		return r.trashHere(a)
	case syncs.TrashRemote:
		r.mu.Lock()
		r.trash = append(r.trash, bound{link: a.Remote.Link, path: a.Path, dir: a.Dir, covers: a.Covers})
		r.mu.Unlock()
		return nil
	case syncs.Forget:
		r.forgetBase([]string{a.Path})
		return nil
	}
	return fmt.Errorf("drive: no way to carry out %s", a.Kind)
}

// agree records a path as both sides now hold it.
func (r *run) agree(rel string, item syncs.Item, dir bool) {
	here, err := syncs.Stat(r.abs(rel))
	if err != nil {
		return
	}
	r.rec.SetBase(syncs.Base{
		Path: rel, Dir: dir, Link: item.Link, Revision: item.Revision, Size: item.Size, SHA1: item.SHA1,
		Mtime: here.Mtime, FileID: here.FileID,
	})
}

func (r *run) forgetBase(paths []string) {
	for _, p := range paths {
		r.rec.DropBase(p)
	}
}

// rebase moves what the record holds at from, and below it, to to.
func (r *run) rebase(from, to string) {
	for p, b := range r.rec.Base() {
		if p == from || strings.HasPrefix(p, from+"/") {
			r.rec.DropBase(p)
			b.Path = to + p[len(from):]
			if here, err := syncs.Stat(r.abs(b.Path)); err == nil {
				b.FileID = here.FileID
			}
			r.rec.SetBase(b)
		}
	}
}

func (r *run) moveHere(a syncs.Action) error {
	src, dst := r.abs(a.From), r.abs(a.Path)
	if _, err := os.Lstat(dst); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o777); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err != nil {
		return err
	}
	r.rebase(a.From, a.Path)
	r.report(syncs.Change{Event: syncs.Moved, Side: syncs.Here, From: a.From, Path: a.Path})
	return nil
}

func (r *run) moveThere(ctx context.Context, a syncs.Action) error {
	dest, err := r.folder(ctx, syncs.Parent(a.Path))
	if err != nil {
		return err
	}
	name := path.Base(a.Path)
	if err := r.s.moveLink(ctx, r.dc, r.by, r.t, a.Base.Link, dest, name); err != nil {
		return err
	}
	if x, ok := r.rec.RemoteItem(a.Base.Link); ok {
		x.Parent, x.Name = dest.linkID, name
		r.rec.SetRemote(x)
	}
	r.rebase(a.From, a.Path)
	r.report(syncs.Change{Event: syncs.Moved, Side: syncs.Drive, From: a.From, Path: a.Path})
	return nil
}

func (r *run) mkdirHere(a syncs.Action) error {
	if err := os.MkdirAll(r.abs(a.Path), 0o777); err != nil {
		return err
	}
	r.agree(a.Path, a.Remote, true)
	return nil
}

func (r *run) mkdirThere(ctx context.Context, a syncs.Action) error {
	f, err := r.folder(ctx, a.Path)
	if err != nil {
		return err
	}
	r.agree(a.Path, syncs.Item{Dir: true, Link: f.linkID}, true)
	return nil
}

// folder is a folder of the Drive side by its path, made with any folder
// above it that is not there yet.
func (r *run) folder(ctx context.Context, rel string) (*folder, error) {
	r.mu.Lock()
	f, ok := r.folders[rel]
	r.mu.Unlock()
	if ok {
		return f, nil
	}
	if item, ok := r.remote[rel]; ok && item.Dir || rel == "" {
		linkID := r.t.root
		if rel != "" {
			linkID = item.Link
		}
		kr, err := r.t.folderKey(ctx, linkID)
		if err != nil {
			return nil, err
		}
		link, err := r.s.getLink(ctx, r.dc.ShareID, linkID)
		if err != nil {
			return nil, err
		}
		hashKey, err := hashKeyOf(link, kr)
		if err != nil {
			return nil, err
		}
		f = &folder{linkID: linkID, path: rel, nodeKR: kr, hashKey: hashKey}
	} else {
		parent, err := r.folder(ctx, syncs.Parent(rel))
		if err != nil {
			return nil, err
		}
		name := path.Base(rel)
		f, err = r.s.createFolder(ctx, r.dc, r.by, parent, name)
		if err != nil {
			return nil, err
		}
		r.t.keep(f.linkID, f.nodeKR)
		r.rec.SetRemote(syncs.Remote{Link: f.linkID, Parent: parent.linkID, Name: name, Dir: true})
		if here, err := syncs.Stat(r.abs(rel)); err == nil && here.Dir {
			r.rec.SetBase(syncs.Base{Path: rel, Dir: true, Link: f.linkID, FileID: here.FileID})
		}
	}
	r.mu.Lock()
	r.folders[rel] = f
	r.mu.Unlock()
	return f, nil
}

func (r *run) upload(ctx context.Context, a syncs.Action) error {
	if a.HasBase && a.Remote.Link != "" && a.Base.SHA1 != "" && a.Local.Size == a.Base.Size {
		sum, err := digest(r.abs(a.Path))
		if err != nil {
			return err
		}
		if sum == a.Base.SHA1 {
			r.agree(a.Path, syncs.Item{Link: a.Base.Link, Revision: a.Base.Revision, Size: a.Base.Size, SHA1: a.Base.SHA1}, false)
			return nil
		}
	}
	up, err := r.send(ctx, a.Path, a.Path, a.Remote.Link, a.Remote.Revision)
	if errors.Is(err, errMovedMeanwhile) {
		return nil
	}
	if err != nil {
		return err
	}
	r.report(syncs.Change{Event: syncs.Uploaded, Path: a.Path, Bytes: up.Size})
	return nil
}

// send uploads the file at rel to name in Drive: a new version of the Drive
// file over, when there is one and it is still at the version the run read, or
// a new file.
func (r *run) send(ctx context.Context, rel, name, over, version string) (Uploaded, error) {
	abs := r.abs(rel)
	before, err := syncs.Stat(abs)
	if err != nil {
		return Uploaded{}, err
	}
	f, err := os.Open(abs)
	if err != nil {
		return Uploaded{}, err
	}
	defer func() { _ = f.Close() }()
	plan, parent, err := r.uploadPlan(ctx, name, over, version)
	if err != nil {
		return Uploaded{}, err
	}
	up, err := r.s.Upload(ctx, r.dc, plan, f, UploadOptions{Modified: time.Unix(0, before.Mtime)})
	if err != nil {
		return Uploaded{}, err
	}
	r.rec.SetRemote(syncs.Remote{
		Link: up.LinkID, Parent: parent, Name: path.Base(name), Revision: up.RevisionID,
		Size: up.Size, SHA1: up.SHA1, Mtime: before.Mtime / int64(time.Second),
	})
	r.rec.SetBase(syncs.Base{
		Path: name, Link: up.LinkID, Revision: up.RevisionID, Size: up.Size, SHA1: up.SHA1,
		Mtime: before.Mtime, FileID: before.FileID,
	})
	return up, nil
}

func (r *run) uploadPlan(ctx context.Context, rel, over, version string) (*UploadPlan, string, error) {
	name := path.Base(rel)
	if over != "" {
		link, nodeKR, err := r.fileKeys(ctx, over)
		if err != nil {
			return nil, "", err
		}
		if link.FileProperties == nil {
			return nil, "", fmt.Errorf("drive: %s has no file properties", over)
		}
		if link.FileProperties.ActiveRevision.ID != version {
			return nil, "", errMovedMeanwhile
		}
		return &UploadPlan{
			Name: name, Dest: syncs.Parent(rel), Revision: true,
			target: &Resolved{dc: r.dc, LinkID: over, NodeKR: nodeKR, Link: link, Name: name},
			from:   version,
		}, link.ParentLinkID, nil
	}
	parent, err := r.folder(ctx, syncs.Parent(rel))
	if err != nil {
		return nil, "", err
	}
	hash, err := lookupHash(name, parent.hashKey)
	if err != nil {
		return nil, "", err
	}
	return &UploadPlan{
		Name: name, Dest: syncs.Parent(rel), hash: hash,
		parent: &Resolved{dc: r.dc, LinkID: parent.linkID, NodeKR: parent.nodeKR, IsFolder: true},
	}, parent.linkID, nil
}

func (r *run) download(ctx context.Context, a syncs.Action) error {
	_, present := r.local[a.Path]
	n, err := r.fetch(ctx, a.Path, a.Remote, a.Local, !present)
	if err != nil || n < 0 {
		return err
	}
	r.report(syncs.Change{Event: syncs.Downloaded, Path: a.Path, Bytes: n})
	return nil
}

// fetch writes a Drive file to rel, unless the file there changed since the
// run read it, which the next run then sees. It answers -1 for that.
func (r *run) fetch(ctx context.Context, rel string, item syncs.Item, was syncs.Local, wasAbsent bool) (int64, error) {
	abs := r.abs(rel)
	link, nodeKR, err := r.fileKeys(ctx, item.Link)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o777); err != nil {
		return 0, err
	}
	tmp, err := localfile.Temp(filepath.Dir(abs))
	if err != nil {
		return 0, err
	}
	sum := sha1.New() //nolint:gosec // Proton records a file's digest as SHA-1
	var written int64
	moved := false
	err = localfile.CommitTo(tmp, func(w io.Writer) (string, time.Time, error) {
		counter := &counting{w: io.MultiWriter(w, sum)}
		if err := r.s.downloadFile(ctx, r.dc, link, nodeKR, item.Revision, link.Size, counter, DownloadOptions{}); err != nil {
			return "", time.Time{}, err
		}
		written = counter.n
		now, statErr := syncs.Stat(abs)
		switch {
		case statErr == nil && wasAbsent:
			moved = true
		case statErr == nil && (now.Size != was.Size || now.Mtime != was.Mtime):
			moved = true
		case statErr != nil && !wasAbsent:
			moved = true
		}
		if moved {
			return "", time.Time{}, errMovedMeanwhile
		}
		return abs, time.Unix(item.Mtime, 0), nil
	})
	if errors.Is(err, errMovedMeanwhile) {
		return -1, nil
	}
	if err != nil {
		return 0, err
	}
	item.SHA1, item.Size = hex.EncodeToString(sum.Sum(nil)), written
	r.agree(rel, item, false)
	return written, nil
}

var errMovedMeanwhile = errors.New("the file changed while it was being written")

type counting struct {
	w io.Writer
	n int64
}

func (c *counting) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

func (r *run) fileKeys(ctx context.Context, linkID string) (*Link, *pgp.KeyRing, error) {
	link, err := r.s.getLink(ctx, r.dc.ShareID, linkID)
	if err != nil {
		return nil, nil, err
	}
	parentKR, err := r.t.folderKey(ctx, link.ParentLinkID)
	if err != nil {
		return nil, nil, err
	}
	nodeKR, err := unlockNode(link, parentKR, nil)
	if err != nil {
		return nil, nil, err
	}
	return link, nodeKR, nil
}

// compare settles a file both sides hold that nothing recorded says is the
// same: the same contents are adopted as they are, and different contents are
// both kept.
func (r *run) compare(ctx context.Context, a syncs.Action) error {
	if a.Remote.Size >= 0 && a.Local.Size != a.Remote.Size {
		return r.keepBoth(ctx, a)
	}
	sum, err := digest(r.abs(a.Path))
	if err != nil {
		return err
	}
	same := sum == a.Remote.SHA1
	if a.Remote.SHA1 == "" {
		if same, err = r.sameAsDrive(ctx, a.Remote, sum); err != nil {
			return err
		}
	}
	if !same {
		return r.keepBoth(ctx, a)
	}
	a.Remote.SHA1, a.Remote.Size = sum, a.Local.Size
	r.agree(a.Path, a.Remote, false)
	return nil
}

// sameAsDrive reads a Drive file that carries no checksum, to compare it.
func (r *run) sameAsDrive(ctx context.Context, item syncs.Item, want string) (bool, error) {
	link, nodeKR, err := r.fileKeys(ctx, item.Link)
	if err != nil {
		return false, err
	}
	sum := sha1.New() //nolint:gosec // Proton records a file's digest as SHA-1
	if err := r.s.downloadFile(ctx, r.dc, link, nodeKR, item.Revision, link.Size, sum, DownloadOptions{}); err != nil {
		return false, err
	}
	return hex.EncodeToString(sum.Sum(nil)) == want, nil
}

// keepBoth gives this computer's version of a file the name of a conflict copy
// and sends it to Drive under it, then writes Drive's version where it was.
func (r *run) keepBoth(ctx context.Context, a syncs.Action) error {
	copyName := r.conflictName(a.Path)
	if err := r.setAside(a.Path, copyName); err != nil {
		return err
	}
	if _, err := r.send(ctx, copyName, copyName, "", ""); err != nil {
		return err
	}
	r.report(syncs.Change{Event: syncs.Conflicted, Path: a.Path, Copy: path.Base(copyName)})
	if _, err := r.fetch(ctx, a.Path, a.Remote, syncs.Local{}, true); err != nil {
		return err
	}
	return nil
}

// setAside gives this computer's file the name of its conflict copy. The record
// forgets the name first, so a run stopped halfway leaves two files the next
// run compares, and never one it takes for moved.
func (r *run) setAside(rel, copyName string) error {
	r.rec.DropBase(rel)
	if err := r.rec.Flush(); err != nil {
		return err
	}
	return os.Rename(r.abs(rel), r.abs(copyName))
}

func (r *run) conflictName(rel string) string {
	dir, name := syncs.Parent(rel), path.Base(rel)
	for n := 1; ; n++ {
		candidate := syncs.ConflictName(name, r.host, r.today, n)
		if dir != "" {
			candidate = dir + "/" + candidate
		}
		_, there := r.remote[candidate]
		if _, err := os.Lstat(r.abs(candidate)); err != nil && !there {
			return candidate
		}
	}
}

// clash settles a file on one side where the other has a folder: the file
// takes the name of a conflict copy on both sides, and the folder its place.
func (r *run) clash(ctx context.Context, a syncs.Action) error {
	copyName := r.conflictName(a.Path)
	if !a.Local.Dir {
		if err := r.setAside(a.Path, copyName); err != nil {
			return err
		}
		if _, err := r.send(ctx, copyName, copyName, "", ""); err != nil {
			return err
		}
		if err := os.MkdirAll(r.abs(a.Path), 0o777); err != nil {
			return err
		}
		r.agree(a.Path, a.Remote, true)
	} else {
		dest, err := r.folder(ctx, syncs.Parent(a.Path))
		if err != nil {
			return err
		}
		if err := r.s.moveLink(ctx, r.dc, r.by, r.t, a.Remote.Link, dest, path.Base(copyName)); err != nil {
			return err
		}
		if x, ok := r.rec.RemoteItem(a.Remote.Link); ok {
			x.Name = path.Base(copyName)
			r.rec.SetRemote(x)
		}
		if _, err := r.fetch(ctx, copyName, a.Remote, syncs.Local{}, true); err != nil {
			return err
		}
		f, err := r.folder(ctx, a.Path)
		if err != nil {
			return err
		}
		r.agree(a.Path, syncs.Item{Dir: true, Link: f.linkID}, true)
	}
	r.report(syncs.Change{Event: syncs.Conflicted, Path: a.Path, Copy: path.Base(copyName)})
	return nil
}

func (r *run) trashHere(a syncs.Action) error {
	if a.Dir && r.holdsMore(a) {
		base := r.rec.Base()
		for _, p := range a.Covers {
			if b, ok := base[p]; ok && !b.Dir {
				if err := r.trashFileHere(p, r.local[p], nil); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if a.Dir {
		return r.trashFileHere(a.Path, a.Local, a.Covers)
	}
	return r.trashFileHere(a.Path, a.Local, nil)
}

// holdsMore reports whether a folder holds something the sync leaves alone,
// such as an excluded file or another sync's folder, which must not go to the
// trash with it.
func (r *run) holdsMore(a syncs.Action) bool {
	covered := map[string]bool{a.Path: true}
	for _, p := range a.Covers {
		covered[p] = true
	}
	more := false
	_ = filepath.WalkDir(r.abs(a.Path), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			more = true
			return filepath.SkipAll
		}
		rel, relErr := filepath.Rel(r.root, path)
		if relErr != nil || !covered[filepath.ToSlash(rel)] && !syncs.Temporary(d.Name()) {
			more = true
			return filepath.SkipAll
		}
		return nil
	})
	return more
}

func (r *run) trashFileHere(rel string, was syncs.Local, covers []string) error {
	abs := r.abs(rel)
	now, err := syncs.Stat(abs)
	if err != nil {
		r.forgetBase(append([]string{rel}, covers...))
		return nil
	}
	if !now.Dir && (now.Size != was.Size || now.Mtime != was.Mtime) {
		return nil
	}
	err = localtrash.Trash(abs)
	if errors.Is(err, localtrash.ErrUnavailable) {
		r.report(syncs.Change{Event: syncs.Skipped, Path: rel, Reason: syncs.SkipNoTrash})
		return nil
	}
	if err != nil {
		return err
	}
	r.forgetBase(append([]string{rel}, covers...))
	r.report(syncs.Change{Event: syncs.Trashed, Side: syncs.Here, Path: rel})
	return nil
}

// emptyTrash sends to Drive's trash what the plan said to, leaving out what
// changed in Drive since the run read it and a folder that holds something the
// sync leaves alone. The record forgets each item only once it is there.
func (r *run) emptyTrash(ctx context.Context) error {
	if len(r.trash) == 0 {
		return nil
	}
	touched, err := r.t.touchedSince(ctx)
	if err != nil {
		return err
	}
	var going []bound
	for _, b := range r.trash {
		if touched[b.link] {
			continue
		}
		if b.dir && r.dirHoldsMore(b, touched) {
			for _, p := range b.covers {
				if item, ok := r.remote[p]; ok && !item.Dir && !touched[item.Link] {
					going = append(going, bound{link: item.Link, path: p})
				}
			}
			continue
		}
		going = append(going, b)
	}
	if len(going) == 0 {
		return nil
	}
	links := make([]string, 0, len(going))
	for _, b := range going {
		links = append(links, b.link)
	}
	refused, err := r.s.Trash(ctx, r.dc, links)
	if err != nil {
		return err
	}
	kept := map[string]bool{}
	for _, no := range refused {
		kept[no.LinkID] = true
		// Recorded and not counted: the item stays in Drive and in the record,
		// so the next run sends it to the trash again.
		slog.DebugContext(ctx, "drive: Proton kept a synced item out of the trash", "link", no.LinkID, "reason", no.Reason)
	}
	for _, b := range going {
		if kept[b.link] {
			continue
		}
		r.t.forget(b.link)
		r.forgetBase(append([]string{b.path}, b.covers...))
		r.report(syncs.Change{Event: syncs.Trashed, Side: syncs.Drive, Path: b.path})
	}
	return r.rec.Flush()
}

// dirHoldsMore reports whether a Drive folder holds something the plan does not
// send to the trash with it, or something that changed since the run read it.
func (r *run) dirHoldsMore(b bound, touched map[string]bool) bool {
	covered := map[string]bool{}
	for _, p := range b.covers {
		if item, ok := r.remote[p]; ok {
			covered[item.Link] = true
		}
	}
	for _, id := range r.t.below(b.link) {
		if !covered[id] || touched[id] {
			return true
		}
	}
	return false
}

func digest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	sum := sha1.New() //nolint:gosec // Proton records a file's digest as SHA-1
	if _, err := io.Copy(sum, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// moveLink puts a link into a folder under a name, in one request: a rename
// where the folder is the one it is in, a move where it is not.
func (s *Service) moveLink(ctx context.Context, dc *Context, by author, t *syncTree, linkID string, dest *folder, name string) error {
	link, err := s.getLink(ctx, dc.ShareID, linkID)
	if err != nil {
		return err
	}
	hash, err := lookupHash(name, dest.hashKey)
	if err != nil {
		return err
	}
	encName, err := encryptName(name, dest.nodeKR, by.key(dest.nodeKR))
	if err != nil {
		return err
	}
	var signedBy any
	if by.email != "" {
		signedBy = by.email
	}
	if link.ParentLinkID == dest.linkID {
		return s.C.Decode(ctx, renameRequest(dc, linkID, map[string]any{
			"Name": encName, "Hash": hash, "OriginalHash": link.Hash, "NameSignatureEmail": signedBy,
		}), nil)
	}
	oldParentKR, err := t.folderKey(ctx, link.ParentLinkID)
	if err != nil {
		return err
	}
	passphrase, _, err := reEncryptNodePassphrase(link, oldParentKR, dest.nodeKR, dc.Addr.Write)
	if err != nil {
		return fmt.Errorf("re-encrypt passphrase: %w", err)
	}
	return s.C.Decode(ctx, proton.Request{
		Method: "PUT", Path: fmt.Sprintf("/drive/shares/%s/links/%s/move", dc.ShareID, linkID),
		Body: map[string]any{
			"Name": encName, "Hash": hash, "ParentLinkID": dest.linkID, "NodePassphrase": passphrase,
			"NameSignatureEmail": signedBy, "OriginalHash": link.Hash,
		},
	}, nil)
}
