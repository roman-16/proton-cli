//go:build !darwin && !windows

package localtrash

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func Trash(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err != nil {
		return err
	}
	home, err := homeTrash()
	if err != nil {
		return err
	}
	if sameDevice(abs, home) {
		return into(home, abs, abs)
	}
	top := topDir(abs)
	dir, err := topTrash(top)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(top, abs)
	if err != nil {
		return err
	}
	return into(dir, abs, rel)
}

func homeTrash() (string, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		data = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(data, "Trash"), nil
}

func device(path string) (uint64, bool) {
	for {
		fi, err := os.Lstat(path)
		if err == nil {
			st, ok := fi.Sys().(*syscall.Stat_t)
			if !ok {
				return 0, false
			}
			return uint64(st.Dev), true //nolint:unconvert // Dev is narrower than 64 bits on some systems
		}
		parent := filepath.Dir(path)
		if parent == path {
			return 0, false
		}
		path = parent
	}
}

func sameDevice(a, b string) bool {
	da, okA := device(a)
	db, okB := device(b)
	return okA && okB && da == db
}

func topDir(path string) string {
	dev, _ := device(path)
	dir := filepath.Dir(path)
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		if d, ok := device(parent); !ok || d != dev {
			return dir
		}
		dir = parent
	}
}

func topTrash(top string) (string, error) {
	uid := strconv.Itoa(os.Getuid())
	shared := filepath.Join(top, ".Trash")
	if fi, err := os.Lstat(shared); err == nil && fi.IsDir() && fi.Mode()&os.ModeSticky != 0 {
		dir := filepath.Join(shared, uid)
		if err := os.MkdirAll(dir, 0o700); err == nil {
			return dir, nil
		}
	}
	own := filepath.Join(top, ".Trash-"+uid)
	if fi, err := os.Lstat(own); err == nil {
		if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return "", ErrUnavailable
		}
		return own, nil
	}
	if err := os.Mkdir(own, 0o700); err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return own, nil
}

func into(trash, abs, recorded string) error {
	files, info := filepath.Join(trash, "files"), filepath.Join(trash, "info")
	for _, dir := range []string{files, info} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
	}
	base := filepath.Base(abs)
	for n := 1; n < 1000; n++ {
		name := base
		if n > 1 {
			name = base + "." + strconv.Itoa(n)
		}
		infoPath := filepath.Join(info, name+".trashinfo")
		f, err := os.OpenFile(infoPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		_, werr := fmt.Fprintf(f, "[Trash Info]\nPath=%s\nDeletionDate=%s\n",
			escape(recorded), time.Now().Format("2006-01-02T15:04:05"))
		cerr := f.Close()
		if err := errors.Join(werr, cerr); err != nil {
			_ = os.Remove(infoPath)
			return err
		}
		if err := os.Rename(abs, filepath.Join(files, name)); err != nil {
			_ = os.Remove(infoPath)
			if errors.Is(err, syscall.EXDEV) {
				return ErrUnavailable
			}
			return err
		}
		return nil
	}
	return fmt.Errorf("%w: every name for %s is taken in the trash", ErrUnavailable, base)
}

func escape(path string) string {
	parts := strings.Split(filepath.ToSlash(path), "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
