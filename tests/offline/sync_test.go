package offline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What a sync is told on the command line is judged before anything is sent:
// its patterns, its folder, and the speed caps every command takes.

func TestASyncsPatternsAreJudgedBeforeTheNetwork(t *testing.T) {
	refuses(t, 1, []string{"drive", "sync", "create", t.TempDir(), "/Studio", "--exclude", `trailing\`},
		`--exclude "trailing\\" is not a pattern`)
}

func TestASyncNeedsAFolderThatIsThere(t *testing.T) {
	refuses(t, 3, []string{"drive", "sync", "create", "/nonexistent/proton-cli-sync", "/Studio"},
		"/nonexistent/proton-cli-sync")
}

func TestNoSyncsIsAnEmptyList(t *testing.T) {
	stdout, stderr, code := run(t, "drive", "sync", "list", "--output", "json")
	if code != 0 || !strings.Contains(stdout, `"syncs": []`) {
		t.Errorf("sync list exited %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
}

func TestApplyingNothingSyncedSaysHowToStart(t *testing.T) {
	refuses(t, 1, []string{"drive", "sync", "apply"}, "Nothing is synced on this computer.", "drive sync create")
}

func TestASpeedCapIsARate(t *testing.T) {
	refuses(t, 1, []string{"drive", "sync", "list", "--upload-limit", "fast"},
		`--upload-limit: "fast" is not a rate.`, "5MB/s")
	refuses(t, 1, []string{"drive", "sync", "list", "--download-limit", "5MB"},
		`--download-limit: "5MB" is not a rate.`)
}

func TestASpeedCapFromTheFileIsARateToo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("upload-limit: quick\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runWithEnv(t, map[string]string{"PROTON_CONFIG": path}, "drive", "sync", "list")
	if code != 1 || !strings.Contains(stderr, `upload-limit: "quick" is not a rate.`) {
		t.Errorf("exit %d, stderr:\n%s", code, stderr)
	}
}
