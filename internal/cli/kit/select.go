package kit

import (
	"context"
	"strings"
	"time"

	"github.com/roman-16/proton-cli/internal/ui"
	"github.com/roman-16/proton-cli/internal/units"
)

type Selector[T any] struct {
	Noun       string
	Columns    []ui.Column[T]
	IDOf       func(T) string
	ByRef      func(context.Context, string) (T, error)
	Refs       []string
	ByFilter   func(context.Context) ([]T, error)
	FilterHint string
	Scope      string
	Limit      int
}

type Selection[T any] struct {
	Rows  []T
	IDs   []string
	noun  string
	cols  []ui.Column[T]
	idsOf func(T) string
	limit int
}

func (s Selection[T]) Len() int { return len(s.IDs) }

func (s Selection[T]) Preview() func(*ui.UI) error {
	return preview(s.noun, s.cols, s.Rows, s.limit)
}

func Sole[T any](rows []T, name func(T) string) string {
	if len(rows) != 1 {
		return ""
	}
	return name(rows[0])
}

func Preview[T any](noun string, cols []ui.Column[T], rows []T) func(*ui.UI) error {
	return preview(noun, cols, rows, 0)
}

func preview[T any](noun string, cols []ui.Column[T], rows []T, limit int) func(*ui.UI) error {
	if len(rows) == 0 {
		return nil
	}
	return func(u *ui.UI) error {
		return ui.Table(u, ui.TableSpec[T]{
			Noun: noun, Columns: cols,
			Total: ui.Unknown, Page: ui.Unpaged, Limit: limit,
		}, rows)
	}
}

func Select[T any](c *Invocation, s Selector[T]) (Selection[T], error) {
	sel := Selection[T]{noun: s.Noun, cols: s.Columns, idsOf: s.IDOf}

	refs := s.Refs
	if refs == nil {
		refs = c.Args
	}
	if len(refs) == 0 && s.ByFilter == nil {
		return sel, NothingSelected(s.FilterHint, s.Scope)
	}

	for _, ref := range refs {
		row, err := s.ByRef(c.Ctx, ref)
		if err != nil {
			return sel, err
		}
		sel.Rows = append(sel.Rows, row)
	}

	filled := false
	if s.ByFilter != nil {
		matched, err := s.ByFilter(c.Ctx)
		if err != nil {
			return sel, err
		}
		if len(matched) > 0 {
			c.computed = true
		}
		filled = s.Limit > 0 && len(matched) >= s.Limit
		sel.Rows = append(sel.Rows, matched...)
	}

	seen := make(map[string]struct{}, len(sel.Rows))
	rows := make([]T, 0, len(sel.Rows))
	for _, row := range sel.Rows {
		id := s.IDOf(row)
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		rows = append(rows, row)
		sel.IDs = append(sel.IDs, id)
	}
	if s.Limit > 0 && len(rows) > s.Limit {
		rows, sel.IDs = rows[:s.Limit], sel.IDs[:s.Limit]
		filled = true
	}
	c.limited = filled
	if filled {
		sel.limit = s.Limit
	}
	sel.Rows = rows
	return sel, nil
}

func NothingSelected(filterHint, scope string) error {
	if filterHint == "" {
		return Fail("Nothing selected.").Hint("pass a REF, or --all to target " + scope + ".")
	}
	return Fail("Nothing selected.").
		Hint("pass a REF, or a filter such as "+filterHint+".",
			"Use --all to target "+scope+".")
}

func StepSelection(set func() bool, filterHint, scope string) Step {
	return func(c *Invocation) error {
		if len(c.Args) == 0 && !set() {
			return NothingSelected(filterHint, scope)
		}
		return nil
	}
}

type Range struct {
	OlderThan string
	NewerThan string
}

func (r *Range) Register(f FlagSet, subject string) {
	f.StringVar(&r.OlderThan, "older-than", "",
		"Match "+subject+" older than DURATION (e.g. 30d, 2w, 1h)")
	f.StringVar(&r.NewerThan, "newer-than", "",
		"Match "+subject+" newer than DURATION")
}

func (r *Range) Set() bool { return r.OlderThan != "" || r.NewerThan != "" }

func (r *Range) Cuts() (olderThan, newerThan time.Time, err error) {
	now := time.Now()
	if olderThan, err = cut(now, "older-than", r.OlderThan); err != nil {
		return
	}
	newerThan, err = cut(now, "newer-than", r.NewerThan)
	return
}

func cut(now time.Time, flag, age string) (time.Time, error) {
	if age == "" {
		return time.Time{}, nil
	}
	d, err := units.ParseDuration(age)
	if err != nil {
		return time.Time{}, Fail("--%s: %v", flag, err)
	}
	return now.Add(-d), nil
}

const AllUsage = "Act on everything in scope, rather than a subset"

func All(f FlagSet, into *bool) { f.BoolVar(into, "all", false, AllUsage) }

const IncomingUsage = "Act on access others granted you, not access you granted"

func Incoming(f FlagSet, into *bool) { f.BoolVar(into, "incoming", false, IncomingUsage) }

type FlagSet interface {
	StringVar(p *string, name, value, usage string)
	StringArrayVar(p *[]string, name string, value []string, usage string)
	BoolVar(p *bool, name string, value bool, usage string)
	IntVar(p *int, name string, value int, usage string)
}

func HintList(flags ...string) string {
	for i, f := range flags {
		flags[i] = "--" + strings.TrimPrefix(f, "--")
	}
	switch len(flags) {
	case 0:
		return ""
	case 1:
		return flags[0]
	}
	return strings.Join(flags[:len(flags)-1], ", ") + " or " + flags[len(flags)-1]
}
