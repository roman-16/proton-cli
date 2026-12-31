package calendar

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/roman-16/proton-cli/internal/cli/kit"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/ical"
	"github.com/roman-16/proton-cli/internal/ref"
	calsvc "github.com/roman-16/proton-cli/internal/service/calendar"
	"github.com/roman-16/proton-cli/internal/ui"
	"github.com/roman-16/proton-cli/internal/units"
	"github.com/spf13/cobra"
)

func eventsCmd() *cobra.Command {
	c := &cobra.Command{Use: "events", Short: "Events in your calendars"}
	c.AddCommand(eventsListCmd(), eventsGetCmd(), eventsCreateCmd(), eventsUpdateCmd(),
		eventsRespondCmd(), eventsDeleteCmd(), eventsExportCmd(), eventsImportCmd())
	return c
}

func splitOccurrence(reference string) (base, occurrence string) {
	at := strings.LastIndexByte(reference, '@')
	if at < 0 {
		return reference, ""
	}
	if suffix := reference[at+1:]; ref.IsOccurrence(suffix) {
		return reference[:at], suffix
	}
	return reference, ""
}

func resolveEvent(c *kit.Invocation, ref string) (calendarID, eventID, occurrence string, err error) {
	base, occurrence := splitOccurrence(ref)
	first, second, err := kit.ExpandPair(c.App, base)
	if err != nil || first != "" {
		return first, second, occurrence, err
	}
	calendarID, eventID, resolved, err := c.App.Calendar.ResolveEvent(c.Ctx, second)
	if err != nil {
		return "", "", "", err
	}
	if occurrence == "" {
		occurrence = resolved
	}
	return calendarID, eventID, occurrence, nil
}

func eventColumns() []ui.Column[calsvc.Event] {
	return []ui.Column[calsvc.Event]{
		{Header: "ID", ID: true, Cell: func(e calsvc.Event) string { return e.ID }},
		{Header: "DATE", Cell: func(e calsvc.Event) string { return e.Start.Format("2006-01-02") }},
		{Header: "TIME", Cell: func(e calsvc.Event) string {
			if e.AllDay {
				return "all day"
			}
			return e.Start.Format("15:04")
		}},
		{Header: "DURATION", Right: true, Cell: func(e calsvc.Event) string {
			return length(e.Start, e.End, e.AllDay)
		}},
		{Header: "TITLE", Flex: true, Handle: true, Cell: func(e calsvc.Event) string { return e.Title }},
		{Header: "LOCATION", Flex: true, Cell: func(e calsvc.Event) string { return e.Location }},
	}
}

func length(start, end time.Time, allDay bool) string {
	if !allDay {
		return units.Duration(end.Sub(start))
	}
	y, m, d := start.Date()
	ey, em, ed := end.Date()
	return units.Duration(time.Date(ey, em, ed, 0, 0, 0, 0, time.UTC).Sub(time.Date(y, m, d, 0, 0, 0, 0, time.UTC)))
}

func eventsListCmd() *cobra.Command {
	var calendar, keyword string
	var days kit.DayRange
	var held kit.Held[calsvc.Event]
	c := &cobra.Command{
		Use:   "list",
		Short: "List events in a date range",
		Long: "List what is on your calendars between two dates.\n\n" +
			"With neither --after nor --before it covers the next 30 days, starting today.\n" +
			"With one of them, it covers the 30 days starting or ending there.\n\n" +
			"--keyword matches the title, the location, the description, the organizer\n" +
			"and the people invited. On its own it covers every event there has been\n" +
			"and the next three years of every repeating one; with --after or --before\n" +
			"it covers those days instead.\n\n" +
			"Each occurrence of a recurring event is listed on its own day, with a\n" +
			"reference that names that occurrence.\n\n" +
			"Covers every calendar unless --calendar narrows it to one.",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			calIDs, err := listedCalendars(c, calendar)
			if err != nil {
				return err
			}
			events, err := listEvents(c, calIDs, days, keyword)
			if err != nil {
				return err
			}
			return held.Answer(c, ui.TableSpec[calsvc.Event]{
				Noun: "events", Columns: eventColumns(), Filtered: keyword != "",
			}, events)
		}),
	}
	c.Flags().StringVar(&calendar, "calendar", "", "Which calendar, by name or ID (default: all of them)")
	c.Flags().StringVar(&keyword, "keyword", "", "Match text in the title, location, description, organizer or attendees")
	days.Register(c)
	held.Register(c, "events")
	return c
}

func listEvents(c *kit.Invocation, calIDs []string, days kit.DayRange, keyword string) ([]calsvc.Event, error) {
	if keyword == "" {
		first, last := days.Or(calsvc.DefaultDays())
		return c.App.Calendar.EventsList(c.Ctx, calIDs, ical.Days(first, last))
	}
	window := calsvc.SearchWindow()
	if days.Set() {
		first, last := days.Or(calsvc.DefaultDays())
		window = ical.Days(first, last)
	}
	return c.App.Calendar.EventsSearch(c.Ctx, calIDs, window, keyword)
}

func eventsGetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get REF",
		Short: "Show one event, decrypted",
		Long: "Show one event, decrypted.\n\n" +
			"Each attendee is listed with their answer: accepted, tentative, declined or\n" +
			"pending. Somebody outside Proton answers by email, and the answer shows once\n" +
			"that email is opened in Proton Mail or with `mail messages get`.",
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			calID, eventID, occurrence, err := resolveEvent(c, c.Args[0])
			if err != nil {
				return err
			}
			ev, err := c.App.Calendar.EventGet(c.Ctx, calID, eventID, occurrence)
			if err != nil {
				return err
			}
			name, err := c.App.Calendar.CalendarName(c.Ctx, ev.CalendarID)
			if err != nil {
				return err
			}
			when := ev.Start.Format("2006-01-02 15:04")
			until := ev.End.Format("2006-01-02 15:04")
			if ev.AllDay {
				when = ev.Start.Format("2006-01-02") + " (all day)"
				until = ""
			}
			return kit.Show(c, ui.RecordSpec{
				Object: ev,
				Fields: []ui.Field{
					{Label: "Title", Value: ev.Title, Handle: true},
					{Label: "Start", Value: when},
					{Label: "End", Value: until},
					{Label: "Duration", Value: length(ev.Start, ev.End, ev.AllDay)},
					{Label: "Location", Value: ev.Location},
					{Label: "Description", Value: ev.Description},
					{Label: "Video call", Value: callURL(ev.VideoCall)},
					{Label: "Recurrence", Value: ev.RRule},
					{Label: "Occurrence", Value: occurrenceLabel(ev.Event)},
					{Label: "Series", Value: seriesLabel(ev.Event)},
					{Label: "Zone", Value: ev.Zone},
					{Label: "Reminders", Value: strings.Join(ev.Reminders, ", ")},
					{Label: "Status", Value: ev.Status, Always: true},
					{Label: "Organizer", Value: ev.Organizer},
					{Label: "Attendees", Value: attendeeLines(ev.Attendees)},
					kit.ColorField(ev.Color),
					{Label: "Calendar", Value: name},
					kit.SignatureField(string(ev.Signature)),
					{Label: "ID", Value: ev.ID, ID: true},
				},
			})
		}),
	}
}

