package mail

import (
	"context"

	"github.com/roman-16/proton-cli/internal/cli/kit"
	mailsvc "github.com/roman-16/proton-cli/internal/service/mail"
	"github.com/roman-16/proton-cli/internal/ui"
	"github.com/spf13/cobra"
)

func draftsCmd() *cobra.Command {
	c := &cobra.Command{Use: "drafts", Short: "Messages not yet sent"}
	c.AddCommand(draftsListCmd(), draftsCreateCmd(), draftsUpdateCmd(), draftsSendCmd(), draftsDeleteCmd())
	return c
}

func draftsListCmd() *cobra.Command {
	page := kit.Page{Default: defaultPageSize}
	var order kit.Order
	c := &cobra.Command{
		Use:   "list",
		Short: "List drafts",
		Long: "List drafts.\n\n" +
			"Newest first, or largest first with --sort size; --desc reverses either.",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			key, err := order.Key()
			if err != nil {
				return err
			}
			opts := mailsvc.ListOptions{
				Page: page.Number, PageSize: page.Size,
				Sort: key, Reverse: order.Desc,
			}
			msgs, total, err := c.App.Mail.DraftsList(c.Ctx, opts)
			if err != nil {
				return err
			}
			if page.Size == 0 {
				total = len(msgs)
			}
			return kit.List(c, ui.TableSpec[mailsvc.Message]{
				Noun: "drafts", Columns: orderedColumns(opts, draftColumns(),
					func(m mailsvc.Message) int64 { return m.Size }),
				Total: total, Page: page.Number, PageSize: page.Size,
			}, msgs)
		}),
	}
	page.Register(c, "drafts")
	order.Register(c, mailsvc.SortKeys()...)
	return c
}

func draftsCreateCmd() *cobra.Command {
	var f composeFlags
	c := &cobra.Command{
		Use:   "create",
		Short: "Save a draft without sending it",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			content, err := f.content(c)
			if err != nil {
				return err
			}
			return kit.Create(c, envelope(ui.ResultSpec{
				Action: ui.Created, Kind: "drafts", Name: content.Subject,
			}, content), func() (string, error) {
				d, err := c.App.Mail.DraftCreate(c.Ctx, content)
				if err != nil {
					return "", err
				}
				return d.ID, nil
			})
		}),
	}
	f.registerRecipients(c)
	f.registerBody(c)
	f.registerAttachments(c)
	f.registerIdentity(c)
	f.registerReceipt(c)
	f.registerEML(c)
	return c
}

func draftsUpdateCmd() *cobra.Command {
	var f composeFlags
	c := &cobra.Command{
		Use:   "update REF",
		Short: "Change a draft's recipients, subject, body or attachments",
		Long: "Change a draft. Only what you pass is replaced; everything else is kept.\n\n" +
			"--to, --cc and --bcc replace the whole list rather than adding to it. --attach\n" +
			"adds files and --detach removes one by name or ID.",
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			id, err := c.App.Mail.ResolveDraft(c.Ctx, c.Args[0])
			if err != nil {
				return err
			}
			draft, err := c.App.Mail.DraftLoad(c.Ctx, id)
			if err != nil {
				return err
			}
			content, err := f.applyTo(c, draft)
			if err != nil {
				return err
			}
			detach := make([]string, 0, len(f.detach))
			for _, spec := range f.detach {
				attID, err := matchDraftAttachment(draft, spec)
				if err != nil {
					return err
				}
				detach = append(detach, attID)
			}
			return kit.Mutate(c, ui.ResultSpec{
				Action: ui.Updated, Kind: "drafts", Count: 1,
				Name: content.Subject, IDs: []string{id},
			}, func() error {
				for _, attID := range detach {
					if err := c.App.Mail.DraftDetach(c.Ctx, id, attID); err != nil {
						return err
					}
				}
				_, err := c.App.Mail.DraftUpdate(c.Ctx, id, content)
				return err
			})
		}),
	}
	f.registerRecipients(c)
	f.registerBody(c)
	c.Flags().Lookup("html").Usage = "Switch the draft to HTML; --html=false switches it to plain text"
	f.registerAttachments(c)
	c.Flags().StringArrayVar(&f.detach, "detach", nil, "Remove an attachment by name or ID (repeatable)")
	f.registerIdentity(c)
	f.registerReceipt(c)
	c.Flags().Lookup("request-receipt").Usage = "Ask the recipients to confirm when they read it; --request-receipt=false takes the request off"
	return c
}

