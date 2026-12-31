package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/roman-16/proton-cli/internal/ical"
	"github.com/roman-16/proton-cli/internal/proton"
)

func atVienna(t *testing.T, month, day, hour int) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Skipf("Europe/Vienna is not available: %v", err)
	}
	return time.Date(2026, time.Month(month), day, hour, 0, 0, 0, loc)
}

func readingIn(t *testing.T, loc *time.Location) {
	t.Helper()
	saved := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = saved })
}

func seriesStored(t *testing.T, rule string) stored {
	t.Helper()
	start := atVienna(t, 4, 6, 9)
	readingIn(t, start.Location())
	return stored{
		raw: rawEvent{ID: "master", CalendarID: "cal1", UID: "uid-1"},
		model: ical.VEvent{
			UID:     "uid-1",
			Summary: "Standup",
			Start:   ical.Timed(start, "Europe/Vienna"),
			End:     ical.Timed(start.Add(15*time.Minute), "Europe/Vienna"),
			RRule:   rule,
		},
	}
}

func allDayStored(id string, day time.Time) stored {
	return stored{
		raw: rawEvent{ID: id, CalendarID: "cal1", UID: "uid-" + id, FullDay: 1},
		model: ical.VEvent{
			UID:     "uid-" + id,
			Summary: "Public holiday",
			Start:   ical.Day(day),
		},
	}
}

func unreadableStored(at time.Time) stored {
	return stored{
		raw: rawEvent{
			ID: "broken", CalendarID: "cal1",
			StartTime: at.Unix(), EndTime: at.Add(time.Hour).Unix(),
			StartTimezone: "Europe/Vienna", EndTimezone: "Europe/Vienna",
		},
		readErr: errRead,
	}
}

func overrideStored(t *testing.T, at time.Time, title string) stored {
	t.Helper()
	id := ical.Timed(at, "Europe/Vienna")
	return stored{
		raw: rawEvent{ID: "override", CalendarID: "cal1", UID: "uid-1"},
		model: ical.VEvent{
			UID:          "uid-1",
			Summary:      title,
			Start:        ical.Timed(at.Add(90*time.Minute), "Europe/Vienna"),
			End:          ical.Timed(at.Add(120*time.Minute), "Europe/Vienna"),
			RecurrenceID: &id,
		},
	}
}

func daysAtVienna(t *testing.T, fromMonth, fromDay, toMonth, toDay int) ical.Window {
	t.Helper()
	return ical.Days(atVienna(t, fromMonth, fromDay, 0), atVienna(t, toMonth, toDay, 0))
}

func TestExpandTurnsASeriesIntoItsOccurrences(t *testing.T) {
	rows := expand(context.Background(), []stored{seriesStored(t, "FREQ=WEEKLY;COUNT=4")}, daysAtVienna(t, 4, 1, 4, 30))
	if len(rows) != 4 {
		t.Fatalf("got %d rows, want one per occurrence", len(rows))
	}
	for i, r := range rows {
		if r.EventID != "master" {
			t.Errorf("row %d is addressed by %q, want the series", i, r.EventID)
		}
		if r.Occurrence == "" || r.Number != i+1 {
			t.Errorf("row %d = %+v", i, r)
		}
	}
	if rows[0].Occurrence != "2026-04-06T09:00" {
		t.Errorf("first occurrence = %q", rows[0].Occurrence)
	}
}

func TestExpandReportsOnlyTheOccurrencesInTheWindow(t *testing.T) {
	rows := expand(context.Background(), []stored{seriesStored(t, "FREQ=WEEKLY;COUNT=20")}, daysAtVienna(t, 5, 4, 5, 10))
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want one", len(rows))
	}
	if rows[0].Occurrence != "2026-05-04T09:00" {
		t.Errorf("occurrence = %q", rows[0].Occurrence)
	}
}