func attendeeLines(attendees []calsvc.Attendee) string {
	lines := make([]string, 0, len(attendees))
	for _, a := range attendees {
		detail := a.Answer
		if a.Role == calsvc.RoleOptional {
			detail = a.Role + ", " + a.Answer
		}
		lines = append(lines, a.Email+" ("+detail+")")
	}
	return strings.Join(lines, "\n")
}

func occurrenceLabel(e calsvc.Event) string {
	switch {
	case e.Number > 0 && e.Count != nil:
		return fmt.Sprintf("%d of %d", e.Number, *e.Count)
	case e.Number > 0:
		return fmt.Sprintf("%d of a recurring series", e.Number)
	case e.Count == nil && e.RRule != "":
		return "the whole series, which has no end"
	case e.Count != nil && *e.Count > 1:
		return fmt.Sprintf("the whole series, %s", ui.Quantity(*e.Count, "occurrences"))
	}
	return ""
}

func seriesLabel(e calsvc.Event) string {
	if e.Occurrence == "" {
		return ""
	}
	return calsvc.Reference(e.CalendarID, e.EventID, "")
}

const colorParagraph = "--color gives an event a color of its own; without one it is drawn in its\n" +
	"calendar's. Once it has one there is no way back. A color of its own is a paid\n" +
	"feature: on a free account it is stored but not drawn."

type details struct {
	title, location, description string
	start, duration, rrule       string
	end                          string
	status                       *kit.Enum
	color                        *kit.Color
	allDay                       bool
	reminders                    []string
	noReminders                  bool
	meet, noMeet                 bool
}

func (d *details) register(c *cobra.Command, verb string) {
	d.status = &kit.Enum{
		Name: "status", Usage: verb + " whether it is going ahead",
		Values: calsvc.EventStatuses(),
	}
	d.status.Register(c)
	d.color = &kit.Color{
		Name: "color", Usage: verb + " the color, by name (purple) or hex (#8080FF)",
	}
	d.color.Register(c)
	f := c.Flags()
	f.StringVar(&d.title, "title", "", verb+" the title")
	f.StringVar(&d.start, "start", "", verb+" the start: a day, or a day and a time "+
		"(2026-04-16, 2026-04-16T14:00, or full RFC 3339)")
	f.StringVar(&d.end, "end", "", verb+" the end: the last day it runs through, or a day and a time")
	f.StringVar(&d.duration, "duration", "", verb+" how long it lasts (e.g. 15m, 1h, 2h30m, 3d)")
	f.StringVar(&d.location, "location", "", verb+" where it is")
	f.StringVar(&d.description, "description", "", verb+" the description")
	f.StringVar(&d.rrule, "rrule", "", verb+" the recurrence rule, e.g. FREQ=WEEKLY;COUNT=10")
	f.StringArrayVar(&d.reminders, "remind", nil,
		"Remind this long before the start, as DURATION or DURATION:email (repeatable)")
}

func eventsCreateCmd() *cobra.Command {
	var d details
	var calendar string
	var attendees []string
	c := &cobra.Command{
		Use:   "create",
		Short: "Create an event",
		Long: "Create an event.\n\n" +
			"--start takes a day and a time, as 2026-04-16T14:00. A bare day is an event\n" +
			"with no time of day, which --all-day has to say as well.\n\n" +
			"Without --end or --duration an event lasts as long as the calendar it is made\n" +
			"in says a new event lasts, which `settings calendars get` shows; an all-day\n" +
			"event lasts a day.\n\n" +
			"--meet gives the event a Proton Meet link, printed below the confirmation. An\n" +
			"event with an --attendee gets one anyway while `settings set auto-add-meet-links`\n" +
			"is on, and --no-meet leaves it out.\n\n" + colorParagraph,
		RunE: kit.Run([]kit.Step{d.check(true), d.mayLink, judgeAttendees(&attendees)}, func(c *kit.Invocation) error {
			if d.title == "" || d.start == "" {
				return kit.Fail("An event needs a title and a start.").
					Hint(`--title Dentist --start 2026-04-16T14:00`)
			}
			cal, chosen, err := targetCalendar(c, calendar)
			if err != nil {
				return err
			}
			calID := cal.ID
			zone, loc, err := workingZone(c)
			if err != nil {
				return err
			}
			written, err := ical.ParseTime(d.start, loc)
			if err != nil {
				return kit.Fail("--start: %v", err)
			}
			start := written.Anchored(zone)
			dur, fromCalendar, err := d.length(c, calID, start, loc)
			if err != nil {
				return err
			}
			status, err := d.status.Value()
			if err != nil {
				return err
			}
			when := "for " + timeLabel(start)
			if chosen {
				when = "in " + cal.Name + " " + when
			}
			meet, unlinked, err := d.linked(c, attendees)
			if err != nil {
				return err
			}
			if err := mayInvite(c, attendees); err != nil {
				return err
			}
			var res *calsvc.EventResult
			if err := kit.Create(c, ui.ResultSpec{
				Action: ui.Created, Kind: "events", Name: d.title,
				Detail: clauses(when, lengthClause(dur, fromCalendar), meetClause(&meet)),
			}, func() (string, error) {
				var err error
				res, err = c.App.Calendar.EventCreate(c.Ctx, calID, calsvc.EventInput{
					Title: d.title, Location: d.location, Description: d.description,
					Start: start, Duration: dur,
					RRule: d.rrule, Reminders: d.reminders, Attendees: attendees,
					Status: calsvc.ICalStatus(status), Color: d.color.Value(), Meet: meet,
				})
				if err != nil {
					return "", err
				}
				return calsvc.Reference(calID, res.ID, ""), nil
			}); err != nil {
				return err
			}
			if unlinked {
				c.Note("No Proton Meet link was added: %s.", kit.TurnedOff(kit.MakesMeetings))
			}
			showCall(c, res)
			if res != nil {
				savedUntold(c, res.Mails, sendEvery(c, res.Mails))
			}
			return nil
		}),
	}
	d.register(c, "Set")
	d.registerMeet(c, "Leave out the Proton Meet link your settings would add")
	c.Flags().StringVar(&calendar, "calendar", "", "Which calendar, by name or ID (default: your default calendar)")
	c.Flags().BoolVar(&d.allDay, "all-day", false, "An event with no time of day")
	c.Flags().StringArrayVar(&attendees, "attendee", nil,
		"Invite someone, as EMAIL or EMAIL:optional; Proton users are added directly, "+
			"others are emailed (repeatable)")
	return c
}

