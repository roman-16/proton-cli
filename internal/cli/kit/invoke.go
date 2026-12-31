package kit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/roman-16/proton-cli/internal/app"
	"github.com/roman-16/proton-cli/internal/confirm"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/idcache"
	"github.com/roman-16/proton-cli/internal/ref"
	"github.com/roman-16/proton-cli/internal/skip"
	"github.com/roman-16/proton-cli/internal/ui"
	"github.com/spf13/cobra"
)

type Invocation struct {
	Ctx  context.Context
	App  *app.App
	Args []string
	Cmd  *cobra.Command

	computed bool

	limited bool

	tally *skip.Tally

	linkAuthorised bool

	agreed bool

	through []confirm.Decision

	amended []func(*ui.ResultSpec)
}

func (c *Invocation) AuthorisedByALink() { c.linkAuthorised = true }

func (c *Invocation) Incomplete() ui.IncompleteSpec {
	if c.tally.Count() == 0 {
		return ui.IncompleteSpec{}
	}
	return ui.IncompleteSpec{
		Count:  c.tally.Count(),
		Kind:   string(c.tally.Kind()),
		Hides:  c.tally.Hides(),
		Remedy: remedy(c.tally.Count(), c.tally.Locked(), c.tally.Unindexed()),
	}
}

func remedy(count, locked, unindexed int) string {
	bug := "This is a bug or damaged data - `" + Program + " report` has the details."
	if unindexed > 0 && unindexed == count {
		return "The index holds nothing readable of them - `" + Program + " index delete calendar`, then `" +
			Program + " index create calendar`, reads them anew."
	}
	reactivate := "`" + Program + " account keys reactivate`"
	switch {
	case locked == 0:
		return bug
	case locked == count && count == 1:
		return "It is sealed to a key a password reset locked - " + reactivate + " opens it."
	case locked == count:
		return "They are sealed to keys a password reset locked - " + reactivate + " opens them."
	}
	subject := fmt.Sprintf("%d of them are", locked)
	if locked == 1 {
		subject = "1 of them is"
	}
	return subject + " sealed to keys a password reset locked - " + reactivate +
		" opens those. The rest is a bug or damaged data - `" + Program + " report` has the details."
}

func (c *Invocation) incomplete(err error) error {
	var missing *errs.NotFound
	if !errors.As(err, &missing) || c.tally.Count() == 0 {
		return err
	}
	spec := c.Incomplete()
	missing.Try = append(missing.Try, spec.Sentence(), Program+" report")
	return err
}

func (c *Invocation) UI() *ui.UI { return c.App.UI }

func (c *Invocation) Changed(flag string) bool {
	return c.Cmd != nil && c.Cmd.Flags().Changed(flag)
}

func (c *Invocation) preview(spec *ui.ResultSpec) error {
	spec.DryRun = true
	if c.linkAuthorised {
		return nil
	}
	if c.Cmd != nil && c.Cmd.Annotations[SignedOut] != "" {
		return nil
	}
	return c.App.Authenticate(c.Ctx)
}

type Step func(*Invocation) error

type Handler func(*Invocation) error

func StepExpand(c *Invocation) error {
	out := make([]string, len(c.Args))
	for i, a := range c.Args {
		full, err := Expand(c.App, a)
		if err != nil {
			return err
		}
		out[i] = full
	}
	c.Args = out
	return nil
}

func Run(steps []Step, h Handler) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		ctx, tally := skip.With(cmd.Context())
		c := &Invocation{Ctx: ctx, App: app.From(ctx), Args: args, Cmd: cmd, tally: tally}
		done := c.UI().Working()
		defer done()
		if err := gate(c); err != nil {
			return errs.Bug(err)
		}
		for _, s := range steps {
			if err := s(c); err != nil {
				return errs.Bug(c.incomplete(c.offered(err)))
			}
		}
		return errs.Bug(c.incomplete(c.offered(h(c))))
	}
}

func (c *Invocation) offered(err error) error {
	var amb *errs.Ambiguous
	if !errors.As(err, &amb) {
		return err
	}
	seen := make([]idcache.Entry, 0, len(amb.Candidates))
	for _, candidate := range amb.Candidates {
		seen = append(seen, idcache.Entry{Collection: Holding(c.Cmd), Ref: candidate.ID})
	}
	c.remember(seen)
	return err
}

func List[T any](c *Invocation, spec ui.TableSpec[T], items []T) error {
	spec.Skipped = c.Incomplete()
	var seen []idcache.Entry
	for _, it := range items {
		row := showing{in: Holding(c.Cmd)}
		for _, col := range spec.Columns {
			if col.Cell == nil {
				continue
			}
			row.cell(col.ID, col.Ref, col.Handle, col.Cell(it))
		}
		if err := row.agrees(it); err != nil {
			return err
		}
		seen = append(seen, row.entries()...)
	}
	c.remember(seen)
	return ui.Table(c.UI(), spec, items)
}