func TestExpandLetsAnEditedOccurrenceReplaceTheGeneratedOne(t *testing.T) {
	at := atVienna(t, 4, 13, 9)
	rows := expand(context.Background(), []stored{
		seriesStored(t, "FREQ=WEEKLY;COUNT=3"),
		overrideStored(t, at, "Standup (long)"),
	}, daysAtVienna(t, 4, 1, 4, 30))

	if len(rows) != 3 {
		t.Fatalf("got %d rows, want three", len(rows))
	}
	var edited *Event
	for i := range rows {
		if rows[i].Title == "Standup (long)" {
			edited = &rows[i]
		}
	}
	if edited == nil {
		t.Fatal("the edited occurrence is missing from the window")
	}
	if edited.EventID != "master" || edited.StoredID != "override" {
		t.Errorf("the edited occurrence is addressed by %q/%q, want the series and its own record", edited.EventID, edited.StoredID)
	}
	if edited.Occurrence != "2026-04-13T09:00" {
		t.Errorf("the edited occurrence is named %q, want its original start", edited.Occurrence)
	}
	if edited.RRule == "" {
		t.Error("the edited occurrence does not report that it belongs to a series")
	}
	for _, r := range rows {
		if r.Occurrence == "2026-04-13T09:00" && r.Title == "Standup" {
			t.Error("the generated occurrence was reported alongside the edited one")
		}
	}
}

func TestExpandStillReportsAnEventItCannotRead(t *testing.T) {
	at := atVienna(t, 4, 16, 9)
	e := unreadableStored(at)
	rows := expand(context.Background(), []stored{e}, daysAtVienna(t, 4, 16, 4, 16))
	if len(rows) != 1 || rows[0].EventID != "broken" || rows[0].Title != "" {
		t.Errorf("expand = %+v", rows)
	}
	if rows := expand(context.Background(), []stored{e}, daysAtVienna(t, 4, 17, 4, 17)); len(rows) != 0 {
		t.Errorf("an unreadable event was reported outside its window: %+v", rows)
	}
}

func TestExpandReportsOnlyTheOneOffEventsInTheWindow(t *testing.T) {
	holiday := allDayStored("holiday", time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC))
	if rows := expand(context.Background(), []stored{holiday}, daysAtVienna(t, 8, 14, 8, 14)); len(rows) != 0 {
		t.Errorf("an all-day event on the day after the last one was reported: %+v", rows)
	}
	rows := expand(context.Background(), []stored{holiday}, daysAtVienna(t, 8, 15, 8, 15))
	if len(rows) != 1 {
		t.Fatalf("the all-day event is missing from its own day: %+v", rows)
	}
	if !rows[0].AllDay || rows[0].End.Sub(rows[0].Start) != 24*time.Hour {
		t.Errorf("the all-day row runs %v, want a whole day: %+v", rows[0].End.Sub(rows[0].Start), rows[0])
	}
}

func TestExpandReportsOnlyTheEditedOccurrencesInTheWindow(t *testing.T) {
	at := atVienna(t, 4, 13, 9)
	events := []stored{
		seriesStored(t, "FREQ=WEEKLY;COUNT=3"),
		overrideStored(t, at, "Standup (long)"),
	}
	rows := expand(context.Background(), events, daysAtVienna(t, 4, 20, 4, 20))
	for _, r := range rows {
		if r.Title == "Standup (long)" {
			t.Errorf("an edited occurrence outside the window was reported: %+v", r)
		}
	}
}

var errRead = &readError{}

type readError struct{}

func (*readError) Error() string { return "cannot read" }

func TestPatchLeavesUnmentionedFieldsAlone(t *testing.T) {
	start := atVienna(t, 4, 6, 9)
	v := ical.VEvent{
		UID: "u", Summary: "Standup", Location: "Meet", Description: "notes",
		Start: ical.Timed(start, "Europe/Vienna"),
		End:   ical.Timed(start.Add(15*time.Minute), "Europe/Vienna"),
		RRule: "FREQ=WEEKLY;COUNT=4",
		ExDates: []ical.DateTime{
			ical.Timed(start.AddDate(0, 0, 7), "Europe/Vienna"),
		},
	}
	title := "Renamed"
	out := EventPatch{Title: &title}.apply(v)

	if out.Summary != "Renamed" {
		t.Errorf("title = %q", out.Summary)
	}
	if out.Location != "Meet" || out.Description != "notes" {
		t.Errorf("a rename dropped other content: %+v", out)
	}
	if out.RRule != v.RRule {
		t.Errorf("a rename dropped the recurrence: %q", out.RRule)
	}
	if len(out.ExDates) != 1 {
		t.Errorf("a rename dropped the exclusions: %+v", out.ExDates)
	}
	if !out.Start.Equal(v.Start) || out.Start.TZID != v.Start.TZID {
		t.Errorf("a rename moved the event: %+v", out.Start)
	}
}

