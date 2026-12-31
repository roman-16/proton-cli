package mail

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/proton"
	"github.com/roman-16/proton-cli/internal/units"
)

var alreadySentCodes = map[int]bool{2500: true, 15034: true}

type Unconfirmed struct {
	Draft     string
	Subject   string
	Scheduled bool
	Err       error
}

func (e *Unconfirmed) Error() string {
	outcome := "sent"
	if e.Scheduled {
		outcome = "scheduled"
	}
	return fmt.Sprintf("Proton did not confirm that message %q was %s.", e.Subject, outcome)
}

func (e *Unconfirmed) Unwrap() error { return e.Err }
func (e *Unconfirmed) ExitCode() int { return errs.ExitUnconfirmed }

type AlreadySent struct {
	At        int64
	Scheduled bool
}

func (e *AlreadySent) Error() string {
	switch {
	case e.Scheduled:
		return "That message is already scheduled."
	case e.At == 0:
		return "That message was already sent."
	}
	return "That message was already sent, on " + units.Time(e.At) + "."
}

func (e *AlreadySent) ExitCode() int { return 4 }

type DraftChanged struct {
	Draft   string
	Subject string
}

func (e *DraftChanged) Error() string {
	return fmt.Sprintf("The draft %q has changed since that version. Nothing was sent.", e.Subject)
}

func (e *DraftChanged) ExitCode() int { return 4 }

func (d *Draft) MustBe(version string) error {
	if d.Version == version {
		return nil
	}
	return errs.Naming(d.Content.Subject, &DraftChanged{Draft: d.ID, Subject: d.Content.Subject})
}

func (s *Service) stillAt(ctx context.Context, id, version string) error {
	raw, u, err := s.messageAndKeys(ctx, id)
	if err != nil {
		return err
	}
	if err := unsent(*raw); err != nil {
		return err
	}
	d, err := s.draftOf(ctx, raw, u)
	if err != nil {
		return err
	}
	return d.MustBe(version)
}

func (s *Service) Send(ctx context.Context, c Content, del Delivery) (string, error) {
	if !c.HasRecipients() {
		return "", fmt.Errorf("at least one recipient is required")
	}
	d, err := s.DraftCreate(ctx, c)
	if err != nil {
		return "", err
	}
	if err := s.SendDraft(ctx, d, del); err != nil {
		var unconfirmed *Unconfirmed
		var sent *AlreadySent
		if !errors.As(err, &unconfirmed) && !errors.As(err, &sent) {
			s.discard(ctx, d.ID)
		}
		return "", err
	}
	return d.ID, nil
}

func (s *Service) SendDraft(ctx context.Context, d *Draft, del Delivery) error {
	c := d.Content
	if !c.HasRecipients() {
		return fmt.Errorf("draft %s has no recipients", d.ID)
	}
	if c.From == nil {
		return fmt.Errorf("draft %s has no sending address", d.ID)
	}

	plans, hasEO, err := s.planRecipients(ctx, c, del)
	if err != nil {
		return err
	}

	var eoModulus proton.Modulus
	if hasEO {
		if eoModulus, err = proton.FetchModulus(ctx, s.C); err != nil {
			return err
		}
	}

	packages, err := s.buildPackages(ctx, c, del, d.Attachments, plans, eoModulus)
	if err != nil {
		return err
	}

	body := map[string]any{"ExpirationTime": nil, "AutoSaveContacts": 0, "Packages": packages}
	if del.At > 0 {
		body["DeliveryTime"] = del.At
	}
	expiresIn := del.ExpiresInSeconds
	if expiresIn == 0 && hasEO {
		expiresIn = defaultEOExpirationSeconds
	}
	if expiresIn > 0 {
		body["ExpiresIn"] = expiresIn
	}
	if del.Version != "" {
		if err := s.stillAt(ctx, d.ID, del.Version); err != nil {
			return err
		}
	}
	path := "/mail/v4/messages/" + d.ID
	err = s.C.Decode(ctx, proton.Request{Method: "POST", Path: path, Body: body}, nil)
	var refused *proton.APIError
	if errors.As(err, &refused) && alreadySentCodes[refused.Code] {
		return &AlreadySent{}
	}
	var unconfirmed *proton.Unconfirmed
	if !errors.As(err, &unconfirmed) {
		return err
	}
	slog.DebugContext(ctx, "mail: delivery unconfirmed", "ref", d.ID, "method", "POST", "path", path, "error", err.Error())
	return errs.Naming(c.Subject, &Unconfirmed{Draft: d.ID, Subject: c.Subject, Scheduled: del.At > 0, Err: err})
}
