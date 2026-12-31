package live

import (
	"fmt"
	"testing"
	"time"
)

func TestPassTrashOfAHiddenVault(t *testing.T) {
	lane(t)
	name := testID() + "-hidden-trash"
	sid := createVault(t, name)
	cleanupRun(t, fmt.Sprintf("Delete vault: proton pass vaults delete -- %s", sid),
		"pass", "vaults", "delete", "--", sid)
	item := testID() + "-trashed-in-hidden"
	ref := createItem(t, "--type", "note", "--name", item, "--vault", sid)
	runOK(t, "pass", "items", "trash", "--", ref)

	runOK(t, "pass", "vaults", "hide", "--", sid)
	cleanupRun(t, fmt.Sprintf("Unhide vault: proton pass vaults unhide -- %s", sid),
		"pass", "vaults", "unhide", "--", sid)
	if !waitFor(30*time.Second, time.Second, func() bool { return vaultHidden(t, sid) }) {
		t.Fatalf("vaults list never showed %s as hidden", name)
	}

	if itemListed(t, item, "pass", "trash", "list", "--limit", "0") {
		t.Error("trash list shows what a hidden vault holds in its trash")
	}
	if !itemListed(t, item, "pass", "trash", "list", "--vault", sid) {
		t.Error("naming the hidden vault did not list its trash")
	}
	_, stderr, code := run(t, "pass", "trash", "list", "--vault", testID()+"-no-such-vault")
	if code != 3 {
		t.Errorf("a vault that is not there listed an empty trash (exit %d): %s", code, truncateOutput(stderr))
	}

	runOK(t, "--yes", "pass", "trash", "restore", "--vault", sid)
	if itemListed(t, item, "pass", "trash", "list", "--vault", sid) {
		t.Error("the hidden vault's trash still holds what was restored")
	}
	if !itemListed(t, item, "pass", "items", "list", "--vault", sid) {
		t.Error("what was restored is not back in its vault")
	}
}

func TestPassTrashRestoreFindsAnItemByItsName(t *testing.T) {
	lane(t)
	name := testID() + "-restored-by-name"
	active := createItem(t, "--type", "note", "--name", name)
	cleanupRun(t, "Delete item: proton pass items delete -- "+active, "pass", "items", "delete", "--", active)

	_, stderr, code := run(t, "pass", "trash", "restore", "--", name)
	if code != 3 {
		t.Errorf("restoring what is not in the trash exited %d, want 3", code)
	}
	assertContains(t, stderr, "No item in the trash matching")

	runOK(t, "pass", "items", "trash", "--", active)
	runOK(t, "pass", "trash", "restore", "--", name)
	if !itemListed(t, name, "pass", "items", "list", "--limit", "0") {
		t.Error("what was restored by its name is not among the items")
	}
}