func TestPatchKeepsTheLengthWhenOnlyTheStartMoves(t *testing.T) {
	v := timedEvent(t, 30*time.Minute)
	moved := ical.Timed(atVienna(t, 4, 6, 12), "Europe/Vienna")
	out := EventPatch{Start: &moved}.apply(v)
	if out.Duration() != 30*time.Minute {
		t.Errorf("duration = %v, want the length it had", out.Duration())
	}
	if !out.Start.Time.Equal(moved.Time) {
		t.Errorf("start = %v", out.Start.Time)
	}
}

func TestPatchTurningAnEventAllDayGivesItAWholeDay(t *testing.T) {
	v := timedEvent(t, 30*time.Minute)
	yes := true
	out := EventPatch{AllDay: &yes}.apply(v)
	if !out.Start.AllDay || !out.End.AllDay {
		t.Fatalf("out = %+v", out)
	}
	if out.Start.String() != "2026-04-06" || out.End.String() != "2026-04-07" {
		t.Errorf("an all-day event runs %s to %s", out.Start.String(), out.End.String())
	}
}

func TestPatchGivingAnAllDayEventATimeOfDayMakesItATimedOne(t *testing.T) {
	v := allDayEvent(t, 4, 6, 1)
	start := ical.Timed(atVienna(t, 4, 6, 13), "Europe/Vienna")
	hour := time.Hour
	out := EventPatch{Start: &start, Duration: &hour}.apply(v)
	if out.Start.AllDay || out.End.AllDay {
		t.Fatalf("the event is still all-day: %+v", out)
	}
	if !out.Start.Time.Equal(start.Time) || out.Duration() != time.Hour {
		t.Errorf("the event runs %v for %v, want 13:00 for an hour", out.Start.Wall(), out.Duration())
	}
	if out.Start.TZID != "Europe/Vienna" {
		t.Errorf("the event is written against %q", out.Start.TZID)
	}
}

func TestPatchMovingByADayLeavesTheKindAndTheClockAlone(t *testing.T) {
	day := ical.Day(atVienna(t, 4, 20, 0))

	timed := EventPatch{Start: &day}.apply(timedEvent(t, 30*time.Minute))
	if timed.Start.AllDay {
		t.Fatalf("a bare day made a meeting all-day: %+v", timed)
	}
	if got := timed.Start.Wall().Format("2006-01-02 15:04"); got != "2026-04-20 09:00" {
		t.Errorf("the meeting moved to %s, want its own time of day on the new day", got)
	}
	if timed.Start.TZID != "Europe/Vienna" || timed.Duration() != 30*time.Minute {
		t.Errorf("a move changed the zone or the length: %+v", timed)
	}

	whole := EventPatch{Start: &day}.apply(allDayEvent(t, 4, 6, 3))
	if !whole.Start.AllDay {
		t.Fatalf("a bare day gave a whole-day event a time of day: %+v", whole)
	}
	if whole.Start.String() != "2026-04-20" || whole.End.String() != "2026-04-23" {
		t.Errorf("the three-day event moved to %s..%s", whole.Start, whole.End)
	}
}

func TestPatchAnchorsToTheZoneTheNewTimeWasWrittenIn(t *testing.T) {
	amsterdam, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Skipf("Europe/Amsterdam is not available: %v", err)
	}
	v := timedEvent(t, 30*time.Minute)

	elsewhere := ical.Timed(time.Date(2026, 4, 20, 13, 0, 0, 0, amsterdam), "Europe/Amsterdam")
	if out := (EventPatch{Start: &elsewhere}).apply(v); out.Start.TZID != "Europe/Amsterdam" {
		t.Errorf("a time written elsewhere left the event on %q", out.Start.TZID)
	}
	day := ical.Day(time.Date(2026, 4, 20, 0, 0, 0, 0, amsterdam))
	if out := (EventPatch{Start: &day}).apply(v); out.Start.TZID != "Europe/Vienna" {
		t.Errorf("a day moved the event to %q, want the zone it was written against", out.Start.TZID)
	}
}

