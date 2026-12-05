package drive

import (
	stdctx "context"
	"path/filepath"
	"strings"

	"github.com/roman-16/proton-cli/internal/cli/kit"
	drivesvc "github.com/roman-16/proton-cli/internal/service/drive"
	"github.com/roman-16/proton-cli/internal/units"
	"github.com/spf13/cobra"
)

type filters struct {
	keyword     string
	pattern     string
	largerThan  string
	smallerThan string
	scope       string
	age         kit.Range
	recursive   bool
	all         bool
	page        kit.Page
}

const defaultLimit = 150

func (f *filters) registerNarrowing(fl kit.FlagSet) {
	fl.StringVar(&f.keyword, "keyword", "", "Match text in the name, and in a file's contents once a drive index exists")
	fl.StringVar(&f.pattern, "pattern", "", "Match names against a shell glob, e.g. *.tmp")
	fl.StringVar(&f.largerThan, "larger-than", "", "Match files above SIZE (e.g. 100MB, 2GB)")
	fl.StringVar(&f.smallerThan, "smaller-than", "", "Match files below SIZE")
	f.age.Register(fl, "files")
	fl.BoolVar(&f.recursive, "recursive", false, "Descend into subfolders when filtering")
}

func (f *filters) register(c *cobra.Command) {
	fl := c.Flags()
	f.registerNarrowing(fl)
	fl.StringVar(&f.scope, "scope", "", "Look only inside this folder (default: the whole drive)")
	kit.All(fl, &f.all)
	f.page.Default = defaultLimit
	f.page.RegisterCap(c, "items")
}

func (f *filters) narrowed() bool {
	return f.keyword != "" || f.pattern != "" || f.largerThan != "" || f.smallerThan != "" ||
		f.age.Set() || f.recursive
}

func (f *filters) set() bool {
	return f.keyword != "" || f.pattern != "" || f.largerThan != "" || f.smallerThan != "" ||
		f.scope != "" || f.age.Set() || f.all
}

func (f *filters) unbounded() bool {
	return f.all && f.keyword == "" && f.pattern == "" && f.largerThan == "" &&
		f.smallerThan == "" && f.scope == "" && !f.age.Set()
}

const (
	filterHint = "--keyword, --pattern, --larger-than, --older-than or --scope"
	itemScope  = "a whole subtree"
)

func selectItems(c *kit.Invocation, dc *drivesvc.Context, f *filters) (kit.Selection[drivesvc.Child], error) {
	if f.unbounded() {
		c.Warn("--all with no other filter covers your whole drive. Add --scope to narrow it.")
	}
	sel := kit.Selector[drivesvc.Child]{
		Noun:       "items",
		Columns:    childColumns(true),
		IDOf:       func(ch drivesvc.Child) string { return ch.LinkID },
		FilterHint: filterHint,
		Scope:      itemScope,
		Limit:      f.page.Size,
		ByRef: func(ctx stdctx.Context, ref string) (drivesvc.Child, error) {
			res, err := c.App.Drive.ResolvePath(ctx, dc, ref)
			if err != nil {
				return drivesvc.Child{}, err
			}
			kind := drivesvc.TypeFile
			if res.IsFolder {
				kind = drivesvc.TypeFolder
			}
			return drivesvc.Child{LinkID: res.LinkID, Name: res.Name, Path: res.Path, Type: kind}, nil
		},
	}
	if f.set() {
		sel.ByFilter = func(ctx stdctx.Context) ([]drivesvc.Child, error) {
			rows, cover, err := matchItems(ctx, c, dc, f)
			if err != nil {
				return nil, err
			}
			shortIndex(c, cover, f)
			return rows, nil
		}
	}
	chosen, err := kit.Select(c, sel)
	if err != nil {
		return chosen, err
	}
	return withoutCoveredItems(chosen), nil
}

func withoutCoveredItems(sel kit.Selection[drivesvc.Child]) kit.Selection[drivesvc.Child] {
	var folders []string
	for _, row := range sel.Rows {
		if row.Type == drivesvc.TypeFolder {
			folders = append(folders, normalise(row.Path))
		}
	}
	if len(folders) == 0 {
		return sel
	}
	rows := make([]drivesvc.Child, 0, len(sel.Rows))
	ids := make([]string, 0, len(sel.IDs))
	for _, row := range sel.Rows {
		if covered(normalise(row.Path), folders) {
			continue
		}
		rows = append(rows, row)
		ids = append(ids, row.LinkID)
	}
	sel.Rows, sel.IDs = rows, ids
	return sel
}

