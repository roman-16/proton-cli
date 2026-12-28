package drive

import (
	"bytes"
	stdctx "context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/roman-16/proton-cli/internal/app"
	"github.com/roman-16/proton-cli/internal/cli/kit"
	"github.com/roman-16/proton-cli/internal/localfile"
	drivesvc "github.com/roman-16/proton-cli/internal/service/drive"
	"github.com/roman-16/proton-cli/internal/ui"
)

func TestAListingNamesAFileByWhereItIs(t *testing.T) {
	row := drivesvc.Child{Name: "scratch.tmp", Path: "/Build/obj/scratch.tmp"}
	if got := nameCell(t, true)(row); got != "/Build/obj/scratch.tmp" {
		t.Errorf("a row from across the tree is %q, want the path it sits at", got)
	}
	if got := nameCell(t, false)(row); got != "scratch.tmp" {
		t.Errorf("a row of one folder's children is %q, want the name alone", got)
	}
}

func nameCell(t *testing.T, paths bool) func(drivesvc.Child) string {
	t.Helper()
	for _, column := range childColumns(paths) {
		if column.Header == "NAME" {
			return column.Cell
		}
	}
	t.Fatal("a listing of items has no NAME column")
	return func(drivesvc.Child) string { return "" }
}

func TestAFolderDownloadSortsWhatIsAlreadyThere(t *testing.T) {
	top := filepath.Join(t.TempDir(), "Documents")
	when := time.Date(2026, 3, 12, 9, 41, 0, 0, time.UTC)
	if err := localfile.Publish(filepath.Join(top, "held.txt"), []byte("held"), when); err != nil {
		t.Fatal(err)
	}
	files := []drivesvc.PlannedFile{
		{Path: "/held.txt", Plain: 4, Modified: when},
		{Path: "/sub/new.txt", Plain: 3, Modified: when},
	}
	places := treePlaces{"": top, "held.txt": filepath.Join(top, "held.txt"), "sub": filepath.Join(top, "sub"), "sub/new.txt": filepath.Join(top, "sub", "new.txt")}
	owed, held, err := sortTree(places, files, false)
	if err != nil {
		t.Fatal(err)
	}
	if held != 1 || len(owed) != 1 || owed[0].Path != "/sub/new.txt" {
		t.Errorf("held %d, owed %+v; want the file already there kept and the new one owed", held, owed)
	}

	if err := os.WriteFile(filepath.Join(top, "held.txt"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err = sortTree(places, files, false)
	if err == nil || !strings.Contains(err.Error(), "held.txt") || !strings.Contains(err.Error(), "differ") {
		t.Errorf("a file that differs = %v, want a refusal naming it", err)
	}
	owed, held, err = sortTree(places, files, true)
	if err != nil || held != 0 || len(owed) != 2 {
		t.Errorf("--force owes %d and keeps %d (%v), want everything downloaded again", len(owed), held, err)
	}
}

func TestNamesThatCleanToOneLocalNameAreAllKept(t *testing.T) {
	var errb bytes.Buffer
	c := &kit.Invocation{
		Ctx: stdctx.Background(),
		App: &app.App{UI: ui.New(ui.Options{Format: ui.FormatText, Out: &bytes.Buffer{}, Err: &errb})},
	}
	top := filepath.Join("dl", "Notes")
	plan := &drivesvc.DownloadPlan{
		Folders: []string{"/x:y", "/x?y"},
		Files: []drivesvc.PlannedFile{
			{Path: "/a?b"},
			{Path: "/a:b"},
			{Path: "/a b (2)"},
			{Path: "/Readme"},
			{Path: "/README"},
			{Path: "/x:y/in.txt"},
			{Path: "/x?y/in.txt"},
		},
	}
	places, err := placeTree(c, top, plan)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"/a:b":        "a b",
		"/a?b":        "a b (3)",
		"/a b (2)":    "a b (2)",
		"/README":     "README",
		"/Readme":     "Readme (2)",
		"/x:y/in.txt": filepath.Join("x y", "in.txt"),
		"/x?y/in.txt": filepath.Join("x y (2)", "in.txt"),
	}
	for inTree, local := range want {
		if got := places.of(inTree); got != filepath.Join(top, local) {
			t.Errorf("%s goes to %s, want %s", inTree, got, filepath.Join(top, local))
		}
	}
	if !strings.Contains(errb.String(), `"a?b" goes to "a b (3)": "a:b" already takes "a b" here.`) {
		t.Errorf("said %q, want the renamed file named", errb.String())
	}

	again, err := placeTree(c, top, &drivesvc.DownloadPlan{Folders: plan.Folders, Files: []drivesvc.PlannedFile{
		plan.Files[6], plan.Files[4], plan.Files[3], plan.Files[2], plan.Files[1], plan.Files[0], plan.Files[5],
	}})
	if err != nil {
		t.Fatal(err)
	}
	for inTree := range want {
		if again.of(inTree) != places.of(inTree) {
			t.Errorf("%s maps to %s on one run and %s on another", inTree, places.of(inTree), again.of(inTree))
		}
	}
}