func eventsUpdateCmd() *cobra.Command {
	var d details
	var onwards bool
	c := &cobra.Command{
		Use:   "update REF",
		Short: "Change an event's title, time, location, description or recurrence",
		Long: "Change an event.\n\n" +
			"Anything you do not mention is left alone, including the reminders and the\n" +
			"recurrence.\n\n" +
			"--start takes a day, which moves the event and leaves its time of day alone,\n" +
			"or a day and a time, which gives an all-day event a time of day and makes it\n" +
			"last what the calendar says a new event lasts. --all-day takes the time of day\n" +
			"away again; --all-day=false is the other direction and needs a --start saying\n" +
			"which time.\n\n" +
			"A reference that names one occurrence of a recurring event changes only that\n" +
			"occurrence. Add --onwards to change it and every later one, or drop the @ part\n" +
			"of the reference to change the whole series, which --dry-run will show you\n" +
			"before you do. With --onwards, the new series' reference is printed. A series\n" +
			"with guests takes no --onwards.\n\n" +
			"Guests outside Proton are emailed about a change to anything but the color\n" +
			"and the reminders.\n\n" +
			"A change to a whole series also reaches the occurrences changed on their\n" +
			"own, except where one has a value of its own.\n\n" +
			"Moving a whole series, or giving it another pattern with --rrule, drops the\n" +
			"changes made to single occurrences, and --onwards drops those from that\n" +
			"occurrence on. Either asks first, or takes --yes. A rule that only ends the\n" +
			"series earlier or later keeps them. Cancelled occurrences stay cancelled\n" +
			"across --onwards. --rrule changes a series, so it needs the whole series\n" +
			"or --onwards.\n\n" +
			"--meet gives the event a Proton Meet link, printed below the confirmation.\n" +
			"--no-meet takes it off and deletes its meeting, except on one occurrence or\n" +
			"with --onwards, where the series keeps the meeting.\n\n" + colorParagraph,
		RunE: kit.Run([]kit.Step{d.check(false), d.mayLink, kit.StepExpand}, func(c *kit.Invocation) error {
			calID, eventID, occurrence, err := resolveEvent(c, c.Args[0])
			if err != nil {
				return err
			}
			if err := takesEvents(c, calID); err != nil {
				return err
			}
			if onwards && occurrence == "" {
				return kit.Fail("--onwards needs a reference that names an occurrence.").
					Hint("`events list` prints one, as CALENDAR/EVENT@2026-04-16T09:00")
			}
			reached, err := reachOf(c, calID, eventID, occurrence, onwards)
			if err != nil {
				return err
			}
			if onwards {
				hints := []string{"drop the @" + occurrence + " to change the whole series"}
				if !c.Changed("rrule") {
					hints = slices.Insert(hints, 0, "leave out --onwards to change this one date")
				}
				if err := reached.got.Undivided(hints...); err != nil {
					return err
				}
			}
			patch, length, err := d.patch(c, calID, reached)
			if err != nil {
				return err
			}
			if at, ok := reached.at(); ok && patch.TouchesTimes() {
				if _, err := patch.Landing(at); err != nil {
					return kit.Fail("--start: %v.", err)
				}
			}
			if err := mayMeet(c, occurrence == "" && reached.meets(), &patch); err != nil {
				return err
			}
			dropped, err := reached.dropped(patch)
			if err != nil {
				return err
			}
			if reached.hasGuests() {
				if patch.Tell, err = c.App.Calendar.GuestsToTell(c.Ctx, calID, eventID, occurrence, patch); err != nil {
					return err
				}
				if err := mayTell(c, patch.Tell, "about the change"); err != nil {
					return err
				}
			}
			reached.losing(dropped)
			extra := reached.extra()
			extra["emailed"] = listed(patch.Tell)
			if len(dropped) > 0 {
				extra["removed_exceptions"] = dropped
			}
			patch.Cancel = func(mails []*calsvc.Mail) error {
				if err := sendInTurn(c, mails); err != nil {
					return errs.Naming(reached.title, fmt.Errorf("event %q was not changed, because the email telling its guests about a date that falls away failed: %w", reached.title, err))
				}
				return nil
			}
			detail := clauses(reached.clause(occurrence, onwards), reached.moved(patch), length, meetClause(patch.Meet), droppedClause(dropped))
			spec := ui.ResultSpec{
				Action: ui.Updated, Kind: "events", Count: 1, Name: reached.name(d.title),
				IDs: []string{calsvc.Reference(calID, eventID, occurrence)}, Extra: extra,
				Preview: droppedPreview(dropped, reached.preview()), Loses: len(dropped) > 0,
				Detail: detail + telling(patch.Tell),
			}
			var res *calsvc.EventResult
			var unsent error
			if onwards {
				err = kit.Create(c, spec, func() (string, error) {
					var err error
					if res, err = c.App.Calendar.SeriesSplit(c.Ctx, calID, eventID, occurrence, patch); err != nil {
						return "", err
					}
					return calsvc.Reference(calID, res.ID, ""), nil
				})
			} else {
				err = kit.Mutate(c, spec, func() error {
					var err error
					if occurrence == "" {
						res, err = c.App.Calendar.EventUpdate(c.Ctx, calID, eventID, patch)
					} else {
						res, err = c.App.Calendar.OccurrenceUpdate(c.Ctx, calID, eventID, occurrence, patch)
					}
					if err != nil {
						return err
					}
					if unsent = sendEvery(c, res.Mails); unsent != nil {
						c.Amend(func(spec *ui.ResultSpec) { spec.Detail, spec.Extra["emailed"] = detail, listed(nil) })
					}
					return nil
				})
			}
			if err != nil {
				return err
			}
			showCall(c, res)
			if res != nil && res.MeetUnchanged {
				c.Note("%s", unchangedNote(*patch.Meet))
			}
			if res == nil {
				return nil
			}
			savedUntold(c, res.Mails, unsent)
			for _, occurrence := range res.Left {
				c.Warn("The occurrence on %s could not be changed with the series, so it stays as it was.", occurrence)
			}
			return nil
		}),
	}
	d.register(c, "Replace")
	d.registerMeet(c, "Take its Proton Meet link off")
	c.Flags().BoolVar(&d.allDay, "all-day", false, "Turn it into an event with no time of day")
	c.Flags().BoolVar(&d.noReminders, "no-remind", false, "Remove the reminders")
	kit.Exclusive(c, "remind", "no-remind")
	c.Flags().BoolVar(&onwards, "onwards", false, "Also change every later occurrence of the series")
	return c
}

