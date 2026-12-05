package mail

import (
	"context"
	"errors"
	"time"

	"github.com/roman-16/proton-cli/internal/cli/kit"
	"github.com/roman-16/proton-cli/internal/errs"
	mailsvc "github.com/roman-16/proton-cli/internal/service/mail"
	"github.com/spf13/cobra"
)

type filters struct {
	unread         bool
	read           bool
	starred        bool
	hasAttachments bool
	from           string
	to             string
	via            string
	subject        string
	keyword        string
	folder         string
	whereByDefault string
	days           kit.DayRange
	age            kit.Range
	all            bool
	order          kit.Order
	page           kit.Page
}

func (f *filters) registerNarrowing(c *cobra.Command, folder string) {
	f.whereByDefault = folder
	fl := c.Flags()
	fl.BoolVar(&f.unread, "unread", false, "Match unread messages")
	fl.BoolVar(&f.read, "read", false, "Match read messages")
	kit.Exclusive(c, "read", "unread")
	fl.BoolVar(&f.starred, "starred", false, "Match starred messages")
	fl.BoolVar(&f.hasAttachments, "has-attachments", false, "Match messages with attachments")
	fl.StringVar(&f.from, "from", "", "Match the sender's address")
	fl.StringVar(&f.to, "to", "", "Match a recipient's address")
	fl.StringVar(&f.via, "via", "", "Match mail that arrived at, or left from, this address of yours")
	fl.StringVar(&f.subject, "subject", "", "Match text in the subject")
	fl.StringVar(&f.keyword, "keyword", "", "Match text in the subject, a name or an address, and in bodies once a mail index exists")
	f.days.Register(c)
	f.age.Register(fl, "messages")
	registerFolder(c, &f.folder, "", folder)
}

func (f *filters) register(c *cobra.Command, noun string) {
	f.registerNarrowing(c, "all")
	kit.All(c.Flags(), &f.all)
	f.page.Default = defaultLimit
	f.page.RegisterCap(c, noun)
}

const defaultLimit = 150

func (f *filters) narrowed() bool {
	return f.unread || f.read || f.starred || f.hasAttachments || f.from != "" || f.to != "" ||
		f.via != "" || f.subject != "" || f.keyword != "" || f.days.Set() || f.age.Set()
}

func (f *filters) set() bool { return f.narrowed() || f.folder != "" || f.all }

func (f *filters) unbounded() bool { return f.all && !f.narrowed() && f.folder == "" }

func (f *filters) list(ctx context.Context, c *kit.Invocation) (mailsvc.ListOptions, error) {
	folder := f.folder
	if folder == "" {
		folder = f.whereByDefault
	}
	if folder != "" {
		box, err := c.App.Mail.ResolveMailbox(ctx, folder)
		if err != nil {
			return mailsvc.ListOptions{}, err
		}
		folder = box.ID
	}
	addressID := ""
	if f.via != "" {
		address, err := ownAddress(ctx, c, f.via)
		if err != nil {
			return mailsvc.ListOptions{}, err
		}
		addressID = address.ID
	}
	from, until := f.days.Window()
	olderThan, newerThan, err := f.age.Cuts()
	if err != nil {
		return mailsvc.ListOptions{}, err
	}
	key, err := f.order.Key()
	if err != nil {
		return mailsvc.ListOptions{}, err
	}
	return mailsvc.ListOptions{
		Keyword: f.keyword, From: f.from, To: f.to, Subject: f.subject,
		Folder: folder, Unread: f.unread, Read: f.read, Starred: f.starred,
		HasAttachments: f.hasAttachments, AddressID: addressID,
		After: latest(from, newerThan), Before: earliest(until, olderThan),
		Sort: key, Reverse: f.order.Desc,
		Page: f.page.Number, PageSize: f.page.Size,
	}, nil
}

func latest(a, b time.Time) time.Time {
	if a.Before(b) {
		return b
	}
	return a
}

func earliest(a, b time.Time) time.Time {
	if a.IsZero() || (!b.IsZero() && b.Before(a)) {
		return b
	}
	return a
}

