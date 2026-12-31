package live

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCalendarEventsList(t *testing.T) {
	lane(t)
	stdout := runOK(t, "calendar", "events", "list", "--calendar", "Default")
	_ = stdout
}

func TestCalendarEventsCRUDByIDs(t *testing.T) {
	lane(t)
	title := testID() + "-event"
	start := time.Now().Add(48 * time.Hour).Format("2006-01-02T15:04")

	idOut := runOK(t, "calendar", "events", "create",
		"--calendar", "Default",
		"--title", title,
		"--start", start,
		"--duration", "1h")
	eventID := assertBarePairRef(t, idOut, "events create")
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", eventID),
		"calendar", "events", "delete", "--", eventID)

	got := runOK(t, "calendar", "events", "get", "--", eventID)
	assertContains(t, got, title)
	assertField(t, got, "Signature:", "verified")

	runOK(t, "calendar", "events", "update", "--title", title+"-updated", "--location", "Vienna",
		"--", eventID)
	got2 := runOK(t, "calendar", "events", "get", "--", eventID)
	assertContains(t, got2, title+"-updated")
	assertContains(t, got2, "Vienna")
}

func TestCalendarEventsGetByTitleRef(t *testing.T) {
	lane(t)
	title := testID() + "-ref"
	start := time.Now().Add(48 * time.Hour).Format("2006-01-02T15:04")
	idOut := runOK(t, "calendar", "events", "create",
		"--calendar", "Default",
		"--title", title,
		"--start", start,
		"--duration", "30m")
	eventID := strings.TrimSpace(idOut)
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", eventID),
		"calendar", "events", "delete", "--", eventID)

	stdout := runOK(t, "calendar", "events", "get", title)
	assertContains(t, stdout, title)
}

func TestCalendarEventsDeleteByTitleRef(t *testing.T) {
	lane(t)
	title := testID() + "-refdel"
	start := time.Now().Add(48 * time.Hour).Format("2006-01-02T15:04")
	runOK(t, "calendar", "events", "create",
		"--calendar", "Default",
		"--title", title,
		"--start", start,
		"--duration", "15m")

	runOK(t, "calendar", "events", "delete", title)

	_, _, code := run(t, "calendar", "events", "get", title)
	if code != 3 {
		t.Errorf("expected exit 3 after delete, got %d", code)
	}
}

func TestCalendarEventsNotFound(t *testing.T) {
	lane(t)
	_, _, code := run(t, "calendar", "events", "get", "no-such-event-"+testID())
	if code != 3 {
		t.Errorf("expected exit 3 for unknown event, got %d", code)
	}
}

func eventIfStillThere(t *testing.T, calendarID, eventID string) map[string]interface{} {
	t.Helper()
	stdout, _, code := run(t, "--output", "json", "api", "GET", "/calendar/v1/"+calendarID+"/events/"+eventID)
	if code != 0 {
		return nil
	}
	var out map[string]interface{}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("api GET of event %s returned unreadable JSON: %v", eventID, err)
	}
	return out
}

func eventPath(t *testing.T, ref string) string {
	t.Helper()
	cal, ev, ok := strings.Cut(ref, "/")
	if !ok {
		t.Fatalf("expected CALENDAR_ID/EVENT_ID, got %q", ref)
	}
	return "/calendar/v1/" + cal + "/events/" + ev
}