func (d *details) patch(c *kit.Invocation, calendarID string, reached *reach) (calsvc.EventPatch, string, error) {
	var p calsvc.EventPatch
	if c.Changed("title") {
		p.Title = &d.title
	}
	if c.Changed("location") {
		p.Location = &d.location
	}
	if c.Changed("description") {
		p.Description = &d.description
	}
	if c.Changed("rrule") {
		p.RRule = &d.rrule
	}
	if c.Changed("all-day") {
		p.AllDay = &d.allDay
	}
	if c.Changed("status") {
		word, err := d.status.Value()
		if err != nil {
			return p, "", err
		}
		status := calsvc.ICalStatus(word)
		p.Status = &status
	}
	if c.Changed("remind") {
		p.Reminders = &d.reminders
	}
	if c.Changed("no-remind") {
		none := []string{}
		p.Reminders = &none
	}
	if d.color.Set() {
		color := d.color.Value()
		p.Color = &color
	}
	if c.Changed("meet") || c.Changed("no-meet") {
		p.Meet = &d.meet
	}

	if !c.Changed("start") {
		return p, "", nil
	}
	zone, loc, err := workingZone(c)
	if err != nil {
		return p, "", err
	}
	written, err := ical.ParseTime(d.start, loc)
	if err != nil {
		return p, "", kit.Fail("--start: %v", err)
	}
	start := written.Anchored(zone)
	p.Start = &start

	gainsATimeOfDay := reached.allDay && !start.AllDay
	if !c.Changed("duration") && !c.Changed("end") && !gainsATimeOfDay {
		return p, "", nil
	}
	dur, fromCalendar, err := d.length(c, calendarID, start, loc)
	if err != nil {
		return p, "", err
	}
	p.Duration = &dur
	return p, lengthClause(dur, fromCalendar), nil
}

func workingZone(c *kit.Invocation) (string, *time.Location, error) {
	zone, err := c.App.Zone(c.Ctx)
	if err != nil {
		return "", nil, err
	}
	loc, err := c.App.Location(c.Ctx)
	if err != nil {
		return "", nil, err
	}
	return zone, loc, nil
}

func timeLabel(d ical.DateTime) string {
	if d.AllDay {
		return d.Time.Format("2006-01-02") + " (all day)"
	}
	zone := d.TZID
	if zone == "" {
		zone = "UTC"
	}
	return d.Wall().Format("2006-01-02 15:04") + " " + zone
}

func lengthClause(dur time.Duration, fromCalendar bool) string {
	if !fromCalendar {
		return ""
	}
	return units.Duration(dur) + " long"
}

const previewSample = 20

type reach struct {
	title  string
	allDay bool
	rows   []calsvc.Event
	total  *int
	series bool
	start  *ical.DateTime
	got    *calsvc.Reach
}

func reachOf(c *kit.Invocation, calID, eventID, occurrence string, onwards bool) (*reach, error) {
	if occurrence != "" && !onwards {
		ev, err := c.App.Calendar.EventGet(c.Ctx, calID, eventID, occurrence)
		if err != nil {
			return nil, err
		}
		one := 1
		return &reach{title: ev.Title, allDay: ev.AllDay, rows: []calsvc.Event{ev.Event}, total: &one}, nil
	}
	got, err := c.App.Calendar.Series(c.Ctx, calID, eventID, occurrence, previewSample)
	if err != nil {
		return nil, err
	}
	return &reach{
		title: got.Title(), series: got.Recurring(), allDay: got.Start.AllDay,
		rows: got.Rows, total: got.Total, start: &got.Start, got: got,
	}, nil
}

func (r *reach) dropped(p calsvc.EventPatch) ([]calsvc.Exception, error) {
	if r.got == nil {
		return nil, nil
	}
	return r.got.Dropped(p)
}

func (r *reach) losing(dropped []calsvc.Exception) {
	if r.total == nil {
		return
	}
	restored := *r.total
	for _, d := range dropped {
		if d.Change == "cancelled" {
			restored++
		}
	}
	r.total = &restored
}

func droppedClause(dropped []calsvc.Exception) string {
	if len(dropped) == 0 {
		return ""
	}
	return "dropping the changes made to " + ui.Quantity(len(dropped), "single occurrences")
}

func droppedPreview(dropped []calsvc.Exception, before func(*ui.UI) error) func(*ui.UI) error {
	if len(dropped) == 0 {
		return before
	}
	table := kit.Preview("single occurrences", []ui.Column[calsvc.Exception]{
		{Header: "OCCURRENCE", Cell: func(e calsvc.Exception) string { return strings.Replace(e.Occurrence, "T", " ", 1) }},
		{Header: "CHANGE", Cell: func(e calsvc.Exception) string { return e.Change }},
	}, dropped)
	return func(u *ui.UI) error {
		if before != nil {
			if err := before(u); err != nil {
				return err
			}
			u.Notef("The changes made to these single occurrences would be dropped:")
		}
		return table(u)
	}
}