func Watch[T any](c *Invocation, spec ui.StreamSpec[T], run func(emit func(T) error) error) error {
	mine := Holding(c.Cmd)
	stream := ui.Open(c.UI(), spec)
	return run(func(item T) error {
		row := showing{in: mine}
		for _, col := range spec.Columns {
			if col.Cell == nil {
				continue
			}
			row.cell(col.ID, col.Ref, col.Handle, col.Cell(item))
		}
		if err := row.agrees(item); err != nil {
			return err
		}
		c.remember(row.entries())
		return stream.Emit(item)
	})
}

func Show(c *Invocation, spec ui.RecordSpec) error {
	spec.Skipped = c.Incomplete()
	row := shown(c, spec.Fields)
	if err := row.agrees(spec.Object); err != nil {
		return err
	}
	c.remember(row.entries())
	return ui.Record(c.UI(), spec)
}

func Read(c *Invocation, spec ui.DocumentSpec) error {
	spec.Skipped = c.Incomplete()
	fields := spec.Header
	for _, p := range spec.Parts {
		fields = append(fields, p.Header...)
	}
	row := shown(c, fields)
	if err := row.agrees(spec.Object); err != nil {
		return err
	}
	c.remember(row.entries())
	return ui.Document(c.UI(), spec)
}

func shown(c *Invocation, fields []ui.Field) *showing {
	row := &showing{in: Holding(c.Cmd)}
	for _, f := range fields {
		row.cell(f.ID, f.Ref, f.Handle, f.Value)
	}
	return row
}

type showing struct {
	in      string
	refs    []idcache.Entry
	handles []string
	own     string
	hasOwn  bool
}

func (s *showing) cell(id bool, elsewhere string, handle bool, value string) {
	if id && !s.hasOwn {
		s.own, s.hasOwn = value, true
	}
	switch {
	case id || elsewhere != "":
		in := s.in
		if elsewhere != "" {
			in = elsewhere
		}
		s.refs = append(s.refs, idcache.Entry{Collection: in, Ref: value})
	case handle && value != "" && !strings.HasPrefix(value, "("):
		s.handles = append(s.handles, value)
	}
}

func (s *showing) entries() []idcache.Entry {
	if len(s.refs) > 0 {
		s.refs[0].Handles = s.handles
	}
	return s.refs
}

func (s *showing) agrees(object any) error {
	if !s.hasOwn {
		return nil
	}
	raw, err := json.Marshal(object)
	if err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil
	}
	if idOf(fields) == s.own {
		return nil
	}
	for _, inner := range fields {
		var wrapped map[string]json.RawMessage
		if json.Unmarshal(inner, &wrapped) == nil && idOf(wrapped) == s.own {
			return nil
		}
	}
	return fmt.Errorf("%s: the ID shown is %s, but the JSON id is %s", s.in, s.own, idOf(fields))
}

