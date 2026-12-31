package mail

import (
	"cmp"
	"log/slog"
	"slices"
	"time"

	"github.com/roman-16/proton-cli/internal/cli/kit"
	calsvc "github.com/roman-16/proton-cli/internal/service/calendar"
	mailsvc "github.com/roman-16/proton-cli/internal/service/mail"
	"github.com/roman-16/proton-cli/internal/ui"
)

const unreadInvitation = "The invitation attached to a message would not open, so the answer in it is not on the event."

func recordAnswers(c *kit.Invocation, msgs []mailsvc.Full) error {
	ordered := slices.Clone(msgs)
	slices.SortStableFunc(ordered, func(a, b mailsvc.Full) int { return cmp.Compare(a.Time, b.Time) })
	for i := range ordered {
		if err := recordAnswersIn(c, &ordered[i]); err != nil {
			return err
		}
	}
	return nil
}

func recordAnswersIn(c *kit.Invocation, msg *mailsvc.Full) error {
	sender, _ := msg.Sender["Address"].(string)
	for _, att := range mailsvc.CalendarAttachments(msg.Attachments) {
		doc, _, err := c.App.Mail.AttachmentDownload(c.Ctx, msg.ID, att.ID)
		if err != nil {
			slog.WarnContext(c.Ctx, unreadInvitation, "reason", "undownloadable", "error", err)
			continue
		}
		if err := recordAnswer(c, string(doc), sender, time.Unix(msg.Time, 0)); err != nil {
			return err
		}
	}
	return nil
}

func recordAnswer(c *kit.Invocation, doc, sender string, sent time.Time) error {
	emailed, err := calsvc.EmailedReply(doc)
	if err != nil {
		slog.WarnContext(c.Ctx, unreadInvitation, "reason", "unreadable", "error", err)
		return nil
	}
	if emailed == nil {
		return nil
	}
	if c.Blocks(kit.ChangesEvents) {
		c.Note("%s answered an invitation. Your confirmation policy keeps the answer off the event.", sender)
		return nil
	}
	verdict, err := c.App.Calendar.JudgeReply(c.Ctx, *emailed, sender, sent)
	if err != nil {
		slog.WarnContext(c.Ctx, unreadInvitation, "reason", "unreadable", "error", err)
		return nil
	}
	c.UI().Note(verdict.Note)
	reply := verdict.Reply
	if reply == nil {
		return nil
	}
	return kit.Aside(c, kit.ChangesEvents, ui.ResultSpec{
		Action: ui.Updated, Kind: "events", Count: 1, Name: reply.Title,
		Detail: "with " + reply.Guest + "'s answer: " + reply.Answer,
	}, reply.Guest+" answered an invitation. Your confirmation policy asks before recording it; --yes records it.",
		func() error { return c.App.Calendar.RecordReply(c.Ctx, reply) })
}
