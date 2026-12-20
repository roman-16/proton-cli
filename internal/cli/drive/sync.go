package drive

import (
	stdctx "context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/roman-16/proton-cli/internal/cli/kit"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/gitignore"
	"github.com/roman-16/proton-cli/internal/localfile"
	drivesvc "github.com/roman-16/proton-cli/internal/service/drive"
	"github.com/roman-16/proton-cli/internal/syncs"
	"github.com/roman-16/proton-cli/internal/ui"
	"github.com/roman-16/proton-cli/internal/units"
	"github.com/spf13/cobra"
)

func syncCmd() *cobra.Command {
	c := &cobra.Command{Use: "sync", Short: "Folders kept the same on this computer and in Drive"}
	c.AddCommand(syncApplyCmd(), syncCreateCmd(), syncDeleteCmd(), syncGetCmd(), syncListCmd(),
		syncUpdateCmd(), syncWatchCmd())
	return c
}

// syncRow is a sync as `sync list` and `sync get` show it.
type syncRow struct {
	ID       string   `json:"id"`
	Folder   string   `json:"folder"`
	Path     string   `json:"path"`
	Excludes []string `json:"excludes"`
	State    string   `json:"state"`
	Reason   string   `json:"reason,omitempty"`
	Files    int      `json:"files"`
	Synced   int64    `json:"synced,omitempty"`

	sync syncs.Sync
}

func rowOf(store *syncs.Store, sy syncs.Sync) syncRow {
	st := store.Status(sy.ID)
	excludes := sy.Excludes
	if excludes == nil {
		excludes = []string{}
	}
	return syncRow{
		ID: sy.ID, Folder: sy.Folder, Path: st.Path, Excludes: excludes, State: st.State,
		Reason: st.Reason, Files: st.Files, Synced: st.Synced, sync: sy,
	}
}

func stateText(r syncRow) string {
	switch r.State {
	case syncs.InSync:
		return "in sync"
	case syncs.Failing:
		return "failing"
	case syncs.Stopped:
		return "stopped"
	}
	return "not synced yet"
}

func syncColumns() []ui.Column[syncRow] {
	return []ui.Column[syncRow]{
		{Header: "ID", ID: true, Cell: func(r syncRow) string { return r.ID }},
		{Header: "FOLDER", Flex: true, Handle: true, Cell: func(r syncRow) string { return r.Folder }},
		{Header: "DRIVE", Flex: true, Cell: func(r syncRow) string { return dashed(r.Path) }},
		{Header: "STATE", Cell: stateText},
		{Header: "SYNCED", Cell: func(r syncRow) string { return units.Time(r.Synced) }},
	}
}