func TestPatchGivingAnAllDayEventMoreDaysEndsItAfterTheLastOne(t *testing.T) {
	threeDays := 3 * 24 * time.Hour
	out := EventPatch{Duration: &threeDays}.apply(allDayEvent(t, 4, 20, 1))
	if out.Start.String() != "2026-04-20" || out.End.String() != "2026-04-23" {
		t.Errorf("a three-day event runs %s to %s", out.Start, out.End)
	}
}

func timedEvent(t *testing.T, dur time.Duration) ical.VEvent {
	t.Helper()
	start := atVienna(t, 4, 6, 9)
	return ical.VEvent{
		UID:   "u",
		Start: ical.Timed(start, "Europe/Vienna"),
		End:   ical.Timed(start.Add(dur), "Europe/Vienna"),
	}
}

func allDayEvent(t *testing.T, month, day, days int) ical.VEvent {
	t.Helper()
	first := ical.Day(atVienna(t, month, day, 0))
	return ical.VEvent{
		UID:   "u",
		Start: first,
		End:   ical.Day(first.Time.AddDate(0, 0, days)),
	}
}

func TestPatchRefusesContradictoryReminderFlags(t *testing.T) {
	raw := rawEvent{Notifications: []rawNotification{{Type: 1, Trigger: "-PT42M"}}}
	kept, err := EventPatch{}.reminders(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 1 || kept[0]["Trigger"] != "-PT42M" {
		t.Errorf("an unmentioned reminder list was not preserved: %v", kept)
	}
	none := []string{}
	cleared, err := EventPatch{Reminders: &none}.reminders(raw)
	if err != nil {
		t.Fatal(err)
	}
	if cleared == nil || len(cleared) != 0 {
		t.Errorf("clearing the reminders produced %v, want an empty list", cleared)
	}
}

func TestPatchCarriesAColourForwardAndWritesTheOneItIsGiven(t *testing.T) {
	had := "#EC3E7C"
	raw := rawEvent{Color: &had}

	kept := EventPatch{}.color(raw)
	if kept == nil || *kept != had {
		t.Errorf("an unmentioned colour became %v, want the one the event had", kept)
	}

	given := "#179FD9"
	set := EventPatch{Color: &given}.color(raw)
	if set == nil || *set != given {
		t.Errorf("the colour given was written as %v, want %s", set, given)
	}

	// An event that never had one keeps having none: Proton reads the field's
	// absence as "drawn in the calendar's colour", and no empty string means that.
	none := EventPatch{}.color(rawEvent{})
	if none != nil {
		t.Errorf("an event with no colour was given %v", *none)
	}
}

func TestSeriesFindsAnOverrideAndTheOnesFromAnInstantOn(t *testing.T) {
	second := atVienna(t, 4, 13, 9)
	third := atVienna(t, 4, 20, 9)
	chain := series{
		master: seriesStored(t, "FREQ=WEEKLY;COUNT=4"),
		overrides: []stored{
			overrideStored(t, second, "second"),
			overrideStored(t, third, "third"),
		},
	}
	chain.overrides[1].raw.ID = "override-3"

	if got := chain.overrideAt(ical.Timed(second, "Europe/Vienna")); got == nil || got.model.Summary != "second" {
		t.Errorf("overrideAt = %+v", got)
	}
	if got := chain.overrideAt(ical.Timed(atVienna(t, 4, 27, 9), "Europe/Vienna")); got != nil {
		t.Errorf("overrideAt found an override that does not exist: %+v", got)
	}
	from := chain.idsFrom(ical.Timed(third, "Europe/Vienna"))
	if len(from) != 1 || from[0] != "override-3" {
		t.Errorf("idsFrom = %v, want only the one at or after the instant", from)
	}
}

func TestAnInvitationInTwoCalendarsKeepsBothCopies(t *testing.T) {
	a := seriesStored(t, "FREQ=WEEKLY;COUNT=2")
	b := a
	b.raw.CalendarID, b.raw.ID = "cal2", "other"
	o := overrideStored(t, a.model.Start.Time, "Edited")
	events := expand(context.Background(), []stored{a, b, o}, daysAtVienna(t, 4, 6, 4, 15))
	if len(events) != 4 {
		t.Fatalf("got %d rows for two separate calendars, want 4", len(events))
	}
	for _, event := range events {
		if event.Title == "Edited" && event.EventID != a.raw.ID {
			t.Error("an edit was attached to the copy in the other calendar")
		}
	}
}

func TestAnEventWhoseGuestsCouldNotBeReadIsNotRewritten(t *testing.T) {
	e := seriesStored(t, "FREQ=WEEKLY;COUNT=2")
	e.guestsErr = errors.New("no key")
	if _, err := e.rewrite(e.model); err == nil || !strings.Contains(err.Error(), "guests") {
		t.Errorf("rewrite = %v, want a refusal naming the guests", err)
	}
}

func TestMovingToADayRefusesATimeThatDoesNotExistThereOrExistsTwice(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	current := ical.Timed(time.Date(2026, 3, 1, 2, 30, 0, 0, loc), "Europe/Vienna")
	for _, day := range []time.Time{time.Date(2026, 3, 29, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)} {
		start := ical.Day(day)
		if _, err := (EventPatch{Start: &start}).Landing(current); err == nil {
			t.Errorf("02:30 on %s was accepted", day.Format("2006-01-02"))
		}
	}
	plain := ical.Day(time.Date(2026, 3, 30, 0, 0, 0, 0, time.UTC))
	if got, err := (EventPatch{Start: &plain}).Landing(current); err != nil || got.Wall().Hour() != 2 {
		t.Errorf("an ordinary day gave %v, %v", got, err)
	}
}

func TestASeriesKeepsWhatWasChangedOnSingleDatesWhileItKeepsItsDates(t *testing.T) {
	series := invitingSeries()
	cancelled := series.Start.At(series.Start.Time.AddDate(0, 0, 14))
	series.ExDates = []ical.DateTime{cancelled}
	rule := func(r string) EventPatch { return EventPatch{RRule: &r} }
	start := func(at time.Time, zone string) EventPatch {
		moved := ical.Timed(at, zone)
		return EventPatch{Start: &moved}
	}
	hour := time.Hour
	for _, tc := range []struct {
		name            string
		patch           EventPatch
		edit, cancelled bool
		drops           []string
	}{
		{"shorter", rule("FREQ=WEEKLY;COUNT=3"), true, true, nil},
		{"longer", rule("FREQ=WEEKLY;COUNT=8"), true, true, nil},
		{"without an end", rule("FREQ=WEEKLY"), true, true, nil},
		{"ended by a date", rule("FREQ=WEEKLY;UNTIL=20261118T225959Z"), true, true, nil},
		{"the same rule, written another way", rule("COUNT=4;FREQ=WEEKLY"), true, true, nil},
		{"the start it has", start(series.Start.Time, "Europe/Vienna"), true, true, nil},
		{"ended between the two", rule("FREQ=WEEKLY;COUNT=2"), true, true, nil},
		{"ended before both", rule("FREQ=WEEKLY;COUNT=1"), false, true, []string{"edited"}},
		{"another weekday", rule("FREQ=WEEKLY;BYDAY=TH"), false, false, []string{"edited", "cancelled"}},
		{"another time", start(series.Start.Time.Add(time.Hour), "Europe/Vienna"), false, false, []string{"edited", "cancelled"}},
		{"another zone", start(series.Start.Time, "America/New_York"), false, false, []string{"edited", "cancelled"}},
		{"another length", EventPatch{Duration: &hour}, false, false, []string{"edited", "cancelled"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, ck, d := inviting(t, series, nil)
			readingIn(t, mustVienna(t))
			d.edited = []rawEvent{editedDate(t, ck)}
			reach, err := s.Series(t.Context(), "cal1", "ev1", "", 20)
			if err != nil {
				t.Fatal(err)
			}
			var drops []string
			dropped, err := reach.Dropped(tc.patch)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range dropped {
				drops = append(drops, e.Change)
			}
			if !slices.Equal(drops, tc.drops) {
				t.Errorf("announced as dropped: %v, want %v", drops, tc.drops)
			}
			if _, err := s.EventUpdate(t.Context(), "cal1", "ev1", tc.patch); err != nil {
				t.Fatal(err)
			}
			if edit := !slices.ContainsFunc(d.synced, func(op map[string]any) bool { return op["ID"] == "edited" }); edit != tc.edit {
				t.Errorf("the edited date is kept: %v, want %v", edit, tc.edit)
			}
			after := written(t, s, ck, d.stored, d.synced[len(d.synced)-1])
			if got := len(after.ExDates) == 1; got != tc.cancelled {
				t.Errorf("the cancelled date is still left out: %v, want %v", got, tc.cancelled)
			}
		})
	}
}

func TestARenameKeepsAnEditOnADateTheRuleDoesNotName(t *testing.T) {
	s, ck, d := inviting(t, invitingSeries(), nil)
	d.edited = []rawEvent{editedDate(t, ck, func(v *ical.VEvent) {
		at := v.RecurrenceID.At(v.RecurrenceID.Time.AddDate(0, 0, 1))
		v.RecurrenceID = &at
	})}
	title := "Daily"
	if _, err := s.EventUpdate(t.Context(), "cal1", "ev1", EventPatch{Title: &title}); err != nil {
		t.Fatal(err)
	}
	for _, op := range d.synced {
		if _, writes := op["Event"]; !writes {
			t.Errorf("%v was removed", op["ID"])
		}
	}
}

func TestAChangeToTheSeriesReachesADateWhereItStillHadTheSeriesValue(t *testing.T) {
	text := func(s string) *string { return &s }
	for _, tc := range []struct {
		name  string
		own   func(*ical.VEvent)
		patch EventPatch
		check func(ical.VEvent) bool
		saved bool
	}{
		{"a title", nil, EventPatch{Title: text("Daily")}, func(v ical.VEvent) bool { return v.Summary == "Daily" }, true},
		{"a title of its own", func(v *ical.VEvent) { v.Summary = "Long one" }, EventPatch{Title: text("Daily")}, nil, false},
		{"a place", nil, EventPatch{Location: text("Room 3")}, func(v ical.VEvent) bool { return v.Location == "Room 3" }, true},
		{"a place of its own", func(v *ical.VEvent) { v.Location = "Room 9" }, EventPatch{Location: text("Room 3")}, nil, false},
		{"a description of its own", func(v *ical.VEvent) { *v = v.WithDescription("Mine") }, EventPatch{Description: text("Bring cake")}, nil, false},
		{"a status of its own", func(v *ical.VEvent) { v.Status = "CONFIRMED" }, EventPatch{Status: text("CANCELLED")}, nil, false},
		{"a description", nil, EventPatch{Description: text("Bring cake")}, func(v ical.VEvent) bool { return v.Description == "Bring cake" }, true},
		{"a status", nil, EventPatch{Status: text("CANCELLED")}, func(v ical.VEvent) bool { return v.Status == "CANCELLED" }, true},
		{
			"a title beside a place of its own", func(v *ical.VEvent) { v.Location = "Room 9" },
			EventPatch{Title: text("Daily"), Location: text("Room 3")},
			func(v ical.VEvent) bool { return v.Summary == "Daily" && v.Location == "Room 9" }, true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, ck, d := inviting(t, invitingSeries(), nil)
			edited := editedDate(t, ck, func(v *ical.VEvent) {
				if tc.own != nil {
					tc.own(v)
				}
			})
			d.edited = []rawEvent{edited}
			before := s.decrypt(t.Context(), ck, edited).model
			if _, err := s.EventUpdate(t.Context(), "cal1", "ev1", tc.patch); err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(d.synced, func(op map[string]any) bool { return op["ID"] == "edited" })
			if (i >= 0) != tc.saved {
				t.Fatalf("the date was written: %v, want %v", i >= 0, tc.saved)
			}
			if i < 0 {
				return
			}
			after := written(t, s, ck, edited, d.synced[i])
			if !tc.check(after) || !after.Start.Equal(before.Start) || !after.RecurrenceID.Equal(*before.RecurrenceID) {
				t.Errorf("after = %+v", after)
			}
		})
	}
}

