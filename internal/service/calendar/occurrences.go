package calendar

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/ical"
	"github.com/roman-16/proton-cli/internal/skip"
)

type EventPatch struct {
	Title       *string
	Location    *string
	Description *string
	Start       *ical.DateTime
	Duration    *time.Duration
	AllDay      *bool
	RRule       *string
	Reminders   *[]string
	Status      *string
	Color       *string
	Meet        *bool

	KeepsMeetingTitle bool
	Tell              []string
	Cancel            func([]*Mail) error
}

func (p EventPatch) TouchesTimes() bool {
	return p.Start != nil || p.Duration != nil || p.AllDay != nil
}

func (p EventPatch) Lands(start ical.DateTime) ical.DateTime {
	landed, _ := p.Landing(start)
	return landed
}

func (p EventPatch) Landing(start ical.DateTime) (ical.DateTime, error) {
	allDay := start.AllDay
	if p.Start != nil {
		allDay = allDay && p.Start.AllDay
	}
	if p.AllDay != nil {
		allDay = *p.AllDay
	}
	switch {
	case p.Start == nil && !allDay:
		return start, nil
	case p.Start == nil:
		return ical.Day(start.Wall()), nil
	case allDay:
		return ical.Day(p.Start.Wall()), nil
	case p.Start.AllDay:
		return onDay(start, *p.Start)
	default:
		return *p.Start, nil
	}
}

func onDay(current, day ical.DateTime) (ical.DateTime, error) {
	wall := current.Wall()
	clock := "15:04"
	if wall.Second() != 0 {
		clock = "15:04:05"
	}
	moved, err := ical.ParseTime(day.Time.Format("2006-01-02")+"T"+wall.Format(clock), current.Location())
	return ical.Timed(moved.Time, current.TZID), err
}

func (p EventPatch) apply(v ical.VEvent) ical.VEvent {
	if p.Title != nil {
		v.Summary = *p.Title
	}
	if p.Location != nil {
		v.Location = *p.Location
	}
	if p.Status != nil {
		v.Status = *p.Status
	}
	if p.Description != nil {
		v = v.WithDescription(*p.Description)
	}
	if p.RRule != nil {
		v.RRule = *p.RRule
	}
	if !p.TouchesTimes() {
		return v
	}
	start, end := v.Span()
	dur := end.Time.Sub(start.Time)
	if p.Duration != nil {
		dur = *p.Duration
	}
	return withTimes(v, p.Lands(start), dur)
}

func withTimes(v ical.VEvent, start ical.DateTime, dur time.Duration) ical.VEvent {
	if start.AllDay {
		last := ical.Day(start.Time.Add(dur))
		if !last.Time.After(start.Time) {
			last = ical.Day(start.Time.AddDate(0, 0, 1))
		}
		v.Start, v.End = start, last
		return v
	}
	v.Start, v.End = start, ical.Timed(start.Time.Add(dur), start.TZID)
	return v
}

func (p EventPatch) called(v ical.VEvent) ical.VEvent {
	if p.Meet == nil {
		return v
	}
	if !*p.Meet {
		return v.WithoutCall()
	}
	if _, has := v.Call(); has {
		return v
	}
	return v.WithConference(ical.Conference{Provider: ical.ProviderMeet, URL: "to be made"})
}

func (p EventPatch) reminders(raw rawEvent) ([]map[string]any, error) {
	if p.Reminders == nil {
		return raw.notifications(), nil
	}
	return buildReminders(*p.Reminders)
}

func (p EventPatch) color(raw rawEvent) *string {
	if p.Color == nil {
		return raw.Color
	}
	return optionalColor(*p.Color)
}

type series struct {
	master    stored
	overrides []stored
}

func (c series) overrideAt(at ical.DateTime) *stored {
	for i := range c.overrides {
		if c.overrides[i].model.RecurrenceID.Equal(at) {
			return &c.overrides[i]
		}
	}
	return nil
}

func (c series) idsFrom(at ical.DateTime) []string {
	var out []string
	for _, o := range c.overrides {
		if !o.model.RecurrenceID.Time.Before(at.Time) {
			out = append(out, o.raw.ID)
		}
	}
	return out
}

