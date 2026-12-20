//go:build linux

package localwatch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatchSeesChangesDeepDownAndInNewFolders(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "skipped"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changes := make(chan struct{}, 64)
	w, err := Start(root, func(rel string) bool { return rel == "skipped" }, func() { changes <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- w.Wait(ctx) }()

	expect := func(what string, act func()) {
		t.Helper()
		for len(changes) > 0 {
			<-changes
		}
		act()
		select {
		case <-changes:
		case <-time.After(2 * time.Second):
			t.Fatalf("%s went unnoticed", what)
		}
	}
	expect("a deep write", func() { _ = os.WriteFile(filepath.Join(root, "a", "b", "f"), []byte("x"), 0o644) })
	expect("a new folder", func() { _ = os.Mkdir(filepath.Join(root, "new"), 0o755) })
	time.Sleep(50 * time.Millisecond)
	expect("a write in the new folder", func() { _ = os.WriteFile(filepath.Join(root, "new", "g"), []byte("x"), 0o644) })

	quiet := func() {
		for {
			select {
			case <-changes:
			case <-time.After(200 * time.Millisecond):
				return
			}
		}
	}
	quiet()
	_ = os.WriteFile(filepath.Join(root, "skipped", "h"), []byte("x"), 0o644)
	select {
	case <-changes:
		t.Error("a write in a skipped folder was reported")
	case <-time.After(200 * time.Millisecond):
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
