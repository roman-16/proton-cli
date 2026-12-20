package drive

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/roman-16/proton-cli/internal/proton"
	"github.com/roman-16/proton-cli/internal/skip"
	"github.com/roman-16/proton-cli/internal/syncs"
)

// syncTree is a sync's Drive folder as one run works on it: the keys of the folders
// opened so far, and the record the folder's contents are written to.
type syncTree struct {
	s    *Service
	dc   *Context
	root string
	rec  *syncs.Record

	mu   sync.Mutex
	keys map[string]*pgp.KeyRing
}

// errFolderGone is a sync whose Drive folder is in the trash or deleted.
var errFolderGone = errors.New("the Drive folder is gone")

func (s *Service) openTree(ctx context.Context, dc *Context, root string, rec *syncs.Record) (*syncTree, string, error) {
	res, err := s.ResolveRef(ctx, dc, root)
	if err != nil {
		if proton.DoesNotExist(err) || isNotFound(err) {
			return nil, "", errFolderGone
		}
		return nil, "", err
	}
	if !res.IsFolder {
		return nil, "", errFolderGone
	}
	for at := res; at != nil; at = at.Parent {
		if at.Link != nil && at.Link.Trashed != 0 {
			return nil, "", errFolderGone
		}
	}
	t := &syncTree{s: s, dc: dc, root: root, rec: rec, keys: map[string]*pgp.KeyRing{root: res.NodeKR}}
	return t, res.Path, nil
}

func isNotFound(err error) bool {
	var missing interface{ ExitCode() int }
	return errors.As(err, &missing) && missing.ExitCode() == 3
}

// folderKey opens a folder of the tree, by the keys of the folders above it.
func (t *syncTree) folderKey(ctx context.Context, linkID string) (*pgp.KeyRing, error) {
	if kr, ok := t.key(linkID); ok {
		return kr, nil
	}
	link, err := t.s.getLink(ctx, t.dc.ShareID, linkID)
	if err != nil {
		return nil, err
	}
	if link.ParentLinkID == "" {
		return nil, fmt.Errorf("drive: %s is not inside the synced folder", linkID)
	}
	parentKR, err := t.folderKey(ctx, link.ParentLinkID)
	if err != nil {
		return nil, err
	}
	kr, err := unlockNode(link, parentKR, nil)
	if err != nil {
		return nil, err
	}
	t.keep(linkID, kr)
	return kr, nil
}

func (t *syncTree) key(linkID string) (*pgp.KeyRing, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	kr, ok := t.keys[linkID]
	return kr, ok
}

func (t *syncTree) keep(linkID string, kr *pgp.KeyRing) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.keys[linkID] = kr
}

// catchUp brings the record's account of the Drive folder up to date: the whole
// folder read the first time, and after that only the folders Proton's event
// feed says changed.
func (t *syncTree) catchUp(ctx context.Context) error {
	meta := t.rec.Meta()
	if !meta.Complete || meta.Cursor == "" {
		return t.readWhole(ctx)
	}
	cursor := meta.Cursor
	changed := map[string]bool{}
	gone := map[string]bool{}
	for range maxDrain {
		page, err := t.s.volumeEventPage(ctx, t.dc.VolumeID, cursor)
		if err != nil {
			return err
		}
		if page.Refresh != 0 {
			slog.WarnContext(ctx, "A synced Drive folder missed part of Proton's history and is read again in full.",
				"kind", string(skip.KindFolder), "reason", string(skip.Unreadable))
			return t.readWhole(ctx)
		}
		known := t.rec.Remote()
		for _, e := range page.Events {
			id := e.Link.LinkID
			if id == t.root {
				if e.EventType == eventDelete || e.Link.Trashed != 0 {
					return errFolderGone
				}
				continue
			}
			before, had := known[id]
			if e.EventType == eventDelete {
				if had {
					gone[id] = true
				}
				continue
			}
			if had {
				changed[before.Parent] = true
			}
			parent := e.Link.ParentLinkID
			if parent == t.root || known[parent].Dir {
				changed[parent] = true
			} else if had {
				gone[id] = true
			}
		}
		cursor = cmp.Or(page.EventID, cursor)
		if page.More == 0 {
			break
		}
	}
	for id := range gone {
		t.forget(id)
	}
	for folder := range changed {
		if folder != t.root {
			if _, still := t.rec.RemoteItem(folder); !still {
				continue
			}
		}
		if err := t.reread(ctx, folder, false); err != nil {
			return err
		}
	}
	t.rec.SetMeta(syncs.Meta{Cursor: cursor, Complete: true, Mounted: meta.Mounted})
	return nil
}

