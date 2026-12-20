// Package localwatch says when something under a folder changes, using what the
// operating system reports rather than reading the folder again and again.
package localwatch

import (
	"context"
	"errors"
)

// ErrUnsupported is a system this package has no way to watch on.
var ErrUnsupported = errors.New("folder changes cannot be watched on this system")

// Watcher reports changes under one folder from the moment Start returns.
type Watcher struct {
	failed chan error
	stop   func()
}

// Wait holds until ctx ends, then stops watching, or until watching fails.
func (w *Watcher) Wait(ctx context.Context) error {
	defer w.stop()
	select {
	case <-ctx.Done():
		return nil
	case err := <-w.failed:
		return err
	}
}