func ownAddress(ctx context.Context, c *kit.Invocation, ref string) (mailsvc.Address, error) {
	expanded, err := kit.Expand(c.App, ref)
	if err != nil {
		return mailsvc.Address{}, err
	}
	address, err := addressList(c).Find(ctx, expanded)
	var missing *errs.NotFound
	if errors.As(err, &missing) {
		missing.Where = "of yours"
		missing.Try = append(missing.Try, "--to "+ref+" matches mail sent to it.")
	}
	return address, err
}

const filterHint = "--unread, --starred, --from, --subject or --older-than"

func (f *filters) registerPaging(c *cobra.Command, noun string) {
	f.page.Default = defaultPageSize
	f.page.Register(c, noun)
}

func (f *filters) registerOrder(c *cobra.Command) {
	f.order.Register(c, mailsvc.SortKeys()...)
}

const defaultPageSize = 25

func (f *filters) total(counted, shown int) int {
	if f.page.Size == 0 {
		return shown
	}
	return counted
}

func selectMessages(c *kit.Invocation, f *filters) (kit.Selection[mailsvc.Message], error) {
	if f.unbounded() {
		c.Note("--all with no other filter affects every message in the account. Add --folder to narrow it.")
	}
	sel := kit.Selector[mailsvc.Message]{
		Noun:       "messages",
		Columns:    messageColumns(),
		IDOf:       func(m mailsvc.Message) string { return m.ID },
		FilterHint: filterHint,
		Scope:      "a whole folder",
		Limit:      f.page.Size,
		ByRef: func(ctx context.Context, ref string) (mailsvc.Message, error) {
			return c.App.Mail.FindMessage(ctx, ref)
		},
	}
	if f.set() {
		sel.ByFilter = func(ctx context.Context) ([]mailsvc.Message, error) {
			opts, err := f.list(ctx, c)
			if err != nil {
				return nil, err
			}
			msgs, _, cover, err := c.App.Mail.Search(ctx, opts)
			if err != nil {
				return nil, err
			}
			shortIndex(c, cover, opts)
			return msgs, nil
		}
	}
	return kit.Select(c, sel)
}

func selectConversations(c *kit.Invocation, f *filters) (kit.Selection[mailsvc.Conversation], error) {
	if f.unbounded() {
		c.Note("--all with no other filter affects every thread in the account. Add --folder to narrow it.")
	}
	sel := kit.Selector[mailsvc.Conversation]{
		Noun:       "conversations",
		Columns:    conversationColumns(),
		IDOf:       func(cv mailsvc.Conversation) string { return cv.ID },
		FilterHint: filterHint,
		Scope:      "a whole folder",
		Limit:      f.page.Size,
		ByRef: func(ctx context.Context, ref string) (mailsvc.Conversation, error) {
			return c.App.Mail.FindConversation(ctx, ref)
		},
	}
	if f.set() {
		sel.ByFilter = func(ctx context.Context) ([]mailsvc.Conversation, error) {
			opts, err := f.list(ctx, c)
			if err != nil {
				return nil, err
			}
			convs, _, cover, err := c.App.Mail.SearchConversations(ctx, opts)
			if err != nil {
				return nil, err
			}
			shortIndex(c, cover, opts)
			return convs, nil
		}
	}
	return kit.Select(c, sel)
}

func shortIndex(c *kit.Invocation, cover mailsvc.Coverage, opts mailsvc.ListOptions) {
	switch {
	case !cover.Indexed && opts.Keyword != "":
		c.Warn("There is no mail index on this machine, so Proton searched subjects, names "+
			"and addresses and no bodies. `%s index create mail` makes bodies searchable.",
			kit.Program)
	case !cover.Indexed:
	case cover.Stale:
		c.Warn("The mail index has fallen behind Proton and was searched as it stands. "+
			"`%s index update` catches it up.", kit.Program)
	case cover.Partial:
		c.Warn("Only %d of %d messages are indexed, newest first, so older mail was not searched. "+
			"`%s index create mail` continues the download.", cover.Have, cover.Total, kit.Program)
	case opts.Keyword != "" && cover.Bodies < cover.Have:
		c.Warn("Only %d of %d message bodies are indexed, newest first, so older mail was searched "+
			"by everything but its text. `%s index create mail` continues the download.",
			cover.Bodies, cover.Have, kit.Program)
	}
}
