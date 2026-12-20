//go:build windows

package localfile

// settle has nothing to do on Windows, where a file's permissions are the
// folder's rather than its own.
func settle(string, string) error { return nil }
