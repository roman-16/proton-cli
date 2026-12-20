package drive

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/roman-16/proton-cli/internal/syncs"
)

func TestAWatchWithNothingSyncedYetWaitsForTheFirstSync(t *testing.T) {
	store := syncs.Open(filepath.Join(t.TempDir(), "sync", "default"))
	ctx, cancel := context.WithCancel(context.Background())
	defer time.AfterFunc(300*time.Millisecond, cancel).Stop()
	if err := (&Service{}).KeepSyncs(ctx, store, func(syncs.Change) error { return nil }); err != nil {
		t.Errorf("a watch on a profile that never synced answered %v", err)
	}
}
