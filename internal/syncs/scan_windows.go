//go:build windows

package syncs

import "io/fs"

// fileID is empty on Windows, where reading it costs opening every file; moves
// there are told by size and time instead.
func fileID(fs.FileInfo) string { return "" }

// Mounted is false on Windows, where a missing disk takes its drive letter, and
// so the folder, with it.
func Mounted(string) bool { return false }