type exceptions struct {
	kept, gone          []stored
	cancelled, restored []ical.DateTime
}

func (c series) exceptions(updated ical.VEvent) (exceptions, error) {
	old := c.master.model
	if !ical.KeepsItsDates(old, updated) {
		return exceptions{gone: c.overrides, restored: old.ExDates}, nil
	}
	out := exceptions{cancelled: old.ExDates}
	if ical.SameRule(updated.RRule, old.RRule) {
		out.kept = c.overrides
		return out, nil
	}
	for _, o := range c.overrides {
		_, happens, err := updated.OccurrenceAt(*o.model.RecurrenceID)
		if err != nil {
			return exceptions{}, err
		}
		if happens {
			out.kept = append(out.kept, o)
		} else {
			out.gone = append(out.gone, o)
		}
	}
	return out, nil
}

func inherit(date, was, now ical.VEvent) ical.VEvent {
	if date.Summary == was.Summary {
		date.Summary = now.Summary
	}
	if date.Location == was.Location {
		date.Location = now.Location
	}
	if statusOf(date) == statusOf(was) {
		date.Status = now.Status
	}
	same := date.Description == was.Description && callOf(date) == callOf(was)
	described := now.ShownDescription() != was.ShownDescription() && date.ShownDescription() == was.ShownDescription()
	if callOf(now) != callOf(was) && callOf(date) == callOf(was) {
		if now.Conference == nil {
			date = date.WithoutCall()
		} else {
			date = date.WithConference(*now.Conference)
		}
	}
	_, calls := date.Call()
	switch {
	case same:
		date.Description = now.Description
	case described && (date.Conference != nil || !calls):
		date = date.WithDescription(now.ShownDescription())
	}
	return date
}

func (ck *calKeys) inheritOp(date, was stored, now eventBody, reminded bool) (op syncOp, model ical.VEvent, err error) {
	model = inherit(date.model, was.model, now.model)
	recoloured := sameColor(date.raw.Color, was.raw.Color) && !sameColor(now.color, was.raw.Color)
	reminded = reminded && date.model.Start.AllDay == was.model.Start.AllDay && sameReminders(date.raw, was.raw)
	if !recoloured && !reminded && !looksDifferent(model, date.model) {
		return nil, model, nil
	}
	model.Sequence = max(model.Sequence, now.model.Sequence)
	body, err := date.rewrite(model)
	if err != nil {
		return nil, model, err
	}
	if recoloured {
		body.color = now.color
	}
	if reminded {
		body.notifications = now.notifications
	}
	op, err = ck.updateOp(date.raw.ID, body)
	return op, model, err
}

func sameColor(a, b *string) bool {
	return a == b || (a != nil && b != nil && *a == *b)
}

func sameReminders(a, b rawEvent) bool {
	return (a.Notifications == nil) == (b.Notifications == nil) && slices.Equal(a.Notifications, b.Notifications)
}

func (s *Service) loadSeries(ctx context.Context, ck *calKeys, calendarID string, master stored) (series, error) {
	raws, err := s.eventsByUID(ctx, master.raw.UID)
	if err != nil {
		return series{}, err
	}

	out := series{master: master}
	for _, raw := range raws {
		if raw.ID == master.raw.ID || raw.CalendarID != calendarID {
			continue
		}
		e := s.decrypt(ctx, ck, raw)
		if e.readErr != nil {
			skip.Record(ctx, skip.KindEvent, raw.ID, skip.Undecryptable, e.readErr)
			continue
		}
		if !e.model.IsOverride() {
			continue
		}
		out.overrides = append(out.overrides, e)
	}
	return out, nil
}

type occurrenceTarget struct {
	chain    series
	at       ical.DateTime
	instance ical.Occurrence
	override *stored
}