func (t *syncTree) readWhole(ctx context.Context) error {
	cursor, err := t.s.latestVolumeEvent(ctx, t.dc.VolumeID)
	if err != nil {
		return err
	}
	for id := range t.rec.Remote() {
		t.rec.DropRemote(id)
	}
	if err := t.reread(ctx, t.root, true); err != nil {
		return err
	}
	meta := t.rec.Meta()
	t.rec.SetMeta(syncs.Meta{Cursor: cursor, Complete: true, Mounted: meta.Mounted})
	return nil
}

// reread lists a folder again and records what it holds now, reading anything
// that arrived in it whole.
func (t *syncTree) reread(ctx context.Context, folder string, deep bool) error {
	kr, err := t.folderKey(ctx, folder)
	if err != nil {
		if proton.DoesNotExist(err) {
			t.forget(folder)
			return nil
		}
		return err
	}
	children, err := t.s.listRawChildren(ctx, t.dc, &Link{LinkID: folder, Type: protonFolder})
	if err != nil {
		if proton.DoesNotExist(err) {
			t.forget(folder)
			return nil
		}
		return err
	}
	listed := map[string]bool{}
	for i := range children {
		child := &children[i]
		if child.Trashed != 0 || (!holds(child.Type) && activeRevisionID(child) == "") {
			continue
		}
		listed[child.LinkID] = true
		_, known := t.rec.RemoteItem(child.LinkID)
		item, childKR := t.describe(ctx, child, kr)
		item.Parent = folder
		t.rec.SetRemote(item)
		if item.Dir && childKR != nil {
			t.keep(child.LinkID, childKR)
			if deep || !known {
				if err := t.reread(ctx, child.LinkID, true); err != nil {
					return err
				}
			}
		}
	}
	for id, x := range t.rec.Remote() {
		if x.Parent == folder && !listed[id] {
			t.forget(id)
		}
	}
	return nil
}

// describe is what the record keeps of one item: its name, and for a file what
// its contents are.
func (t *syncTree) describe(ctx context.Context, link *Link, parentKR *pgp.KeyRing) (syncs.Remote, *pgp.KeyRing) {
	item := syncs.Remote{Link: link.LinkID, Dir: holds(link.Type)}
	name, err := decryptName(link.Name, parentKR)
	if err != nil {
		skip.Record(ctx, skip.KindItem, link.LinkID, skip.Undecryptable, err)
		item.Unread = true
		return item, nil
	}
	item.Name = name
	nodeKR, err := unlockNode(link, parentKR, nil)
	if err != nil {
		skip.Record(ctx, skip.KindItem, link.LinkID, skip.Unlockable, err)
		item.Unread = true
		return item, nil
	}
	if item.Dir {
		return item, nodeKR
	}
	if link.MIMEType == mimeProtonDocument || link.MIMEType == mimeProtonSpreadsheet {
		item.Document = true
	}
	item.Revision = activeRevisionID(link)
	item.Mtime = cmp.Or(link.RealModifyTime, link.ModifyTime)
	if x, err := decryptXAttr(link.XAttr, nodeKR); err == nil {
		item.Size, item.SHA1 = x.Common.Size, x.Common.Digests.SHA1
		if at, err := time.Parse(time.RFC3339, x.Common.ModificationTime); err == nil {
			item.Mtime = at.Unix()
		}
	} else {
		// Recorded and not counted: the file is still synced, and without the
		// record of itself its contents are compared by reading them.
		slog.DebugContext(ctx, "drive: a synced file's record of itself could not be read",
			"link", link.LinkID, "error", err)
		item.Size = -1
	}
	return item, nil
}