func TestAColourAndRemindersReachADateThatHadNoneOfItsOwn(t *testing.T) {
	color, own := "#DB60D6", "#3CBB3A"
	reminders := []string{"15m"}
	for _, tc := range []struct {
		name      string
		color     *string
		reminders []rawNotification
		saved     bool
	}{
		{"neither of its own", nil, nil, true},
		{"both of its own", &own, []rawNotification{{Type: 1, Trigger: "-PT1H"}}, false},
	} {
		s, ck, d := inviting(t, invitingSeries(), nil)
		edited := editedDate(t, ck)
		edited.Color, edited.Notifications = tc.color, tc.reminders
		d.edited = []rawEvent{edited}
		if _, err := s.EventUpdate(t.Context(), "cal1", "ev1", EventPatch{Color: &color, Reminders: &reminders}); err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(d.synced, func(op map[string]any) bool { return op["ID"] == "edited" })
		if (i >= 0) != tc.saved {
			t.Errorf("%s: the date was written: %v", tc.name, i >= 0)
			continue
		}
		if i < 0 {
			continue
		}
		event := d.synced[i]["Event"].(map[string]any)
		if got := event["Color"].(*string); got == nil || *got != color || len(event["Notifications"].([]map[string]any)) != 1 {
			t.Errorf("%s: %v, %v", tc.name, got, event["Notifications"])
		}
	}
}

