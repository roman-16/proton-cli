package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/roman-16/proton-cli/internal/account/keys"
	"github.com/roman-16/proton-cli/internal/app"
	"github.com/roman-16/proton-cli/internal/cli/kit"
	"github.com/roman-16/proton-cli/internal/confirm"
	"github.com/roman-16/proton-cli/internal/proton"
	calsvc "github.com/roman-16/proton-cli/internal/service/calendar"
	"github.com/roman-16/proton-cli/internal/ui"
)

type emptyCalendar struct{ asked int }

func (d *emptyCalendar) Do(context.Context, proton.Request) (*proton.Response, error) {
	return nil, errors.New("emptyCalendar only decodes")
}

func (d *emptyCalendar) Decode(_ context.Context, _ proton.Request, out any) error {
	d.asked++
	return json.Unmarshal([]byte(`{}`), out)
}

func TestABlockedCalendarIsNotEvenLookedAt(t *testing.T) {
	reply := strings.Join([]string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//test//EN", "METHOD:REPLY",
		"BEGIN:VEVENT", "UID:uid-1", "DTSTAMP:20260416T090000Z", "DTSTART:20260420T080000Z", "SEQUENCE:0",
		"ORGANIZER:mailto:me@proton.me", "ATTENDEE;PARTSTAT=ACCEPTED:mailto:jane@example.com",
		"END:VEVENT", "END:VCALENDAR", "",
	}, "\r\n")
	for _, tc := range []struct {
		policy, says string
		asked        bool
	}{
		{"calendar:all=deny", "jane@example.com answered an invitation. Your confirmation policy keeps the answer off the event.", false},
		{"mutations=deny", "Your confirmation policy keeps the answer off the event.", false},
		{"drive:all=deny", "is not one you organize", true},
	} {
		source, err := confirm.Parse(tc.policy)
		if err != nil {
			t.Fatal(err)
		}
		var out, errb bytes.Buffer
		calendar := &emptyCalendar{}
		c := &kit.Invocation{Ctx: t.Context(), App: &app.App{
			Calendar: calsvc.New(calendar, func(context.Context) (*keys.Unlocked, error) { return &keys.Unlocked{}, nil }),
			Confirm:  confirm.Policy{source},
			UI:       ui.New(ui.Options{Format: ui.FormatJSON, Out: &out, Err: &errb, NoInput: true}),
		}}
		if err := recordAnswer(c, reply, "jane@example.com", time.Unix(1, 0)); err != nil {
			t.Fatalf("%s: %v", tc.policy, err)
		}
		if (calendar.asked > 0) != tc.asked || !strings.Contains(errb.String(), tc.says) || out.Len() > 0 {
			t.Errorf("%s: asked the calendar %d times, said %q, answered %q", tc.policy, calendar.asked, errb.String(), out.String())
		}
	}
}
