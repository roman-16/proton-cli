package live

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/roman-16/proton-cli/tests/account"
)

// syncFolder is a Drive folder and a folder on this machine, tied by a sync the
// test deletes, with a trash of its own so nothing reaches the developer's.
type syncFolder struct {
	id    string
	here  string
	drive string
	trash string
}

func newSync(t *testing.T, excludes ...string) syncFolder {
	t.Helper()
	s := syncFolder{here: t.TempDir(), drive: "/" + testID() + "-sync", trash: t.TempDir()}
	args := []string{"drive", "sync", "create", s.here, s.drive}
	for _, pattern := range excludes {
		args = append(args, "--exclude", pattern)
	}
	s.id = strings.TrimSpace(runOK(t, args...))
	cleanupRun(t, "Delete folder: proton drive items delete "+s.drive, "drive", "items", "delete", s.drive)
	cleanupRun(t, "Stop syncing: proton drive sync delete "+s.id, "drive", "sync", "delete", s.id)
	return s
}

func (s syncFolder) write(t *testing.T, rel, text string) {
	t.Helper()
	path := filepath.Join(s.here, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (s syncFolder) read(t *testing.T, rel string) (string, bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(s.here, filepath.FromSlash(rel)))
	if err != nil {
		return "", false
	}
	return string(b), true
}

// upload puts text into the Drive folder at rel, as another computer would.
func (s syncFolder) upload(t *testing.T, rel, text string) {
	t.Helper()
	src := filepath.Join(t.TempDir(), filepath.Base(rel))
	if err := os.WriteFile(src, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := s.drive
	if dir := filepath.ToSlash(filepath.Dir(rel)); dir != "." {
		dest += "/" + dir
	}
	runOK(t, "drive", "items", "upload", "--if-exists", "replace", src, dest)
}

func (s syncFolder) driveHolds(t *testing.T) []string {
	t.Helper()
	var names []string
	for _, row := range runJSONArray(t, "drive", "items", "list", s.drive, "--recursive", "--pattern", "*", "--limit", "0") {
		item := row.(map[string]interface{})
		path, _ := item["path"].(string)
		names = append(names, strings.TrimPrefix(path, s.drive+"/"))
	}
	slices.Sort(names)
	return names
}

// apply runs one sync and answers its outcome and the changes it made.
func (s syncFolder) apply(t *testing.T) (string, []map[string]interface{}) {
	t.Helper()
	stdout, stderr, code := runWithEnv(t, map[string]string{"XDG_DATA_HOME": s.trash},
		"drive", "sync", "apply", "--output", "json", s.id)
	if code != 0 {
		t.Fatalf("sync apply exited %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	var result struct {
		Syncs []struct {
			Outcome string                   `json:"outcome"`
			Changes []map[string]interface{} `json:"changes"`
		} `json:"syncs"`
	}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil || len(result.Syncs) != 1 {
		t.Fatalf("sync apply answered %q: %v", stdout, err)
	}
	return result.Syncs[0].Outcome, result.Syncs[0].Changes
}

func changed(changes []map[string]interface{}, event, path string) bool {
	for _, c := range changes {
		if c["event"] == event && c["path"] == path {
			return true
		}
	}
	return false
}

func TestDriveSyncCreateListGetUpdateDelete(t *testing.T) {
	lane(t)
	s := newSync(t, "*.tmp")

	var found map[string]interface{}
	for _, row := range runJSONArray(t, "drive", "sync", "list") {
		if item := row.(map[string]interface{}); item["id"] == s.id {
			found = item
		}
	}
	if found == nil {
		t.Fatalf("sync list does not hold %s", s.id)
	}
	if found["folder"] != s.here || found["path"] != s.drive || found["state"] != "not_synced" {
		t.Errorf("sync list row = %v", found)
	}

	got := runJSON(t, "drive", "sync", "get", s.here)
	if got["id"] != s.id {
		t.Errorf("sync get by folder found %v, want %s", got["id"], s.id)
	}
	if excludes, _ := got["excludes"].([]interface{}); len(excludes) != 1 || excludes[0] != "*.tmp" {
		t.Errorf("excludes = %v, want [*.tmp]", got["excludes"])
	}

	runOK(t, "drive", "sync", "update", "--exclude", "cache/", "--exclude", "*.log", s.id)
	got = runJSON(t, "drive", "sync", "get", s.id)
	if excludes, _ := got["excludes"].([]interface{}); len(excludes) != 2 || excludes[0] != "cache/" {
		t.Errorf("excludes after update = %v", got["excludes"])
	}

	_, stderr, code := run(t, "drive", "sync", "create", s.here, "/"+testID()+"-other")
	if code != 4 {
		t.Errorf("syncing a folder twice exited %d, want 4\n%s", code, stderr)
	}

	runOK(t, "drive", "sync", "delete", s.id)
	for _, row := range runJSONArray(t, "drive", "sync", "list") {
		if row.(map[string]interface{})["id"] == s.id {
			t.Errorf("sync %s is still listed after delete", s.id)
		}
	}
}

func TestDriveSyncApplyCarriesChangesBothWays(t *testing.T) {
	lane(t)
	s := newSync(t, "*.tmp")
	s.write(t, "here.txt", "made here")
	s.write(t, "sub/deep.txt", "made here, deeper")
	s.write(t, "scratch.tmp", "left out")
	s.upload(t, "there.txt", "made in Drive")

	outcome, changes := s.apply(t)
	if outcome != "in_sync" {
		t.Fatalf("first sync ended %q", outcome)
	}
	if !changed(changes, "uploaded", "here.txt") || !changed(changes, "uploaded", "sub/deep.txt") ||
		!changed(changes, "downloaded", "there.txt") {
		t.Errorf("first sync changed %v", changes)
	}
	if text, ok := s.read(t, "there.txt"); !ok || text != "made in Drive" {
		t.Errorf("there.txt here holds %q", text)
	}
	if got := s.driveHolds(t); !slices.Equal(got, []string{"here.txt", "sub", "sub/deep.txt", "there.txt"}) {
		t.Errorf("Drive holds %v", got)
	}

	if _, changes := s.apply(t); len(changes) != 0 {
		t.Errorf("a sync with nothing to do changed %v", changes)
	}

	s.write(t, "here.txt", "changed here")
	_, changes = s.apply(t)
	if !changed(changes, "uploaded", "here.txt") {
		t.Errorf("a changed file was not uploaded: %v", changes)
	}
	if revs := runJSONArray(t, "drive", "items", "revisions", "list", s.drive+"/here.txt"); len(revs) != 2 {
		t.Errorf("here.txt has %d revisions in Drive, want 2", len(revs))
	}

	s.upload(t, "there.txt", "changed in Drive")
	_, changes = s.apply(t)
	if text, _ := s.read(t, "there.txt"); !changed(changes, "downloaded", "there.txt") || text != "changed in Drive" {
		t.Errorf("a change in Drive did not arrive: %q, %v", text, changes)
	}

	if err := os.Rename(filepath.Join(s.here, "here.txt"), filepath.Join(s.here, "renamed.txt")); err != nil {
		t.Fatal(err)
	}
	_, changes = s.apply(t)
	if !changed(changes, "moved", "renamed.txt") || changed(changes, "uploaded", "renamed.txt") {
		t.Errorf("a rename here was not a move in Drive: %v", changes)
	}

	runOK(t, "drive", "items", "trash", s.drive+"/there.txt")
	_, changes = s.apply(t)
	if _, still := s.read(t, "there.txt"); still || !changed(changes, "trashed", "there.txt") {
		t.Errorf("a file trashed in Drive stayed here: %v", changes)
	}
	if _, err := os.Stat(filepath.Join(s.trash, "Trash", "files", "there.txt")); err != nil {
		t.Errorf("there.txt is not in this computer's trash: %v", err)
	}

	if err := os.Remove(filepath.Join(s.here, "sub", "deep.txt")); err != nil {
		t.Fatal(err)
	}
	_, changes = s.apply(t)
	if !changed(changes, "trashed", "sub/deep.txt") || slices.Contains(s.driveHolds(t), "sub/deep.txt") {
		t.Errorf("a file deleted here stayed in Drive: %v", changes)
	}
}

func TestDriveSyncKeepsBothVersionsOfAFileChangedOnBothSides(t *testing.T) {
	lane(t)
	s := newSync(t)
	s.write(t, "song.py", "first")
	s.apply(t)

	s.write(t, "song.py", "this computer's edit")
	s.upload(t, "song.py", "the other computer's edit")
	_, changes := s.apply(t)
	var copyName string
	for _, c := range changes {
		if c["event"] == "conflict" && c["path"] == "song.py" {
			copyName, _ = c["copy"].(string)
		}
	}
	if !strings.HasPrefix(copyName, "song (") || !strings.HasSuffix(copyName, ").py") {
		t.Fatalf("no conflict copy was named: %v", changes)
	}
	if text, _ := s.read(t, "song.py"); text != "the other computer's edit" {
		t.Errorf("song.py here holds %q, want Drive's version", text)
	}
	if text, _ := s.read(t, copyName); text != "this computer's edit" {
		t.Errorf("%s holds %q, want this computer's version", copyName, text)
	}
	if !slices.Contains(s.driveHolds(t), copyName) {
		t.Errorf("Drive has no %s", copyName)
	}
}

func TestDriveSyncFirstSyncAdoptsWhatIsTheSame(t *testing.T) {
	lane(t)
	s := newSync(t)
	s.upload(t, "same.txt", "identical")
	s.write(t, "same.txt", "identical")
	_, changes := s.apply(t)
	if len(changes) != 0 {
		t.Errorf("a file the same on both sides was transferred: %v", changes)
	}
}

func TestDriveSyncApplyDryRunChangesNothing(t *testing.T) {
	lane(t)
	s := newSync(t)
	s.write(t, "here.txt", "made here")
	stdout := runOK(t, "drive", "sync", "apply", "--dry-run", "--output", "json", s.id)
	if !strings.Contains(stdout, `"dry_run":true`) && !strings.Contains(stdout, `"dry_run": true`) {
		t.Errorf("dry run answered %s", stdout)
	}
	if got := s.driveHolds(t); len(got) != 0 {
		t.Errorf("a dry run put %v in Drive", got)
	}
}

func TestDriveSyncWatchUploadsALocalChange(t *testing.T) {
	lane(t)
	s := newSync(t)
	w, err := watchAs(account.Primary, "drive", "sync", "watch", "--output", "json")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.stop(t) })
	w.waitReady(t, 30*time.Second)
	w.waitForLine(t, 2*time.Minute, func(line string) bool {
		return strings.Contains(line, `"event":"in_sync"`) && strings.Contains(line, `"first":true`) &&
			strings.Contains(line, s.id)
	})
	s.write(t, "arrived.txt", "written while watched")
	w.waitForLine(t, time.Minute, func(line string) bool {
		return strings.Contains(line, `"event":"uploaded"`) && strings.Contains(line, `"path":"arrived.txt"`)
	})
	if !slices.Contains(s.driveHolds(t), "arrived.txt") {
		t.Error("the watch reported an upload Drive does not hold")
	}
}