func idOf(fields map[string]json.RawMessage) string {
	raw, ok := fields["id"]
	if !ok {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	return string(raw)
}

func (c *Invocation) Mention(id string) string {
	c.remember([]idcache.Entry{{Collection: Holding(c.Cmd), Ref: id}})
	return ui.Short(id, c.UI().ShortIDs())
}

func (c *Invocation) remember(entries []idcache.Entry) {
	if len(entries) == 0 || c.App == nil || c.App.IDCache == nil {
		return
	}
	_ = c.App.IDCache.Save(entries...)
}

func Mutate(c *Invocation, spec ui.ResultSpec, apply func() error) error {
	if c.App.DryRun {
		if err := c.preview(&spec); err != nil {
			return err
		}
		return c.result(spec)
	}
	if err := consent(c, c.unread(spec)); err != nil {
		return err
	}
	if spec.Count == 0 {
		return c.result(spec)
	}
	if err := apply(); err != nil {
		return err
	}
	return c.result(spec)
}

func (c *Invocation) unread(spec ui.ResultSpec) ui.ResultSpec {
	spec.Skipped = c.Incomplete()
	return spec
}

func (c *Invocation) Amend(change func(*ui.ResultSpec)) { c.amended = append(c.amended, change) }

func (c *Invocation) result(spec ui.ResultSpec) error {
	for _, change := range c.amended {
		change(&spec)
	}
	spec.Limited = c.limited
	return ui.Result(c.UI(), c.unread(spec))
}

func Agree(c *Invocation, spec ui.ResultSpec) error {
	if err := consent(c, spec); err != nil {
		return err
	}
	c.agreed = true
	return nil
}

func consent(c *Invocation, spec ui.ResultSpec) error {
	if c.App.Yes || spec.Count == 0 {
		return nil
	}
	asked := c.asked()
	byPolicy := asked.Outcome == confirm.Ask && !c.agreed
	if !spec.Asks(c.computed) && !byPolicy {
		return nil
	}
	if !c.UI().CanPrompt() {
		refusal := spec.Refusal()
		if byPolicy && !spec.Asks(c.computed) {
			refusal += " " + policyAsks(asked.Class)
		}
		return Fail("%s", refusal).
			Hint("--yes to confirm, or --dry-run to see what it would touch.")
	}
	ok, err := ui.Confirm(c.UI(), spec)
	if err != nil {
		return err
	}
	if !ok {
		return Fail("Cancelled.")
	}
	return nil
}

func Create(c *Invocation, spec ui.ResultSpec, apply func() (string, error)) error {
	spec.Count = 1
	if c.App.DryRun {
		if err := c.preview(&spec); err != nil {
			return err
		}
		return c.result(spec)
	}
	if err := consent(c, c.unread(spec)); err != nil {
		return err
	}
	id, err := apply()
	if err != nil {
		return err
	}
	spec.IDs = []string{id}
	spec.EmitIDs = true
	return c.result(spec)
}

func Expand(a *app.App, reference string) (string, error) {
	if reference == "" || ref.Full(reference) || !ref.Short(reference) {
		return reference, nil
	}
	if a == nil || a.IDCache == nil {
		return reference, nil
	}
	full, err := a.IDCache.Resolve(reference)
	if err == nil {
		return full, nil
	}
	var amb *idcache.AmbiguousError
	if errors.As(err, &amb) {
		candidates := make([]errs.Candidate, 0, len(amb.Candidates))
		for _, id := range amb.Candidates {
			candidates = append(candidates, errs.Candidate{ID: id})
		}
		return "", &errs.Ambiguous{Kind: "cached ID", Ref: reference, Candidates: candidates}
	}
	if errors.Is(err, idcache.ErrNotFound) {
		return reference, nil
	}
	return "", err
}

func ExpandPair(a *app.App, reference string) (first, second string, err error) {
	parts, occurrence := ref.Split(reference)
	suffix := ""
	if occurrence != "" {
		suffix = ref.Occurrence + occurrence
	}
	if len(parts) == 2 {
		first, firstKnown, err := known(a, parts[0])
		if err != nil {
			return "", "", err
		}
		second, secondKnown, err := known(a, parts[1])
		if err != nil {
			return "", "", err
		}
		if firstKnown && secondKnown {
			return first, second + suffix, nil
		}
		return "", reference, nil
	}
	if len(parts) != 1 {
		return "", reference, nil
	}
	id, isID, err := known(a, parts[0])
	if err != nil || !isID {
		return "", reference, err
	}
	if a != nil && a.IDCache != nil {
		if container, ok := a.IDCache.Container(id); ok {
			return container, id + suffix, nil
		}
	}
	return "", id + suffix, nil
}

func known(a *app.App, half string) (string, bool, error) {
	if ref.Full(half) {
		return half, true, nil
	}
	full, err := Expand(a, half)
	if err != nil {
		return "", false, err
	}
	return full, full != half, nil
}

func JoinPair(first, second string) string {
	if first == "" {
		return second
	}
	return ref.Join(first, second)
}

func Dedupe(ss []string) []string {
	seen := make(map[string]struct{}, len(ss))
	out := make([]string, 0, len(ss))
	for _, s := range ss {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func (c *Invocation) Note(format string, a ...any) { c.UI().Notef(format, a...) }

func (c *Invocation) Warn(format string, a ...any) { c.UI().Warnf(format, a...) }

func Fail(format string, a ...any) *errs.Problem { return errs.Problemf(format, a...) }

func Object(c *Invocation, v any) error { return ui.Record(c.UI(), ui.RecordSpec{Object: v}) }

func Attempt[T any](c *Invocation, spec ui.ResultSpec, apply func() ([]T, error)) error {
	if c.App.DryRun {
		if err := c.preview(&spec); err != nil {
			return err
		}
		return c.result(spec)
	}
	if err := consent(c, c.unread(spec)); err != nil {
		return err
	}
	if spec.Count == 0 {
		return c.result(spec)
	}
	skipped, err := apply()
	if err != nil {
		for _, s := range skipped {
			c.Warn("%v", s)
		}
		return err
	}
	spec.Count -= len(skipped)
	spec.IDs = landed(spec.IDs, skipped)
	if err := c.result(spec); err != nil {
		return err
	}
	for _, s := range skipped {
		c.Warn("%v", s)
	}
	return nil
}

func Relocate[T any](c *Invocation, spec ui.ResultSpec, apply func() ([]string, []T, error)) error {
	if c.App.DryRun {
		if err := c.preview(&spec); err != nil {
			return err
		}
		return c.result(spec)
	}
	if err := consent(c, c.unread(spec)); err != nil {
		return err
	}
	if spec.Count == 0 {
		return c.result(spec)
	}
	moved, refused, err := apply()
	if err != nil {
		return err
	}
	spec.Count, spec.IDs, spec.EmitIDs = len(moved), moved, true
	if err := c.result(spec); err != nil {
		return err
	}
	for _, r := range refused {
		c.Warn("%v", r)
	}
	return nil
}

type namesWhatItSkipped interface{ SkippedID() string }

func landed[T any](ids []string, skipped []T) []string {
	gone := map[string]bool{}
	for _, s := range skipped {
		if named, ok := any(s).(namesWhatItSkipped); ok {
			gone[named.SkippedID()] = true
		}
	}
	if len(gone) == 0 {
		return ids
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if !gone[id] {
			out = append(out, id)
		}
	}
	return out
}
