package ical

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func vienna(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatalf("Europe/Vienna: %v", err)
	}
	return loc
}

func readingIn(t *testing.T, loc *time.Location) {
	t.Helper()
	saved := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = saved })
}

func weekly(t *testing.T, rule string, day int) VEvent {
	t.Helper()
	loc := vienna(t)
	readingIn(t, loc)
	start := time.Date(2026, 10, day, 9, 0, 0, 0, loc)
	return VEvent{
		UID:     "uid-1",
		Summary: "Standup",
		Start:   Timed(start, "Europe/Vienna"),
		End:     Timed(start.Add(15*time.Minute), "Europe/Vienna"),
		RRule:   rule,
	}
}

func TestOccurrencesKeepTheWallClockAcrossADaylightSavingChange(t *testing.T) {
	loc := vienna(t)
	v := weekly(t, "FREQ=WEEKLY;COUNT=4", 12)
	occs, err := v.Occurrences(Days(date(loc, 2026, time.October, 1), date(loc, 2026, time.November, 30)))
	if err != nil {
		t.Fatal(err)
	}
	if len(occs) != 4 {
		t.Fatalf("got %d occurrences, want 4", len(occs))
	}
	for i, o := range occs {
		if got := o.Start.Wall().Format("15:04"); got != "09:00" {
			t.Errorf("occurrence %d starts at %s, want 09:00", i+1, got)
		}
		if o.Number != i+1 {
			t.Errorf("occurrence %d is numbered %d", i+1, o.Number)
		}
		if o.End.Time.Sub(o.Start.Time) != 15*time.Minute {
			t.Errorf("occurrence %d lasts %v", i+1, o.End.Time.Sub(o.Start.Time))
		}
	}
	if _, offsetFirst := occs[0].Start.Time.Zone(); true {
		_, offsetLast := occs[3].Start.Time.Zone()
		if offsetFirst == offsetLast {
			t.Skip("this zone does not change offset in the tested window")
		}
	}
}

func TestOccurrencesIncludeAnEventThatReachesIntoTheWindow(t *testing.T) {
	loc := vienna(t)
	start := time.Date(2026, 4, 16, 9, 0, 0, 0, loc)
	v := VEvent{
		UID: "u", Summary: "Conference",
		Start: Timed(start, "Europe/Vienna"),
		End:   Timed(start.Add(72*time.Hour), "Europe/Vienna"),
	}
	occs, err := v.Occurrences(Days(date(loc, 2026, time.April, 17), date(loc, 2026, time.April, 17)))
	if err != nil {
		t.Fatal(err)
	}
	if len(occs) != 1 {
		t.Fatalf("an event spanning the window was not reported: %+v", occs)
	}
}

func TestOccurrencesSkipExclusionsButNotTheirNumbers(t *testing.T) {
	// COUNT counts what the rule generates, so an excluded date still takes its
	// place: truncating a counted rule depends on that.
	loc := vienna(t)
	v := weekly(t, "FREQ=WEEKLY;COUNT=4", 12)
	v.ExDates = []DateTime{Timed(time.Date(2026, 10, 19, 9, 0, 0, 0, loc), "Europe/Vienna")}
	occs, err := v.Occurrences(Days(date(loc, 2026, time.October, 1), date(loc, 2026, time.November, 30)))
	if err != nil {
		t.Fatal(err)
	}
	if len(occs) != 3 {
		t.Fatalf("got %d occurrences, want 3 with one excluded", len(occs))
	}
	if occs[1].Number != 3 {
		t.Errorf("the occurrence after the excluded one is numbered %d, want 3", occs[1].Number)
	}
}