func (r *reach) name(renamed string) string {
	if renamed != "" {
		return renamed
	}
	return r.title
}

func (r *reach) clause(occurrence string, onwards bool) string {
	switch {
	case occurrence != "" && onwards:
		return "from " + occurrence + " onwards"
	case occurrence != "":
		return "on " + occurrence
	case !r.series:
		return ""
	case r.total == nil:
		return "and every occurrence of it, a series with no end"
	case *r.total > 1:
		return "and all " + ui.Quantity(*r.total, "occurrences") + " of it"
	}
	return ""
}

func (r *reach) at() (ical.DateTime, bool) {
	if r.start != nil {
		return *r.start, true
	}
	if len(r.rows) == 0 {
		return ical.DateTime{}, false
	}
	first := r.rows[0]
	if r.allDay {
		return ical.Day(first.Start), true
	}
	return ical.Timed(first.Start, first.Zone), true
}

func (r *reach) moved(p calsvc.EventPatch) string {
	at, ok := r.at()
	if !p.TouchesTimes() || !ok {
		return ""
	}
	return "now " + timeLabel(p.Lands(at))
}

func (r *reach) preview() func(*ui.UI) error {
	if !r.series {
		return nil
	}
	return kit.Preview("events", eventColumns(), r.rows)
}

func (r *reach) extra() map[string]any {
	extra := map[string]any{}
	if r.series {
		extra["occurrences"] = r.total
	}
	return extra
}

func (r *reach) hasGuests() bool {
	return slices.ContainsFunc(r.rows, func(e calsvc.Event) bool { return len(e.Attendees) > 0 })
}

func firstArg(c *kit.Invocation) string {
	if len(c.Args) == 0 {
		return ""
	}
	return c.Args[0]
}

func clauses(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, ", ")
}

func (d *details) check(needsStart bool) kit.Step {
	return func(c *kit.Invocation) error {
		if c.Changed("rrule") {
			rule, err := ical.ParseRule(d.rrule)
			if err != nil {
				return kit.Fail("--rrule: %v.", err)
			}
			d.rrule = rule
			onwards := false
			if c.Cmd != nil {
				onwards, _ = c.Cmd.Flags().GetBool("onwards")
			}
			if _, occurrence := splitOccurrence(firstArg(c)); occurrence != "" && !onwards {
				return kit.Fail("--rrule changes a whole series, and %s names one occurrence.", firstArg(c)).
					Hint("add --onwards to change it from there on, or drop the @" + occurrence + " part for the whole series")
			}
		}
		if d.end != "" && d.duration != "" {
			return kit.Fail("--end and --duration both say when it ends.").
				Hint("pass one of them.")
		}
		if !needsStart && !c.Changed("start") {
			for _, flag := range []string{"duration", "end"} {
				if c.Changed(flag) {
					return kit.Fail("--%s needs --start, since a length has to hang off a beginning.", flag)
				}
			}
			if c.Changed("all-day") && !d.allDay {
				return wantsATimeOfDay("2026-04-16")
			}
			return nil
		}
		if d.start == "" {
			return nil
		}
		start, err := ical.ParseTime(d.start, time.UTC)
		if err != nil {
			return kit.Fail("--start: %v", err)
		}
		day := start.Time.Format("2006-01-02")
		switch {
		case d.allDay && !start.AllDay:
			return kit.Fail("--all-day and a time of day in --start contradict each other.").
				Hint("--start " + day + " for the day alone.")
		case c.Changed("all-day") && !d.allDay && start.AllDay:
			return wantsATimeOfDay(day)
		case needsStart && start.AllDay && !d.allDay:
			return kit.Fail("--start names a day but not a time of day.").
				Hint("--start " + day + " --all-day for a whole day, or --start " + day + "T09:00.")
		}
		if d.end != "" {
			end, err := ical.ParseTime(d.end, time.UTC)
			if err != nil {
				return kit.Fail("--end: %v", err)
			}
			if end.AllDay != start.AllDay {
				return kit.Fail("--start and --end disagree on whether the event has a time of day.").
					Hint("write both as days, or both with a time.")
			}
		}
		if d.duration != "" && start.AllDay {
			dur, err := units.ParseDuration(d.duration)
			if err != nil {
				return kit.Fail("--duration: %v", err)
			}
			if dur%(24*time.Hour) != 0 {
				return kit.Fail("--duration for an all-day event is measured in days.").
					Hint("--duration 3d")
			}
		}
		return nil
	}
}

func judgeAttendees(attendees *[]string) kit.Step {
	return func(*kit.Invocation) error {
		for _, raw := range *attendees {
			email, _, roleErr := calsvc.ParseAttendee(raw)
			switch {
			case email == "" && roleErr == nil:
				continue
			case !kit.IsAddress(email):
				return kit.Fail("--attendee: %q is not an email address.", email).
					Hint("--attendee jane@example.com")
			case roleErr != nil:
				return kit.Fail("--attendee %s: after the colon, write optional or required.", strings.TrimSpace(raw)).
					Hint("--attendee " + email + ":optional")
			}
		}
		return nil
	}
}

func wantsATimeOfDay(day string) error {
	return kit.Fail("--all-day=false gives the event a time of day, so --start has to say which.").
		Hint("--all-day=false --start " + day + "T13:00")
}

func (d *details) length(c *kit.Invocation, calendarID string, start ical.DateTime,
	loc *time.Location,
) (dur time.Duration, fromCalendar bool, err error) {
	const day = 24 * time.Hour
	switch {
	case d.end != "":
		end, err := ical.ParseTime(d.end, loc)
		if err != nil {
			return 0, false, kit.Fail("--end: %v", err)
		}
		if start.AllDay {
			days := end.Time.Sub(start.Time)/day + 1
			if days < 1 {
				return 0, false, kit.Fail("--end is before --start.")
			}
			return days * day, false, nil
		}
		if !end.Time.After(start.Time) {
			return 0, false, kit.Fail("--end is not after --start.")
		}
		return end.Time.Sub(start.Time), false, nil
	case d.duration != "":
		dur, err := units.ParseDuration(d.duration)
		if err != nil {
			return 0, false, kit.Fail("--duration: %v", err)
		}
		return dur, false, nil
	case start.AllDay:
		return day, false, nil
	}
	defaults, err := c.App.Calendar.CalendarDefaults(c.Ctx, calendarID)
	if err != nil {
		return 0, false, err
	}
	minutes := defaults.Duration
	if minutes <= 0 {
		minutes = composerDefaultMinutes
	}
	return time.Duration(minutes) * time.Minute, true, nil
}

