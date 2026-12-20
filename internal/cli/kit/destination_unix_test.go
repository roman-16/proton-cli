//go:build !windows

package kit

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// A file written over keeps the permissions it had, whoever wrote it before.
func TestAForcedWriteKeepsThePermissionsOfWhatItReplaces(t *testing.T) {
	for _, c := range []struct {
		name string
		dest func(dir, path string) *Destination
	}{
		{"a named path", func(_, path string) *Destination { return &Destination{dest: path, force: true} }},
		{"a directory", func(dir, _ string) *Destination { return &Destination{destDir: dir, force: true} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "secrets.json")
			write(t, path, "old")
			if err := os.Chmod(path, 0o640); err != nil {
				t.Fatal(err)
			}

			if _, err := c.dest(dir, path).Write(nil, "secrets.json", []byte("new")); err != nil {
				t.Fatal(err)
			}

			fi, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if fi.Mode().Perm() != 0o640 {
				t.Errorf("the replaced file is %v, want -rw-r-----", fi.Mode().Perm())
			}
			if got := read(t, path); got != "new" {
				t.Errorf("wrote %q", got)
			}
		})
	}
}

// Between checking a destination and writing to it, anyone who may write to the
// directory can put a link there. Publishing by rename is what makes the file
// that was checked the file that is written: the link is replaced, and whatever
// it pointed at is left alone.
func TestAForcedWriteReplacesALinkRatherThanFollowingIt(t *testing.T) {
	dir := t.TempDir()
	elsewhere := filepath.Join(dir, "elsewhere")
	write(t, elsewhere, "untouched")
	path := filepath.Join(dir, "export.json")
	if err := os.Symlink(elsewhere, path); err != nil {
		t.Fatal(err)
	}

	d := &Destination{dest: path, force: true}
	if _, err := d.Write(nil, "ignored", []byte("new")); err != nil {
		t.Fatal(err)
	}

	if got := read(t, elsewhere); got != "untouched" {
		t.Errorf("followed the link and wrote %q through it", got)
	}
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		t.Error("the destination is still a link")
	}
	if got := read(t, path); got != "new" {
		t.Errorf("wrote %q", got)
	}
}

// A new file gets the permissions any new file in that folder gets.
func TestAStreamedWriteGetsTheFoldersUsualPermissions(t *testing.T) {
	dir := t.TempDir()
	d := &Destination{destDir: dir}

	path, err := d.Stream(nil, "photo.jpg", func(w io.Writer) error {
		_, err := io.WriteString(w, "bytes")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	usual := filepath.Join(dir, "usual")
	f, err := os.OpenFile(usual, os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	want, err := os.Lstat(usual)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != want.Mode().Perm() {
		t.Errorf("the download is %v, a new file here is %v", fi.Mode().Perm(), want.Mode().Perm())
	}
}