func (s *Service) resolveOccurrence(ctx context.Context, ck *calKeys, calendarID string, master stored, occurrence string) (occurrenceTarget, error) {
	if !master.model.Recurring() {
		return occurrenceTarget{}, errs.Problemf("%s is not a recurring event, so it has no occurrences.", master.raw.ID)
	}
	at, err := master.model.ParseOccurrence(occurrence)
	if err != nil {
		return occurrenceTarget{}, errs.Problemf("%v", err).
			Hint("occurrences are named by their start, as `events list` prints it")
	}
	instance, ok, err := master.model.OccurrenceAt(at)
	if err != nil {
		return occurrenceTarget{}, err
	}
	chain, err := s.loadSeries(ctx, ck, calendarID, master)
	if err != nil {
		return occurrenceTarget{}, err
	}
	override := chain.overrideAt(at)
	if !ok && override == nil {
		return occurrenceTarget{}, &errs.NotFound{Kind: "occurrence", Ref: occurrence}
	}
	return occurrenceTarget{chain: chain, at: at, instance: instance, override: override}, nil
}

func (t occurrenceTarget) row() Event {
	master := t.chain.master
	if t.override != nil {
		ev := t.override.row()
		ev.EventID = master.raw.ID
		ev.StoredID = t.override.raw.ID
		ev.Occurrence = t.at.String()
		ev.RRule = master.model.RRule
		ev.Number = t.instance.Number
		ev.addressed()
		return ev
	}
	return master.occurrenceRow(t.instance)
}

func (t occurrenceTarget) writable() error {
	if t.override == nil {
		return nil
	}
	return t.override.writable()
}

func (t occurrenceTarget) sharedEdit() bool {
	return t.override != nil && !t.override.raw.IsPersonalSingleEdit
}

func (t occurrenceTarget) currentVEvent() ical.VEvent {
	if t.override != nil {
		return t.override.model
	}
	return t.scheduled()
}

func (t occurrenceTarget) scheduled() ical.VEvent {
	v := t.chain.master.model
	v.RRule = ""
	v.ExDates = nil
	v.RecurrenceID = nil
	v.Start = t.instance.Start
	v.End = t.instance.End
	return v
}

func (s *Service) EventUpdate(ctx context.Context, calendarID, eventID string, p EventPatch) (*EventResult, error) {
	ck, err := s.unlockCalendar(ctx, calendarID)
	if err != nil {
		return nil, err
	}
	old, err := s.readMaster(ctx, ck, calendarID, eventID)
	if err != nil {
		return nil, err
	}
	updated, made, unchanged, err := s.withMeet(ctx, ck, p, p.apply(old.model), old.raw.IsOrganizer)
	if err != nil {
		return nil, err
	}
	saved := false
	defer func() {
		if !saved {
			s.giveBack(ctx, made)
		}
	}()

	var dates exceptions
	if old.model.Recurring() {
		chain, err := s.loadSeries(ctx, ck, calendarID, old)
		if err != nil {
			return nil, err
		}
		if dates, err = chain.exceptions(updated); err != nil {
			return nil, err
		}
		updated.ExDates = dates.cancelled
	}
	updated.Sequence = ical.NextSequence(old.model, updated)

	notifs, err := p.reminders(old.raw)
	if err != nil {
		return nil, err
	}
	body, err := old.rewrite(updated)
	if err != nil {
		return nil, err
	}
	body.notifications = notifs
	body.color = p.color(old.raw)
	var untitled untitledMeeting
	if made == nil && p.Title != nil && *p.Title != old.model.Summary {
		body.meetTitle, untitled = s.retitle(ctx, ck, updated, p.KeepsMeetingTitle)
	}
	op, err := ck.updateOp(eventID, body)
	if err != nil {
		return nil, err
	}
	ops := make([]syncOp, 0, len(dates.gone)+len(dates.kept)+1)
	var cancellations []*Mail
	for _, date := range dates.gone {
		ops = append(ops, deleteOp(date.raw.ID))
		if len(p.Tell) == 0 || date.raw.IsPersonalSingleEdit {
			continue
		}
		if err := date.writable(); err != nil {
			return nil, err
		}
		cancellations = append(cancellations, cancelMail(noOlderThan(old, date.model), p.Tell))
	}
	ops = append(ops, op)
	var left []string
	mails := updateMails(updated, old.model, p.Tell)
	for _, date := range dates.kept {
		op, model, err := ck.inheritOp(date, old, body, p.Reminders != nil)
		if err != nil {
			// Recorded and not counted: the date keeps what it held, and the result
			// names it so the reader is told on the screen.
			slog.DebugContext(ctx, "calendar: an edited date could not take over a change to its series",
				"ref", date.raw.ID, "error", err)
			left = append(left, date.model.RecurrenceID.String())
			continue
		}
		if op == nil {
			continue
		}
		ops = append(ops, op)
		if !date.raw.IsPersonalSingleEdit && looksDifferent(model, date.model) {
			mails = append(mails, updateMails(model, date.model, p.Tell)...)
		}
	}
	if len(cancellations) > 0 && p.Cancel != nil {
		if err := p.Cancel(cancellations); err != nil {
			return nil, err
		}
	}
	if _, err := s.sync(ctx, calendarID, ck.memberID, ops); err != nil {
		return nil, err
	}
	saved = true
	untitled.warn(ctx)
	if p.Meet != nil && !*p.Meet && !unchanged {
		s.endMeeting(ctx, ck, old.model)
	}
	return &EventResult{ID: eventID, Left: left, Mails: mails, Call: gaveCall(updated, made), MeetUnchanged: unchanged}, nil
}

