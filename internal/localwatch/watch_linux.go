//go:build linux

package localwatch

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

const mask = unix.IN_CREATE | unix.IN_DELETE | unix.IN_MODIFY | unix.IN_MOVED_FROM | unix.IN_MOVED_TO |
	unix.IN_CLOSE_WRITE | unix.IN_ATTRIB | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_ONLYDIR

// Start watches root, and calls changed whenever something under it changes.
// skip names the folders, relative to root, not worth watching.
func Start(root string, skip func(rel string) bool, changed func()) (*Watcher, error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, fmt.Errorf("watch %s: %w", root, err)
	}
	file := os.NewFile(uintptr(fd), "inotify")
	in := &inotify{fd: fd, root: root, skip: skip, dirs: map[int32]string{}}
	if err := in.addTree(root); err != nil {
		_ = file.Close()
		return nil, err
	}
	w := &Watcher{failed: make(chan error, 1), stop: func() { _ = file.Close() }}
	go func() {
		buf := make([]byte, 64*1024)
		for {
			n, err := file.Read(buf)
			if err != nil {
				if !errors.Is(err, os.ErrClosed) {
					w.failed <- fmt.Errorf("watch %s: %w", root, err)
				}
				return
			}
			if in.read(buf[:n]) {
				changed()
			}
		}
	}()
	return w, nil
}

type inotify struct {
	fd   int
	root string
	skip func(string) bool
	mu   sync.Mutex
	dirs map[int32]string
}

func (in *inotify) addTree(top string) error {
	return filepath.WalkDir(top, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == top {
				return err
			}
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(in.root, path)
		if rel != "." && in.skip != nil && in.skip(filepath.ToSlash(rel)) {
			return filepath.SkipDir
		}
		wd, err := unix.InotifyAddWatch(in.fd, path, mask)
		if err != nil {
			if errors.Is(err, unix.ENOSPC) {
				return fmt.Errorf("watch %s: the system allows no more folders to be watched: %w", in.root, err)
			}
			return nil
		}
		in.mu.Lock()
		in.dirs[int32(wd)] = path //nolint:gosec // inotify descriptors fit in 32 bits
		in.mu.Unlock()
		return nil
	})
}

func (in *inotify) read(buf []byte) bool {
	seen := false
	for offset := 0; offset+unix.SizeofInotifyEvent <= len(buf); {
		event := (*unix.InotifyEvent)(unsafe.Pointer(&buf[offset]))
		nameStart := offset + unix.SizeofInotifyEvent
		nameEnd := nameStart + int(event.Len)
		if nameEnd > len(buf) {
			return true
		}
		name := string(trimNull(buf[nameStart:nameEnd]))
		offset = nameEnd
		switch {
		case event.Mask&unix.IN_Q_OVERFLOW != 0:
			seen = true
		case event.Mask&unix.IN_IGNORED != 0:
			in.mu.Lock()
			delete(in.dirs, event.Wd)
			in.mu.Unlock()
		default:
			seen = true
			in.mu.Lock()
			dir := in.dirs[event.Wd]
			in.mu.Unlock()
			if dir != "" && name != "" && event.Mask&unix.IN_ISDIR != 0 &&
				event.Mask&(unix.IN_CREATE|unix.IN_MOVED_TO) != 0 {
				_ = in.addTree(filepath.Join(dir, name))
			}
		}
	}
	return seen
}

func trimNull(b []byte) []byte {
	for i, c := range b {
		if c == 0 {
			return b[:i]
		}
	}
	return b
}