// forget takes an item out of the record's account of the folder, with
// everything inside it.
func (t *syncTree) forget(id string) {
	remote := t.rec.Remote()
	queue := []string{id}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		t.rec.DropRemote(next)
		t.mu.Lock()
		delete(t.keys, next)
		t.mu.Unlock()
		for child, x := range remote {
			if x.Parent == next {
				queue = append(queue, child)
			}
		}
	}
}

// placed is the Drive folder by path, as the record now describes it, with
// what cannot be placed here set aside.
type placed struct {
	items map[string]syncs.Item
	// documents are the Proton Docs and Sheets, by path, which have no file to
	// download.
	documents map[string]string
	// unplaced are the links whose path cannot be read: a name that does not
	// decrypt, and everything inside a folder whose name does not.
	unplaced map[string]bool
}

func (t *syncTree) items() placed {
	remote := t.rec.Remote()
	paths := map[string]string{t.root: ""}
	var pathOf func(id string, depth int) (string, bool)
	pathOf = func(id string, depth int) (string, bool) {
		if p, ok := paths[id]; ok {
			return p, true
		}
		x, ok := remote[id]
		if !ok || x.Unread || depth > maxDepth {
			return "", false
		}
		parent, ok := pathOf(x.Parent, depth+1)
		if !ok {
			return "", false
		}
		p := x.Name
		if parent != "" {
			p = parent + "/" + x.Name
		}
		paths[id] = p
		return p, true
	}
	out := placed{items: map[string]syncs.Item{}, documents: map[string]string{}, unplaced: map[string]bool{}}
	for id, x := range remote {
		p, ok := pathOf(id, 0)
		if !ok {
			out.unplaced[id] = true
			continue
		}
		if x.Document {
			out.documents[p] = syncs.SkipDocument
			out.unplaced[id] = true
			continue
		}
		out.items[p] = syncs.Item{Dir: x.Dir, Link: x.Link, Revision: x.Revision, Size: x.Size, SHA1: x.SHA1, Mtime: x.Mtime}
	}
	return out
}

// below is every link the record holds inside a folder, at any depth.
func (t *syncTree) below(folder string) []string {
	children := map[string][]string{}
	for id, x := range t.rec.Remote() {
		children[x.Parent] = append(children[x.Parent], id)
	}
	var out []string
	queue := append([]string{}, children[folder]...)
	for len(queue) > 0 && len(out) <= maxTree {
		id := queue[0]
		queue = queue[1:]
		out = append(out, id)
		queue = append(queue, children[id]...)
	}
	return out
}

// touchedSince is every link Proton's event feed names after the cursor the
// record stands at, and every folder something in it was put into: what has
// changed in Drive since the run read it.
func (t *syncTree) touchedSince(ctx context.Context) (map[string]bool, error) {
	touched := map[string]bool{}
	cursor := t.rec.Meta().Cursor
	if cursor == "" {
		return touched, nil
	}
	for range maxDrain {
		page, err := t.s.volumeEventPage(ctx, t.dc.VolumeID, cursor)
		if err != nil {
			return nil, err
		}
		for _, e := range page.Events {
			touched[e.Link.LinkID] = true
			if e.Link.ParentLinkID != "" {
				touched[e.Link.ParentLinkID] = true
			}
		}
		cursor = cmp.Or(page.EventID, cursor)
		if page.More == 0 || page.Refresh != 0 {
			break
		}
	}
	return touched, nil
}