func TestRemindersStayOffADateOfAnotherKindOfDay(t *testing.T) {
	reminders := []string{"15m"}
	s, ck, d := inviting(t, invitingSeries(), nil)
	d.edited = []rawEvent{editedDate(t, ck, func(v *ical.VEvent) { v.Start, v.End = ical.Day(v.Start.Time), ical.DateTime{} })}
	if _, err := s.EventUpdate(t.Context(), "cal1", "ev1", EventPatch{Reminders: &reminders}); err != nil {
		t.Fatal(err)
	}
	if len(d.synced) != 1 {
		t.Errorf("saved %v, want the series alone", d.synced)
	}
}

func TestADateThatOnlyTakesTheColourIsNotMailed(t *testing.T) {
	title, color := "Daily", "#DB60D6"
	s, ck, d := inviting(t, invitingSeries(), nil)
	d.edited = []rawEvent{editedDate(t, ck, func(v *ical.VEvent) { v.Summary = "Long one" })}
	res, err := s.EventUpdate(t.Context(), "cal1", "ev1", EventPatch{Title: &title, Color: &color, Tell: []string{"jane@example.com"}})
	if err != nil || len(d.synced) != 2 || len(res.Mails) != 1 {
		t.Errorf("saved %d, mailed %+v, %v; want both saved and one email", len(d.synced), res, err)
	}
}