func withoutRefusedItems(sel kit.Selection[drivesvc.Child], refused []drivesvc.Refused) kit.Selection[drivesvc.Child] {
	if len(refused) == 0 {
		return sel
	}
	staying := make(map[string]bool, len(refused))
	for _, one := range refused {
		staying[one.LinkID] = true
	}
	rows := make([]drivesvc.Child, 0, len(sel.Rows))
	ids := make([]string, 0, len(sel.IDs))
	for _, row := range sel.Rows {
		if staying[row.LinkID] {
			continue
		}
		rows = append(rows, row)
		ids = append(ids, row.LinkID)
	}
	sel.Rows, sel.IDs = rows, ids
	return sel
}

func covered(path string, folders []string) bool {
	for _, folder := range folders {
		prefix := folder + "/"
		if folder == "/" {
			prefix = "/"
		}
		if path != folder && strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func matchItems(ctx stdctx.Context, c *kit.Invocation, dc *drivesvc.Context, f *filters) ([]drivesvc.Child, drivesvc.Coverage, error) {
	var cover drivesvc.Coverage
	root := f.scope
	if root == "" {
		root = "/"
	}
	root, err := c.App.Drive.Located(ctx, dc, root)
	if err != nil {
		return nil, cover, err
	}

	var minSize, maxSize int64
	if f.largerThan != "" {
		n, err := units.ParseSize(f.largerThan)
		if err != nil {
			return nil, cover, kit.Fail("--larger-than: %v", err)
		}
		minSize = n
	}
	if f.smallerThan != "" {
		n, err := units.ParseSize(f.smallerThan)
		if err != nil {
			return nil, cover, kit.Fail("--smaller-than: %v", err)
		}
		maxSize = n
	}
	olderThan, newerThan, err := f.age.Cuts()
	if err != nil {
		return nil, cover, err
	}

	children, cover, err := c.App.Drive.Walk(ctx, dc, root, f.keyword)
	if err != nil {
		return nil, cover, err
	}

	fileOnly := minSize > 0 || maxSize > 0 || !olderThan.IsZero() || !newerThan.IsZero()

	out := make([]drivesvc.Child, 0, len(children))
	for _, ch := range children {
		if !f.recursive && depthBelow(root, ch.Path) > 1 {
			continue
		}
		isFile := ch.Type != drivesvc.TypeFolder
		if fileOnly && !isFile {
			continue
		}
		if f.pattern != "" && !matchGlob(f.pattern, ch.Name) {
			continue
		}
		if minSize > 0 && ch.Size < minSize {
			continue
		}
		if maxSize > 0 && ch.Size > maxSize {
			continue
		}
		if !olderThan.IsZero() && ch.ModifyTime > olderThan.Unix() {
			continue
		}
		if !newerThan.IsZero() && ch.ModifyTime < newerThan.Unix() {
			continue
		}
		out = append(out, ch)
	}
	return out, cover, nil
}

func shortIndex(c *kit.Invocation, cover drivesvc.Coverage, f *filters) {
	if f.keyword == "" || !cover.Short() {
		return
	}
	switch {
	case cover.Indexed:
		c.Warn("Only %d of %d files have their text indexed, newest first, so the rest were "+
			"searched by name alone. `%s index create drive` continues the download.",
			cover.Read, cover.Texts, kit.Program)
	case cover.Foreign:
		c.Warn("Only your own files have their text indexed, so names alone were searched here.")
	case cover.Unfinished:
		c.Warn("The drive index is not complete, so the tree was read from Proton and only names "+
			"were searched. `%s index create drive` finishes it.", kit.Program)
	default:
		c.Warn("There is no drive index on this machine, so only names were searched. "+
			"`%s index create drive` makes the text of your files searchable.", kit.Program)
	}
}

func depthBelow(root, p string) int {
	rest := strings.TrimPrefix(p, normalise(root))
	return strings.Count(strings.Trim(rest, "/"), "/") + 1
}

func normalise(p string) string {
	p = "/" + strings.Trim(p, "/")
	if p == "/" {
		return p
	}
	return p
}

func matchGlob(pattern, name string) bool {
	if pattern == "" {
		return true
	}
	ok, err := filepath.Match(pattern, name)
	return err == nil && ok
}