var defaultCalendarID = sync.OnceValues(func() (string, error) {
	stdout, stderr, code, err := runArgs(nil, "--output", "json", "calendar", "settings", "calendars", "list")
	if err != nil || code != 0 {
		return "", fmt.Errorf("list calendars (exit %d): %v %s", code, err, strings.TrimSpace(stderr))
	}
	var env struct {
		Calendars []struct{ ID string } `json:"calendars"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		return "", err
	}
	if len(env.Calendars) == 0 {
		return "", nil
	}
	return env.Calendars[0].ID, nil
})

func firstCalendarID(t *testing.T) string {
	t.Helper()
	id, err := defaultCalendarID()
	if err != nil {
		t.Fatalf("could not read the account's calendars: %v", err)
	}
	if id == "" {
		t.Fatal("an account always has a calendar, and this one lists none")
	}
	return id
}

func TestCalendarEventRecurrenceAndDescription(t *testing.T) {
	lane(t)
	calID := firstCalendarID(t)

	title := testID() + "-evt"
	eventID := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", calID, "--title", title,
		"--description", "quarterly sync", "--start", "2026-08-16T14:00", "--duration", "1h",
		"--rrule", "FREQ=WEEKLY;COUNT=5", "--remind", "15m"))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete %s", eventID),
		"calendar", "events", "delete", eventID)

	got := runOK(t, "calendar", "events", "get", eventID)
	assertContains(t, got, "quarterly sync")
	assertContains(t, got, "FREQ=WEEKLY")
}

func TestCalendarEventReminderNotification(t *testing.T) {
	lane(t)
	calID := firstCalendarID(t)

	title := testID() + "-remind"
	eventID := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", calID, "--title", title,
		"--start", "2026-09-01T09:00", "--duration", "30m", "--remind", "15m"))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete %s", eventID),
		"calendar", "events", "delete", eventID)

	data := runJSON(t, "api", "GET", eventPath(t, eventID))
	ev, _ := data["Event"].(map[string]interface{})
	notifs, _ := ev["Notifications"].([]interface{})
	found := false
	for _, n := range notifs {
		if m, ok := n.(map[string]interface{}); ok {
			if trig, _ := m["Trigger"].(string); trig == "-PT15M" {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("expected a -PT15M notification on the event, got: %v", notifs)
	}
}

func TestCalendarEventWithProtonAttendee(t *testing.T) {
	lane(t)
	calID := firstCalendarID(t)

	title := testID() + "-attendee"
	eventID := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", calID, "--title", title,
		"--start", "2026-08-17T10:00", "--duration", "30m",
		"--attendee", selfEmail()))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete %s", eventID),
		"calendar", "events", "delete", eventID)

	if !looksLikeID(eventID) {
		t.Errorf("expected an event ID on stdout, got %q", eventID)
	}
	runOK(t, "calendar", "events", "get", eventID)
}

func TestCalendarEventWithAttendeeOutsideProton(t *testing.T) {
	lane(t)
	guest := externalRecipient(t)
	calID := firstCalendarID(t)

	title := testID() + "-external-attendee"
	_, stderr, code := run(t, "--confirm", "mail:all=deny", "calendar", "events", "create",
		"--calendar", calID, "--title", title+"-refused",
		"--start", "2026-08-18T10:00", "--duration", "30m",
		"--attendee", guest)
	if code != 6 {
		t.Fatalf("inviting %s with mail turned off exited %d, want 6\nstderr: %s", guest, code, truncateOutput(stderr))
	}
	assertContains(t, stderr, "means sending mail")

	eventID := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", calID, "--title", title,
		"--start", "2026-08-18T10:00", "--duration", "30m",
		"--attendee", guest))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete %s", eventID),
		"calendar", "events", "delete", eventID)

	if !looksLikeID(eventID) {
		t.Fatalf("expected an event ID on stdout, got %q", eventID)
	}
	assertContains(t, runOK(t, "calendar", "events", "get", eventID), guest+" (pending)")
	ev := runJSON(t, "calendar", "events", "get", eventID)
	if got := answerOf(ev, guest); got != "pending" {
		t.Errorf("the guest's answer is %q, want pending: %v", got, ev["attendees"])
	}

	_, stderr = runOKStderr(t, "calendar", "events", "update", "--location", "Room 3", eventID)
	assertContains(t, stderr, "telling "+guest)
	if quiet := runJSON(t, "calendar", "events", "update", "--remind", "15m", eventID); len(emailedBy(quiet)) != 0 {
		t.Errorf("a reminder of your own was emailed to %v", emailedBy(quiet))
	}

	_, stderr, code = run(t, "--confirm", "mail:all=deny", "calendar", "events", "delete", eventID)
	if code != 6 {
		t.Fatalf("deleting it with mail turned off exited %d, want 6\nstderr: %s", code, truncateOutput(stderr))
	}
	assertContains(t, stderr, "about the cancellation means sending mail")
	if told := emailedBy(runJSON(t, "calendar", "events", "delete", eventID)); len(told) != 1 || told[0] != guest {
		t.Errorf("the cancellation went to %v, want %s", told, guest)
	}
	if _, _, code := run(t, "calendar", "events", "get", eventID); code != 3 {
		t.Errorf("the cancelled event is still there (exit %d)", code)
	}
	if findMessage(t, "sent", "Cancelled: "+title) == "" {
		t.Error("no cancellation is among the sent mail")
	}
}

func emailedBy(result map[string]interface{}) []string {
	told, _ := result["emailed"].([]interface{})
	out := make([]string, 0, len(told))
	for _, email := range told {
		s, _ := email.(string)
		out = append(out, s)
	}
	return out
}

func TestCalendarASeriesWithGuestsIsEndedByItsRule(t *testing.T) {
	lane(t)
	title := testID() + "-guests-onwards"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", firstCalendarID(t), "--title", title, "--start", seriesAnchor+"T09:00", "--duration", "15m",
		"--rrule", "FREQ=WEEKLY;COUNT=4", "--attendee", selfEmail(), "--no-meet"))
	cleanupRun(t, "Delete the series: proton calendar events delete "+ref, "calendar", "events", "delete", "--", ref)

	refs := occurrenceRefs(t, title, seriesAnchor, "2027-03-29")
	if len(refs) != 4 {
		t.Fatalf("the series listed %d occurrences, want 4", len(refs))
	}
	for _, args := range [][]string{
		{"calendar", "events", "update", "--onwards", "--title", title + "-late", "--", refs[2]},
		{"calendar", "events", "delete", "--onwards", "--", refs[2]},
	} {
		_, stderr, code := run(t, args...)
		if code != 1 {
			t.Errorf("%v exited %d, want 1", args, code)
		}
		assertContains(t, stderr, "has guests, so --onwards cannot split it")
	}
	if after := occurrenceRefs(t, title, seriesAnchor, "2027-03-29"); len(after) != 4 {
		t.Fatalf("a refused --onwards left %d occurrences, want 4", len(after))
	}

	_, stderr, _ := run(t, "calendar", "events", "delete", "--onwards", "--", refs[2])
	assertContains(t, stderr, `--rrule "FREQ=WEEKLY;COUNT=2"`)
	runOK(t, "calendar", "events", "update", "--rrule", "FREQ=WEEKLY;COUNT=2", "--", ref)
	if after := occurrenceRefs(t, title, seriesAnchor, "2027-03-29"); len(after) != 2 {
		t.Errorf("the rule the refusal names left %d occurrences, want 2", len(after))
	}
	runOK(t, "calendar", "events", "update", "--rrule", "FREQ=WEEKLY;COUNT=3", "--", ref)
	if after := occurrenceRefs(t, title, seriesAnchor, "2027-03-29"); len(after) != 3 {
		t.Errorf("a later end left %d occurrences, want 3", len(after))
	}
}

const seriesAnchor = "2027-03-01"

func occurrencesOf(t *testing.T, title, from, to string) []map[string]interface{} {
	t.Helper()
	rows := runJSONArray(t, "calendar", "events", "list",
		"--calendar", "Default", "--after", from, "--before", to)
	var out []map[string]interface{}
	for _, r := range rows {
		row, ok := r.(map[string]interface{})
		if !ok {
			continue
		}
		if got, _ := row["title"].(string); strings.Contains(got, title) {
			out = append(out, row)
		}
	}
	return out
}

func occurrenceRefs(t *testing.T, title, from, to string) []string {
	t.Helper()
	var out []string
	for _, row := range occurrencesOf(t, title, from, to) {
		ref, _ := row["id"].(string)
		out = append(out, ref)
	}
	return out
}

func createSeries(t *testing.T, title, start, rule string, extra ...string) string {
	t.Helper()
	args := append([]string{
		"calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", start, "--duration", "15m", "--rrule", rule,
	}, extra...)
	ref := strings.TrimSpace(runOK(t, args...))
	if !looksLikePairRef(ref) {
		t.Fatalf("expected CALENDAR_ID/EVENT_ID on stdout, got %q", ref)
	}
	cleanupRun(t, fmt.Sprintf("Delete series: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)
	return ref
}

func TestCalendarRecurringSeriesAppearsOnEveryOccurrence(t *testing.T) {
	lane(t)
	title := testID() + "-weekly"
	createSeries(t, title, seriesAnchor+"T09:00", "FREQ=WEEKLY;COUNT=5")

	all := occurrencesOf(t, title, seriesAnchor, "2027-04-05")
	if len(all) != 5 {
		t.Fatalf("a five-occurrence series listed %d rows", len(all))
	}
	for i, row := range all {
		occ, _ := row["occurrence"].(string)
		if occ == "" {
			t.Errorf("row %d has no occurrence, so it cannot be addressed", i)
		}
		if n, _ := row["occurrence_number"].(float64); int(n) != i+1 {
			t.Errorf("row %d is numbered %v", i, row["occurrence_number"])
		}
	}

	later := occurrencesOf(t, title, "2027-03-22", "2027-03-22")
	if len(later) != 1 {
		t.Fatalf("a window three weeks out listed %d rows, want 1", len(later))
	}
	if occ, _ := later[0]["occurrence"].(string); occ != "2027-03-22T09:00" {
		t.Errorf("the occurrence in that window is %q", occ)
	}
}

func TestCalendarAllDayEventAppearsInAList(t *testing.T) {
	lane(t)
	title := testID() + "-allday"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", "2027-05-04", "--all-day"))
	cleanupRun(t, fmt.Sprintf("Delete all-day event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	rows := occurrencesOf(t, title, "2027-05-04", "2027-05-04")
	if len(rows) != 1 {
		t.Fatalf("an all-day event listed %d rows in its own day, want 1", len(rows))
	}
	if allDay, _ := rows[0]["all_day"].(bool); !allDay {
		t.Error("the row does not report itself as all-day")
	}
	assertContains(t, runOK(t, "calendar", "events", "list",
		"--calendar", "Default", "--after", "2027-05-04", "--before", "2027-05-04"), "all day")
}

func TestCalendarAllDayEventLastsAWholeDay(t *testing.T) {
	lane(t)
	title := testID() + "-allday-span"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", "2027-05-11", "--all-day"))
	cleanupRun(t, fmt.Sprintf("Delete all-day event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	rows := occurrencesOf(t, title, "2027-05-11", "2027-05-11")
	if len(rows) != 1 {
		t.Fatalf("an all-day event listed %d rows in its own day, want 1", len(rows))
	}
	start, _ := rows[0]["start"].(string)
	end, _ := rows[0]["end"].(string)
	from, err := time.Parse(time.RFC3339, start)
	if err != nil {
		t.Fatalf("start %q is not a timestamp: %v", start, err)
	}
	until, err := time.Parse(time.RFC3339, end)
	if err != nil {
		t.Fatalf("end %q is not a timestamp: %v", end, err)
	}
	if from.Format("2006-01-02") != "2027-05-11" {
		t.Errorf("the row starts %s, want the day the event names", start)
	}
	if until.Format("2006-01-02") != "2027-05-12" {
		t.Errorf("the row ends %s, want the midnight after its day", end)
	}
	assertField(t, runOK(t, "calendar", "events", "get", "--", ref), "Duration:", "1d")
}

func TestCalendarAllDayEventGainsAndLosesItsTimeOfDay(t *testing.T) {
	lane(t)
	title := testID() + "-allday-toggle"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", "2027-08-02", "--all-day"))
	cleanupRun(t, fmt.Sprintf("Delete all-day event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	runOK(t, "calendar", "events", "update",
		"--start", "2027-08-02T13:00", "--duration", "45m", "--", ref)
	timed := runOK(t, "calendar", "events", "get", "--", ref)
	assertField(t, timed, "Start:", "2027-08-02 13:00")
	assertField(t, timed, "Duration:", "45m")

	runOK(t, "calendar", "events", "update", "--all-day", "--", ref)
	wholeDay := runOK(t, "calendar", "events", "get", "--", ref)
	assertField(t, wholeDay, "Start:", "2027-08-02 (all day)")
	assertField(t, wholeDay, "Duration:", "1d")

	rows := occurrencesOf(t, title, "2027-08-02", "2027-08-02")
	if len(rows) != 1 {
		t.Fatalf("the event listed %d rows on its own day, want 1", len(rows))
	}
	if allDay, _ := rows[0]["all_day"].(bool); !allDay {
		t.Error("the row does not report itself as all-day again")
	}
}

func TestCalendarAllDayEventEndsOnTheDayNamed(t *testing.T) {
	lane(t)
	title := testID() + "-allday-through"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", "2027-08-09", "--end", "2027-08-11", "--all-day"))
	cleanupRun(t, fmt.Sprintf("Delete all-day event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	assertField(t, runOK(t, "calendar", "events", "get", "--", ref), "Duration:", "3d")
	if rows := occurrencesOf(t, title, "2027-08-11", "2027-08-11"); len(rows) != 1 {
		t.Errorf("the last day named listed %d rows, want the event on it", len(rows))
	}
	if rows := occurrencesOf(t, title, "2027-08-12", "2027-08-12"); len(rows) != 0 {
		t.Errorf("the day after the last one named listed %d rows", len(rows))
	}
}

func TestCalendarEventWithNoLengthTakesTheCalendarsDefault(t *testing.T) {
	lane(t)
	before := runJSON(t, "calendar", "settings", "calendars", "get", "Default")
	defaults, _ := before["defaults"].(map[string]interface{})
	restore, _ := defaults["default_duration_minutes"].(float64)
	if restore <= 0 {
		t.Fatalf("the calendar reports a default duration of %v minutes", restore)
	}
	runOK(t, "calendar", "settings", "calendars", "update", "Default", "--default-duration", "45m")
	cleanupRun(t, fmt.Sprintf("Restore the calendar's default duration: %d minutes", int(restore)),
		"calendar", "settings", "calendars", "update", "Default",
		"--default-duration", fmt.Sprintf("%dm", int(restore)))

	title := testID() + "-default-length"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title, "--start", "2027-08-16T09:00"))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	assertField(t, runOK(t, "calendar", "events", "get", "--", ref), "Duration:", "45m")
}

func TestCalendarListStopsAtTheLastDayNamed(t *testing.T) {
	lane(t)
	series := testID() + "-leak-series"
	seriesRef := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", series,
		"--start", "2027-05-18", "--all-day", "--rrule", "FREQ=DAILY;COUNT=5"))
	cleanupRun(t, fmt.Sprintf("Delete all-day series: proton calendar events delete -- %s", seriesRef),
		"calendar", "events", "delete", "--", seriesRef)

	oneOff := testID() + "-leak-oneoff"
	oneOffRef := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", oneOff,
		"--start", "2027-05-19", "--all-day"))
	cleanupRun(t, fmt.Sprintf("Delete all-day event: proton calendar events delete -- %s", oneOffRef),
		"calendar", "events", "delete", "--", oneOffRef)

	rows := occurrencesOf(t, series, "2027-05-18", "2027-05-18")
	if len(rows) != 1 {
		t.Errorf("a one-day window listed %d occurrences of a daily all-day series, want 1", len(rows))
	}
	if rows := occurrencesOf(t, oneOff, "2027-05-18", "2027-05-18"); len(rows) != 0 {
		t.Errorf("a one-day window listed an all-day event belonging to the next day: %+v", rows)
	}
}

func TestCalendarListIncludesTheLastDayNamed(t *testing.T) {
	lane(t)
	title := testID() + "-lastday"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", "2027-06-10T23:30", "--duration", "15m"))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	if rows := occurrencesOf(t, title, "2027-06-10", "2027-06-10"); len(rows) != 1 {
		t.Errorf("an event late on the last day named listed %d rows, want 1", len(rows))
	}
}

func TestCalendarListCoversMoreDaysThanProtonAnswersAtOnce(t *testing.T) {
	lane(t)
	prefix := testID() + "-wide"
	ends := []struct{ name, day string }{
		{name: "early", day: "2027-09-02"},
		{name: "late", day: "2027-12-28"},
	}
	for _, end := range ends {
		ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
			"--calendar", "Default", "--title", prefix+"-"+end.name,
			"--start", end.day+"T10:00", "--duration", "1h"))
		cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", ref),
			"calendar", "events", "delete", "--", ref)
	}

	rows := occurrencesOf(t, prefix, "2027-09-01", "2027-12-31")
	if len(rows) != 2 {
		t.Fatalf("a four-month window listed %d rows of the two events in it, want both once: %+v", len(rows), rows)
	}
	for _, end := range ends {
		if !slices.ContainsFunc(rows, func(row map[string]interface{}) bool {
			title, _ := row["title"].(string)
			return title == prefix+"-"+end.name
		}) {
			t.Errorf("the %s event is not on the listing", end.name)
		}
	}
}

func TestCalendarUpdatingAnEventKeepsItsReminders(t *testing.T) {
	lane(t)
	title := testID() + "-remind"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", "2027-07-01T09:00", "--duration", "30m", "--remind", "42m"))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	if got := triggersOf(t, ref); !contains(got, "-PT42M") {
		t.Fatalf("the event was created with reminders %v, want -PT42M", got)
	}
	runOK(t, "calendar", "events", "update", "--title", title+"-renamed", "--", ref)
	if got := triggersOf(t, ref); !contains(got, "-PT42M") {
		t.Errorf("renaming the event left it with reminders %v, want -PT42M kept", got)
	}

	runOK(t, "calendar", "events", "update", "--remind", "5m", "--", ref)
	if got := triggersOf(t, ref); !contains(got, "-PT5M") || contains(got, "-PT42M") {
		t.Errorf("--remind left the event with %v, want only -PT5M", got)
	}
	runOK(t, "calendar", "events", "update", "--no-remind", "--", ref)
	if got := triggersOf(t, ref); len(got) != 0 {
		t.Errorf("--no-remind left the event with %v", got)
	}
}

func TestCalendarAnEventKeepsTheColourItWasGiven(t *testing.T) {
	lane(t)
	title := testID() + "-colour"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", "2027-07-02T09:00", "--duration", "30m", "--color", "pacific"))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	if got := colourOf(t, ref); got != "#179FD9" {
		t.Fatalf("the event was created with colour %q, want pacific", got)
	}
	assertContains(t, runOK(t, "calendar", "events", "get", "--", ref), "pacific")
	if got := runJSON(t, "calendar", "events", "get", "--", ref)["color"]; got != "#179FD9" {
		t.Errorf("machine output reports the colour as %v, want #179FD9", got)
	}

	runOK(t, "calendar", "events", "update", "--title", title+"-renamed", "--", ref)
	if got := colourOf(t, ref); got != "#179FD9" {
		t.Errorf("renaming the event left it with colour %q, want pacific kept", got)
	}

	runOK(t, "calendar", "events", "update", "--color", "strawberry", "--", ref)
	if got := colourOf(t, ref); got != "#EC3E7C" {
		t.Errorf("--color left the event with %q, want strawberry", got)
	}

	plain := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title+"-plain",
		"--start", "2027-07-02T11:00", "--duration", "30m"))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", plain),
		"calendar", "events", "delete", "--", plain)
	if got := colourOf(t, plain); got != "" {
		t.Errorf("an event created with no colour has %q", got)
	}
}

func TestCalendarAColourReachesWhatTheReferenceNames(t *testing.T) {
	lane(t)
	const pacific, strawberry, carrot = "#179FD9", "#EC3E7C", "#F78400"
	last := "2027-03-29"
	title := testID() + "-colour-series"
	createSeries(t, title, seriesAnchor+"T11:00", "FREQ=WEEKLY;COUNT=4", "--color", "pacific")

	refs := occurrenceRefs(t, title, seriesAnchor, last)
	if len(refs) != 4 {
		t.Fatalf("the series listed %d occurrences, want 4", len(refs))
	}

	runOK(t, "calendar", "events", "update", "--color", "strawberry", "--", refs[1])
	if got := colours(t, title, seriesAnchor, last); !slices.Equal(got,
		[]string{pacific, strawberry, pacific, pacific}) {
		t.Errorf("colouring one occurrence left the series %v", got)
	}

	runOK(t, "calendar", "events", "update", "--color", "carrot", "--onwards", "--", refs[2])
	cleanupSplitRemainder(t, title, seriesAnchor, last, carrot)
	if got := colours(t, title, seriesAnchor, last); !slices.Equal(got,
		[]string{pacific, strawberry, carrot, carrot}) {
		t.Errorf("colouring from an occurrence on left the series %v", got)
	}
}

func colours(t *testing.T, title, from, to string) []string {
	t.Helper()
	var out []string
	for _, row := range occurrencesOf(t, title, from, to) {
		colour, _ := row["color"].(string)
		out = append(out, colour)
	}
	return out
}

func cleanupSplitRemainder(t *testing.T, title, from, to, colour string) {
	t.Helper()
	for _, row := range occurrencesOf(t, title, from, to) {
		if got, _ := row["color"].(string); got != colour {
			continue
		}
		cal, _ := row["calendar_id"].(string)
		id, _ := row["event_id"].(string)
		cleanupRun(t, fmt.Sprintf("Delete split remainder: proton calendar events delete -- %s/%s", cal, id),
			"calendar", "events", "delete", "--yes", "--", cal+"/"+id)
		return
	}
}

func colourOf(t *testing.T, ref string) string {
	t.Helper()
	data := runJSON(t, "api", "GET", eventPath(t, ref))
	ev, _ := data["Event"].(map[string]interface{})
	colour, _ := ev["Color"].(string)
	return colour
}

func triggersOf(t *testing.T, ref string) []string {
	t.Helper()
	data := runJSON(t, "api", "GET", eventPath(t, ref))
	ev, _ := data["Event"].(map[string]interface{})
	notifs, _ := ev["Notifications"].([]interface{})
	var out []string
	for _, n := range notifs {
		if m, ok := n.(map[string]interface{}); ok {
			if trig, _ := m["Trigger"].(string); trig != "" {
				out = append(out, trig)
			}
		}
	}
	return out
}

func TestCalendarOccurrenceUpdateLeavesTheSeriesAlone(t *testing.T) {
	lane(t)
	title := testID() + "-single"
	createSeries(t, title, seriesAnchor+"T09:00", "FREQ=WEEKLY;COUNT=4")

	refs := occurrenceRefs(t, title, seriesAnchor, "2027-03-29")
	if len(refs) != 4 {
		t.Fatalf("the series listed %d occurrences, want 4", len(refs))
	}
	second := refs[1]
	runOK(t, "calendar", "events", "update", "--title", title+"-moved",
		"--start", "2027-03-08T14:00", "--duration", "45m", "--", second)

	after := occurrencesOf(t, title, seriesAnchor, "2027-03-29")
	if len(after) != 4 {
		t.Fatalf("editing one occurrence left %d rows, want the series intact", len(after))
	}
	var edited map[string]interface{}
	for _, row := range after {
		if got, _ := row["title"].(string); strings.Contains(got, "-moved") {
			edited = row
		}
	}
	if edited == nil {
		t.Fatal("the edited occurrence is not in the window")
	}
	if occ, _ := edited["occurrence"].(string); occ != "2027-03-08T09:00" {
		t.Errorf("the edited occurrence is named %q, want its original start", occ)
	}
	if stored, _ := edited["stored_id"].(string); stored == "" {
		t.Error("the edited occurrence does not report the record backing it")
	}
	assertContains(t, runOK(t, "calendar", "events", "get", "--", second), title+"-moved")
}

func TestCalendarOccurrenceDeleteLeavesTheSeriesAloneAndSticks(t *testing.T) {
	lane(t)
	title := testID() + "-cancel"
	createSeries(t, title, seriesAnchor+"T09:00", "FREQ=WEEKLY;COUNT=4")

	refs := occurrenceRefs(t, title, seriesAnchor, "2027-03-29")
	if len(refs) != 4 {
		t.Fatalf("the series listed %d occurrences, want 4", len(refs))
	}
	runOK(t, "calendar", "events", "delete", "--yes", "--", refs[2])

	after := occurrenceRefs(t, title, seriesAnchor, "2027-03-29")
	if len(after) != 3 {
		t.Fatalf("cancelling one occurrence left %d, want 3", len(after))
	}
	if contains(after, refs[2]) {
		t.Error("the cancelled occurrence is still listed")
	}

	runOK(t, "calendar", "events", "delete", "--yes", "--", refs[2])
	if again := occurrenceRefs(t, title, seriesAnchor, "2027-03-29"); len(again) != 3 {
		t.Errorf("cancelling the same occurrence twice left %d occurrences, want 3", len(again))
	}
}

func TestCalendarSeriesUpdateKeepsItsExclusions(t *testing.T) {
	lane(t)
	title := testID() + "-exdate"
	ref := createSeries(t, title, seriesAnchor+"T09:00", "FREQ=WEEKLY;COUNT=4")

	refs := occurrenceRefs(t, title, seriesAnchor, "2027-03-29")
	if len(refs) != 4 {
		t.Fatalf("the series listed %d occurrences, want 4", len(refs))
	}
	runOK(t, "calendar", "events", "delete", "--yes", "--", refs[1])
	runOK(t, "calendar", "events", "update", "--title", title+"-renamed", "--", ref)

	after := occurrencesOf(t, title, seriesAnchor, "2027-03-29")
	if len(after) != 3 {
		t.Errorf("renaming the series left %d occurrences, want the cancelled one still gone", len(after))
	}
	for _, row := range after {
		if got, _ := row["title"].(string); !strings.Contains(got, "-renamed") {
			t.Errorf("an occurrence still reads %q after the rename", got)
		}
	}
}

func TestCalendarASeriesKeepsSingleChangesWhileItKeepsItsDates(t *testing.T) {
	lane(t)
	const last = "2027-03-29"
	title := testID() + "-kept"
	ref := createSeries(t, title, seriesAnchor+"T13:00", "FREQ=WEEKLY;COUNT=4")
	refs := occurrenceRefs(t, title, seriesAnchor, last)
	if len(refs) != 4 {
		t.Fatalf("the series listed %d occurrences, want 4", len(refs))
	}
	runOK(t, "calendar", "events", "delete", "--", refs[0])
	runOK(t, "calendar", "events", "update", "--color", "strawberry", "--", refs[1])
	runOK(t, "calendar", "events", "update", "--title", title+"-own", "--", refs[2])

	titles := func() []string {
		var out []string
		for _, row := range occurrencesOf(t, title, seriesAnchor, last) {
			got, _ := row["title"].(string)
			out = append(out, strings.TrimPrefix(got, title))
		}
		return out
	}
	for _, tc := range []struct {
		rule string
		want []string
	}{
		{"FREQ=WEEKLY;COUNT=3", []string{"", "-own"}},
		{"FREQ=WEEKLY;COUNT=5", []string{"", "-own", "", ""}},
	} {
		answer := runJSON(t, "calendar", "events", "update", "--rrule", tc.rule, "--", ref)
		if answer["removed_exceptions"] != nil {
			t.Errorf("%s dropped %v", tc.rule, answer["removed_exceptions"])
		}
		if got := titles(); !slices.Equal(got, tc.want) {
			t.Errorf("%s left %q, want %q", tc.rule, got, tc.want)
		}
	}

	runOK(t, "calendar", "events", "update", "--title", title+"-daily", "--", ref)
	if got := titles(); !slices.Equal(got, []string{"-daily", "-own", "-daily", "-daily"}) {
		t.Errorf("renaming the series left %q", got)
	}
	if got := colours(t, title, seriesAnchor, last); len(got) != 4 || got[0] != "#EC3E7C" || got[1] == got[0] {
		t.Errorf("renaming the series left the colours %q", got)
	}
}

func TestCalendarOnwardsEndsTheSeriesAtAnOccurrence(t *testing.T) {
	lane(t)
	title := testID() + "-onwards"
	createSeries(t, title, seriesAnchor+"T09:00", "FREQ=WEEKLY;COUNT=5")

	refs := occurrenceRefs(t, title, seriesAnchor, "2027-04-05")
	if len(refs) != 5 {
		t.Fatalf("the series listed %d occurrences, want 5", len(refs))
	}
	runOK(t, "calendar", "events", "delete", "--onwards", "--yes", "--", refs[2])

	after := occurrenceRefs(t, title, seriesAnchor, "2027-04-05")
	if len(after) != 2 {
		t.Fatalf("ending the series at the third occurrence left %d, want 2", len(after))
	}
	for _, r := range after[:2] {
		if !contains(refs[:2], r) {
			t.Errorf("%q is not one of the occurrences before the split", r)
		}
	}
}

func TestCalendarOnwardsUpdateSplitsTheSeries(t *testing.T) {
	lane(t)
	title := testID() + "-split"
	createSeries(t, title, seriesAnchor+"T09:00", "FREQ=WEEKLY;COUNT=5")

	refs := occurrenceRefs(t, title, seriesAnchor, "2027-04-05")
	if len(refs) != 5 {
		t.Fatalf("the series listed %d occurrences, want 5", len(refs))
	}
	runOK(t, "calendar", "events", "update", "--onwards",
		"--title", title+"-later", "--start", "2027-03-15T11:00", "--duration", "30m", "--", refs[2])

	after := occurrencesOf(t, title, seriesAnchor, "2027-04-05")
	if len(after) != 5 {
		t.Fatalf("splitting the series left %d occurrences, want 5", len(after))
	}
	early, late := 0, 0
	for _, row := range after {
		got, _ := row["title"].(string)
		if strings.Contains(got, "-later") {
			late++
			continue
		}
		early++
	}
	if early != 2 || late != 3 {
		t.Errorf("the split left %d occurrences before and %d after, want 2 and 3", early, late)
	}
	var uids []string
	for _, row := range after {
		if uid, _ := row["uid"].(string); uid != "" && !contains(uids, uid) {
			uids = append(uids, uid)
		}
	}
	if len(uids) != 2 {
		t.Errorf("the split produced %d identities, want 2", len(uids))
	}

	for _, row := range after {
		if got, _ := row["title"].(string); strings.Contains(got, "-later") {
			cal, _ := row["calendar_id"].(string)
			id, _ := row["event_id"].(string)
			cleanupRun(t, fmt.Sprintf("Delete split remainder: proton calendar events delete -- %s/%s", cal, id),
				"calendar", "events", "delete", "--yes", "--", cal+"/"+id)
			break
		}
	}
}

func TestCalendarOnwardsRefusesTheFirstOccurrence(t *testing.T) {
	lane(t)
	title := testID() + "-firstocc"
	createSeries(t, title, seriesAnchor+"T09:00", "FREQ=WEEKLY;COUNT=3")

	refs := occurrenceRefs(t, title, seriesAnchor, "2027-03-22")
	if len(refs) == 0 {
		t.Fatal("the series listed no occurrences")
	}
	_, stderr, code := run(t, "calendar", "events", "delete", "--onwards", "--yes", "--", refs[0])
	if code == 0 {
		t.Error("ending a series at its first occurrence was accepted")
	}
	assertContains(t, stderr, "first occurrence")
}

func TestCalendarDeletingASeriesRemovesEveryOccurrence(t *testing.T) {
	lane(t)
	title := testID() + "-whole"
	ref := createSeries(t, title, seriesAnchor+"T09:00", "FREQ=WEEKLY;COUNT=4")

	_, stderr := runOKStderr(t, "calendar", "events", "delete", "--dry-run", "--", ref)
	assertContains(t, stderr, "all 4 occurrences of it")

	runOK(t, "calendar", "events", "delete", "--yes", "--", ref)
	if after := occurrenceRefs(t, title, seriesAnchor, "2027-03-29"); len(after) != 0 {
		t.Errorf("deleting the series left %d occurrences", len(after))
	}
}

func TestCalendarRecurringSeriesKeepsItsWallClockAcrossADaylightSavingChange(t *testing.T) {
	lane(t)
	title := testID() + "-dst"
	createSeries(t, title, "2027-10-28T09:00", "FREQ=DAILY;COUNT=6", "--zone", "Europe/Vienna")

	rows := occurrencesOf(t, title, "2027-10-28", "2027-11-02")
	if len(rows) != 6 {
		t.Fatalf("the series listed %d occurrences, want 6", len(rows))
	}
	for _, row := range rows {
		occ, _ := row["occurrence"].(string)
		if !strings.HasSuffix(occ, "T09:00") {
			t.Errorf("an occurrence reads %q, want every one at 09:00", occ)
		}
		if zone, _ := row["zone"].(string); zone != "Europe/Vienna" {
			t.Errorf("an occurrence is anchored to %q", zone)
		}
	}
}

func TestCalendarSeriesRuleCanBeChanged(t *testing.T) {
	lane(t)
	title := testID() + "-rerule"
	ref := createSeries(t, title, seriesAnchor+"T09:00", "FREQ=WEEKLY;COUNT=3")

	runOK(t, "calendar", "events", "update", "--rrule", "FREQ=DAILY;COUNT=4", "--", ref)
	got := runOK(t, "calendar", "events", "get", "--", ref)
	assertContains(t, got, "FREQ=DAILY")

	if rows := occurrencesOf(t, title, seriesAnchor, "2027-03-08"); len(rows) != 4 {
		t.Errorf("the re-ruled series listed %d occurrences, want 4", len(rows))
	}
}

func TestCalendarEventEndIsTheSameAsADuration(t *testing.T) {
	lane(t)
	title := testID() + "-end"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", "2027-08-03T09:00", "--end", "2027-08-03T10:30"))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	got := runJSON(t, "calendar", "events", "get", "--", ref)
	start, _ := got["start"].(string)
	end, _ := got["end"].(string)
	if !strings.Contains(start, "2027-08-03T09:00") || !strings.Contains(end, "2027-08-03T10:30") {
		t.Errorf("--end gave start %q end %q, want 09:00 to 10:30", start, end)
	}
}

func TestCalendarEventEmailReminderRoundTrips(t *testing.T) {
	lane(t)
	title := testID() + "-remind-email"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", "2027-08-10T09:00", "--duration", "30m",
		"--remind", "1d:email", "--remind", "17m"))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	data := runJSON(t, "api", "GET", eventPath(t, ref))
	ev, _ := data["Event"].(map[string]interface{})
	notifs, _ := ev["Notifications"].([]interface{})
	kinds := map[string]float64{}
	for _, n := range notifs {
		if m, ok := n.(map[string]interface{}); ok {
			trig, _ := m["Trigger"].(string)
			kind, _ := m["Type"].(float64)
			kinds[trig] = kind
		}
	}
	if kinds["-P1D"] != 0 {
		t.Errorf("1d:email stored as Type %v, want 0 (email)", kinds["-P1D"])
	}
	if kinds["-PT17M"] != 1 {
		t.Errorf("a bare 17m stored as Type %v, want 1 (device)", kinds["-PT17M"])
	}

	got := runJSON(t, "calendar", "events", "get", "--", ref)
	reminders, _ := got["reminders"].([]interface{})
	var printed []string
	for _, r := range reminders {
		if s, ok := r.(string); ok {
			printed = append(printed, s)
		}
	}
	if !contains(printed, "1d:email") || !contains(printed, "17m") {
		t.Errorf("reminders printed as %v, want 1d:email and 17m", printed)
	}
}

func TestCalendarEventsExportWritesAnICSFile(t *testing.T) {
	lane(t)
	title := testID() + "-export"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", "2027-09-06T09:00", "--duration", "15m",
		"--rrule", "FREQ=WEEKLY;COUNT=5", "--remind", "10m"))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	out := runOK(t, "calendar", "events", "export",
		"--after", "2027-09-01", "--before", "2027-09-30", "--dest", "-")

	for _, want := range []string{"BEGIN:VCALENDAR", "END:VCALENDAR", "BEGIN:VEVENT", title} {
		if !strings.Contains(out, want) {
			t.Errorf("the export is missing %q", want)
		}
	}
	if strings.Contains(out, "METHOD") {
		t.Error("a calendar file must carry no METHOD; that is what makes it a file and not an invitation")
	}
	if !strings.Contains(out, "RRULE:FREQ=WEEKLY") {
		t.Error("a series should be exported once with its rule, not expanded")
	}
	if got := strings.Count(out, title); got != 1 {
		t.Errorf("the series appears %d times; expanding it would make five unrelated events", got)
	}
	if !strings.Contains(out, "BEGIN:VALARM") || !strings.Contains(out, "TRIGGER:-PT10M") {
		t.Error("reminders should travel as VALARM components")
	}
}

func TestCalendarEventStatusIsStoredAndRead(t *testing.T) {
	lane(t)
	title := testID() + "-status"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", "2027-09-20T09:00", "--duration", "30m", "--status", "cancelled"))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	if got := runJSON(t, "calendar", "events", "get", "--", ref)["status"]; got != "cancelled" {
		t.Errorf("status came back as %v, want cancelled", got)
	}

	runOK(t, "calendar", "events", "update", "--status", "confirmed", "--", ref)
	if got := runJSON(t, "calendar", "events", "get", "--", ref)["status"]; got != "confirmed" {
		t.Errorf("after confirming, status is %v, want confirmed", got)
	}
}

func TestCalendarEventWithoutAStatusIsConfirmed(t *testing.T) {
	lane(t)
	title := testID() + "-nostatus"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", "2027-09-27T09:00", "--duration", "30m"))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	if got := runJSON(t, "calendar", "events", "get", "--", ref)["status"]; got != "confirmed" {
		t.Errorf("an event that never said is %v, want confirmed", got)
	}
}

func editEventNamed(t *testing.T, ics, title, line string) string {
	t.Helper()
	const begin = "BEGIN:VEVENT"
	parts := strings.Split(ics, begin)
	for i := 1; i < len(parts); i++ {
		if strings.Contains(parts[i], title) {
			parts[i] = "\r\n" + line + parts[i]
			return strings.Join(parts, begin)
		}
	}
	t.Fatalf("the export holds no event called %s", title)
	return ""
}

func TestCalendarEventsImportRoundTripsAnExport(t *testing.T) {
	lane(t)
	title := testID() + "-roundtrip"
	day := "2027-10-04"
	runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", day+"T09:00", "--duration", "45m", "--remind", "20m",
		"--color", "pacific")
	cleanup(t, "Delete event: proton calendar events list, then delete the one called "+title, func() error {
		for _, ref := range eventsTitled(t, day, title) {
			if _, stderr, code, err := runArgs(nil, "--yes", "calendar", "events", "delete", "--", ref); err != nil {
				return err
			} else if code != 0 {
				return fmt.Errorf("exit %d: %s", code, stderr)
			}
		}
		return nil
	})

	file := filepath.Join(t.TempDir(), "export.ics")
	runOK(t, "calendar", "events", "export",
		"--after", "2027-10-01", "--before", "2027-10-31", "--dest", file)

	written, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read the export: %v", err)
	}
	if !strings.Contains(string(written), "COLOR:#179FD9") {
		t.Error("the export does not carry the event's colour, so a round trip loses it")
	}
	edited := editEventNamed(t, string(written), title, "LOCATION:Room 12")
	edited = strings.Replace(edited, "COLOR:#179FD9", "COLOR:tomato", 1)
	if err := os.WriteFile(file, []byte(edited), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	runOK(t, "calendar", "events", "import", "--calendar", "Default", file)

	copies := eventsTitled(t, day, title)
	if len(copies) != 1 {
		t.Fatalf("re-importing an export made %d events out of one", len(copies))
	}
	assertContains(t, runOK(t, "calendar", "events", "get", "--", copies[0]), "Room 12")
	if got := colourOf(t, copies[0]); got != "#EC3E7C" {
		t.Errorf("the imported colour is %q, want the accent nearest tomato", got)
	}
}

func eventsTitled(t *testing.T, day, title string) []string {
	t.Helper()
	var refs []string
	for _, row := range runJSONArray(t, "calendar", "events", "list", "--after", day, "--before", day) {
		m, _ := row.(map[string]interface{})
		if s, _ := m["title"].(string); s != title {
			continue
		}
		ref, _ := m["id"].(string)
		refs = append(refs, ref)
	}
	return refs
}

func TestCalendarNewEventsGoToTheDefaultCalendar(t *testing.T) {
	lane(t)
	was, _ := runJSON(t, "calendar", "settings", "get")["default_calendar"].(string)
	restore := was
	if restore == "" {
		restore = "Default"
	}
	cleanup(t, "Restore the default calendar: proton calendar settings calendars update --default "+restore,
		func() error {
			_, stderr, code := run(t, "calendar", "settings", "calendars", "update", "--default", restore)
			if code != 0 {
				return fmt.Errorf("exit %d: %s", code, strings.TrimSpace(stderr))
			}
			return nil
		})

	name := testID() + "-default"
	id := assertBareID(t, runOK(t, "calendar", "settings", "calendars", "create", "--name", name),
		"calendars create")
	cleanupRun(t, "Delete calendar: proton calendar settings calendars delete -- "+id,
		"calendar", "settings", "calendars", "delete", "--", id)

	runOK(t, "calendar", "settings", "calendars", "update", "--default", id)
	if got, _ := runJSON(t, "calendar", "settings", "get")["default_calendar"].(string); got != id {
		t.Fatalf("the default calendar is %q, want the one --default was given", got)
	}

	out, stderr := runOKStderr(t, "calendar", "events", "create", "--title", name+"-evt",
		"--start", "2027-06-01T10:00", "--duration", "30m")
	if ref := assertBarePairRef(t, out, "events create"); !strings.HasPrefix(ref, id+"/") {
		t.Errorf("the event went into %s, want the default calendar %s", ref, id)
	}
	assertContains(t, stderr, "in "+name+" for ")

	_, stderr = runOKStderr(t, "calendar", "settings", "calendars", "delete", "--", id)
	assertContains(t, stderr, "as your new default calendar")
	if got, _ := runJSON(t, "calendar", "settings", "get")["default_calendar"].(string); got == "" || got == id {
		t.Errorf("after deleting the default calendar the default is %q, want the next calendar of your own", got)
	}
}

func meetLinkOf(t *testing.T, ref string) string {
	t.Helper()
	call, _ := runJSON(t, "calendar", "events", "get", ref)["video_call"].(map[string]interface{})
	url, _ := call["url"].(string)
	return url
}

func TestCalendarEventsMeetLink(t *testing.T) {
	lane(t)
	calID := firstCalendarID(t)
	title := testID() + "-meet"
	stdout, stderr := runOKStderr(t, "calendar", "events", "create",
		"--calendar", calID, "--title", title, "--start", "2027-04-06T10:00", "--duration", "30m",
		"--description", "Bring the numbers", "--meet")
	ref := assertBarePairRef(t, stdout, "events create --meet")
	cleanupRun(t, "Delete event: proton calendar events delete "+ref, "calendar", "events", "delete", ref)
	assertContains(t, stderr, "with a Proton Meet link")
	assertContains(t, stderr, "Join with Proton Meet: https://meet.proton.me/join/id-")

	url := meetLinkOf(t, ref)
	if url == "" {
		t.Fatal("the event has no video call")
	}
	name := strings.TrimPrefix(strings.SplitN(url, "#", 2)[0], "https://meet.proton.me/join/id-")
	cleanupRun(t, "Delete meeting: proton meet meetings delete "+name, "meet", "meetings", "delete", name)
	got := runJSON(t, "calendar", "events", "get", ref)
	if got["description"] != "Bring the numbers" {
		t.Errorf("the description shows the join instructions: %q", got["description"])
	}
	assertNotContains(t, runOK(t, "--output", "json", "calendar", "events", "list",
		"--calendar", calID, "--after", "2027-04-06", "--before", "2027-04-06"), "meet.proton.me")

	runOK(t, "calendar", "events", "update", "--location", "Room 3", "--title", title+"-renamed", ref)
	if meetLinkOf(t, ref) != url {
		t.Error("changing the event lost its Proton Meet link")
	}
	if meeting := runJSON(t, "meet", "meetings", "get", url); meeting["title"] != title+"-renamed" {
		t.Errorf("the meeting kept the title %q", meeting["title"])
	}

	_, stderr = runOKStderr(t, "calendar", "events", "update", "--meet", ref)
	assertContains(t, stderr, "already has a Proton Meet link")

	runOK(t, "calendar", "events", "update", "--no-meet", ref)
	if meetLinkOf(t, ref) != "" {
		t.Error("--no-meet left the link on the event")
	}
	if _, _, code := run(t, "meet", "meetings", "get", url); code != 3 {
		t.Errorf("the meeting outlived the link: get answers exit %d, want 3", code)
	}
}

func TestCalendarEventsAutoAddMeetLinks(t *testing.T) {
	lane(t)
	before, _ := runJSON(t, "calendar", "settings", "get")["auto_add_meet_links"].(string)
	runOK(t, "calendar", "settings", "set", "auto-add-meet-links", "on")
	cleanupRun(t, "Restore: proton calendar settings set auto-add-meet-links "+before,
		"calendar", "settings", "set", "auto-add-meet-links", before)

	calID := firstCalendarID(t)
	title := testID() + "-auto-meet"
	with := assertBarePairRef(t, runOK(t, "calendar", "events", "create",
		"--calendar", calID, "--title", title, "--start", "2027-04-07T10:00", "--duration", "30m",
		"--attendee", selfEmail()), "events create with a guest")
	cleanupRun(t, "Delete event: proton calendar events delete "+with, "calendar", "events", "delete", with)
	if meetLinkOf(t, with) == "" {
		t.Error("an event with a guest got no Proton Meet link while auto-add-meet-links is on")
	}

	without := assertBarePairRef(t, runOK(t, "calendar", "events", "create",
		"--calendar", calID, "--title", title+"-none", "--start", "2027-04-07T11:00", "--duration", "30m",
		"--attendee", selfEmail(), "--no-meet"), "events create --no-meet")
	cleanupRun(t, "Delete event: proton calendar events delete "+without, "calendar", "events", "delete", without)
	if meetLinkOf(t, without) != "" {
		t.Error("--no-meet left a Proton Meet link on the event")
	}
}

func TestCalendarEventsExportAllTakesEveryDay(t *testing.T) {
	lane(t)
	title := testID() + "-whole"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create",
		"--calendar", "Default", "--title", title,
		"--start", "2029-03-05T09:00", "--duration", "15m"))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	if month := runOK(t, "calendar", "events", "export", "--calendar", "Default", "--dest", "-"); strings.Contains(month, title) {
		t.Error("the next 30 days hold an event three years out")
	}
	whole := runOK(t, "calendar", "events", "export", "--calendar", "Default", "--all", "--dest", "-")
	if got := strings.Count(whole, title); got != 1 {
		t.Errorf("the whole calendar names the event %d times, want once", got)
	}

	into := t.TempDir()
	runOK(t, "calendar", "events", "export", "--calendar", "Default", "--all", "--dest-dir", into)
	if _, err := os.Stat(filepath.Join(into, "Default.ics")); err != nil {
		t.Errorf("the file is not named after the calendar: %v", err)
	}
}

func TestCalendarEventsTakeTheIDTheirListingPrints(t *testing.T) {
	lane(t)
	title := testID() + "-listed-id"
	start := time.Now().Add(48 * time.Hour)
	runOK(t, "calendar", "events", "create", "--calendar", "Default", "--title", title,
		"--start", start.Format("2006-01-02T15:04"), "--duration", "30m")
	day := start.Format("2006-01-02")
	var row map[string]interface{}
	for _, r := range runJSONArray(t, "calendar", "events", "list", "--after", day, "--before", day) {
		if m, _ := r.(map[string]interface{}); m["title"] == title {
			row = m
		}
	}
	if row == nil {
		t.Fatalf("the event %q is not in the listing of %s", title, day)
	}
	ref, _ := row["id"].(string)
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	assertContains(t, runOK(t, "calendar", "events", "get", "--", ref), title)
	bare, _ := row["event_id"].(string)
	updated := runJSON(t, "calendar", "events", "update", "--location", "Graz", "--", bare)
	if ids, _ := updated["ids"].([]interface{}); len(ids) != 1 || ids[0] != ref {
		t.Errorf("update reported %v, want the event's reference %s", updated["ids"], ref)
	}
	assertContains(t, runOK(t, "calendar", "events", "get", "--", ref), "Graz")
}

func TestCalendarEventsFindAPastEventByItsTitle(t *testing.T) {
	lane(t)
	title := testID() + "-past"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create", "--calendar", "Default", "--title", title,
		"--start", time.Now().AddDate(0, 0, -3).Format("2006-01-02T15:04"), "--duration", "30m"))
	cleanupRun(t, fmt.Sprintf("Delete event: proton calendar events delete -- %s", ref),
		"calendar", "events", "delete", "--", ref)

	assertContains(t, runOK(t, "calendar", "events", "get", title), title)
}

func TestCalendarEventsOfferEveryOccurrenceOfARepeatingTitle(t *testing.T) {
	lane(t)
	title := testID() + "-weekly"
	ref := strings.TrimSpace(runOK(t, "calendar", "events", "create", "--calendar", "Default", "--title", title,
		"--start", time.Now().Add(48*time.Hour).Format("2006-01-02T15:04"), "--duration", "15m",
		"--rrule", "FREQ=WEEKLY;COUNT=3"))
	cleanupRun(t, fmt.Sprintf("Delete series: proton calendar events delete --yes -- %s", ref),
		"calendar", "events", "delete", "--yes", "--", ref)

	_, stderr, code := run(t, "calendar", "events", "get", title)
	if code != 4 {
		t.Fatalf("a title three occurrences share exited %d, want 4", code)
	}
	var series, occurrence string
	for _, line := range strings.Split(stderr, "\n") {
		fields := strings.Fields(line)
		switch {
		case len(fields) == 0:
		case strings.Contains(line, "every occurrence"):
			series = fields[0]
		case strings.Contains(fields[0], "@") && occurrence == "":
			occurrence = fields[0]
		}
	}
	if series != ref {
		t.Errorf("the series is offered as %q, want %q", series, ref)
	}
	if occurrence == "" {
		t.Fatalf("no occurrence was offered:\n%s", stderr)
	}
	assertContains(t, runOK(t, "calendar", "events", "get", "--", occurrence), title)
}

func TestCalendarOnwardsKeepsACancelledOccurrenceCancelled(t *testing.T) {
	lane(t)
	title := testID() + "-split-cancel"
	createSeries(t, title, seriesAnchor+"T09:00", "FREQ=WEEKLY;COUNT=5")
	refs := occurrenceRefs(t, title, seriesAnchor, "2027-04-05")
	if len(refs) != 5 {
		t.Fatalf("the series listed %d occurrences, want 5", len(refs))
	}
	runOK(t, "calendar", "events", "delete", "--yes", "--", refs[3])
	tail := strings.TrimSpace(runOK(t, "calendar", "events", "update", "--onwards", "--start", "2027-03-08T10:00", "--", refs[1]))
	cleanupRun(t, "Delete split remainder: proton calendar events delete -- "+tail,
		"calendar", "events", "delete", "--yes", "--", tail)

	after := occurrencesOf(t, title, seriesAnchor, "2027-04-05")
	if len(after) != 4 {
		t.Errorf("the split left %d occurrences, want 4 with the cancelled one still gone", len(after))
	}
	for _, row := range after {
		if start, _ := row["start"].(string); strings.HasPrefix(start, "2027-03-22") {
			t.Errorf("the cancelled 2027-03-22 came back: %v", row)
		}
	}
}

func TestCalendarOnwardsCountsANewCountFromTheCut(t *testing.T) {
	lane(t)
	title := testID() + "-split-count"
	createSeries(t, title, seriesAnchor+"T09:00", "FREQ=WEEKLY;COUNT=5")
	refs := occurrenceRefs(t, title, seriesAnchor, "2027-04-05")
	if len(refs) != 5 {
		t.Fatalf("the series listed %d occurrences, want 5", len(refs))
	}
	tail := strings.TrimSpace(runOK(t, "calendar", "events", "update", "--onwards", "--rrule", "FREQ=WEEKLY;COUNT=2", "--", refs[2]))
	cleanupRun(t, "Delete split remainder: proton calendar events delete -- "+tail,
		"calendar", "events", "delete", "--yes", "--", tail)

	if after := occurrencesOf(t, title, seriesAnchor, "2027-04-05"); len(after) != 4 {
		t.Errorf("the split left %d occurrences, want the 2 before the cut and 2 from it", len(after))
	}
}
