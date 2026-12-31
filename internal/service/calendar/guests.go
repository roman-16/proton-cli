package calendar

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/roman-16/proton-cli/internal/account/keys"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/ical"
	"github.com/roman-16/proton-cli/internal/proton"
)

type Mail struct {
	From       string
	ICS        string
	Recipients []string
	Subject    string
	Body       string
	Method     string
}

const statusConfirmed = "CONFIRMED"

func guestsOf(v ical.VEvent) []string {
	out := make([]string, 0, len(v.Attendees))
	for _, a := range v.Attendees {
		out = append(out, a.Email+":"+RoleWord(a.Role))
	}
	return out
}

func emailsOf(v ical.VEvent) []string {
	out := make([]string, 0, len(v.Attendees))
	for _, a := range v.Attendees {
		out = append(out, a.Email)
	}
	return out
}

func callOf(v ical.VEvent) ical.Call {
	call, _ := v.Call()
	return call
}

func statusOf(v ical.VEvent) string {
	if v.Status == "" {
		return statusConfirmed
	}
	return v.Status
}

func asksAgain(updated, old ical.VEvent) bool {
	return ical.NextSequence(old, updated) > old.Sequence
}

func looksDifferent(updated, old ical.VEvent) bool {
	return !ical.KeepsItsDates(old, updated) ||
		updated.Summary != old.Summary ||
		updated.Location != old.Location ||
		updated.ShownDescription() != old.ShownDescription() ||
		statusOf(updated) != statusOf(old) ||
		!ical.SameRule(updated.RRule, old.RRule) ||
		callOf(updated) != callOf(old)
}

func (s *Service) GuestsToTell(ctx context.Context, calendarID, eventID, occurrence string, p EventPatch) ([]string, error) {
	seen, err := s.hosted(ctx, calendarID, eventID, occurrence)
	if err != nil || seen == nil || !looksDifferent(p.called(p.apply(*seen)), *seen) {
		return nil, err
	}
	outside, _, err := s.guestsAt(ctx, emailsOf(*seen))
	return outside, err
}

func (s *Service) OutsideGuests(ctx context.Context, attendees []string) ([]string, error) {
	_, _, _, outside, err := s.resolveAttendees(ctx, "", attendees)
	return outside, err
}

type Cancellation struct {
	Mail     *Mail
	AtProton bool
}

func (s *Service) Cancellation(ctx context.Context, calendarID, eventID, occurrence string) (Cancellation, error) {
	seen, err := s.hosted(ctx, calendarID, eventID, occurrence)
	if err != nil || seen == nil {
		return Cancellation{}, err
	}
	outside, atProton, err := s.guestsAt(ctx, emailsOf(*seen))
	if err != nil {
		return Cancellation{}, err
	}
	c := Cancellation{AtProton: atProton}
	if len(outside) > 0 {
		c.Mail = cancelMail(*seen, outside)
	}
	return c, nil
}

func (s *Service) hosted(ctx context.Context, calendarID, eventID, occurrence string) (*ical.VEvent, error) {
	ck, err := s.unlockCalendar(ctx, calendarID)
	if err != nil {
		return nil, err
	}
	master, err := s.readMaster(ctx, ck, calendarID, eventID)
	if err != nil || master.raw.IsOrganizer != 1 || len(master.model.Attendees) == 0 {
		return nil, err
	}
	if occurrence == "" {
		return &master.model, nil
	}
	target, err := s.resolveOccurrence(ctx, ck, calendarID, master, occurrence)
	if err != nil {
		return nil, err
	}
	if err := target.writable(); err != nil {
		return nil, err
	}
	seen := noOlderThan(master, target.currentVEvent().AsOverride(master.model, target.at))
	return &seen, nil
}

func noOlderThan(master stored, date ical.VEvent) ical.VEvent {
	date.Sequence = max(date.Sequence, master.model.Sequence)
	return date
}

func (s *Service) guestsAt(ctx context.Context, emails []string) (outside []string, atProton bool, err error) {
	for _, email := range emails {
		here, err := keys.AtProton(ctx, s.C, email)
		switch {
		case proton.NothingReaches(err):
			// Recorded and not counted: an address Proton says is gone has nobody
			// behind it to tell, and the list of who is told is on the screen.
			slog.DebugContext(ctx, "calendar: a guest's address no longer exists", "signer", email)
		case err != nil:
			return nil, false, err
		case here:
			atProton = true
		default:
			outside = append(outside, email)
		}
	}
	return outside, atProton, nil
}

func inviteMail(v ical.VEvent, recipients []string) *Mail {
	return &Mail{
		From:       v.Organizer,
		ICS:        v.Unanswered().Document("REQUEST"),
		Recipients: recipients,
		Subject:    "Invitation: " + v.Summary,
		Body:       fmt.Sprintf("You have been invited to %q.\n\nThe calendar invitation is attached.", v.Summary),
		Method:     "REQUEST",
	}
}

func updateMails(updated, old ical.VEvent, recipients []string) []*Mail {
	if len(recipients) == 0 {
		return nil
	}
	if asksAgain(updated, old) {
		updated = updated.Unanswered()
	}
	updated.DTStamp = time.Now()
	return []*Mail{{
		From:       updated.Organizer,
		ICS:        updated.Document("REQUEST"),
		Recipients: recipients,
		Subject:    "Updated invitation: " + updated.Summary,
		Body:       fmt.Sprintf("%q has been updated.\n\nThe updated calendar invitation is attached.", updated.Summary),
		Method:     "REQUEST",
	}}
}

func cancelMail(v ical.VEvent, recipients []string) *Mail {
	what := fmt.Sprintf("%q", v.Summary)
	if v.IsOverride() {
		what += " on " + dated(v.Start)
	}
	return &Mail{
		From:       v.Organizer,
		ICS:        v.CancelDocument(),
		Recipients: recipients,
		Subject:    "Cancelled: " + v.Summary,
		Body:       what + " has been cancelled.\n\nThe cancellation is attached.",
		Method:     "CANCEL",
	}
}

func dated(at ical.DateTime) string {
	if at.AllDay {
		return at.Time.Format("2006-01-02")
	}
	zone := at.TZID
	if zone == "" {
		zone = "UTC"
	}
	return at.Wall().Format("2006-01-02 15:04") + " " + zone
}

func undivided(v ical.VEvent, hints ...string) error {
	if len(v.Attendees) == 0 {
		return nil
	}
	return errs.Naming(v.Summary, errs.Problemf("%q has guests, so --onwards cannot split it.", v.Summary).Hint(hints...))
}