func (s *Service) OccurrenceUpdate(ctx context.Context, calendarID, eventID, occurrence string, p EventPatch) (*EventResult, error) {
	ck, err := s.unlockCalendar(ctx, calendarID)
	if err != nil {
		return nil, err
	}
	master, err := s.readMaster(ctx, ck, calendarID, eventID)
	if err != nil {
		return nil, err
	}
	target, err := s.resolveOccurrence(ctx, ck, calendarID, master, occurrence)
	if err != nil {
		return nil, err
	}
	if err := target.writable(); err != nil {
		return nil, err
	}

	current := target.currentVEvent()
	updated, made, unchanged, err := s.withMeet(ctx, ck, p, p.apply(current), master.raw.IsOrganizer)
	if err != nil {
		return nil, err
	}
	saved := false
	defer func() {
		if !saved {
			s.giveBack(ctx, made)
		}
	}()
	updated = updated.AsOverride(master.model, target.at)
	given := master.raw
	if target.sharedEdit() {
		given = target.override.raw
	} else {
		updated.Attendees = master.model.Attendees
	}
	// A replacement may never claim to be older than the series it belongs to, and
	// Proton refuses a sequence that goes backwards.
	updated.Sequence = max(ical.NextSequence(current, updated), master.model.Sequence)

	notifs, err := p.reminders(overrideRaw(target, master))
	if err != nil {
		return nil, err
	}
	body := eventBody{
		model:         updated,
		notifications: notifs,
		color:         p.color(overrideRaw(target, master)),
		isOrganizer:   master.raw.IsOrganizer,
		personal:      !target.sharedEdit() && !looksDifferent(updated, current),
	}
	if !target.sharedEdit() && !body.personal {
		if _, err := s.attachAttendees(ctx, &body, guestsOf(updated)); err != nil {
			return nil, err
		}
		if !asksAgain(updated, current) {
			keepAnswers(body.attendeeList, given.AttendeesInfo.Attendees)
		}
	} else {
		body.attendeeList = attendeeList(given, asksAgain(updated, current))
	}

	var ops []syncOp
	if target.override != nil {
		body.keyPacket = target.override.raw.SharedKeyPacket
		body.calendarKeyPacket = target.override.raw.CalendarKeyPacket
		op, err := ck.updateOp(target.override.raw.ID, body)
		if err != nil {
			return nil, err
		}
		ops = append(ops, op)
	} else {
		// Proton refuses a replacement whose series carries no sequence at all, so
		// the series is written back alongside it. This CLI always writes one, but
		// an event another client created may not have.
		parent, err := ck.rewriteOp(master, master.model)
		if err != nil {
			return nil, err
		}
		op, _, err := ck.createOp(body)
		if err != nil {
			return nil, err
		}
		ops = append(ops, parent, op)
	}

	if _, err := s.sync(ctx, calendarID, ck.memberID, ops); err != nil {
		return nil, err
	}
	saved = true
	return &EventResult{ID: eventID, Mails: updateMails(updated, current, p.Tell), Call: gaveCall(updated, made), MeetUnchanged: unchanged}, nil
}

