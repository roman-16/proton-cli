package ical

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/teambition/rrule-go"
)

// Proton stores a recurring event as one VEVENT carrying a rule. There is no
// endpoint that expands it: every client works out the occurrences itself, which
// is why the same arithmetic lives here.

const maxExpansion = 10_000

var ErrTooManyOccurrences = fmt.Errorf("a rule generating more than %d occurrences", maxExpansion)

type Occurrence struct {
	Number int
	Start  DateTime
	End    DateTime
}

func (v VEvent) Occurrences(w Window) ([]Occurrence, error) {
	var out []Occurrence
	err := v.walk(skipExcluded, func(o Occurrence) (bool, error) {
		if w.Ended(o.Start) {
			return false, nil
		}
		if w.Covers(o.Start, o.End) {
			out = append(out, o)
		}
		return true, nil
	})
	return out, err
}

func (v VEvent) OccurrenceAt(at DateTime) (Occurrence, bool, error) {
	var found Occurrence
	ok := false
	err := v.walk(includeExcluded, func(o Occurrence) (bool, error) {
		if o.Start.Equal(at) {
			found, ok = o, true
			return false, nil
		}
		return !o.Start.Time.After(at.Time), nil
	})
	return found, ok, err
}

func (v VEvent) Walk(visit func(Occurrence) bool) error {
	return v.walk(skipExcluded, func(o Occurrence) (bool, error) { return visit(o), nil })
}

func (v VEvent) Endless() bool {
	return v.Recurring() && RuleValue(v.RRule, "COUNT") == "" && RuleValue(v.RRule, "UNTIL") == ""
}

func (v VEvent) CountOccurrences() (*int, error) {
	if v.Endless() {
		return nil, nil
	}
	if n := ruleCount(v.RRule); n > 0 && len(v.ExDates) == 0 {
		return &n, nil
	}
	n := 0
	if err := v.walk(skipExcluded, func(Occurrence) (bool, error) {
		n++
		return true, nil
	}); err != nil {
		return nil, err
	}
	return &n, nil
}

func (v VEvent) ParseOccurrence(s string) (DateTime, error) {
	if v.Start.AllDay {
		t, err := time.ParseInLocation(refDateLayout, s, time.UTC)
		if err != nil {
			return DateTime{}, fmt.Errorf("%q is not a date (expected YYYY-MM-DD)", s)
		}
		return Day(t), nil
	}
	t, err := ParseWallTime(s, time.Local)
	if err != nil {
		return DateTime{}, fmt.Errorf("%q is not a time (expected YYYY-MM-DDTHH:MM)", s)
	}
	return DateTime{Time: t, TZID: v.Start.TZID}, nil
}

const (
	skipExcluded    = true
	includeExcluded = false
)

func (v VEvent) walk(skip bool, visit func(Occurrence) (bool, error)) error {
	if v.Start.IsZero() {
		return fmt.Errorf("event %s has no start", v.UID)
	}
	start, end := v.Span()
	duration := end.Time.Sub(start.Time)
	if !v.Recurring() {
		_, err := visit(Occurrence{Number: 1, Start: start, End: end})
		return err
	}

	next, err := v.iterator()
	if err != nil {
		return err
	}
	for n := 1; ; n++ {
		t, ok := next()
		if !ok {
			return nil
		}
		if n > maxExpansion {
			return ErrTooManyOccurrences
		}
		at := v.Start.At(t)
		if skip && slices.ContainsFunc(v.ExDates, at.Equal) {
			continue
		}
		carryOn, err := visit(Occurrence{
			Number: n,
			Start:  at,
			End:    v.Start.At(t.Add(duration)),
		})
		if err != nil || !carryOn {
			return err
		}
	}
}

func (v VEvent) iterator() (func() (time.Time, bool), error) {
	opt, err := rrule.StrToROption(v.RRule)
	if err != nil {
		return nil, fmt.Errorf("recurrence rule %q: %w", v.RRule, err)
	}
	opt.Dtstart = v.Start.Wall()
	r, err := rrule.NewRRule(*opt)
	if err != nil {
		return nil, fmt.Errorf("recurrence rule %q: %w", v.RRule, err)
	}
	return r.Iterator(), nil
}

func (v VEvent) ExcludeOccurrence(occ DateTime) (VEvent, bool) {
	exdate := v.Start.At(occ.Time)
	if slices.ContainsFunc(v.ExDates, exdate.Equal) {
		return v, false
	}
	v.ExDates = append(slices.Clone(v.ExDates), exdate)
	v.sortExDates()
	return v, true
}

