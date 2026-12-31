package calendar

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/ical"
)

const (
	atProton      = `{"Address":{"Keys":[{"PublicKey":"key","Primary":1}]}}`
	outsideProton = `{"Address":{"Keys":[]}}`

	goneFromProton = "gone"
)

func janeOutside() map[string]string {
	return map[string]string{"jane@example.com": outsideProton, "carol@proton.me": atProton}
}

func invitingEvent() ical.VEvent {
	v := meetEvent().WithoutCall()
	v.Organizer = "me@proton.me"
	v.Attendees = []ical.Attendee{
		{Email: "jane@example.com", Token: attendeeToken(v.UID, "jane@example.com")},
		{Email: "carol@proton.me", Token: attendeeToken(v.UID, "carol@proton.me")},
	}
	return v
}

func invitingSeries() ical.VEvent {
	v := invitingEvent()
	v.RRule = "FREQ=WEEKLY;COUNT=4"
	return v
}

func inviting(t *testing.T, v ical.VEvent, guests map[string]string) (*Service, *calKeys, *syncDoer) {
	t.Helper()
	d := &syncDoer{t: t, guests: guests}
	s, ck := meetService(t, d, &fakeMeetings{})
	d.stored = storedAs(t, ck, v)
	return s, ck, d
}

func mailedTo(m *Mail) []string {
	if m == nil {
		return nil
	}
	return m.Recipients
}

func only(t *testing.T, mails []*Mail) *Mail {
	t.Helper()
	switch len(mails) {
	case 0:
		return nil
	case 1:
		return mails[0]
	}
	t.Fatalf("%d emails, want one at most", len(mails))
	return nil
}

func unfolded(ics string) string { return strings.ReplaceAll(ics, "\r\n ", "") }

func TestAGuestOutsideProtonHearsAboutWhatTheySee(t *testing.T) {
	later := ical.Timed(time.Date(2026, 11, 3, 14, 0, 0, 0, time.UTC), "Europe/Vienna")
	same := invitingEvent().Start
	yes, no := true, false
	text := func(s string) *string { return &s }
	jane := []string{"jane@example.com"}
	for _, tc := range []struct {
		name   string
		patch  EventPatch
		guests map[string]string
		want   []string
	}{
		{"moved", EventPatch{Start: &later}, janeOutside(), jane},
		{"moved, with guests at Proton alone", EventPatch{Start: &later}, map[string]string{"jane@example.com": atProton, "carol@proton.me": atProton}, nil},
		{"renamed", EventPatch{Title: text("Design sync")}, janeOutside(), jane},
		{"put somewhere else", EventPatch{Location: text("Room 3")}, janeOutside(), jane},
		{"described anew", EventPatch{Description: text("Bring nothing")}, janeOutside(), jane},
		{"made to repeat", EventPatch{RRule: text("FREQ=WEEKLY")}, janeOutside(), jane},
		{"called off", EventPatch{Status: text("CANCELLED")}, janeOutside(), jane},
		{"given a call", EventPatch{Meet: &yes}, janeOutside(), jane},
		{"left without the call it never had", EventPatch{Meet: &no}, nil, nil},
		{"recoloured, with other reminders", EventPatch{Color: text("#DB60D6"), Reminders: &[]string{"15m"}}, nil, nil},
		{"set to what it was", EventPatch{Title: text("Design review"), Start: &same, Status: text("TENTATIVE")}, nil, nil},
	} {
		s, _, _ := inviting(t, invitingEvent(), tc.guests)
		told, err := s.GuestsToTell(t.Context(), "cal1", "ev1", "", tc.patch)
		if err != nil || !slices.Equal(told, tc.want) {
			t.Errorf("%s: %v, %v; want %v", tc.name, told, err, tc.want)
		}
		tc.patch.Tell = told
		res, err := s.EventUpdate(t.Context(), "cal1", "ev1", tc.patch)
		if err != nil || !slices.Equal(mailedTo(only(t, res.Mails)), tc.want) {
			t.Errorf("%s: mailed %+v, %v; want it to go to %v", tc.name, res, err, tc.want)
		}
	}
}