func (s *Service) SeriesSplit(ctx context.Context, calendarID, eventID, occurrence string, p EventPatch) (*EventResult, error) {
	ck, err := s.unlockCalendar(ctx, calendarID)
	if err != nil {
		return nil, err
	}
	master, err := s.readMaster(ctx, ck, calendarID, eventID)
	if err != nil {
		return nil, err
	}
	if err := undivided(master.model); err != nil {
		return nil, err
	}
	target, err := s.resolveOccurrence(ctx, ck, calendarID, master, occurrence)
	if err != nil {
		return nil, err
	}
	truncated, ok := master.model.TruncateBefore(target.at, target.instance.Number)
	if !ok {
		return nil, errs.Problemf("This is the first occurrence, so there is nothing before it to keep.").
			Hint(fmt.Sprintf("update the whole series instead: drop the @%s from the reference", occurrence))
	}
	truncated.Sequence = master.model.Sequence + 1

	current := target.scheduled()
	remainder, made, unchanged, err := s.withMeet(ctx, ck, p, p.apply(current), master.raw.IsOrganizer)
	if err != nil {
		return nil, err
	}
	saved := false
	defer func() {
		if !saved {
			s.giveBack(ctx, made)
		}
	}()
	remainder, _ = futureOf(master.model, target.at, target.instance.Number, remainder, p)

	notifs, err := p.reminders(master.raw)
	if err != nil {
		return nil, err
	}
	head, err := ck.rewriteOp(master, truncated)
	if err != nil {
		return nil, err
	}
	tailBody := eventBody{
		model:         remainder,
		notifications: notifs,
		color:         p.color(master.raw),
		isOrganizer:   master.raw.IsOrganizer,
	}
	tail, _, err := ck.createOp(tailBody)
	if err != nil {
		return nil, err
	}

	ops := make([]syncOp, 0, len(target.chain.overrides)+2)
	for _, id := range target.chain.idsFrom(target.at) {
		ops = append(ops, deleteOp(id))
	}
	ops = append(ops, head, tail)

	created, err := s.sync(ctx, calendarID, ck.memberID, ops)
	if err != nil {
		return nil, err
	}
	saved = true
	res := &EventResult{ID: eventID, Call: gaveCall(remainder, made), MeetUnchanged: unchanged}
	if len(created) > 0 {
		res.ID = created[len(created)-1]
	}
	return res, nil
}

func (s *Service) EventDelete(ctx context.Context, calendarID, eventID string) error {
	ck, err := s.unlockCalendar(ctx, calendarID)
	if err != nil {
		return err
	}
	raw, err := s.rawEvent(ctx, calendarID, eventID)
	if err != nil {
		return err
	}
	ops := []syncOp{deleteOp(eventID)}
	if raw.UID != "" {
		related, err := s.eventsByUID(ctx, raw.UID)
		if err != nil {
			return err
		}
		for _, other := range related {
			if other.ID != eventID && other.CalendarID == calendarID {
				ops = append(ops, deleteOp(other.ID))
			}
		}
	}
	_, err = s.sync(ctx, calendarID, ck.memberID, ops)
	return err
}

func (s *Service) OccurrenceDelete(ctx context.Context, calendarID, eventID, occurrence string, tellProton bool) error {
	ck, err := s.unlockCalendar(ctx, calendarID)
	if err != nil {
		return err
	}
	master, err := s.readMaster(ctx, ck, calendarID, eventID)
	if err != nil {
		return err
	}
	target, err := s.resolveOccurrence(ctx, ck, calendarID, master, occurrence)
	if err != nil {
		return err
	}
	if err := target.writable(); err != nil {
		return err
	}

	var ops []syncOp
	if target.override != nil {
		ops = append(ops, deleteOp(target.override.raw.ID))
	}
	if excluded, changed := master.model.ExcludeOccurrence(target.at); changed {
		body, err := master.rewrite(excluded)
		if err != nil {
			return err
		}
		if tellProton && !target.sharedEdit() {
			cancelled := target.currentVEvent().AsOverride(master.model, target.at).Cancelled()
			body.cancelled = &cancelled
		}
		op, err := ck.updateOp(master.raw.ID, body)
		if err != nil {
			return err
		}
		ops = append(ops, op)
	}
	_, err = s.sync(ctx, calendarID, ck.memberID, ops)
	return err
}

