package syncs

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
)

type world struct {
	base   map[string]Base
	local  map[string]Local
	remote map[string]Item
}

func agreed(paths ...string) world {
	w := world{base: map[string]Base{}, local: map[string]Local{}, remote: map[string]Item{}}
	for i, p := range paths {
		dir := strings.HasSuffix(p, "/")
		p = strings.TrimSuffix(p, "/")
		id := fmt.Sprintf("i%d", i)
		link := fmt.Sprintf("L%d", i)
		w.base[p] = Base{Path: p, Dir: dir, Link: link, Revision: "r1", Size: 10, Mtime: 100, FileID: id}
		w.local[p] = Local{Dir: dir, Size: 10, Mtime: 100, FileID: id}
		w.remote[p] = Item{Dir: dir, Link: link, Revision: "r1", Size: 10}
	}
	return w
}

func (w world) plan(untouched ...string) []string {
	var skip func(string) bool
	if len(untouched) > 0 {
		skip = func(p string) bool { return slices.Contains(untouched, p) }
	}
	var out []string
	for _, a := range Plan(w.base, w.local, w.remote, skip) {
		s := string(a.Kind) + " " + a.Path
		if a.From != "" {
			s = string(a.Kind) + " " + a.From + " > " + a.Path
		}
		if len(a.Covers) > 0 {
			s += " +" + fmt.Sprint(len(a.Covers))
		}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func expect(t *testing.T, name string, got []string, want ...string) {
	t.Helper()
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got  %q\n want %q", name, got, want)
	}
}

func TestNothingToDo(t *testing.T) {
	w := agreed("a.txt", "docs/", "docs/b.txt")
	expect(t, "agreed", w.plan())
}

func TestNewChangedAndDeletedFiles(t *testing.T) {
	w := agreed("same", "edited-here", "edited-there", "gone-here", "gone-there", "gone-both")
	w.local["new-here"] = Local{Size: 1, Mtime: 5, FileID: "x"}
	w.remote["new-there"] = Item{Link: "N", Revision: "r1", Size: 2}
	w.local["edited-here"] = Local{Size: 11, Mtime: 200, FileID: w.base["edited-here"].FileID}
	w.remote["edited-there"] = Item{Link: w.base["edited-there"].Link, Revision: "r2", Size: 3}
	delete(w.local, "gone-here")
	delete(w.remote, "gone-there")
	delete(w.local, "gone-both")
	delete(w.remote, "gone-both")
	expect(t, "each kind", w.plan(),
		"upload new-here", "download new-there", "upload edited-here", "download edited-there",
		"trash_remote gone-here", "trash_local gone-there", "forget gone-both")
}

func TestChangedOnBothSidesIsCompared(t *testing.T) {
	w := agreed("song.py")
	w.local["song.py"] = Local{Size: 20, Mtime: 300, FileID: w.base["song.py"].FileID}
	w.remote["song.py"] = Item{Link: w.base["song.py"].Link, Revision: "r2", Size: 30}
	expect(t, "both edited", w.plan(), "compare song.py")
}

func TestAnEditBeatsADeletion(t *testing.T) {
	w := agreed("kept-here", "kept-there")
	w.local["kept-here"] = Local{Size: 20, Mtime: 300, FileID: w.base["kept-here"].FileID}
	delete(w.remote, "kept-here")
	delete(w.local, "kept-there")
	w.remote["kept-there"] = Item{Link: w.base["kept-there"].Link, Revision: "r2", Size: 30}
	expect(t, "edit against delete", w.plan(), "upload kept-here", "download kept-there")
}

func TestFirstSyncMerges(t *testing.T) {
	w := world{base: map[string]Base{}, local: map[string]Local{
		"both":      {Size: 5, Mtime: 1, FileID: "a"},
		"here-only": {Size: 5, Mtime: 1, FileID: "b"},
		"shared":    {Dir: true, FileID: "c"},
	}, remote: map[string]Item{
		"both":       {Link: "A", Revision: "r", Size: 5},
		"there-only": {Link: "B", Revision: "r", Size: 5},
		"shared":     {Dir: true, Link: "C"},
		"there-dir":  {Dir: true, Link: "D"},
	}}
	expect(t, "merge", w.plan(),
		"compare both", "upload here-only", "download there-only", "adopt shared", "mkdir_local there-dir")
}

func TestMovedInDriveIsMovedHere(t *testing.T) {
	w := agreed("old/", "old/a.txt", "old/b.txt", "loose.txt")
	for _, p := range []string{"old", "old/a.txt", "old/b.txt"} {
		r := w.remote[p]
		delete(w.remote, p)
		w.remote["new"+strings.TrimPrefix(p, "old")] = r
	}
	r := w.remote["loose.txt"]
	delete(w.remote, "loose.txt")
	w.remote["new/loose.txt"] = r
	expect(t, "folder and file moved there", w.plan(), "move_local old > new", "move_local loose.txt > new/loose.txt")
}

func TestMovedHereIsMovedInDrive(t *testing.T) {
	w := agreed("old/", "old/a.txt", "x.txt")
	for _, p := range []string{"old", "old/a.txt"} {
		l := w.local[p]
		delete(w.local, p)
		w.local["new"+strings.TrimPrefix(p, "old")] = l
	}
	l := w.local["x.txt"]
	delete(w.local, "x.txt")
	w.local["renamed.txt"] = l
	expect(t, "moved here", w.plan(), "move_remote old > new", "move_remote x.txt > renamed.txt")
}

func TestMovedHereWithoutFileIDsIsToldBySizeAndTime(t *testing.T) {
	w := agreed("x.txt")
	b := w.base["x.txt"]
	b.FileID = ""
	w.base["x.txt"] = b
	delete(w.local, "x.txt")
	w.local["y.txt"] = Local{Size: b.Size, Mtime: b.Mtime}
	expect(t, "moved on Windows", w.plan(), "move_remote x.txt > y.txt")
}

func TestEditedHereAndRenamedThere(t *testing.T) {
	w := agreed("a.txt")
	w.local["a.txt"] = Local{Size: 99, Mtime: 999, FileID: w.base["a.txt"].FileID}
	r := w.remote["a.txt"]
	delete(w.remote, "a.txt")
	w.remote["b.txt"] = r
	expect(t, "edit follows the rename", w.plan(), "move_local a.txt > b.txt", "upload b.txt")
}

func TestDeletedHereAndMovedThereIsTrashed(t *testing.T) {
	w := agreed("a.txt")
	delete(w.local, "a.txt")
	r := w.remote["a.txt"]
	delete(w.remote, "a.txt")
	w.remote["sub/a.txt"] = r
	w.remote["sub"] = Item{Dir: true, Link: "S"}
	expect(t, "deleted while moved", w.plan(), "trash_remote sub/a.txt", "mkdir_local sub")
}

func TestAFolderGoesToTheTrashWhole(t *testing.T) {
	w := agreed("drums/", "drums/kick.wav", "drums/deep/", "drums/deep/snare.wav", "keep.txt")
	for _, p := range []string{"drums", "drums/kick.wav", "drums/deep", "drums/deep/snare.wav"} {
		delete(w.local, p)
	}
	expect(t, "folder deleted here", w.plan(), "trash_remote drums +3")
}

func TestAFolderStaysWhenTheOtherSideAddedToIt(t *testing.T) {
	w := agreed("drums/", "drums/kick.wav")
	delete(w.remote, "drums")
	delete(w.remote, "drums/kick.wav")
	w.local["drums/new.wav"] = Local{Size: 1, Mtime: 1, FileID: "n"}
	expect(t, "folder deleted there, file added here", w.plan(),
		"mkdir_remote drums", "trash_local drums/kick.wav", "upload drums/new.wav")
}

func TestAFileAgainstAFolderClashes(t *testing.T) {
	w := world{
		base: map[string]Base{}, local: map[string]Local{"x": {Size: 1, Mtime: 1}},
		remote: map[string]Item{"x": {Dir: true, Link: "X"}, "x/in.txt": {Link: "I", Revision: "r"}},
	}
	expect(t, "clash", w.plan(), "clash x", "download x/in.txt")
}

func TestUntouchedPathsAreLeftAlone(t *testing.T) {
	w := agreed("excluded.tmp", "kept.txt")
	delete(w.local, "excluded.tmp")
	w.local["new.tmp"] = Local{Size: 1, Mtime: 1}
	expect(t, "excluded", w.plan("excluded.tmp", "new.tmp"))
}

func TestOrderPutsFoldersBeforeTheirContentsAndTrashLast(t *testing.T) {
	ordered := Order([]Action{
		{Kind: TrashLocal, Path: "z"},
		{Kind: Upload, Path: "a/b/c"},
		{Kind: MkdirRemote, Path: "a/b"},
		{Kind: MkdirRemote, Path: "a"},
		{Kind: Clash, Path: "q"},
		{Kind: MoveLocal, Path: "m"},
	})
	var kinds []string
	for _, a := range ordered {
		kinds = append(kinds, string(a.Kind)+" "+a.Path)
	}
	want := []string{"clash q", "move_local m", "mkdir_remote a", "mkdir_remote a/b", "upload a/b/c", "trash_local z"}
	if !slices.Equal(kinds, want) {
		t.Errorf("order %q, want %q", kinds, want)
	}
}

func TestAFreedFileIDHandedToAnotherFileIsNoMove(t *testing.T) {
	w := agreed("old.txt")
	id := w.base["old.txt"].FileID
	delete(w.local, "old.txt")
	w.local["unrelated.txt"] = Local{Size: 5, Mtime: 999, FileID: id}
	expect(t, "reused identity", w.plan(), "trash_remote old.txt", "upload unrelated.txt")
}