func TestADateWrittenWithALongerSeriesIsNoOlderThanIt(t *testing.T) {
	title, longer := "Daily", "FREQ=WEEKLY;COUNT=8"
	series := invitingSeries()
	series.Sequence = 6
	s, ck, d := inviting(t, series, nil)
	edited := editedDate(t, ck)
	d.edited = []rawEvent{edited}
	if _, err := s.EventUpdate(t.Context(), "cal1", "ev1", EventPatch{Title: &title, RRule: &longer}); err != nil || len(d.synced) != 2 {
		t.Fatalf("%v, saved %d", err, len(d.synced))
	}
	whole, date := written(t, s, ck, d.stored, d.synced[0]), written(t, s, ck, edited, d.synced[1])
	if whole.Sequence != 7 || date.Sequence != 7 {
		t.Errorf("the series is at %d and its date at %d, want both at 7", whole.Sequence, date.Sequence)
	}
}

func TestADateThatCannotBeRewrittenIsLeftAndNamed(t *testing.T) {
	title := "Daily"
	s, ck, d := inviting(t, invitingSeries(), nil)
	readingIn(t, mustVienna(t))
	edited := editedDate(t, ck)
	unreadableGuests(&edited)
	d.edited = []rawEvent{edited}
	res, err := s.EventUpdate(t.Context(), "cal1", "ev1", EventPatch{Title: &title})
	if err != nil || len(d.synced) != 1 || !slices.Equal(res.Left, []string{"2026-11-10T11:00"}) {
		t.Errorf("%+v, %v, saved %d; want the series saved and the date named", res, err, len(d.synced))
	}
}