func dashed(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func syncList(c *kit.Invocation) *kit.Lookup[syncRow] {
	return &kit.Lookup[syncRow]{
		Kind: "sync",
		Load: func(stdctx.Context) ([]syncRow, error) {
			list, err := c.App.Syncs.List()
			if err != nil {
				return nil, err
			}
			rows := make([]syncRow, 0, len(list))
			for _, sy := range list {
				rows = append(rows, rowOf(c.App.Syncs, sy))
			}
			return rows, nil
		},
		ID:     func(r syncRow) string { return r.ID },
		Handle: func(r syncRow) string { return r.Folder },
	}
}

// folderRefs reads a reference that is a path on this computer as the folder
// it names, so `.` and `~/studio` find the sync of that folder.
func folderRefs(c *kit.Invocation) error {
	for i, ref := range c.Args {
		if !strings.ContainsAny(ref, `/\`) && ref != "." && ref != ".." {
			continue
		}
		abs, err := filepath.Abs(ref)
		if err != nil {
			return err
		}
		c.Args[i] = abs
	}
	return nil
}

func checkExcludes(patterns []string) error {
	for _, p := range patterns {
		if err := gitignore.Check(p); err != nil {
			return kit.Fail("--exclude %q is not a pattern: %v.", p, err).
				Hint("patterns are written the way a .gitignore writes them, like *.tmp or renders/")
		}
	}
	return nil
}

func syncCreateCmd() *cobra.Command {
	var excludes []string
	c := &cobra.Command{
		Use:   "create FOLDER PATH",
		Short: "Sync a folder on this computer with a Drive folder",
		Long: "Sync a folder on this computer with a Drive folder.\n\n" +
			"Nothing is transferred until `sync apply` runs, or a running `sync watch`\n" +
			"takes the new sync up within seconds. A Drive folder that is not there is\n" +
			"created. The first sync merges what both folders already hold: the same\n" +
			"file on both sides is kept as it is, and different files under one name\n" +
			"are both kept.\n\n" +
			"--exclude takes a pattern the way a .gitignore writes it, and can be given\n" +
			"more than once. A folder inside another synced folder is left out of the\n" +
			"outer sync.",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			if err := checkExcludes(excludes); err != nil {
				return err
			}
			folder, err := filepath.Abs(c.Args[0])
			if err != nil {
				return err
			}
			fi, err := os.Stat(folder)
			if errors.Is(err, os.ErrNotExist) {
				return &errs.NotFound{Kind: "folder", Ref: folder}
			}
			if err != nil {
				return err
			}
			if !fi.IsDir() {
				return kit.Fail("%s is not a folder.", folder)
			}
			list, err := c.App.Syncs.List()
			if err != nil {
				return err
			}
			for _, sy := range list {
				if sy.Folder == folder {
					return kit.Fail("%s is already synced, with %s.", folder, dashed(c.App.Syncs.Status(sy.ID).Path)).Exit(4)
				}
			}
			dc, err := context(c)
			if err != nil {
				return err
			}
			drivePath := c.Args[1]
			target, err := c.App.Drive.ResolvePath(c.Ctx, dc, drivePath)
			var missing *errs.NotFound
			missingFolder := errors.As(err, &missing)
			if err != nil && !missingFolder {
				return err
			}
			if target != nil {
				if !target.IsFolder {
					return kit.Fail("%s is not a folder.", target.Describe(drivePath))
				}
				for _, sy := range list {
					if sy.LinkID == target.LinkID {
						return kit.Fail("%s is already synced, with %s.", target.Path, sy.Folder).Exit(4)
					}
				}
			}
			detail := "with " + drivePath
			if missingFolder {
				detail += ", a new Drive folder"
			}
			return kit.Create(c, ui.ResultSpec{Action: ui.Created, Kind: "sync", Name: folder, Detail: detail}, func() (string, error) {
				if missingFolder {
					paths, err := c.App.Drive.PlanFolders(c.Ctx, dc, drivePath)
					if err != nil {
						return "", err
					}
					if err := c.App.Drive.CreateFolders(c.Ctx, dc, paths); err != nil {
						return "", err
					}
					if target, err = c.App.Drive.ResolvePath(c.Ctx, dc, drivePath); err != nil {
						return "", err
					}
				}
				id, err := syncs.NewID()
				if err != nil {
					return "", err
				}
				sy := syncs.Sync{ID: id, Folder: folder, LinkID: target.LinkID, VolumeID: dc.VolumeID, Excludes: excludes}
				err = c.App.Syncs.Edit(func(list []syncs.Sync) ([]syncs.Sync, error) {
					for _, other := range list {
						if other.Folder == folder || other.LinkID == sy.LinkID {
							return nil, kit.Fail("%s is already synced.", folder).Exit(4)
						}
					}
					return append(list, sy), nil
				})
				if err != nil {
					return "", err
				}
				return id, c.App.Syncs.SetStatus(id, syncs.Status{Path: target.Path, State: syncs.NotSynced})
			})
		}),
	}
	c.Flags().StringArrayVar(&excludes, "exclude", nil, "Leave out what this .gitignore pattern matches; repeat for more")
	return c
}

func syncListCmd() *cobra.Command {
	var held kit.Held[syncRow]
	c := &cobra.Command{
		Use:   "list",
		Short: "List the folders this computer syncs",
		Long: "List the folders this computer syncs.\n\n" +
			"STATE is how the last sync of the folder ended: in sync, failing (it is\n" +
			"retried), stopped (the folder or the Drive folder is gone), or not synced\n" +
			"yet. DRIVE is where the Drive folder is now; a sync follows its folder\n" +
			"wherever it is moved in Drive.",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			rows, err := syncList(c).Rows(c.Ctx)
			if err != nil {
				return err
			}
			return held.Answer(c, ui.TableSpec[syncRow]{Noun: "syncs", Columns: syncColumns()}, rows)
		}),
	}
	held.Register(c, "syncs",
		kit.Key[syncRow]{Name: "folder", Less: func(a, b syncRow) int { return kit.Fold(a.Folder, b.Folder) }},
		kit.Key[syncRow]{Name: "synced", Less: func(a, b syncRow) int { return kit.Ints(a.Synced, b.Synced) }},
	)
	return c
}

func syncGetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get REF",
		Short: "Show a sync",
		Long: "Show a sync.\n\n" +
			"REF is the sync's ID, or its folder on this computer.",
		RunE: kit.Run([]kit.Step{kit.StepExpand, folderRefs}, func(c *kit.Invocation) error {
			row, err := syncList(c).Find(c.Ctx, c.Args[0])
			if err != nil {
				return err
			}
			reason := ""
			if row.State == syncs.Stopped || row.State == syncs.Failing {
				reason = stopReason(row.Reason)
			}
			return kit.Show(c, ui.RecordSpec{
				Object: row,
				Fields: []ui.Field{
					{Label: "ID", Value: row.ID, ID: true},
					{Label: "Folder", Value: row.Folder, Handle: true},
					{Label: "Drive", Value: dashed(row.Path)},
					{Label: "Exclude", Value: strings.Join(row.Excludes, "\n")},
					{Label: "State", Value: stateText(row)},
					{Label: "Why", Value: reason},
					{Label: "Files", Value: fmt.Sprint(row.Files)},
					{Label: "Synced", Value: units.Time(row.Synced)},
				},
			})
		}),
	}
}

func syncUpdateCmd() *cobra.Command {
	var excludes []string
	var clear bool
	c := &cobra.Command{
		Use:   "update REF",
		Short: "Change what a sync leaves out",
		Long: "Change what a sync leaves out.\n\n" +
			"--exclude replaces the whole list, and can be given more than once.\n" +
			"What a new pattern matches stays as it is on both sides and is no longer\n" +
			"synced. A running `sync watch` takes the change up within seconds.",
		RunE: kit.Run([]kit.Step{kit.StepExpand, folderRefs}, func(c *kit.Invocation) error {
			if !c.Changed("exclude") && !clear {
				return kit.Fail("Nothing to change.").Hint("--exclude PATTERN, or --clear-exclude")
			}
			if err := checkExcludes(excludes); err != nil {
				return err
			}
			row, err := syncList(c).Find(c.Ctx, c.Args[0])
			if err != nil {
				return err
			}
			if clear {
				excludes = []string{}
			}
			return kit.Mutate(c, ui.ResultSpec{
				Action: ui.Updated, Kind: "syncs", Count: 1, Name: row.Folder, IDs: []string{row.ID},
			}, func() error {
				return c.App.Syncs.Edit(func(list []syncs.Sync) ([]syncs.Sync, error) {
					for i := range list {
						if list[i].ID == row.ID {
							list[i].Excludes = excludes
						}
					}
					return list, nil
				})
			})
		}),
	}
	c.Flags().StringArrayVar(&excludes, "exclude", nil, "Leave out what this .gitignore pattern matches; repeat for more")
	c.Flags().BoolVar(&clear, "clear-exclude", false, "Leave nothing out")
	kit.Exclusive(c, "exclude", "clear-exclude")
	return c
}

func syncDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete REF...",
		Short: "Stop syncing folders",
		Long: "Stop syncing folders.\n\n" +
			"The files stay as they are, on this computer and in Drive. Syncing the\n" +
			"folder again later starts with a full comparison of both sides.",
		RunE: kit.Run([]kit.Step{kit.StepExpand, folderRefs}, func(c *kit.Invocation) error {
			sel, err := kit.SelectFrom(c, "syncs", syncColumns(), syncList(c))
			if err != nil {
				return err
			}
			return kit.Mutate(c, ui.ResultSpec{
				Action: ui.Deleted, Kind: "syncs", Count: sel.Len(), IDs: sel.IDs,
				Name:    kit.Sole(sel.Rows, func(r syncRow) string { return r.Folder }),
				Preview: sel.Preview(),
			}, func() error {
				gone := map[string]bool{}
				for _, id := range sel.IDs {
					gone[id] = true
				}
				err := c.App.Syncs.Edit(func(list []syncs.Sync) ([]syncs.Sync, error) {
					return slices.DeleteFunc(list, func(sy syncs.Sync) bool { return gone[sy.ID] }), nil
				})
				if err != nil {
					return err
				}
				for _, id := range sel.IDs {
					if err := forget(c.App.Syncs, id); err != nil {
						return err
					}
				}
				return nil
			})
		}),
	}
}

// forget drops what is kept about a deleted sync once whatever was running it
// has let go of it, which a watch does within seconds of the list changing.
func forget(store *syncs.Store, id string) error {
	deadline := time.Now().Add(10 * time.Second)
	for {
		lock, err := store.Claim(id)
		if err == nil {
			lock.Release()
			break
		}
		if !errors.Is(err, localfile.ErrBusy) || time.Now().After(deadline) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	return store.Forget(id)
}

func syncApplyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "apply [REF...]",
		Short: "Sync every folder once",
		Long: "Sync every folder once, or the ones named.\n\n" +
			"What changed on either side since the last sync is carried over: new and\n" +
			"changed files, moves and renames, and deletions, which go to a trash on\n" +
			"the other side. A file changed on both sides is kept twice: this\n" +
			"computer's version takes the name of a conflict copy, such as\n" +
			"\"song (roman-work 2026-12-20).py\". Stopping it is safe, and the next run\n" +
			"carries on. A folder a running `sync watch` keeps is left to it.\n\n" +
			"It exits 3 when a folder or its Drive folder is gone, 5 when Proton or the\n" +
			"network failed, and 4 when another run had a folder.",
		RunE: kit.Run([]kit.Step{kit.StepExpand, folderRefs}, func(c *kit.Invocation) error {
			chosen, err := chosenSyncs(c)
			if err != nil {
				return err
			}
			extra := map[string]any{}
			spec := ui.ResultSpec{Action: ui.Applied, Kind: "syncs", Count: len(chosen), Extra: extra}
			if c.App.DryRun {
				outcomes, err := c.App.Drive.ApplySyncs(c.Ctx, c.App.Syncs, chosen, true, nil)
				if err != nil {
					return err
				}
				extra["syncs"] = outcomes
				spec.Preview = func(u *ui.UI) error {
					for _, out := range outcomes {
						u.Notef("%s: %s", out.Folder, foreseenSummary(out))
					}
					return nil
				}
				return kit.Mutate(c, spec, nil)
			}
			var settled error
			err = kit.Mutate(c, spec, func() error {
				outcomes, err := c.App.Drive.ApplySyncs(c.Ctx, c.App.Syncs, chosen, false, nil)
				if err != nil {
					return err
				}
				extra["syncs"] = outcomes
				if !c.UI().Format.Machine() {
					for _, out := range outcomes {
						tellOutcome(c, out)
					}
				}
				settled = verdict(outcomes)
				return nil
			})
			if err != nil {
				return err
			}
			return settled
		}),
	}
}

func chosenSyncs(c *kit.Invocation) ([]syncs.Sync, error) {
	rows, err := syncList(c).Rows(c.Ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, kit.Fail("Nothing is synced on this computer.").Hint(kit.Program + " drive sync create FOLDER PATH")
	}
	if len(c.Args) == 0 {
		out := make([]syncs.Sync, 0, len(rows))
		for _, r := range rows {
			out = append(out, r.sync)
		}
		return out, nil
	}
	lookup := syncList(c)
	var out []syncs.Sync
	for _, ref := range c.Args {
		row, err := lookup.Find(c.Ctx, ref)
		if err != nil {
			return nil, err
		}
		out = append(out, row.sync)
	}
	return out, nil
}

// verdict is the exit a run of several syncs ends with: a folder that is gone
// first, then a failure worth retrying, then a folder another run had.
func verdict(outcomes []syncs.Outcome) error {
	count := map[string]int{}
	for _, out := range outcomes {
		count[out.Outcome]++
	}
	switch {
	case count[syncs.EndedStopped] > 0:
		return kit.Fail("%s stopped: a folder or its Drive folder is gone.", ui.Quantity(count[syncs.EndedStopped], "syncs")).Exit(3)
	case count[syncs.EndedFailed] > 0:
		return kit.Fail("%s could not finish. The next run carries on.", ui.Quantity(count[syncs.EndedFailed], "syncs")).Exit(5)
	case count[syncs.EndedBusy] > 0:
		return kit.Fail("%s had another run syncing it.", ui.Quantity(count[syncs.EndedBusy], "syncs")).Exit(4)
	}
	return nil
}

func tellOutcome(c *kit.Invocation, out syncs.Outcome) {
	switch out.Outcome {
	case syncs.EndedBusy:
		c.Note("%s: another run is syncing it.", out.Folder)
		return
	case syncs.EndedStopped:
		c.Warn("%s: %s Nothing was removed.", out.Folder, capital(stopReason(out.Reason)))
		return
	}
	c.Note("%s: %s", out.Folder, summary(out.Changes))
	for _, ch := range out.Changes {
		switch ch.Event {
		case syncs.Conflicted:
			c.Warn("%s changed on both sides. This computer's version is %s.", filepath.Join(out.Folder, ch.Path), ch.Copy)
		case syncs.Skipped:
			c.Warn("Skipped %s: %s.", filepath.Join(out.Folder, ch.Path), skipReason(ch.Reason))
		}
	}
	if out.Outcome == syncs.EndedFailed {
		c.Warn("%s: %s The next run carries on.", out.Folder, failText(out.Reason))
	}
}

func summary(changes []syncs.Change) string {
	n := map[string]int{}
	for _, ch := range changes {
		n[ch.Event+ch.Side]++
	}
	parts := []string{}
	add := func(count int, what string) {
		if count > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", count, what))
		}
	}
	add(n[syncs.Uploaded], "uploaded")
	add(n[syncs.Downloaded], "downloaded")
	add(n[syncs.Moved+syncs.Here]+n[syncs.Moved+syncs.Drive], "moved")
	add(n[syncs.Trashed+syncs.Drive], "moved to Drive's trash")
	add(n[syncs.Trashed+syncs.Here], "moved to this computer's trash")
	add(n[syncs.Conflicted], "kept twice")
	if len(parts) == 0 {
		return "in sync."
	}
	return strings.Join(parts, ", ") + "."
}

func foreseenSummary(out syncs.Outcome) string {
	switch out.Outcome {
	case syncs.EndedStopped:
		return capital(stopReason(out.Reason))
	case syncs.EndedFailed:
		return failText(out.Reason)
	}
	n := map[string]int{}
	for _, ch := range out.Changes {
		n[ch.Event+ch.Side]++
	}
	parts := []string{}
	add := func(count int, what string) {
		if count > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", what, count))
		}
	}
	add(n[syncs.Uploaded], "upload")
	add(n[syncs.Downloaded], "download")
	add(n[syncs.Moved+syncs.Here]+n[syncs.Moved+syncs.Drive], "move")
	add(n[syncs.Trashed+syncs.Drive], "move to Drive's trash")
	add(n[syncs.Trashed+syncs.Here], "move to this computer's trash")
	add(n[syncs.Compared], "compare")
	add(n[syncs.Conflicted], "keep twice")
	if len(parts) == 0 {
		return "nothing to do"
	}
	return strings.Join(parts, ", ")
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func stopReason(reason string) string {
	switch reason {
	case syncs.FolderMissing:
		return "the folder is missing."
	case syncs.NotMounted:
		return "the folder is no longer mounted."
	case syncs.DriveFolderGone:
		return "the Drive folder is in the trash or deleted."
	case syncs.Network:
		return "Proton could not be reached."
	case syncs.Proton:
		return "Proton refused the request."
	}
	return ""
}

func failText(reason string) string {
	if reason == syncs.Network {
		return "Proton could not be reached."
	}
	return "Proton refused the request."
}

func skipReason(reason string) string {
	switch reason {
	case syncs.SkipSymlink:
		return "a symlink"
	case syncs.SkipSpecial:
		return "not a regular file"
	case syncs.SkipUnreadable:
		return "it cannot be read"
	case syncs.SkipUnwritable:
		return "it cannot be written"
	case syncs.SkipNameInvalid:
		return "its name cannot be used on this computer"
	case syncs.SkipNameClash:
		return "this computer cannot tell its name from another's"
	case syncs.SkipDocument:
		return "a Proton Docs or Sheets file"
	case syncs.SkipNoTrash:
		return "there is no trash for it here, so it stays"
	case syncs.SkipRefused:
		return "Proton refused it"
	}
	return reason
}

// said is a change as a watch's line says it.
func said(ch syncs.Change) string {
	switch ch.Event {
	case syncs.Uploaded:
		return "uploaded " + ch.Path
	case syncs.Downloaded:
		return "downloaded " + ch.Path
	case syncs.Moved:
		if ch.Side == syncs.Drive {
			return "moved in Drive: " + ch.From + " to " + ch.Path
		}
		return "moved here: " + ch.From + " to " + ch.Path
	case syncs.Trashed:
		if ch.Side == syncs.Drive {
			return "moved to Drive's trash: " + ch.Path
		}
		return "moved to this computer's trash: " + ch.Path
	case syncs.Conflicted:
		return "conflict: " + ch.Path + " changed on both sides; this computer's version is " + ch.Copy
	case syncs.Skipped:
		return "skipped " + ch.Path + ": " + skipReason(ch.Reason)
	case syncs.Failed:
		return "failed: " + strings.TrimSuffix(failText(ch.Reason), ".") + "; retrying"
	case syncs.Halted:
		return "stopped: " + stopReason(ch.Reason) + " Nothing was removed."
	case syncs.Caught:
		if ch.First {
			return fmt.Sprintf("in sync: first sync done, %s", ui.Quantity(ch.Files, "files"))
		}
		return "in sync"
	}
	return ch.Event
}

func syncWatchCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "watch",
		Short: "Keep every folder in sync until you stop it",
		Long: "Keep every folder in sync until you stop it.\n\n" +
			"A change on this computer is synced once the folder has been quiet for 5\n" +
			"seconds, and a change in Drive within 30 seconds. One line is printed per\n" +
			"change. Syncs created, changed or deleted while it runs are taken up\n" +
			"within seconds. Stopping it is safe, and the next start carries on.\n\n" +
			"Only one watch runs at a time. A failure is retried with growing waits;\n" +
			"an ended session stops the watch with exit 2.",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			list, err := c.App.Syncs.List()
			if err != nil {
				return err
			}
			opening := fmt.Sprintf("Watching %s, and syncing what changes. Ctrl+C to stop.", ui.Quantity(len(list), "folders"))
			if len(list) == 0 {
				opening = "Watching for folders to sync; nothing is synced yet. Ctrl+C to stop."
			}
			if c.App.DryRun {
				return kit.Fail("A watch has nothing to preview.").Hint(kit.Program + " drive sync apply --dry-run")
			}
			if err := c.App.Authenticate(c.Ctx); err != nil {
				return err
			}
			err = kit.Watch(c, ui.StreamSpec[syncs.Change]{
				Columns: []ui.StreamColumn[syncs.Change]{
					{Width: 5, Cell: func(syncs.Change) string { return time.Now().Format("15:04") }},
					{Cell: func(ch syncs.Change) string { return ch.Folder + "  " + said(ch) }},
				},
				Opening: opening,
			}, func(emit func(syncs.Change) error) error {
				return c.App.Drive.KeepSyncs(c.Ctx, c.App.Syncs, emit)
			})
			if errors.Is(err, drivesvc.ErrWatching) {
				return kit.Fail("Another `%s drive sync watch` is already running.", kit.Program).Exit(4)
			}
			return err
		}),
	}
}