const composerDefaultMinutes = 30

func eventsRespondCmd() *cobra.Command {
	answer := &kit.Enum{
		Name: "answer", Usage: "Your reply to the invitation",
		Values: calsvc.Replies(),
	}
	c := &cobra.Command{
		Use:   "respond REF",
		Short: "Answer an invitation, telling the organizer",
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			reply, err := answer.Value()
			if err != nil {
				return err
			}
			calID, eventID, occurrence, err := resolveEvent(c, c.Args[0])
			if err != nil {
				return err
			}
			if err := takesEvents(c, calID); err != nil {
				return err
			}
			if occurrence != "" {
				return kit.Fail("An answer applies to the whole series, not to one occurrence.").
					Hint(fmt.Sprintf("drop the @%s from the reference", occurrence))
			}
			if err := mayAnswer(c, calID, eventID); err != nil {
				return err
			}
			var res *calsvc.RespondResult
			if err := kit.Mutate(c, ui.ResultSpec{
				Action: ui.Responded, Kind: "events", Count: 1,
				Detail: reply, IDs: []string{calsvc.Reference(calID, eventID, "")},
			}, func() error {
				var err error
				res, err = c.App.Calendar.EventRespond(c.Ctx, calID, eventID, reply)
				return err
			}); err != nil {
				return err
			}
			if res != nil && res.Reply != nil && !c.Blocks(kit.SendsMail) {
				if err := sendMail(c, res.Reply); err != nil {
					slog.WarnContext(c.Ctx, fmt.Sprintf("You responded, but telling the organizer by email failed: %v", err), "error", err)
				}
			}
			return nil
		}),
	}
	answer.Register(c)
	_ = c.MarkFlagRequired("answer")
	return c
}

func eventsDeleteCmd() *cobra.Command {
	var onwards bool
	c := &cobra.Command{
		Use:   "delete REF...",
		Short: "Delete events",
		Long: "Delete events.\n\n" +
			"A reference that names one occurrence of a recurring event deletes only that\n" +
			"occurrence. Add --onwards to delete it and every later one, or drop the @ part\n" +
			"of the reference to delete the whole series. A series with guests takes no\n" +
			"--onwards: `events update --rrule` ends it earlier.\n\n" +
			"Guests outside Proton are emailed a cancellation first. When it cannot be\n" +
			"sent, the event stays.",
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			type target struct {
				calID, eventID, occurrence, title string
				cancellation                      calsvc.Cancellation
			}
			targets := make([]target, 0, len(c.Args))
			var told []string
			var rows []calsvc.Event
			var reached *reach
			counted, endless, anySeries := 0, false, false
			seen, spanned, singles := map[string]bool{}, map[string]string{}, map[string][]string{}
			for _, ref := range c.Args {
				calID, eventID, occurrence, err := resolveEvent(c, ref)
				if err != nil {
					return err
				}
				if err := takesEvents(c, calID); err != nil {
					return err
				}
				if onwards && occurrence == "" {
					return kit.Fail("--onwards needs a reference that names an occurrence.").
						Hint("`events list` prints one, as CALENDAR/EVENT@2026-04-16T09:00")
				}
				reached, err = reachOf(c, calID, eventID, occurrence, onwards)
				if err != nil {
					return err
				}
				if onwards {
					if err := reached.got.Undivided("leave out --onwards to delete this one date",
						endingBefore(c, reached.got, calID, eventID, occurrence)); err != nil {
						return err
					}
				}
				event, at := calsvc.Reference(calID, eventID, ""), calsvc.Reference(calID, eventID, occurrence)
				spans := occurrence == "" || onwards
				earlier := ""
				switch {
				case seen[at]:
					earlier = at
				case spanned[event] != "":
					earlier = spanned[event]
				case spans && len(singles[event]) > 0:
					earlier = singles[event][0]
				}
				if earlier != "" {
					return errs.Naming(reached.title, kit.Fail("%s and %s both name event %q.", earlier, at, reached.title).
						Hint("pass each event once"))
				}
				seen[at] = true
				if spans {
					spanned[event] = at
				} else {
					singles[event] = append(singles[event], at)
				}
				anySeries = anySeries || reached.series
				t := target{calID: calID, eventID: eventID, occurrence: occurrence, title: reached.title}
				if reached.hasGuests() {
					if t.cancellation, err = c.App.Calendar.Cancellation(c.Ctx, calID, eventID, occurrence); err != nil {
						return err
					}
					if t.cancellation.Mail != nil {
						told = append(told, t.cancellation.Mail.Recipients...)
					}
				}
				targets = append(targets, t)
				rows = append(rows, reached.rows...)
				if reached.total == nil {
					endless = true
					continue
				}
				counted += *reached.total
			}

			refs := make([]string, 0, len(targets))
			for _, t := range targets {
				refs = append(refs, calsvc.Reference(t.calID, t.eventID, t.occurrence))
			}
			whole := &reach{rows: rows, total: &counted, series: anySeries}
			if endless {
				whole.total = nil
			}
			detail, name := "", ""
			if len(targets) == 1 {
				detail = reached.clause(targets[0].occurrence, onwards)
				name = reached.title
			}
			remove := func(t target) error {
				if err := sendMail(c, t.cancellation.Mail); err != nil {
					return errs.Naming(t.title, fmt.Errorf("event %q was not deleted, because the email telling its guests failed: %w", t.title, err))
				}
				switch {
				case t.occurrence == "":
					return c.App.Calendar.EventDelete(c.Ctx, t.calID, t.eventID)
				case onwards:
					return c.App.Calendar.SeriesTruncate(c.Ctx, t.calID, t.eventID, t.occurrence)
				}
				return c.App.Calendar.OccurrenceDelete(c.Ctx, t.calID, t.eventID, t.occurrence, t.cancellation.AtProton)
			}
			told = kit.Dedupe(told)
			if err := mayTell(c, told, "about the cancellation"); err != nil {
				return err
			}
			extra := whole.extra()
			extra["emailed"] = listed(told)
			return kit.Mutate(c, ui.ResultSpec{
				Action: ui.Deleted, Kind: "events", Count: len(targets), IDs: refs,
				Name: name, Detail: detail + telling(told), Preview: whole.preview(), Extra: extra,
			}, func() error {
				for i, t := range targets {
					if err := remove(t); err != nil {
						if i > 0 {
							c.Note("%s already deleted: %s.", ui.Quantity(i, "events"), mentions(c, refs[:i]))
						}
						return err
					}
				}
				return nil
			})
		}),
	}
	c.Flags().BoolVar(&onwards, "onwards", false, "Also delete every later occurrence of the series")
	return c
}

