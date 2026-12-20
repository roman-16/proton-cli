package syncs

import (
	"path"
	"slices"
	"sort"
	"strings"
)

// Item is one file or folder of the Drive folder, by its path in it.
type Item struct {
	Dir      bool
	Link     string
	Revision string
	Size     int64
	SHA1     string
	Mtime    int64
}

type Kind string

const (
	// Upload sends a file here to Drive: a new version of the Drive file it
	// was agreed with, or a new file.
	Upload Kind = "upload"
	// Download writes a Drive file here.
	Download Kind = "download"
	// Compare is a file on both sides that nothing recorded says are the same:
	// their contents decide between adopting both and keeping both.
	Compare     Kind = "compare"
	MkdirRemote Kind = "mkdir_remote"
	MkdirLocal  Kind = "mkdir_local"
	MoveRemote  Kind = "move_remote"
	MoveLocal   Kind = "move_local"
	TrashRemote Kind = "trash_remote"
	TrashLocal  Kind = "trash_local"
	// Forget is what is gone from both sides: only the record of it goes.
	Forget Kind = "forget"
	// Adopt is a folder on both sides, which only needs recording.
	Adopt Kind = "adopt"
	// Clash is a file on one side where the other has a folder.
	Clash Kind = "clash"
)

type Action struct {
	Kind    Kind
	Path    string
	From    string
	Dir     bool
	Local   Local
	Remote  Item
	Base    Base
	HasBase bool
	// Covers is what a folder going to a trash takes with it, which the record
	// forgets with it.
	Covers []string
}

// Plan works out what bringing both sides into agreement takes, from what each
// holds now and what both held when they last agreed. A path untouched names
// is left as it is on both sides and in the record.
func Plan(base map[string]Base, local map[string]Local, remote map[string]Item, untouched func(string) bool) []Action {
	base, local, remote = clone(base), clone(local), clone(remote)
	keep := func(p string) bool { return untouched == nil || !untouched(p) }
	filter(base, keep)
	filter(local, keep)
	filter(remote, keep)

	var actions []Action
	actions = append(actions, remoteMoves(base, local, remote)...)
	actions = append(actions, localMoves(base, local, remote)...)

	paths := union(keys(base), keys(local), keys(remote))
	byPath := map[string]*Action{}
	for _, p := range paths {
		b, hasB := base[p]
		l, hasL := local[p]
		r, hasR := remote[p]
		if a, ok := decide(p, b, hasB, l, hasL, r, hasR); ok {
			a.Local, a.Remote, a.Base, a.HasBase = l, r, b, hasB
			byPath[p] = &a
		}
	}
	collapse(paths, byPath)
	for _, p := range paths {
		if a, ok := byPath[p]; ok {
			actions = append(actions, *a)
		}
	}
	return actions
}