func (s *Service) SeriesTruncate(ctx context.Context, calendarID, eventID, occurrence string) error {
	ck, err := s.unlockCalendar(ctx, calendarID)
	if err != nil {
		return err
	}
	master, err := s.readMaster(ctx, ck, calendarID, eventID)
	if err != nil {
		return err
	}
	if err := undivided(master.model); err != nil {
		return err
	}
	target, err := s.resolveOccurrence(ctx, ck, calendarID, master, occurrence)
	if err != nil {
		return err
	}
	truncated, ok := master.model.TruncateBefore(target.at, target.instance.Number)
	if !ok {
		return errs.Problemf("This is the first occurrence, so ending the series here removes all of it.").
			Hint(fmt.Sprintf("delete the whole series instead: drop the @%s from the reference", occurrence))
	}

	ops := make([]syncOp, 0, len(target.chain.overrides)+1)
	for _, id := range target.chain.idsFrom(target.at) {
		ops = append(ops, deleteOp(id))
	}
	op, err := ck.rewriteOp(master, truncated)
	if err != nil {
		return err
	}
	_, err = s.sync(ctx, calendarID, ck.memberID, append(ops, op))
	return err
}

func (s *Service) readMaster(ctx context.Context, ck *calKeys, calendarID, eventID string) (stored, error) {
	e, err := s.storedEvent(ctx, ck, calendarID, eventID)
	if err != nil {
		return stored{}, err
	}
	if err := e.writable(); err != nil {
		return stored{}, err
	}
	return e, nil
}

func overrideRaw(t occurrenceTarget, master stored) rawEvent {
	if t.override != nil {
		return t.override.raw
	}
	return master.raw
}

func (ck *calKeys) rewriteOp(e stored, model ical.VEvent) (syncOp, error) {
	body, err := e.rewrite(model)
	if err != nil {
		return nil, err
	}
	return ck.updateOp(e.raw.ID, body)
}

func (e stored) writable() error {
	if e.readErr != nil {
		return fmt.Errorf("read the event before changing it: %w", e.readErr)
	}
	if e.guestsErr != nil {
		return errs.Naming(e.model.Summary, fmt.Errorf("the guests of event %q could not be read, so it was left as it is: %w", e.model.Summary, e.guestsErr))
	}
	return nil
}

func (e stored) rewrite(model ical.VEvent) (eventBody, error) {
	if err := e.writable(); err != nil {
		return eventBody{}, err
	}
	return eventBody{
		model:             model,
		notifications:     e.raw.notifications(),
		color:             e.raw.Color,
		isOrganizer:       e.raw.IsOrganizer,
		personal:          e.raw.IsPersonalSingleEdit,
		keyPacket:         e.raw.SharedKeyPacket,
		calendarKeyPacket: e.raw.CalendarKeyPacket,
		attendeeList:      attendeeList(e.raw, asksAgain(model, e.model)),
	}, nil
}

func attendeeList(raw rawEvent, unanswered bool) []map[string]any {
	if len(raw.AttendeesInfo.Attendees) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(raw.AttendeesInfo.Attendees))
	for _, a := range raw.AttendeesInfo.Attendees {
		status := a.Status
		if unanswered {
			status = 0
		}
		out = append(out, map[string]any{"Token": a.Token, "Status": status})
	}
	return out
}

func keepAnswers(list []map[string]any, given []rawAttendee) {
	for _, entry := range list {
		if a, ok := rawAttendeeByToken(given, entry["Token"].(string)); ok {
			entry["Status"] = a.Status
		}
	}
}

func futureOf(series ical.VEvent, at ical.DateTime, ordinal int, remainder ical.VEvent, p EventPatch) (ical.VEvent, []ical.DateTime) {
	remainder.RRule = series.RRule
	if p.RRule != nil {
		remainder.RRule = *p.RRule
	}
	return remainder.AsFutureSeries(series, at, ordinal, p.RRule != nil)
}
