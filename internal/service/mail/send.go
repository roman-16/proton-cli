package mail

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/proton"
)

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
		if !errors.As(err, &unconfirmed) {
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
	path := "/mail/v4/messages/" + d.ID
	err = s.C.Decode(ctx, proton.Request{Method: "POST", Path: path, Body: body}, nil)
	var unconfirmed *proton.Unconfirmed
	if !errors.As(err, &unconfirmed) {
		return err
	}
	slog.DebugContext(ctx, "mail: delivery unconfirmed", "ref", d.ID, "method", "POST", "path", path, "error", err.Error())
	return errs.Naming(c.Subject, &Unconfirmed{Draft: d.ID, Subject: c.Subject, Scheduled: del.At > 0, Err: err})
}