func clone[T any](m map[string]T) map[string]T {
	out := make(map[string]T, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func filter[T any](m map[string]T, keep func(string) bool) {
	for k := range m {
		if !keep(k) {
			delete(m, k)
		}
	}
}

func keys[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func union(lists ...[]string) []string {
	seen := map[string]bool{}
	for _, list := range lists {
		for _, k := range list {
			seen[k] = true
		}
	}
	out := keys(seen)
	sort.Strings(out)
	return out
}

func byDepth(m map[string]Base) []string {
	out := keys(m)
	sort.Slice(out, func(i, j int) bool {
		di, dj := strings.Count(out[i], "/"), strings.Count(out[j], "/")
		if di != dj {
			return di < dj
		}
		return out[i] < out[j]
	})
	return out
}

// rekey moves what a map holds at from, and everything below it, to to.
func rekey[T any](m map[string]T, from, to string) {
	for k, v := range m {
		if k == from || strings.HasPrefix(k, from+"/") {
			delete(m, k)
			m[to+k[len(from):]] = v
		}
	}
}

// remoteMoves are items Drive holds under the link they were agreed with, at
// another path: moved or renamed there, and moved or renamed here to match.
func remoteMoves(base map[string]Base, local map[string]Local, remote map[string]Item) []Action {
	at := map[string]string{}
	for p, r := range remote {
		if r.Link != "" {
			at[r.Link] = p
		}
	}
	ids := localIDs(local)
	var out []Action
	for _, p := range byDepth(base) {
		b, still := base[p]
		if !still || b.Link == "" {
			continue
		}
		q, ok := at[b.Link]
		if !ok || q == p {
			continue
		}
		from := p
		if l, here := local[p]; !here || l.Dir != b.Dir || (b.FileID != "" && l.FileID != "" && l.FileID != b.FileID) {
			moved, found := ids[b.FileID]
			if b.FileID == "" || !found || !unchanged(local[moved], b) {
				rekey(base, p, q)
				continue
			}
			from = moved
		}
		if _, taken := local[q]; taken && from != q {
			continue
		}
		rekey(base, p, q)
		if from != q {
			rekey(local, from, q)
			out = append(out, Action{Kind: MoveLocal, From: from, Path: q, Dir: b.Dir, Base: base[q], HasBase: true})
		}
	}
	return out
}

// unchanged reports whether a file found under the identity a base recorded is
// still that file: a file system hands a freed identity to the next new file,
// and a moved file keeps its size and time.
func unchanged(l Local, b Base) bool {
	return l.Dir == b.Dir && (b.Dir || (l.Size == b.Size && l.Mtime == b.Mtime))
}

func localIDs(local map[string]Local) map[string]string {
	ids := map[string]string{}
	twice := map[string]bool{}
	for p, l := range local {
		if l.FileID == "" {
			continue
		}
		if _, seen := ids[l.FileID]; seen {
			twice[l.FileID] = true
		}
		ids[l.FileID] = p
	}
	for id := range twice {
		delete(ids, id)
	}
	return ids
}

// localMoves are items this computer holds at a new path: told by the file
// system's own identity where it has one, and by size and time where it has
// none. Drive is moved to match.
func localMoves(base map[string]Base, local map[string]Local, remote map[string]Item) []Action {
	ids := localIDs(local)
	bySize := map[[2]int64][]string{}
	for p, l := range local {
		if _, agreed := base[p]; !agreed && !l.Dir && l.FileID == "" {
			key := [2]int64{l.Size, l.Mtime}
			bySize[key] = append(bySize[key], p)
		}
	}
	var out []Action
	for _, p := range byDepth(base) {
		b, still := base[p]
		if !still {
			continue
		}
		if l, here := local[p]; here && l.Dir == b.Dir && (b.FileID == "" || l.FileID == "" || l.FileID == b.FileID) {
			continue
		}
		q := ""
		if b.FileID != "" {
			if moved, found := ids[b.FileID]; found && unchanged(local[moved], b) {
				q = moved
			}
		} else if !b.Dir {
			if candidates := bySize[[2]int64{b.Size, b.Mtime}]; len(candidates) == 1 {
				q = candidates[0]
			}
		}
		if q == "" || q == p {
			continue
		}
		if _, agreed := base[q]; agreed {
			continue
		}
		if l := local[q]; l.Dir != b.Dir {
			continue
		}
		r, there := remote[p]
		if !there || r.Link != b.Link {
			continue
		}
		if _, taken := remote[q]; taken {
			continue
		}
		rekey(base, p, q)
		rekey(remote, p, q)
		out = append(out, Action{Kind: MoveRemote, From: p, Path: q, Dir: b.Dir, Base: base[q], HasBase: true, Remote: remote[q]})
	}
	return out
}

func decide(p string, b Base, hasB bool, l Local, hasL bool, r Item, hasR bool) (Action, bool) {
	if hasL && hasR && l.Dir != r.Dir {
		return Action{Kind: Clash, Path: p, Dir: l.Dir}, true
	}
	if !hasB {
		switch {
		case hasL && hasR && l.Dir:
			return Action{Kind: Adopt, Path: p, Dir: true}, true
		case hasL && hasR:
			return Action{Kind: Compare, Path: p}, true
		case hasL && l.Dir:
			return Action{Kind: MkdirRemote, Path: p, Dir: true}, true
		case hasL:
			return Action{Kind: Upload, Path: p}, true
		case hasR && r.Dir:
			return Action{Kind: MkdirLocal, Path: p, Dir: true}, true
		case hasR:
			return Action{Kind: Download, Path: p}, true
		}
		return Action{}, false
	}
	localChanged := hasL && (l.Dir != b.Dir || (!l.Dir && (l.Size != b.Size || l.Mtime != b.Mtime)))
	remoteChanged := hasR && (r.Dir != b.Dir || (!r.Dir && r.Revision != b.Revision))
	switch {
	case hasL && hasR:
		switch {
		case l.Dir:
			if r.Link != b.Link {
				return Action{Kind: Adopt, Path: p, Dir: true}, true
			}
			return Action{}, false
		case localChanged && remoteChanged:
			return Action{Kind: Compare, Path: p}, true
		case localChanged:
			return Action{Kind: Upload, Path: p}, true
		case remoteChanged || r.Link != b.Link:
			return Action{Kind: Download, Path: p}, true
		}
		return Action{}, false
	case hasL:
		if localChanged {
			if l.Dir {
				return Action{Kind: MkdirRemote, Path: p, Dir: true}, true
			}
			return Action{Kind: Upload, Path: p}, true
		}
		return Action{Kind: TrashLocal, Path: p, Dir: l.Dir}, true
	case hasR:
		if remoteChanged {
			if r.Dir {
				return Action{Kind: MkdirLocal, Path: p, Dir: true}, true
			}
			return Action{Kind: Download, Path: p}, true
		}
		return Action{Kind: TrashRemote, Path: p, Dir: r.Dir}, true
	}
	return Action{Kind: Forget, Path: p, Dir: b.Dir}, true
}

// collapse sends a folder to a trash as one item when everything in it is going
// there too, and keeps a folder whose contents the other side still needs,
// making it again where it was deleted.
func collapse(paths []string, byPath map[string]*Action) {
	for _, p := range paths {
		a, ok := byPath[p]
		if !ok || !a.Dir || (a.Kind != TrashRemote && a.Kind != TrashLocal) {
			continue
		}
		below := descendants(paths, p)
		all := true
		for _, q := range below {
			if d, ok := byPath[q]; ok && d.Kind != a.Kind && d.Kind != Forget {
				all = false
				break
			}
		}
		if !all {
			if a.Kind == TrashRemote {
				a.Kind = MkdirLocal
			} else {
				a.Kind = MkdirRemote
			}
			continue
		}
		for _, q := range below {
			if _, ok := byPath[q]; ok {
				a.Covers = append(a.Covers, q)
				delete(byPath, q)
			}
		}
	}
}

func descendants(sorted []string, p string) []string {
	prefix := p + "/"
	start := sort.SearchStrings(sorted, prefix)
	end := start
	for end < len(sorted) && strings.HasPrefix(sorted[end], prefix) {
		end++
	}
	return sorted[start:end]
}

// Order is the order a plan is carried out in: names freed first, then moves
// and new folders from the top down, transfers once every folder is there, and
// what goes to a trash last.
func Order(actions []Action) []Action {
	rank := map[Kind]int{
		Clash: 0, MoveRemote: 1, MoveLocal: 1, MkdirRemote: 2, MkdirLocal: 2, Adopt: 3,
		Upload: 4, Download: 4, Compare: 4, TrashRemote: 5, TrashLocal: 5, Forget: 6,
	}
	out := slices.Clone(actions)
	slices.SortStableFunc(out, func(a, b Action) int {
		if d := rank[a.Kind] - rank[b.Kind]; d != 0 {
			return d
		}
		if a.Kind == MkdirRemote || a.Kind == MkdirLocal || a.Kind == MoveRemote || a.Kind == MoveLocal {
			return strings.Count(a.Path, "/") - strings.Count(b.Path, "/")
		}
		return 0
	})
	return out
}

// Parent is the folder a path is in, or "" for the top of the sync.
func Parent(p string) string {
	dir := path.Dir(p)
	if dir == "." {
		return ""
	}
	return dir
}