func TestOccurrencesReadsOrdinalBydayRules(t *testing.T) {
	loc := vienna(t)
	v := weekly(t, "FREQ=MONTHLY;BYDAY=2MO;COUNT=3", 12)
	occs, err := v.Occurrences(Days(date(loc, 2026, time.January, 1), date(loc, 2027, time.June, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if len(occs) != 3 {
		t.Fatalf("got %d occurrences, want 3", len(occs))
	}
	for _, o := range occs {
		w := o.Start.Wall()
		if w.Weekday() != time.Monday || w.Day() > 14 || w.Day() < 8 {
			t.Errorf("%s is not the second Monday of its month", w.Format("2006-01-02"))
		}
	}
}

func TestOccurrencesOfAnAllDaySeries(t *testing.T) {
	loc := vienna(t)
	day := time.Date(2026, 4, 16, 0, 0, 0, 0, time.UTC)
	v := VEvent{
		UID: "u", Start: Day(day), End: Day(day.AddDate(0, 0, 1)),
		RRule: "FREQ=DAILY;COUNT=3",
	}
	occs, err := v.Occurrences(Days(date(loc, 2026, time.April, 16), date(loc, 2026, time.April, 26)))
	if err != nil {
		t.Fatal(err)
	}
	if len(occs) != 3 {
		t.Fatalf("got %d occurrences, want 3", len(occs))
	}
	if !occs[0].Start.AllDay || occs[0].Start.String() != "2026-04-16" {
		t.Errorf("first occurrence = %+v", occs[0].Start)
	}
	if occs[2].Start.String() != "2026-04-18" {
		t.Errorf("third occurrence = %s", occs[2].Start.String())
	}
}

func TestOccurrencesOfAnAllDaySeriesStopAtTheLastDay(t *testing.T) {
	loc := vienna(t)
	start := time.Date(2026, 8, 14, 0, 0, 0, 0, time.UTC)
	v := VEvent{UID: "u", Start: Day(start), RRule: "FREQ=DAILY;COUNT=5"}

	occ, err := v.Occurrences(Days(date(loc, 2026, time.August, 14), date(loc, 2026, time.August, 14)))
	if err != nil {
		t.Fatal(err)
	}
	if len(occ) != 1 {
		t.Fatalf("a one-day window reported %d occurrences, want 1", len(occ))
	}
	if got := occ[0].Start.String(); got != "2026-08-14" {
		t.Errorf("the occurrence reported is %s, want the day asked for", got)
	}
	if got := occ[0].End.String(); got != "2026-08-15" {
		t.Errorf("the occurrence ends %s, want the midnight after its day", got)
	}

	two, err := v.Occurrences(Days(date(loc, 2026, time.August, 14), date(loc, 2026, time.August, 15)))
	if err != nil {
		t.Fatal(err)
	}
	if len(two) != 2 {
		t.Errorf("a two-day window reported %d occurrences, want 2", len(two))
	}
}

func TestOccurrenceAtFindsAnInstanceAndItsNumber(t *testing.T) {
	v := weekly(t, "FREQ=WEEKLY;COUNT=8", 12)
	at, err := v.ParseOccurrence("2026-10-26T09:00")
	if err != nil {
		t.Fatal(err)
	}
	occ, ok, err := v.OccurrenceAt(at)
	if err != nil || !ok {
		t.Fatalf("OccurrenceAt: ok=%v err=%v", ok, err)
	}
	if occ.Number != 3 {
		t.Errorf("occurrence number = %d, want 3", occ.Number)
	}

	missing, err := v.ParseOccurrence("2026-10-27T09:00")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := v.OccurrenceAt(missing); ok {
		t.Error("OccurrenceAt found an instance the rule does not generate")
	}
}

func TestParseOccurrenceReadsTheReferenceInTheFrameItWasPrintedIn(t *testing.T) {
	loc := vienna(t)
	v := weekly(t, "FREQ=WEEKLY", 12)
	at, err := v.ParseOccurrence("2026-10-19T09:00")
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 10, 19, 9, 0, 0, 0, loc); !at.Time.Equal(want) {
		t.Errorf("ParseOccurrence = %v, want %v", at.Time, want)
	}
	if at.TZID != "Europe/Vienna" {
		t.Errorf("ParseOccurrence lost the anchor: %+v", at)
	}
}

func TestExcludeOccurrenceWritesTheExclusionInTheSeriesZone(t *testing.T) {
	// A bare UTC exclusion does not cancel an instance of a zone-anchored series,
	// so the "deleted" occurrence would keep coming back.
	v := weekly(t, "FREQ=WEEKLY;COUNT=4", 12)
	at, _ := v.ParseOccurrence("2026-10-19T09:00")
	excluded, changed := v.ExcludeOccurrence(at)
	if !changed {
		t.Fatal("ExcludeOccurrence reported no change")
	}
	if len(excluded.ExDates) != 1 || excluded.ExDates[0].TZID != "Europe/Vienna" {
		t.Fatalf("exclusion = %+v", excluded.ExDates)
	}
	if excluded.RRule != v.RRule {
		t.Errorf("excluding one occurrence changed the rule: %q", excluded.RRule)
	}
	if _, changed := excluded.ExcludeOccurrence(at); changed {
		t.Error("excluding the same occurrence twice added a second exclusion")
	}
}

func TestExcludeOccurrenceKeepsExclusionsSorted(t *testing.T) {
	v := weekly(t, "FREQ=WEEKLY;COUNT=4", 12)
	late, _ := v.ParseOccurrence("2026-11-02T09:00")
	early, _ := v.ParseOccurrence("2026-10-19T09:00")
	out, _ := v.ExcludeOccurrence(late)
	out, _ = out.ExcludeOccurrence(early)
	if len(out.ExDates) != 2 || !out.ExDates[0].Time.Before(out.ExDates[1].Time) {
		t.Errorf("exclusions are not sorted: %+v", out.ExDates)
	}
}

func TestTruncateBeforeShortensACountedRule(t *testing.T) {
	v := weekly(t, "FREQ=WEEKLY;COUNT=8", 12)
	at, _ := v.ParseOccurrence("2026-10-26T09:00")
	out, ok := v.TruncateBefore(at, 3)
	if !ok {
		t.Fatal("TruncateBefore refused a mid-series split")
	}
	if out.RRule != "FREQ=WEEKLY;COUNT=2" {
		t.Errorf("rule = %q, want COUNT=2", out.RRule)
	}
}

func TestTruncateBeforeRefusesTheFirstOccurrence(t *testing.T) {
	v := weekly(t, "FREQ=WEEKLY;COUNT=8", 12)
	at, _ := v.ParseOccurrence("2026-10-12T09:00")
	if _, ok := v.TruncateBefore(at, 1); ok {
		t.Error("TruncateBefore accepted the first occurrence")
	}
}

func TestTruncateBeforeReplacesAnExistingUntil(t *testing.T) {
	v := weekly(t, "FREQ=WEEKLY;UNTIL=20261231T225959Z", 12)
	at, _ := v.ParseOccurrence("2026-10-26T09:00")
	out, ok := v.TruncateBefore(at, 3)
	if !ok {
		t.Fatal("TruncateBefore refused")
	}
	if out.RRule != "FREQ=WEEKLY;UNTIL=20261025T225959Z" {
		t.Errorf("rule = %q", out.RRule)
	}
}

func TestTruncateBeforeDropsACountWhenItSetsAnUntil(t *testing.T) {
	v := weekly(t, "FREQ=WEEKLY;INTERVAL=2", 12)
	at, _ := v.ParseOccurrence("2026-10-26T09:00")
	out, _ := v.TruncateBefore(at, 2)
	if RuleValue(out.RRule, "INTERVAL") != "2" {
		t.Errorf("truncating lost part of the rule: %q", out.RRule)
	}
	if RuleValue(out.RRule, "COUNT") != "" {
		t.Errorf("rule kept a count alongside an until: %q", out.RRule)
	}
}

func TestAsOverrideNamesTheInstanceAndCarriesNoRule(t *testing.T) {
	series := weekly(t, "FREQ=WEEKLY;COUNT=8", 12)
	series.ExDates = []DateTime{series.Start}
	at, _ := series.ParseOccurrence("2026-10-26T09:00")

	edited := series
	edited.Summary = "Standup (long)"
	out := edited.AsOverride(series, at)

	if out.UID != series.UID {
		t.Errorf("an override must keep the series identity, got %q", out.UID)
	}
	if out.RecurrenceID == nil || !out.RecurrenceID.Equal(at) {
		t.Errorf("recurrence id = %+v", out.RecurrenceID)
	}
	if out.RecurrenceID.TZID != "Europe/Vienna" {
		t.Errorf("recurrence id lost the series anchor: %+v", out.RecurrenceID)
	}
	if out.RRule != "" || out.ExDates != nil {
		t.Errorf("an override carries recurrence of its own: %+v", out)
	}
}

func TestAsFutureSeriesDerivesAUIDAndReducesTheCount(t *testing.T) {
	series := weekly(t, "FREQ=WEEKLY;COUNT=8", 12)
	at, _ := series.ParseOccurrence("2026-10-26T09:00")
	out, _ := series.AsFutureSeries(series, at, 3, false)
	if out.UID == series.UID {
		t.Error("the remainder of a split must have its own identity")
	}
	if out.UID != "uid-1_R20261026T090000" {
		t.Errorf("UID = %q", out.UID)
	}
	if out.RRule != "FREQ=WEEKLY;COUNT=6" {
		t.Errorf("rule = %q, want the remaining count", out.RRule)
	}
	if out.Sequence != 0 {
		t.Errorf("a new series starts at sequence 0, got %d", out.Sequence)
	}
}

func TestFutureUIDDoesNotStackOffsets(t *testing.T) {
	at := Timed(time.Date(2026, 10, 26, 9, 0, 0, 0, time.UTC), "")
	once := FutureUID("uid-1@proton-cli", at)
	twice := FutureUID(once, at)
	if once != twice {
		t.Errorf("splitting twice stacked offsets: %q then %q", once, twice)
	}
	if once != "uid-1_R20261026T090000@proton-cli" {
		t.Errorf("FutureUID = %q", once)
	}
}

func TestNextSequenceRisesOnlyForABreakingChange(t *testing.T) {
	old := weekly(t, "FREQ=WEEKLY;COUNT=8", 12)
	old.Sequence = 4

	renamed := old
	renamed.Summary = "New name"
	if got := NextSequence(old, renamed); got != 4 {
		t.Errorf("renaming bumped the sequence to %d; attendees do not need telling", got)
	}

	moved := old
	moved.Start = Timed(old.Start.Time.Add(time.Hour), old.Start.TZID)
	if got := NextSequence(old, moved); got != 5 {
		t.Errorf("moving the event left the sequence at %d", got)
	}

	rezoned := old
	rezoned.Start = Timed(old.Start.Time, "America/New_York")
	if got := NextSequence(old, rezoned); got != 5 {
		t.Errorf("a series read in another zone left the sequence at %d", got)
	}

	shortened := old
	shortened.RRule = "FREQ=WEEKLY;COUNT=3"
	if got := NextSequence(old, shortened); got != 4 {
		t.Errorf("shortening the tail bumped the sequence to %d", got)
	}

	for rule, want := range map[string]int{
		"FREQ=WEEKLY;COUNT=9":                5,
		"FREQ=WEEKLY":                        5,
		"FREQ=WEEKLY;UNTIL=20260501T000000Z": 4,
		"FREQ=WEEKLY;UNTIL=20271231T000000Z": 5,
		"COUNT=8;FREQ=WEEKLY":                4,
	} {
		ended := old
		ended.RRule = rule
		if got := NextSequence(old, ended); got != want {
			t.Errorf("%s in place of %s gives sequence %d, want %d", rule, old.RRule, got, want)
		}
	}
	endless := old
	endless.RRule = "FREQ=WEEKLY"
	if got := NextSequence(endless, old); got != 4 {
		t.Errorf("giving an endless series an end bumped the sequence to %d", got)
	}

	repatterned := old
	repatterned.RRule = "FREQ=DAILY;COUNT=8"
	if got := NextSequence(old, repatterned); got != 5 {
		t.Errorf("changing the pattern left the sequence at %d", got)
	}
}

func TestASeriesKeepsItsDatesUntilItsTimesOrPatternChange(t *testing.T) {
	old := weekly(t, "FREQ=WEEKLY;BYDAY=TH;COUNT=8", 12)
	changed := func(change func(*VEvent)) VEvent {
		v := old
		change(&v)
		return v
	}
	for _, tc := range []struct {
		name string
		now  VEvent
		want bool
	}{
		{"nothing", old, true},
		{"its title", changed(func(v *VEvent) { v.Summary = "New name" }), true},
		{"a later end", changed(func(v *VEvent) { v.RRule = "FREQ=WEEKLY;BYDAY=TH" }), true},
		{"the order its rule is written in", changed(func(v *VEvent) { v.RRule = "BYDAY=TH;COUNT=8;FREQ=WEEKLY" }), true},
		{"its weekday", changed(func(v *VEvent) { v.RRule = "FREQ=WEEKLY;BYDAY=FR;COUNT=8" }), false},
		{"no rule at all", changed(func(v *VEvent) { v.RRule = "" }), false},
		{"its length", changed(func(v *VEvent) { v.End = Timed(v.End.Time.Add(time.Hour), v.End.TZID) }), false},
		{"its zone", changed(func(v *VEvent) { v.Start = Timed(v.Start.Time, "America/New_York") }), false},
	} {
		if got := KeepsItsDates(old, tc.now); got != tc.want {
			t.Errorf("changing %s: keeps its dates %v, want %v", tc.name, got, tc.want)
		}
	}
	whole := VEvent{Start: Day(time.Date(2026, 4, 16, 0, 0, 0, 0, time.UTC))}
	spelled := whole
	spelled.End = Day(time.Date(2026, 4, 17, 0, 0, 0, 0, time.UTC))
	if !KeepsItsDates(whole, spelled) {
		t.Error("a whole day given the end it had without saying so counts as moved")
	}
}

func TestOccurrencesOfANonRecurringEventIsItself(t *testing.T) {
	loc := vienna(t)
	start := time.Date(2026, 4, 16, 9, 0, 0, 0, loc)
	v := VEvent{UID: "u", Start: Timed(start, "Europe/Vienna"), End: Timed(start.Add(time.Hour), "Europe/Vienna")}
	occs, err := v.Occurrences(Days(date(loc, 2026, time.April, 15), date(loc, 2026, time.April, 17)))
	if err != nil {
		t.Fatal(err)
	}
	if len(occs) != 1 || occs[0].Number != 1 {
		t.Errorf("Occurrences = %+v", occs)
	}
}

func TestCountOccurrencesCountsWhatEnds(t *testing.T) {
	for _, tc := range []struct {
		name string
		rule string
		want *int
	}{
		{"a rule saying how many times", "FREQ=DAILY;COUNT=12", ptr(12)},
		{"a rule saying when it stops", "FREQ=DAILY;UNTIL=20261231T225959Z", ptr(81)},
		{"a rule saying neither", "FREQ=DAILY", nil},
	} {
		v := weekly(t, tc.rule, 12)
		got, err := v.CountOccurrences()
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		switch {
		case tc.want == nil && got != nil:
			t.Errorf("%s: counted %d, want no count at all", tc.name, *got)
		case tc.want != nil && got == nil:
			t.Errorf("%s: no count, want %d", tc.name, *tc.want)
		case tc.want != nil && *got != *tc.want:
			t.Errorf("%s: counted %d, want %d", tc.name, *got, *tc.want)
		}
	}
}

func TestCountOccurrencesLeavesOutTheCancelledOnes(t *testing.T) {
	v := weekly(t, "FREQ=WEEKLY;COUNT=10", 12)
	v.ExDates = []DateTime{v.Start.At(v.Start.Wall().AddDate(0, 0, 7))}
	got, err := v.CountOccurrences()
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || *got != 9 {
		t.Errorf("CountOccurrences = %v, want 9", got)
	}
}

func TestAWalkThatRunsOutOfRoomSaysSo(t *testing.T) {
	v := weekly(t, "FREQ=MINUTELY", 12)
	if err := v.Walk(func(Occurrence) bool { return true }); !errors.Is(err, ErrTooManyOccurrences) {
		t.Errorf("Walk err = %v, want ErrTooManyOccurrences", err)
	}
}

func ptr(n int) *int { return &n }

func TestOccurrenceAtStillFindsACancelledInstance(t *testing.T) {
	v := weekly(t, "FREQ=WEEKLY;COUNT=4", 12)
	at, err := v.ParseOccurrence("2026-10-19T09:00")
	if err != nil {
		t.Fatal(err)
	}
	cancelled, changed := v.ExcludeOccurrence(at)
	if !changed {
		t.Fatal("ExcludeOccurrence reported no change")
	}

	occ, ok, err := cancelled.OccurrenceAt(at)
	if err != nil || !ok {
		t.Fatalf("OccurrenceAt on a cancelled instance: ok=%v err=%v", ok, err)
	}
	if occ.Number != 2 {
		t.Errorf("the cancelled instance is numbered %d, want 2", occ.Number)
	}
	if _, changed := cancelled.ExcludeOccurrence(at); changed {
		t.Error("cancelling the same instance twice added a second exclusion")
	}
	loc := vienna(t)
	occs, err := cancelled.Occurrences(Days(date(loc, 2026, time.October, 1), date(loc, 2026, time.November, 30)))
	if err != nil {
		t.Fatal(err)
	}
	if len(occs) != 3 {
		t.Errorf("a window listed %d occurrences, want the cancelled one hidden", len(occs))
	}
}

func TestASplitCountsANewCountFromTheCut(t *testing.T) {
	series := weekly(t, "FREQ=WEEKLY;COUNT=10", 5)
	at := series.Start.At(series.Start.Time.AddDate(0, 0, 28))
	given := series
	given.RRule = "FREQ=WEEKLY;COUNT=2"
	if got, _ := given.AsFutureSeries(series, at, 5, true); got.RRule != "FREQ=WEEKLY;COUNT=2" {
		t.Errorf("a new COUNT became %q, want it kept as given", got.RRule)
	}
	if got, _ := series.AsFutureSeries(series, at, 5, false); got.RRule != "FREQ=WEEKLY;COUNT=6" {
		t.Errorf("the series' own COUNT became %q, want what is left of it", got.RRule)
	}
	same := series
	if got, _ := same.AsFutureSeries(series, at, 5, true); got.RRule != "FREQ=WEEKLY;COUNT=10" {
		t.Errorf("a COUNT given anew that equals the old one became %q, want it kept as given", got.RRule)
	}
}

func TestASplitKeepsEachCancellationOnItsSide(t *testing.T) {
	series := weekly(t, "FREQ=WEEKLY;COUNT=10", 5)
	week := func(n int) DateTime { return series.Start.At(series.Start.Time.AddDate(0, 0, 7*n)) }
	series.ExDates = []DateTime{week(1), week(6)}
	head, ok := series.TruncateBefore(week(4), 5)
	if !ok || len(head.ExDates) != 1 || !head.ExDates[0].Equal(week(1)) {
		t.Errorf("the first part keeps %v, want the cancellation before the cut", head.ExDates)
	}
	later := series
	later.Start = week(4).At(week(4).Time.Add(time.Hour))
	later.End = week(4).At(week(4).Time.Add(75 * time.Minute))
	tail, _ := later.AsFutureSeries(series, week(4), 5, false)
	moved := week(6).At(week(6).Time.Add(time.Hour))
	if len(tail.ExDates) != 1 || !tail.ExDates[0].Equal(moved) {
		t.Errorf("the new series cancels %v, want %v", tail.ExDates, moved)
	}
}

func TestAWalkReachesExactlyTheLimit(t *testing.T) {
	series := weekly(t, fmt.Sprintf("FREQ=DAILY;COUNT=%d", maxExpansion), 5)
	n := 0
	if err := series.Walk(func(Occurrence) bool { n++; return true }); err != nil || n != maxExpansion {
		t.Errorf("walked %d (%v), want all %d", n, err, maxExpansion)
	}
}

func TestACountPastWhatFitsIsNoCount(t *testing.T) {
	for _, rule := range []string{"FREQ=DAILY;COUNT=99999999999999999999", "FREQ=DAILY;COUNT=18446744073709551618"} {
		if got := ruleCount(rule); got != 0 {
			t.Errorf("ruleCount(%q) = %d, want 0", rule, got)
		}
	}
}
