package syncs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Local is one file or folder as it is on this computer now.
type Local struct {
	Dir    bool
	Size   int64
	Mtime  int64
	FileID string
}

// Skip is something a sync leaves alone, and why.
type Skip struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// The reasons a sync leaves something alone.
const (
	SkipSymlink     = "symlink"
	SkipSpecial     = "special_file"
	SkipUnreadable  = "unreadable"
	SkipUnwritable  = "unwritable"
	SkipNameInvalid = "name_not_allowed"
	SkipNameClash   = "name_clash"
	SkipDocument    = "proton_doc"
	SkipNoTrash     = "no_trash"
	SkipRefused     = "refused"
)

// ErrFolderMissing is a synced folder that is not there.
var ErrFolderMissing = errors.New("the folder is missing")

// Leave reports whether a path, relative and slash-separated, is none of this
// sync's business: excluded, another sync's, or a file proton is writing.
type Leave func(rel string, dir bool) bool

// Scanned is what a folder holds now: what a sync looks after, what it leaves
// alone, and what an earlier run left half written.
type Scanned struct {
	Items     map[string]Local
	Skipped   []Skip
	Leftovers []string
}

// Scan reads what the folder holds now, from the file system's own records and
// never from the files' contents.
func Scan(root string, leave Leave) (Scanned, error) {
	fi, err := os.Stat(root)
	if errors.Is(err, os.ErrNotExist) {
		return Scanned{}, ErrFolderMissing
	}
	if err != nil {
		return Scanned{}, err
	}
	if !fi.IsDir() {
		return Scanned{}, ErrFolderMissing
	}
	out := map[string]Local{}
	var skipped []Skip
	var leftovers []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if path == root {
			return err
		}
		rel := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))
		if err != nil {
			skipped = append(skipped, Skip{Path: rel, Reason: SkipUnreadable})
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if Temporary(d.Name()) {
			if d.Type().IsRegular() {
				leftovers = append(leftovers, rel)
			}
			return nil
		}
		isDir := d.IsDir()
		if leave != nil && leave(rel, isDir) {
			if isDir {
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			skipped = append(skipped, Skip{Path: rel, Reason: SkipSymlink})
			return nil
		case !isDir && !d.Type().IsRegular():
			skipped = append(skipped, Skip{Path: rel, Reason: SkipSpecial})
			return nil
		}
		info, err := d.Info()
		if err != nil {
			skipped = append(skipped, Skip{Path: rel, Reason: SkipUnreadable})
			return nil
		}
		entry := Local{Dir: isDir, FileID: fileID(info)}
		if !isDir {
			entry.Size, entry.Mtime = info.Size(), info.ModTime().UnixNano()
		}
		out[rel] = entry
		return nil
	})
	return Scanned{Items: out, Skipped: skipped, Leftovers: leftovers}, err
}

// Temporary reports whether a name is one of the files proton writes before
// renaming them into place.
func Temporary(name string) bool { return strings.HasPrefix(name, ".proton-cli  ") }

// Stat reads one file the way Scan reads every file.
func Stat(path string) (Local, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return Local{}, err
	}
	entry := Local{Dir: info.IsDir(), FileID: fileID(info)}
	if !entry.Dir {
		entry.Size, entry.Mtime = info.Size(), info.ModTime().UnixNano()
	}
	return entry, nil
}