func TestADateTakesTheSeriesCallUnlessItHasOneOfItsOwn(t *testing.T) {
	without := meetEvent().WithoutCall()
	with := meetEvent()
	other := without.WithConference(ical.Conference{ID: "OTHERMEET1", URL: "https://meet.proton.me/join/id-OTHERMEET1#pwd-x", Provider: ical.ProviderMeet, Host: "me@proton.me"})
	for _, tc := range []struct {
		name           string
		date, was, now ical.VEvent
		want           ical.Call
	}{
		{"the series is given one", without, without, with, callOf(with)},
		{"the series loses it", with, with, without, ical.Call{}},
		{"the series loses it, and the date has its own", other, with, without, callOf(other)},
		{"the series is given one, and the date has its own", other, without, with, callOf(other)},
	} {
		if got := inherit(tc.date, tc.was, tc.now); callOf(got) != tc.want || got.ShownDescription() != "Bring the numbers" {
			t.Errorf("%s: %+v, %q", tc.name, callOf(got), got.ShownDescription())
		}
	}
}

func TestALinkOnlyADatesDescriptionHoldsOutlivesANewDescription(t *testing.T) {
	was := meetEvent().WithoutCall()
	now := was.WithDescription("Bring cake")
	date := meetEvent()
	date.Conference = nil
	if got := inherit(date, was, now); callOf(got) != callOf(date) {
		t.Errorf("the date's own link is gone from %q", got.Description)
	}
	if got := inherit(was, was, now); got.Description != "Bring cake" {
		t.Errorf("a date without a link kept %q", got.Description)
	}
}

func TestAMovedSeriesNamesTheSingleChangesItDrops(t *testing.T) {
	master := seriesStored(t, "FREQ=WEEKLY;COUNT=6")
	cancelled := master.model.Start.At(atVienna(t, 4, 13, 9))
	master.model.ExDates = []ical.DateTime{cancelled}
	edited := overrideStored(t, atVienna(t, 4, 20, 9), "Edited")
	r := &Reach{master: master.model, chain: series{master: master, overrides: []stored{edited}}}
	renamed := "Renamed"

	if got, _ := r.Dropped(EventPatch{Title: &renamed}); len(got) != 0 {
		t.Errorf("a new title drops %v, want nothing", got)
	}
	later := master.model.Start.At(master.model.Start.Time.Add(time.Hour))
	got, _ := r.Dropped(EventPatch{Start: &later})
	if len(got) != 2 || got[0].Change != "cancelled" || got[1].Change != "edited" {
		t.Errorf("a new time drops %+v, want the cancellation and the edit", got)
	}

	at := master.model.Start.At(atVienna(t, 4, 13, 9))
	r.at, r.ordinal = &at, 2
	if got, _ := r.Dropped(EventPatch{}); len(got) != 1 || got[0].Change != "edited" {
		t.Errorf("a split keeping the time drops %+v, want only the edit after the cut", got)
	}
}

type answerDoer struct{ body string }

func (d answerDoer) Do(context.Context, proton.Request) (*proton.Response, error) {
	return &proton.Response{Status: 200, Body: []byte(d.body)}, nil
}

func (d answerDoer) Decode(_ context.Context, _ proton.Request, out any) error {
	return json.Unmarshal([]byte(d.body), out)
}

func TestADeleteNeedsNoAnswerButAWriteDoes(t *testing.T) {
	ctx := context.Background()
	quiet := New(answerDoer{`{"Code":1001,"Responses":[]}`}, testKeys(nil))
	if _, err := quiet.syncBatch(ctx, "cal", "member", []syncOp{deleteOp("e1")}, false); err != nil {
		t.Errorf("a delete Proton did not answer for failed: %v", err)
	}
	write := syncOp{"ID": "e2", "Event": map[string]any{}}
	if _, err := quiet.syncBatch(ctx, "cal", "member", []syncOp{deleteOp("e1"), write}, false); err == nil {
		t.Error("a write Proton did not answer for was taken as done")
	}
	answered := New(answerDoer{`{"Code":1001,"Responses":[{"Index":1,"Response":{"Code":1000,"Event":{"ID":"new"}}}]}`}, testKeys(nil))
	got, err := answered.syncBatch(ctx, "cal", "member", []syncOp{deleteOp("e1"), write}, false)
	if err != nil || len(got) != 1 || got[0] != "new" {
		t.Errorf("written = %v (%v), want the write's ID", got, err)
	}
}
