//go:build !windows

package syncs

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

func fileID(info fs.FileInfo) string {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return strconv.FormatUint(uint64(st.Dev), 16) + ":" + strconv.FormatUint(uint64(st.Ino), 16) //nolint:unconvert // narrower on some systems
}

// Mounted reports whether a folder is where a disk is mounted, which is what
// tells a disk that is not mounted any more from a folder somebody emptied.
func Mounted(path string) bool {
	self, err := os.Stat(path)
	if err != nil {
		return false
	}
	parent, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return false
	}
	a, okA := self.Sys().(*syscall.Stat_t)
	b, okB := parent.Sys().(*syscall.Stat_t)
	return okA && okB && a.Dev != b.Dev
}
