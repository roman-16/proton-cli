//go:build windows

package localwatch

import (
	"fmt"
	"sync/atomic"

	"golang.org/x/sys/windows"
)

const filter = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME |
	windows.FILE_NOTIFY_CHANGE_SIZE | windows.FILE_NOTIFY_CHANGE_LAST_WRITE | windows.FILE_NOTIFY_CHANGE_ATTRIBUTES

// Start watches root, and calls changed whenever something under it changes.
// Windows watches a whole tree at once, so skip has nothing to leave out.
func Start(root string, _ func(rel string) bool, changed func()) (*Watcher, error) {
	path, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(path, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return nil, fmt.Errorf("watch %s: %w", root, err)
	}
	var stopped atomic.Bool
	w := &Watcher{failed: make(chan error, 1), stop: func() {
		stopped.Store(true)
		_ = windows.CancelIoEx(h, nil)
	}}
	go func() {
		defer func() { _ = windows.CloseHandle(h) }()
		buf := make([]byte, 64*1024)
		for {
			var n uint32
			err := windows.ReadDirectoryChanges(h, &buf[0], uint32(len(buf)), true, filter, &n, nil, 0)
			if stopped.Load() {
				return
			}
			if err != nil {
				w.failed <- fmt.Errorf("watch %s: %w", root, err)
				return
			}
			changed()
		}
	}()
	return w, nil
}