func mentions(c *kit.Invocation, refs []string) string {
	shown := make([]string, 0, len(refs))
	for _, ref := range refs {
		shown = append(shown, c.Mention(ref))
	}
	return ui.Listing(shown)
}

func endingBefore(c *kit.Invocation, r *calsvc.Reach, calID, eventID, occurrence string) string {
	rule, ok := r.RuleBefore()
	if !ok {
		return "drop the @" + occurrence + " to delete the whole series"
	}
	return fmt.Sprintf("end the series before it: %s calendar events update %s --rrule %q",
		kit.Program, c.Mention(calsvc.Reference(calID, eventID, "")), rule)
}

func (d *details) mayLink(c *kit.Invocation) error {
	if !d.meet {
		return nil
	}
	return c.Through(kit.MakesMeetings, "")
}

func (d *details) linked(c *kit.Invocation, attendees []string) (meet, unlinked bool, err error) {
	if d.meet {
		return true, false, nil
	}
	if c.Changed("meet") || c.Changed("no-meet") || guests(attendees) == 0 || !c.App.Calendar.AutoAddsMeet(c.Ctx) {
		return false, false, nil
	}
	if c.Blocks(kit.MakesMeetings) {
		return false, true, nil
	}
	return true, false, c.Through(kit.MakesMeetings, "")
}

func (r *reach) meets() bool { return r.got != nil && r.got.Meets() }

func mayMeet(c *kit.Invocation, meets bool, p *calsvc.EventPatch) error {
	if !meets {
		return nil
	}
	if p.Meet != nil && !*p.Meet {
		return c.Through(kit.DeletesMeetings, "Taking the Proton Meet link off deletes its meeting")
	}
	if p.Title == nil {
		return nil
	}
	if p.KeepsMeetingTitle = c.Blocks(kit.RenamesMeetings); p.KeepsMeetingTitle {
		return nil
	}
	return c.Through(kit.RenamesMeetings, "")
}

func mayInvite(c *kit.Invocation, attendees []string) error {
	if len(attendees) == 0 || c.Unrestricted(kit.SendsMail) {
		return nil
	}
	outside, err := c.App.Calendar.OutsideGuests(c.Ctx, attendees)
	if err != nil || len(outside) == 0 {
		return err
	}
	return c.Through(kit.SendsMail, "Inviting "+ui.Listing(outside)+" means sending mail")
}

func mayTell(c *kit.Invocation, outside []string, what string) error {
	if len(outside) == 0 {
		return nil
	}
	return c.Through(kit.SendsMail, "Telling "+ui.Listing(outside)+" "+what+" means sending mail")
}

func telling(guests []string) string {
	if len(guests) == 0 {
		return ""
	}
	return ", telling " + ui.Listing(guests)
}

func listed(guests []string) []string {
	if guests == nil {
		return []string{}
	}
	return guests
}

func mayAnswer(c *kit.Invocation, calID, eventID string) error {
	if c.Unrestricted(kit.SendsMail) {
		return nil
	}
	organizer, outside, err := c.App.Calendar.Organizer(c.Ctx, calID, eventID)
	if err != nil || organizer == "" || (!outside && c.Blocks(kit.SendsMail)) {
		return err
	}
	return c.Through(kit.SendsMail, "Answering "+organizer+" means sending mail")
}

func savedUntold(c *kit.Invocation, mails []*calsvc.Mail, err error) {
	if err == nil {
		return
	}
	var guests []string
	for _, m := range mails {
		guests = append(guests, m.Recipients...)
	}
	slog.WarnContext(c.Ctx, fmt.Sprintf("The change was saved, but telling %s failed: %v", ui.Listing(kit.Dedupe(guests)), err), "error", err)
}

func (d *details) registerMeet(c *cobra.Command, without string) {
	c.Flags().BoolVar(&d.meet, "meet", false, "Give it a Proton Meet link")
	c.Flags().BoolVar(&d.noMeet, "no-meet", false, without)
	kit.Exclusive(c, "meet", "no-meet")
}

func meetClause(meet *bool) string {
	switch {
	case meet == nil:
		return ""
	case *meet:
		return "with a Proton Meet link"
	}
	return "without its Proton Meet link"
}

func unchangedNote(meet bool) string {
	if meet {
		return "The event already has a Proton Meet link."
	}
	return "The event has no Proton Meet link."
}

func callURL(call *calsvc.VideoCall) string {
	if call == nil {
		return ""
	}
	return call.URL
}

func showCall(c *kit.Invocation, res *calsvc.EventResult) {
	if res == nil || res.Call == nil || c.UI().Format.Machine() {
		return
	}
	c.Note("Join with Proton Meet: %s", res.Call.URL)
}

func guests(attendees []string) int {
	n := 0
	for _, a := range attendees {
		if email, _, _ := calsvc.ParseAttendee(a); email != "" {
			n++
		}
	}
	return n
}

func listedCalendars(c *kit.Invocation, ref string) ([]string, error) {
	cals, err := c.App.Calendar.CalendarsWithKeys(c.Ctx)
	if err != nil {
		return nil, err
	}
	if ref != "" {
		id, err := resolveCalendar(c, ref)
		if err != nil {
			return nil, err
		}
		return []string{id}, nil
	}
	ids := make([]string, 0, len(cals))
	for _, cal := range cals {
		ids = append(ids, cal.ID)
	}
	return ids, nil
}

func resolveCalendar(c *kit.Invocation, ref string) (string, error) {
	expanded, err := kit.Expand(c.App, ref)
	if err != nil {
		return "", err
	}
	return c.App.Calendar.ResolveCalendarID(c.Ctx, expanded)
}