func (v VEvent) TruncateBefore(occ DateTime, ordinal int) (VEvent, bool) {
	v.ExDates = slices.DeleteFunc(slices.Clone(v.ExDates), func(d DateTime) bool { return !d.Time.Before(occ.Time) })
	if count := ruleCount(v.RRule); count > 0 {
		remaining := ordinal - 1
		if remaining < 1 {
			return v, false
		}
		v.RRule = RuleWith(v.RRule, "COUNT", strconv.Itoa(remaining))
		return v, true
	}
	if ordinal <= 1 {
		return v, false
	}
	v.RRule = RuleWith(RuleWithout(v.RRule, "COUNT"), "UNTIL", UntilValue(v.Start.At(occ.Time)))
	return v, true
}

func (v VEvent) AsOverride(series VEvent, occ DateTime) VEvent {
	id := series.Start.At(occ.Time)
	v.UID = series.UID
	v.RecurrenceID = &id
	v.RRule = ""
	v.ExDates = nil
	return v
}

func (v VEvent) AsFutureSeries(series VEvent, occ DateTime, ordinal int, ruleGiven bool) (VEvent, []DateTime) {
	v.UID = FutureUID(series.UID, series.Start.At(occ.Time))
	v.RecurrenceID = nil
	v.Sequence = 0
	if count := ruleCount(v.RRule); count > 0 && !ruleGiven {
		remaining := count - (ordinal - 1)
		if remaining < 1 {
			v.RRule = ""
		} else {
			v.RRule = RuleWith(v.RRule, "COUNT", strconv.Itoa(remaining))
		}
	}
	v.ExDates = nil
	kept, lost := v.Carried(series, occ)
	v.ExDates = kept
	return v, lost
}

func (v VEvent) Carried(series VEvent, occ DateTime) (kept, lost []DateTime) {
	days := civilDays(occ.Wall(), v.Start.Wall())
	for _, ex := range series.ExDates {
		if ex.Time.Before(occ.Time) {
			continue
		}
		moved := v.Start.onDate(ex.Wall().AddDate(0, 0, days))
		if _, ok, err := v.OccurrenceAt(moved); err == nil && ok {
			kept = append(kept, moved)
			continue
		}
		lost = append(lost, ex)
	}
	return kept, lost
}

func civilDays(from, to time.Time) int {
	a := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	b := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
	return int(b.Sub(a).Hours() / 24)
}

func (d DateTime) onDate(day time.Time) DateTime {
	if d.AllDay {
		return Day(day)
	}
	wall := d.Wall()
	return Timed(time.Date(day.Year(), day.Month(), day.Day(), wall.Hour(), wall.Minute(), wall.Second(), 0, d.Location()), d.TZID)
}

var recurrenceOffset = regexp.MustCompile(`(?:_R\d{8}(?:T\d{6})?)+$`)

func FutureUID(uid string, occ DateTime) string {
	offset := "_R" + occ.Wall().Format(dateLayout)
	if !occ.AllDay {
		offset += "T" + occ.Wall().Format("150405")
	}
	pre, post := uid, ""
	if at := strings.LastIndexByte(uid, '@'); at >= 0 {
		pre, post = uid[:at], uid[at:]
	}
	return recurrenceOffset.ReplaceAllString(pre, "") + offset + post
}

func KeepsItsDates(old, updated VEvent) bool {
	start, end := updated.Span()
	oldStart, oldEnd := old.Span()
	return start.Equal(oldStart) && end.Equal(oldEnd) && start.AllDay == oldStart.AllDay &&
		(!old.Recurring() || start.TZID == oldStart.TZID) &&
		onlyEndsElsewhere(old.RRule, updated.RRule)
}

// Proton refuses a sequence that goes backwards, and a rule with dates the old
// one lacks under the same sequence.
func NextSequence(old, updated VEvent) int {
	if KeepsItsDates(old, updated) && !endsLater(old, updated) {
		return old.Sequence
	}
	return old.Sequence + 1
}

func endsLater(old, updated VEvent) bool {
	if SameRule(old.RRule, updated.RRule) || old.Endless() {
		return false
	}
	if updated.Endless() {
		return true
	}
	old.ExDates, updated.ExDates = nil, nil
	before, err := old.CountOccurrences()
	if err != nil {
		return true
	}
	after, err := updated.CountOccurrences()
	return err != nil || *after > *before
}

func onlyEndsElsewhere(old, updated string) bool {
	if (old == "") != (updated == "") {
		return false
	}
	return SameRule(RuleWithout(old, "COUNT", "UNTIL"), RuleWithout(updated, "COUNT", "UNTIL"))
}

func SameRule(a, b string) bool { return inOrder(a) == inOrder(b) }

func inOrder(rule string) string {
	parts := strings.Split(rule, ";")
	slices.Sort(parts)
	return strings.Join(parts, ";")
}
