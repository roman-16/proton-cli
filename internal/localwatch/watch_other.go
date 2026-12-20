//go:build !linux && !windows && !darwin

package localwatch

// Start has nothing to watch with here; the caller reads the folder on a timer
// instead.
func Start(string, func(string) bool, func()) (*Watcher, error) {
	return nil, ErrUnsupported
}