func targetCalendar(c *kit.Invocation, ref string) (cal calsvc.Calendar, chosen bool, err error) {
	if ref == "" {
		cal, err = c.App.Calendar.DefaultCalendar(c.Ctx)
		if errors.Is(err, calsvc.ErrNoCalendarTakesEvents) {
			return cal, false, kit.Fail("You have no calendar that takes events.").
				Hint(kit.Program + " calendar settings calendars create --name Personal")
		}
		return cal, true, err
	}
	expanded, err := kit.Expand(c.App, ref)
	if err != nil {
		return cal, false, err
	}
	if _, err := c.App.Calendar.CalendarsWithKeys(c.Ctx); err != nil {
		return cal, false, err
	}
	if cal, err = calendarList(c).Find(c.Ctx, expanded); err != nil {
		return cal, false, err
	}
	return cal, false, cal.TakesEvents()
}

func takesEvents(c *kit.Invocation, calendarID string) error {
	cal, err := calendarList(c).Find(c.Ctx, calendarID)
	if err != nil {
		return err
	}
	return cal.TakesEvents()
}

func eventsExportCmd() *cobra.Command {
	var calendar string
	var days kit.DayRange
	var dest kit.Destination
	var all bool
	c := &cobra.Command{
		Use:   "export",
		Short: "Write events out as an .ics file",
		Long: "Write events out as an .ics file.\n\n" +
			"With neither --after nor --before it covers the next 30 days, starting today.\n" +
			"With one of them, it covers the 30 days starting or ending there. --all covers\n" +
			"every event, whenever it is.\n\n" +
			"A recurring series is written once, with its rule, so another client reads\n" +
			"it back as the same series.",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			if err := dest.Validate(true); err != nil {
				return err
			}
			calIDs, err := listedCalendars(c, calendar)
			if err != nil {
				return err
			}
			var within *ical.Window
			name := ""
			if all {
				if name, err = wholeName(c, calendar, calIDs); err != nil {
					return err
				}
			} else {
				first, last := days.Or(calsvc.DefaultDays())
				w := ical.Days(first, last)
				within = &w
				name = fmt.Sprintf("%s to %s.ics", first.Format("2006-01-02"), last.Format("2006-01-02"))
			}
			events, err := c.App.Calendar.EventsExport(c.Ctx, calIDs, within)
			if err != nil {
				return err
			}
			doc := []byte(ical.Calendar(events))
			var written string
			if err := kit.Mutate(c, ui.ResultSpec{
				Action: ui.Exported, Kind: "events", Count: len(events),
				Detail: "to " + dest.Describe(), AnswerFollows: dest.Stdout(),
			}, func() error {
				written, err = dest.Write(c, name, doc)
				return err
			}); err != nil {
				return err
			}
			if written != "" {
				c.Note("Wrote %s.", written)
			}
			return nil
		}),
	}
	c.Flags().StringVar(&calendar, "calendar", "", "Which calendar, by name or ID (default: all of them)")
	days.Register(c)
	dest.Register(c)
	kit.All(c.Flags(), &all)
	kit.Exclusive(c, "all", "after")
	kit.Exclusive(c, "all", "before")
	return c
}

func wholeName(c *kit.Invocation, calendar string, ids []string) (string, error) {
	if calendar == "" || len(ids) != 1 {
		return "all calendars.ics", nil
	}
	cals, err := c.App.Calendar.CalendarsList(c.Ctx)
	if err != nil {
		return "", err
	}
	for _, cal := range cals {
		if cal.ID == ids[0] {
			return cal.Name + ".ics", nil
		}
	}
	return ids[0] + ".ics", nil
}

func eventsImportCmd() *cobra.Command {
	var calendar string
	c := &cobra.Command{
		Use:   "import PATH",
		Short: "Read events in from an .ics file",
		Long: "Read events in from an .ics file, or from stdin with -.\n\n" +
			"An event is addressed by its UID, so reading a file back changes that event\n" +
			"rather than making a second one.\n\n" +
			"Participants are left out. An imported event is a record; no invitations\n" +
			"are sent.\n\n" +
			"A color in the file becomes the nearest of Proton's twenty accent colors,\n" +
			"since those are the only ones it stores.",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			text, err := kit.ReadTextArg(c, c.Args[0], "PATH")
			if err != nil {
				return err
			}
			if c.Args[0] != "-" {
				b, err := os.ReadFile(c.Args[0])
				if err != nil {
					return kit.Fail("could not read %s: %v", c.Args[0], err)
				}
				text = string(b)
			}
			events, err := ical.ParseCalendar(text)
			if err != nil {
				return kit.Fail("%s is not a calendar file: %v", c.Args[0], err)
			}
			if len(events) == 0 {
				return kit.Fail("%s holds no events.", c.Args[0])
			}
			cal, chosen, err := targetCalendar(c, calendar)
			if err != nil {
				return err
			}
			detail := "from " + c.Args[0]
			if chosen {
				detail += " into " + cal.Name
			}
			return kit.Attempt(c, ui.ResultSpec{
				Action: ui.Imported, Kind: "events", Count: len(events),
				Detail:  detail,
				Preview: kit.Preview("events", importColumns(), events),
			}, func() ([]calsvc.SkippedEvent, error) {
				res, err := c.App.Calendar.EventsImport(c.Ctx, cal.ID, events)
				if err != nil {
					return nil, err
				}
				return res.Skipped, nil
			})
		}),
	}
	c.Flags().StringVar(&calendar, "calendar", "", "Which calendar to import into, by name or ID (default: your default calendar)")
	return c
}

func importColumns() []ui.Column[ical.VEvent] {
	return []ui.Column[ical.VEvent]{
		{Header: "WHEN", Cell: func(v ical.VEvent) string {
			if v.Start.IsZero() {
				return ""
			}
			if v.Start.AllDay {
				return v.Start.Time.Format("2006-01-02")
			}
			return v.Start.Time.Local().Format("2006-01-02 15:04")
		}},
		{Header: "TITLE", Flex: true, Cell: func(v ical.VEvent) string { return v.Summary }},
		{Header: "REPEATS", Cell: func(v ical.VEvent) string { return v.RRule }},
	}
}