func TestAMoveToAnotherZoneIsToldForASeriesAlone(t *testing.T) {
	elsewhere := ical.Timed(invitingEvent().Start.Time, "America/New_York")
	for _, tc := range []struct {
		name  string
		event ical.VEvent
		want  []string
	}{
		{"a series, whose later dates move with the clocks", invitingSeries(), []string{"jane@example.com"}},
		{"a single event, which stays when it was", invitingEvent(), nil},
	} {
		s, _, _ := inviting(t, tc.event, janeOutside())
		if told, err := s.GuestsToTell(t.Context(), "cal1", "ev1", "", EventPatch{Start: &elsewhere}); err != nil || !slices.Equal(told, tc.want) {
			t.Errorf("%s: %v, %v; want %v", tc.name, told, err, tc.want)
		}
	}
}

func TestAGuestWhoseAddressIsGoneHoldsNothingUp(t *testing.T) {
	s, _, _ := inviting(t, invitingEvent(), map[string]string{"jane@example.com": outsideProton, "carol@proton.me": goneFromProton})
	c, err := s.Cancellation(t.Context(), "cal1", "ev1", "")
	if err != nil || !slices.Equal(mailedTo(c.Mail), []string{"jane@example.com"}) || c.AtProton {
		t.Errorf("cancellation = %+v, %v; want jane told and nobody at Proton", c, err)
	}
}

func TestNobodyIsToldAboutAnEventSomebodyElseOrganizes(t *testing.T) {
	s, _, d := inviting(t, invitingEvent(), nil)
	d.stored.IsOrganizer = 0
	title := "Mine alone"
	told, err := s.GuestsToTell(t.Context(), "cal1", "ev1", "", EventPatch{Title: &title})
	if err != nil || len(told) != 0 {
		t.Errorf("a change is told to %v, %v", told, err)
	}
	if c, err := s.Cancellation(t.Context(), "cal1", "ev1", ""); err != nil || c.Mail != nil || c.AtProton {
		t.Errorf("a deletion is told: %+v, %v", c, err)
	}
}

func TestAnAnswerStaysUntilTheTimeChanges(t *testing.T) {
	later := ical.Timed(time.Date(2026, 11, 3, 14, 0, 0, 0, time.UTC), "Europe/Vienna")
	place, shorter, longer := "Room 3", "FREQ=WEEKLY;COUNT=3", "FREQ=WEEKLY;COUNT=8"
	for _, tc := range []struct {
		name  string
		patch EventPatch
		want  string

		stored int
	}{
		{"a new place", EventPatch{Location: &place}, "PARTSTAT=ACCEPTED", answerWord(t, "accepted").code},
		{"a new time", EventPatch{Start: &later}, "PARTSTAT=NEEDS-ACTION", 0},
		{"a series that ends earlier", EventPatch{RRule: &shorter}, "PARTSTAT=ACCEPTED", answerWord(t, "accepted").code},
		{"a series that ends later", EventPatch{RRule: &longer}, "PARTSTAT=NEEDS-ACTION", 0},
	} {
		s, _, d := inviting(t, invitingSeries(), janeOutside())
		acceptedByJane(t, d)
		tc.patch.Tell = []string{"jane@example.com"}
		res, err := s.EventUpdate(t.Context(), "cal1", "ev1", tc.patch)
		if err != nil {
			t.Fatal(err)
		}
		if ics := unfolded(only(t, res.Mails).ICS); !strings.Contains(ics, tc.want) || !strings.Contains(ics, "METHOD:REQUEST") {
			t.Errorf("%s: want %s in\n%s", tc.name, tc.want, ics)
		}
		if only(t, res.Mails).From != "me@proton.me" {
			t.Errorf("%s: written from %q, want the organizer", tc.name, only(t, res.Mails).From)
		}
		if got := storedAnswer(d.synced[len(d.synced)-1], "jane@example.com"); got != tc.stored {
			t.Errorf("%s: the event keeps the answer %d, want %d", tc.name, got, tc.stored)
		}
	}
}

