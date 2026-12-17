package mail

import (
	"context"

	"github.com/roman-16/proton-cli/internal/account/keys"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/fetch"
	"github.com/roman-16/proton-cli/internal/mailtext"
)

type AnswerSpec struct {
	Action int
	Body   string
	// HTML forces the body's format. When nil the parent's format is kept, which
	// is what the web client does.
	HTML          *bool
	To, CC, BCC   []Recipient
	From          string
	Attach        []LocalAttachment
	NoQuote       bool
	NoAttachments bool
	// NoSignature suppresses the sending address's signature and Proton's footer.
	NoSignature bool
	Receipt     bool
}

func (s *Service) Answer(ctx context.Context, parentID string, spec AnswerSpec) (Content, error) {
	var raw *rawMessage
	var u *keys.Unlocked
	var set mailSettings
	requests := []func(context.Context) error{func(ctx context.Context) error {
		var err error
		raw, u, err = s.messageAndKeys(ctx, parentID)
		return err
	}}
	if !spec.NoQuote {
		requests = append(requests, func(ctx context.Context) error {
			var err error
			set, err = s.settings(ctx)
			return err
		})
	}
	if err := fetch.Together(ctx, requests...); err != nil {
		return Content{}, err
	}

	parentAddress := raw.parsedHeader("X-Original-To")
	if raw.isSent() {
		parentAddress = senderAddress(raw.Sender)
	}
	sender, err := resolveSender(u, SenderRequest{
		Explicit:        spec.From,
		ParentAddress:   parentAddress,
		ParentAddressID: raw.AddressID,
	})
	if err != nil {
		return Content{}, err
	}

	body, _, err := s.openBody(ctx, u, *raw, false)
	if err != nil {
		return Content{}, errs.Problemf("The message being answered could not be decrypted, so it cannot be quoted.").
			Hint("--no-quote answers without it.").
			Exit(errs.ExitBug)
	}
	if set.blocksTracking() {
		body, _ = mailtext.CleanLinks(body, mailtext.IsHTML(raw.MIMEType))
	}
	parent := replyContext{
		Sender:   Recipient{Address: senderAddress(raw.Sender), Name: senderName(raw.Sender)},
		To:       recipientsFromRaw(raw.ToList),
		CC:       recipientsFromRaw(raw.CCList),
		BCC:      recipientsFromRaw(raw.BCCList),
		ReplyTos: recipientsFromRaw(raw.ReplyTos),
		Subject:  raw.Subject,
		Body:     body,
		HTML:     mailtext.IsHTML(raw.MIMEType),
		Time:     raw.Time,
		Sent:     raw.isSent(),
	}

	html := parent.HTML
	if spec.HTML != nil {
		html = *spec.HTML
	}
	action := spec.Action
	c := Content{
		From:            sender,
		Subject:         subjectFor(action, raw.Subject),
		Body:            spec.Body,
		HTML:            html,
		Attach:          spec.Attach,
		ParentID:        raw.ID,
		Action:          &action,
		ParentAddressID: raw.AddressID,
		Receipt:         spec.Receipt,
	}

	if action == ActionForward {
		c.To = spec.To
		c.CC = spec.CC
		c.BCC = spec.BCC
		if !spec.NoAttachments {
			c.Carry = carriedFrom(raw)
		}
	} else {
		own := make([]string, 0, len(u.Addresses))
		for _, a := range u.Addresses {
			own = append(own, a.Email)
		}
		to, cc, bcc := replyRecipients(action, parent, own)
		if len(spec.To) > 0 {
			to = spec.To
		}
		c.To, c.CC, c.BCC = to, append(cc, spec.CC...), append(bcc, spec.BCC...)
	}
	if !c.HasRecipients() {
		if action == ActionForward {
			return Content{}, errs.Problemf("--to is required when forwarding")
		}
		return Content{}, errs.Problemf("The message being replied to carries no address to reply to.").
			Hint("name the recipient yourself with --to")
	}

	var quote string
	if !spec.NoQuote {
		quote = quoteBlock(action, parent, html)
	}
	var signature string
	if !spec.NoSignature {
		if signature, err = s.SignatureBlock(ctx, sender); err != nil {
			return Content{}, err
		}
	}
	c.AppendSignature(signature, quote)
	return c, nil
}

func carriedFrom(raw *rawMessage) []CarriedAttachment {
	out := make([]CarriedAttachment, 0, len(raw.Attachments))
	for _, a := range raw.Attachments {
		out = append(out, CarriedAttachment{ID: a.ID, Name: a.Name, KeyPackets: a.KeyPackets})
	}
	return out
}

func senderName(sender map[string]any) string {
	if s, ok := sender["Name"].(string); ok {
		return s
	}
	return ""
}
