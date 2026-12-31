package calendar

import (
	"github.com/roman-16/proton-cli/internal/cli/kit"
	calsvc "github.com/roman-16/proton-cli/internal/service/calendar"
	mailsvc "github.com/roman-16/proton-cli/internal/service/mail"
	"github.com/spf13/cobra"
)

func New() *cobra.Command {
	c := &cobra.Command{
		Use:   "calendar",
		Short: "Calendars and events",
	}
	c.AddCommand(bookingPagesCmd(), busyTimesCmd(), eventsCmd(), invitationsCmd(), remindersCmd(), settingsCmd())
	return c
}

func sendInTurn(c *kit.Invocation, mails []*calsvc.Mail) error {
	for _, m := range mails {
		if err := sendMail(c, m); err != nil {
			return err
		}
	}
	return nil
}

func sendEvery(c *kit.Invocation, mails []*calsvc.Mail) (first error) {
	for _, m := range mails {
		if err := sendMail(c, m); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func sendMail(c *kit.Invocation, m *calsvc.Mail) error {
	if m == nil {
		return nil
	}
	sender, err := c.App.Mail.ResolveSender(c.Ctx, mailsvc.SenderRequest{ParentAddress: m.From})
	if err != nil {
		return err
	}
	_, err = c.App.Mail.Send(c.Ctx, mailsvc.Content{
		From:    sender,
		To:      mailsvc.ParseRecipients(m.Recipients),
		Subject: m.Subject,
		Body:    m.Body,
		Attach: []mailsvc.LocalAttachment{{
			Filename: "invite.ics",
			MIMEType: "text/calendar; method=" + m.Method,
			Data:     []byte(m.ICS),
		}},
	}, mailsvc.Delivery{})
	return err
}
