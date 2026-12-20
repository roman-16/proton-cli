//go:build !windows

package localfile

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"sync"
)

// settle gives a file about to replace path the permissions it should have
// there: the ones the file it replaces had, or what a new file in that folder
// gets, rather than the private ones it was written under.
func settle(tmp, path string) error {
	if fi, err := os.Stat(path); err == nil {
		return os.Chmod(tmp, fi.Mode().Perm())
	}
	return os.Chmod(tmp, fresh(filepath.Dir(path)))
}

var (
	freshOnce sync.Once
	freshMode os.FileMode = 0o644
)

// fresh is what the umask makes of a new file, which only creating one says:
// asking the umask means setting it, and that changes it for every goroutine.
func fresh(dir string) os.FileMode {
	freshOnce.Do(func() {
		var b [8]byte
		_, _ = rand.Read(b[:])
		probe := filepath.Join(dir, ".proton-cli  probe "+hex.EncodeToString(b[:]))
		f, err := os.OpenFile(probe, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
		if err != nil {
			return
		}
		fi, err := f.Stat()
		_ = f.Close()
		_ = os.Remove(probe)
		if err == nil {
			freshMode = fi.Mode().Perm()
		}
	})
	return freshMode
}