func TestAnUpdateIsStampedLaterThanTheInvitationItReplaces(t *testing.T) {
	invited := invitingEvent()
	invited.DTStamp = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s, _, _ := inviting(t, invited, nil)
	place := "Room 3"
	res, err := s.EventUpdate(t.Context(), "cal1", "ev1", EventPatch{Location: &place, Tell: []string{"jane@example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(only(t, res.Mails).ICS, "DTSTAMP:20260102T030405Z") {
		t.Errorf("the update carries the invitation's own stamp\n%s", only(t, res.Mails).ICS)
	}
}

func storedAnswer(op map[string]any, email string) int {
	for _, a := range op["Event"].(map[string]any)["Attendees"].([]map[string]any) {
		if a["Token"] == attendeeToken("uid-1", canonicalAddr(email)) {
			return a["Status"].(int)
		}
	}
	return -1
}

func acceptedByJane(t *testing.T, d *syncDoer) {
	t.Helper()
	d.stored.AttendeesInfo.Attendees = []rawAttendee{{Token: attendeeToken("uid-1", "jane@example.com"), Status: answerWord(t, "accepted").code}}
}

func TestAChangeToOneDateIsMailedAndKeepsItsAnswers(t *testing.T) {
	accepted := answerWord(t, "accepted").code
	later := ical.Timed(time.Date(2026, 11, 10, 14, 0, 0, 0, time.UTC), "Europe/Vienna")
	title := "Design sync"
	for _, tc := range []struct {
		name   string
		patch  EventPatch
		stored int
	}{
		{"renamed", EventPatch{Title: &title}, accepted},
		{"moved", EventPatch{Start: &later}, 0},
	} {
		s, _, d := inviting(t, invitingSeries(), map[string]string{"jane@example.com": outsideProton, "carol@proton.me": outsideProton})
		readingIn(t, mustVienna(t))
		acceptedByJane(t, d)
		told, err := s.GuestsToTell(t.Context(), "cal1", "ev1", "2026-11-10T11:00", tc.patch)
		if err != nil || len(told) != 2 {
			t.Fatalf("%s: told %v, %v", tc.name, told, err)
		}
		tc.patch.Tell = told
		res, err := s.OccurrenceUpdate(t.Context(), "cal1", "ev1", "2026-11-10T11:00", tc.patch)
		if err != nil || len(mailedTo(only(t, res.Mails))) != 2 {
			t.Fatalf("%s: %+v, %v", tc.name, res, err)
		}
		if !strings.Contains(unfolded(only(t, res.Mails).ICS), "RECURRENCE-ID;TZID=Europe/Vienna:20261110T110000") {
			t.Errorf("%s: the email does not name the date\n%s", tc.name, only(t, res.Mails).ICS)
		}
		if got := storedAnswer(d.synced[len(d.synced)-1], "jane@example.com"); got != tc.stored {
			t.Errorf("%s: the date keeps the answer %d, want %d", tc.name, got, tc.stored)
		}
	}
}

func editedDate(t *testing.T, ck *calKeys, own ...func(*ical.VEvent)) rawEvent {
	t.Helper()
	v := invitingEvent()
	at := v.Start.At(v.Start.Time.AddDate(0, 0, 7))
	v.RecurrenceID = &at
	v.Start, v.End = ical.Timed(at.Time.Add(2*time.Hour), "Europe/Vienna"), ical.Timed(at.Time.Add(3*time.Hour), "Europe/Vienna")
	v.Sequence = 3
	for _, change := range own {
		change(&v)
	}
	raw := storedAs(t, ck, v)
	raw.ID = "edited"
	return raw
}

func TestACancelledDateThatWasMovedIsNamedByWhereItMoved(t *testing.T) {
	s, ck, d := inviting(t, invitingSeries(), janeOutside())
	readingIn(t, mustVienna(t))
	d.edited = []rawEvent{editedDate(t, ck)}
	c, err := s.Cancellation(t.Context(), "cal1", "ev1", "2026-11-10T11:00")
	if err != nil || c.Mail == nil {
		t.Fatalf("%+v, %v", c, err)
	}
	if !strings.Contains(c.Mail.Body, "on 2026-11-10 13:00 Europe/Vienna") {
		t.Errorf("body = %q", c.Mail.Body)
	}
	for _, line := range []string{"RECURRENCE-ID;TZID=Europe/Vienna:20261110T110000", "SEQUENCE:4"} {
		if !strings.Contains(unfolded(c.Mail.ICS), line) {
			t.Errorf("%q is missing from\n%s", line, c.Mail.ICS)
		}
	}
}

func TestADateOnlyTheOrganizerEditedIsStillNotedForTheGuestsAtProton(t *testing.T) {
	for _, personal := range []bool{true, false} {
		s, ck, d := inviting(t, invitingSeries(), nil)
		readingIn(t, mustVienna(t))
		edited := editedDate(t, ck)
		edited.IsPersonalSingleEdit = personal
		d.edited = []rawEvent{edited}
		if err := s.OccurrenceDelete(t.Context(), "cal1", "ev1", "2026-11-10T11:00", true); err != nil {
			t.Fatal(err)
		}
		if len(d.synced) != 2 || d.synced[0]["ID"] != "edited" {
			t.Fatalf("saved %v, want the edit removed and the series changed", d.synced)
		}
		if _, noted := d.synced[1]["Event"].(map[string]any)["CancelledOccurrenceContent"]; noted != personal {
			t.Errorf("an edit of the organizer's own %v: noted = %v", personal, noted)
		}
	}
}

func TestADateWhoseGuestsCannotBeReadIsLeftAlone(t *testing.T) {
	s, ck, d := inviting(t, invitingSeries(), janeOutside())
	readingIn(t, mustVienna(t))
	edited := editedDate(t, ck)
	unreadableGuests(&edited)
	d.edited = []rawEvent{edited}
	title := "Design sync"
	if _, err := s.OccurrenceUpdate(t.Context(), "cal1", "ev1", "2026-11-10T11:00", EventPatch{Title: &title}); err == nil || len(d.synced) != 0 {
		t.Errorf("a change: %v, saved %d", err, len(d.synced))
	}
	if err := s.OccurrenceDelete(t.Context(), "cal1", "ev1", "2026-11-10T11:00", false); err == nil || len(d.synced) != 0 {
		t.Errorf("a deletion: %v, saved %d", err, len(d.synced))
	}
}

func answerWord(t *testing.T, word string) answer {
	t.Helper()
	a, ok := answerWhere(func(known answer) bool { return known.word == word })
	if !ok {
		t.Fatalf("no answer is called %q", word)
	}
	return a
}

func TestGuestsThatCannotBeLookedUpAreAFailure(t *testing.T) {
	s, _, _ := inviting(t, invitingEvent(), nil)
	later := ical.Timed(time.Date(2026, 11, 3, 14, 0, 0, 0, time.UTC), "Europe/Vienna")
	if told, err := s.GuestsToTell(t.Context(), "cal1", "ev1", "", EventPatch{Start: &later}); err == nil {
		t.Errorf("told = %v, want the failed lookup", told)
	}
	if c, err := s.Cancellation(t.Context(), "cal1", "ev1", ""); err == nil {
		t.Errorf("cancellation = %+v, want the failed lookup", c)
	}
}

func TestACancellationNamesWhatIsOff(t *testing.T) {
	for _, tc := range []struct {
		name, occurrence, body string
		carries, leavesOut     []string
	}{
		{
			"the whole series", "", "\"Design review\" has been cancelled.\n\nThe cancellation is attached.",
			[]string{"RRULE:FREQ=WEEKLY;COUNT=4"},
			[]string{"RECURRENCE-ID"},
		},
		{
			"one date", "2026-11-10T11:00", "\"Design review\" on 2026-11-10 11:00 Europe/Vienna has been cancelled.\n\nThe cancellation is attached.",
			[]string{"RECURRENCE-ID;TZID=Europe/Vienna:20261110T110000", "DTSTART;TZID=Europe/Vienna:20261110T110000"},
			[]string{"RRULE"},
		},
	} {
		s, _, _ := inviting(t, invitingSeries(), janeOutside())
		readingIn(t, mustVienna(t))
		c, err := s.Cancellation(t.Context(), "cal1", "ev1", tc.occurrence)
		if err != nil || c.Mail == nil {
			t.Fatalf("%s: %+v, %v", tc.name, c, err)
		}
		if !c.AtProton || !slices.Equal(c.Mail.Recipients, []string{"jane@example.com"}) || c.Mail.Method != "CANCEL" ||
			c.Mail.Subject != "Cancelled: Design review" || c.Mail.Body != tc.body {
			t.Errorf("%s: %+v, at Proton %v", tc.name, c.Mail, c.AtProton)
		}
		ics := unfolded(c.Mail.ICS)
		for _, line := range append(tc.carries, "METHOD:CANCEL", "STATUS:CANCELLED", "SEQUENCE:1", "UID:uid-1", "mailto:jane@example.com") {
			if !strings.Contains(ics, line) {
				t.Errorf("%s: %q is missing from\n%s", tc.name, line, ics)
			}
		}
		for _, line := range append(tc.leavesOut, "Bring the numbers") {
			if strings.Contains(ics, line) {
				t.Errorf("%s: %q is in\n%s", tc.name, line, ics)
			}
		}
	}
}

func mustVienna(t *testing.T) *time.Location {
	t.Helper()
	return atVienna(t, 11, 3, 0).Location()
}

func TestADeletedDateIsNotedForTheGuestsAtProton(t *testing.T) {
	for _, guestsAtProton := range []bool{true, false} {
		s, _, d := inviting(t, invitingSeries(), nil)
		readingIn(t, mustVienna(t))
		if err := s.OccurrenceDelete(t.Context(), "cal1", "ev1", "2026-11-10T11:00", guestsAtProton); err != nil {
			t.Fatal(err)
		}
		note, noted := d.synced[0]["Event"].(map[string]any)["CancelledOccurrenceContent"]
		if noted != guestsAtProton {
			t.Errorf("guests at Proton %v: noted = %v", guestsAtProton, noted)
			continue
		}
		if !noted {
			continue
		}
		card := unfolded(note.([]any)[0].(*pgphelper.Card).Data)
		for _, line := range []string{"RECURRENCE-ID;TZID=Europe/Vienna:20261110T110000", "SEQUENCE:1"} {
			if !strings.Contains(card, line) {
				t.Errorf("%q is missing from\n%s", line, card)
			}
		}
	}
}

func TestASeriesWithGuestsIsNotSplit(t *testing.T) {
	s, _, d := inviting(t, invitingSeries(), nil)
	readingIn(t, mustVienna(t))
	const says = `"Design review" has guests, so --onwards cannot split it.`
	if _, err := s.SeriesSplit(t.Context(), "cal1", "ev1", "2026-11-10T11:00", EventPatch{}); err == nil || err.Error() != says {
		t.Errorf("a split: %v", err)
	}
	if err := s.SeriesTruncate(t.Context(), "cal1", "ev1", "2026-11-10T11:00"); err == nil || err.Error() != says {
		t.Errorf("a cut: %v", err)
	}
	if len(d.synced) != 0 {
		t.Errorf("%d changes were saved", len(d.synced))
	}
}

func TestADateThatFallsAwayIsCancelledForTheGuestsWhoKnewOfIt(t *testing.T) {
	later := ical.Timed(invitingEvent().Start.Time.Add(time.Hour), "Europe/Vienna")
	shorter, still := "FREQ=WEEKLY;COUNT=1", "FREQ=WEEKLY;COUNT=2"
	title := "Design sync"
	for _, tc := range []struct {
		name     string
		patch    EventPatch
		personal bool
		want     int
	}{
		{"the series moves", EventPatch{Start: &later}, false, 1},
		{"the series ends before it", EventPatch{RRule: &shorter}, false, 1},
		{"the series ends after it", EventPatch{RRule: &still}, false, 0},
		{"the series is renamed", EventPatch{Title: &title}, false, 0},
		{"nobody else knew of the edit", EventPatch{Start: &later}, true, 0},
	} {
		s, ck, d := inviting(t, invitingSeries(), nil)
		edited := editedDate(t, ck)
		edited.IsPersonalSingleEdit = tc.personal
		d.edited = []rawEvent{edited}
		var sent []*Mail
		tc.patch.Tell = []string{"jane@example.com"}
		tc.patch.Cancel = func(mails []*Mail) error {
			if len(d.synced) != 0 {
				t.Errorf("%s: the cancellation follows the change", tc.name)
			}
			sent = mails
			return nil
		}
		if _, err := s.EventUpdate(t.Context(), "cal1", "ev1", tc.patch); err != nil || len(sent) != tc.want {
			t.Errorf("%s: %d cancellations, %v; want %d", tc.name, len(sent), err, tc.want)
			continue
		}
		for _, m := range sent {
			if m.Method != "CANCEL" || !strings.Contains(m.Body, "on 2026-11-10 13:00 Europe/Vienna has been cancelled") ||
				!strings.Contains(unfolded(m.ICS), "RECURRENCE-ID;TZID=Europe/Vienna:20261110T110000") {
				t.Errorf("%s: %+v", tc.name, m)
			}
		}
	}
}

func TestNoCancellationIsSentForAChangeThatIsRefused(t *testing.T) {
	later := ical.Timed(invitingEvent().Start.Time.Add(time.Hour), "Europe/Vienna")
	yes := true
	zoom := func(v *ical.VEvent) {
		*v = v.WithConference(ical.Conference{ID: "123", URL: "https://us02web.zoom.us/j/123", Provider: ical.ProviderZoom})
	}
	for _, tc := range []struct {
		name   string
		series func(*ical.VEvent)
		patch  EventPatch
		edit   func(*rawEvent)
		meets  Meetings
	}{
		{"a reminder that is no time", nil, EventPatch{Start: &later, Reminders: &[]string{"soon"}}, nil, &fakeMeetings{}},
		{"a call of another service", zoom, EventPatch{Start: &later, Meet: &yes}, nil, &fakeMeetings{}},
		{"a meeting that cannot be made", nil, EventPatch{Start: &later, Meet: &yes}, nil, &fakeMeetings{createErr: errors.New("no room")}},
		{"a date whose guests cannot be read", nil, EventPatch{Start: &later}, unreadableGuests, &fakeMeetings{}},
	} {
		series := invitingSeries()
		if tc.series != nil {
			tc.series(&series)
		}
		s, ck, d := inviting(t, series, nil)
		s.SetMeetings(tc.meets)
		edited := editedDate(t, ck)
		if tc.edit != nil {
			tc.edit(&edited)
		}
		d.edited = []rawEvent{edited}
		tc.patch.Tell = []string{"jane@example.com"}
		tc.patch.Cancel = func([]*Mail) error {
			t.Errorf("%s: a cancellation went out", tc.name)
			return nil
		}
		if _, err := s.EventUpdate(t.Context(), "cal1", "ev1", tc.patch); err == nil || len(d.synced) != 0 {
			t.Errorf("%s: %v, saved %d", tc.name, err, len(d.synced))
		}
	}
}

func unreadableGuests(raw *rawEvent) {
	raw.AttendeesEvents = []map[string]any{{"Type": 3, "Data": "bm90IGEgbWVzc2FnZQ==", "Signature": ""}}
}

func TestAMeetingIsGivenBackWhenTheCancellationCannotBeSent(t *testing.T) {
	later, yes := ical.Timed(invitingEvent().Start.Time.Add(time.Hour), "Europe/Vienna"), true
	meetings := &fakeMeetings{}
	s, ck, d := inviting(t, invitingSeries(), nil)
	s.SetMeetings(meetings)
	d.edited = []rawEvent{editedDate(t, ck)}
	_, err := s.EventUpdate(t.Context(), "cal1", "ev1", EventPatch{
		Start: &later, Meet: &yes, Tell: []string{"jane@example.com"},
		Cancel: func([]*Mail) error { return errors.New("the mail server is down") },
	})
	if err == nil || len(d.synced) != 0 || len(meetings.deleted) != 1 {
		t.Errorf("%v, saved %d, gave back %v", err, len(d.synced), meetings.deleted)
	}
}

func TestACancelledDateIsNeverOlderThanItsSeries(t *testing.T) {
	series := invitingSeries()
	series.Sequence = 5
	s, ck, d := inviting(t, series, nil)
	d.edited = []rawEvent{editedDate(t, ck)}
	later := ical.Timed(series.Start.Time.Add(time.Hour), "Europe/Vienna")
	var sent []*Mail
	_, err := s.EventUpdate(t.Context(), "cal1", "ev1", EventPatch{
		Start: &later, Tell: []string{"jane@example.com"},
		Cancel: func(mails []*Mail) error { sent = mails; return nil },
	})
	if err != nil || len(sent) != 1 || !strings.Contains(sent[0].ICS, "SEQUENCE:6") {
		t.Errorf("%+v, %v; want a cancellation numbered after the series' 5", sent, err)
	}
}

func TestTheSameRuleInAnotherOrderIsToldToNobody(t *testing.T) {
	s, _, _ := inviting(t, invitingSeries(), nil)
	rule := "COUNT=4;FREQ=WEEKLY"
	if told, err := s.GuestsToTell(t.Context(), "cal1", "ev1", "", EventPatch{RRule: &rule}); err != nil || len(told) != 0 {
		t.Errorf("told %v, %v", told, err)
	}
}

func TestAnAnswerGivenAfterAPrivateEditIsKeptWhenTheDateIsShared(t *testing.T) {
	s, ck, d := inviting(t, invitingSeries(), map[string]string{"jane@example.com": outsideProton, "carol@proton.me": outsideProton})
	readingIn(t, mustVienna(t))
	acceptedByJane(t, d)
	edited := editedDate(t, ck)
	edited.IsPersonalSingleEdit = true
	edited.AttendeesInfo.Attendees = []rawAttendee{{Token: attendeeToken("uid-1", "jane@example.com")}}
	d.edited = []rawEvent{edited}
	title := "Design sync"
	res, err := s.OccurrenceUpdate(t.Context(), "cal1", "ev1", "2026-11-10T11:00", EventPatch{Title: &title, Tell: []string{"jane@example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := storedAnswer(d.synced[len(d.synced)-1], "jane@example.com"); got != answerWord(t, "accepted").code || !strings.Contains(unfolded(only(t, res.Mails).ICS), "PARTSTAT=ACCEPTED") {
		t.Errorf("jane's answer is stored as %d and mailed as\n%s", got, only(t, res.Mails).ICS)
	}
}

func TestADateChangedWithTheSeriesIsMailedToTheGuestsWhoKnewOfIt(t *testing.T) {
	title := "Design sync"
	for _, personal := range []bool{true, false} {
		s, ck, d := inviting(t, invitingSeries(), nil)
		edited := editedDate(t, ck)
		edited.IsPersonalSingleEdit = personal
		d.edited = []rawEvent{edited}
		res, err := s.EventUpdate(t.Context(), "cal1", "ev1", EventPatch{Title: &title, Tell: []string{"jane@example.com"}})
		if err != nil {
			t.Fatal(err)
		}
		dates := 0
		for _, m := range res.Mails {
			if strings.Contains(m.ICS, "RECURRENCE-ID") {
				dates++
			}
		}
		if want := map[bool]int{true: 0, false: 1}[personal]; dates != want || len(res.Mails) != want+1 {
			t.Errorf("an edit of the organizer's own %v: %d emails, %d of them about the date", personal, len(res.Mails), dates)
		}
		i := slices.IndexFunc(d.synced, func(op map[string]any) bool { return op["ID"] == "edited" })
		if i < 0 || d.synced[i]["Event"].(map[string]any)["IsPersonalSingleEdit"] != personal {
			t.Errorf("an edit of the organizer's own %v is saved as %v", personal, d.synced)
		}
	}
}

func TestAnEditOnlyTheOrganizerSeesIsKeptFromTheGuestsAtProton(t *testing.T) {
	carol, err := pgphelper.GenerateKey("carol", "carol@proton.me")
	if err != nil {
		t.Fatal(err)
	}
	public, err := carol.GetArmoredPublicKey()
	if err != nil {
		t.Fatal(err)
	}
	published, err := json.Marshal(map[string]any{"Address": map[string]any{"Keys": []any{map[string]any{"PublicKey": public, "Primary": 1, "Flags": 3}}}})
	if err != nil {
		t.Fatal(err)
	}
	color, title := "#DB60D6", "Design sync"
	reminders := []string{"15m"}
	mine, theirs := true, false
	for _, tc := range []struct {
		name            string
		edited          *bool
		patch           EventPatch
		personal, added bool
	}{
		{"recoloured", nil, EventPatch{Color: &color}, true, false},
		{"given a reminder", nil, EventPatch{Reminders: &reminders}, true, false},
		{"renamed", nil, EventPatch{Title: &title}, false, true},
		{"recoloured again", &mine, EventPatch{Color: &color}, true, false},
		{"renamed after a recolouring", &mine, EventPatch{Title: &title}, false, true},
		{"recoloured after a renaming", &theirs, EventPatch{Color: &color}, false, false},
	} {
		s, ck, d := inviting(t, invitingSeries(), map[string]string{"jane@example.com": outsideProton, "carol@proton.me": string(published)})
		readingIn(t, mustVienna(t))
		acceptedByJane(t, d)
		if tc.edited != nil {
			edited := editedDate(t, ck)
			edited.IsPersonalSingleEdit = *tc.edited
			edited.AttendeesInfo = d.stored.AttendeesInfo
			d.edited = []rawEvent{edited}
		}
		if _, err := s.OccurrenceUpdate(t.Context(), "cal1", "ev1", "2026-11-10T11:00", tc.patch); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		op := d.synced[len(d.synced)-1]
		event := op["Event"].(map[string]any)
		if _, added := event["AddedProtonAttendees"]; event["IsPersonalSingleEdit"] != tc.personal || added != tc.added {
			t.Errorf("%s: personal %v, handed to the guests at Proton %v", tc.name, event["IsPersonalSingleEdit"], added)
		}
		if got := storedAnswer(op, "jane@example.com"); got != answerWord(t, "accepted").code {
			t.Errorf("%s: jane's answer is stored as %d", tc.name, got)
		}
	}
}