func matchDraftAttachment(draft *mailsvc.Draft, spec string) (string, error) {
	at, err := mailsvc.MatchAttachment("on that draft", spec, draft.AttachmentList(),
		func(a mailsvc.DraftAttachment) mailsvc.Attachment {
			return mailsvc.Attachment{ID: a.ID, Name: a.Name, Size: a.Size}
		})
	if err != nil {
		return "", err
	}
	return at.ID, nil
}

func draftsSendCmd() *cobra.Command {
	var d deliveryFlags
	var version string
	c := &cobra.Command{
		Use:   "send REF",
		Short: "Send a draft as it stands",
		Long: "Send a draft as it stands.\n\n" +
			"No signature is appended: the draft already holds whatever signature it was\n" +
			"created with.\n\n" +
			"--if-version sends only the version that was read or approved. A draft whose\n" +
			"sender, recipients, subject, text, attachments or receipt request changed\n" +
			"since is refused with exit 4. So is a message that was already sent.",
		RunE: kit.Run([]kit.Step{wellFormedVersion(&version), d.supply, kit.StepExpand}, func(c *kit.Invocation) error {
			del, at, err := d.delivery()
			if err != nil {
				return err
			}
			id, err := c.App.Mail.ResolveUnsent(c.Ctx, c.Args[0])
			if err != nil {
				return err
			}
			draft, err := c.App.Mail.DraftLoad(c.Ctx, id)
			if err != nil {
				return err
			}
			if version != "" {
				if err := draft.MustBe(version); err != nil {
					return unsent(err)
				}
				del.Version = version
			}
			if !draft.Content.HasRecipients() {
				return kit.Fail("That draft has no recipients.").
					Hint(kit.Program + " mail drafts update " + c.Args[0] + " --to someone@example.com")
			}
			action, detail := ui.Sent, ""
			if !at.IsZero() {
				action = ui.Scheduled
				detail = "for " + at.Format("2006-01-02 15:04 -07:00")
			}
			spec := envelope(ui.ResultSpec{
				Action: action, Kind: "messages", Count: 1,
				Name: draft.Content.Subject, Detail: detail,
				IDs: []string{id}, EmitIDs: true,
			}, draft.Content)
			if c.App.DryRun {
				spec.Extra["version"] = draft.Version
			}
			if err := kit.Mutate(c, spec, func() error {
				if err := withContactSettings(c, &del, draft.Content); err != nil {
					return err
				}
				return unsent(c.App.Mail.SendDraft(c.Ctx, draft, del))
			}); err != nil {
				return err
			}
			if c.App.DryRun {
				c.UI().Hint("To send only this version, add --if-version " + draft.Version + ".")
			}
			return nil
		}),
	}
	d.register(c)
	c.Flags().StringVar(&version, "if-version", "",
		"Send only while the draft is still at this version, as mail messages get shows it")
	return c
}

func wellFormedVersion(version *string) kit.Step {
	return func(c *kit.Invocation) error {
		if !c.Changed("if-version") || mailsvc.IsVersion(*version) {
			return nil
		}
		return kit.Fail("%q is not a draft version.", *version).
			Hint(kit.Program + " mail messages get " + c.Args[0] + " shows it as Version")
	}
}

func draftsDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete REF...",
		Short: "Delete drafts",
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			sel, err := kit.Select(c, kit.Selector[mailsvc.Message]{
				Noun:    "drafts",
				Columns: draftColumns(),
				IDOf:    func(m mailsvc.Message) string { return m.ID },
				ByRef: func(ctx context.Context, ref string) (mailsvc.Message, error) {
					id, err := c.App.Mail.ResolveDraft(ctx, ref)
					if err != nil {
						return mailsvc.Message{}, err
					}
					m, err := c.App.Mail.FindMessage(ctx, id)
					return m, err
				},
			})
			if err != nil {
				return err
			}
			return kit.Attempt(c, ui.ResultSpec{
				Action: ui.Deleted, Kind: "drafts", Count: sel.Len(), IDs: sel.IDs,
				Preview: sel.Preview(),
			}, func() ([]mailsvc.Refused, error) { return c.App.Mail.Delete(c.Ctx, sel.IDs) })
		}),
	}
}
