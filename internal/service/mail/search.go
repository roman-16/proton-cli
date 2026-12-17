package mail

import (
	"context"
	"log/slog"
	"slices"
	"sort"
	"time"

	"github.com/roman-16/proton-cli/internal/search"
	"github.com/roman-16/proton-cli/internal/skip"
)

type Coverage struct {
	Indexed     bool
	Partial     bool
	Have, Total int
	Bodies      int
	Stale       bool
}

func (s *Service) Search(ctx context.Context, opts ListOptions) ([]Message, int, Coverage, error) {
	in, cover, ok := s.searchable(ctx, opts)
	if !ok {
		msgs, total, err := s.List(ctx, opts)
		return msgs, total, cover, err
	}
	matched := matching(in, opts)
	orderMessages(matched, opts)
	page, total := pageOf(matched, opts)
	out := make([]Message, 0, len(page))
	for _, m := range page {
		out = append(out, m.message())
	}
	return out, total, cover, nil
}

func (s *Service) SearchConversations(ctx context.Context, opts ListOptions) ([]Conversation, int, Coverage, error) {
	in, cover, ok := s.searchable(ctx, opts)
	if !ok {
		convs, total, err := s.ConversationsList(ctx, opts)
		return convs, total, cover, err
	}
	threads := matchingThreads(in, opts)
	orderThreads(threads, opts)
	page, total := pageOf(threads, opts)
	return page, total, cover, nil
}

func (s *Service) searchable(ctx context.Context, opts ListOptions) ([]stored, Coverage, bool) {
	if !opts.Narrowed() || !s.Indexed() {
		return nil, Coverage{}, false
	}
	lock, busy := s.index.Claim()
	if busy == nil {
		defer lock.Release()
	}
	x, err := s.openIndex(ctx)
	if err != nil {
		// Recorded and not counted: nothing is missing from the answer, because
		// Proton answers the same question. What the reader loses is bodies, and
		// the command says so where it would have said the index was short.
		slog.DebugContext(ctx, "mail: the index could not be read, so Proton answered",
			"kind", string(skip.KindMessage), "reason", string(skip.Unreadable), "error", err)
		return nil, Coverage{}, false
	}
	if busy != nil {
		slog.DebugContext(ctx, "mail: the index was busy, so the search read it as it stands",
			"kind", string(skip.KindMessage), "reason", string(skip.Unreadable), "error", busy)
	} else {
		x.syncBeforeSearch(ctx)
	}
	in := x.records(ctx)
	status := x.Status()
	cover := Coverage{
		Indexed: true, Have: len(in), Total: max(status.Total, len(in)),
		Partial: !status.Complete, Bodies: bodiesIn(in), Stale: status.Stale,
	}
	return in, cover, true
}

func bodiesIn(in []stored) int {
	bodies := 0
	for _, m := range in {
		if m.settled() {
			bodies++
		}
	}
	return bodies
}

func (x *indexSession) syncBeforeSearch(ctx context.Context) {
	if _, err := x.syncIndex(ctx); err != nil {
		// Recorded and not counted: the index is a copy, so a catch-up that
		// failed costs whatever changed since the last one and nothing that was
		// there before. The answer says how much of the mailbox it covers.
		slog.DebugContext(ctx, "mail: the index could not be brought up to date",
			"kind", string(skip.KindMessage), "reason", string(skip.Unreadable), "error", err)
	}
}

func matching(in []stored, opts ListOptions) []stored {
	terms := search.Terms(opts.Keyword)
	folder := opts.Folder
	if folder == "" {
		folder = labelInbox
	}
	first, last := bounds(opts)
	now := time.Now().Unix()
	out := make([]stored, 0, len(in))
	for _, m := range in {
		switch {
		case m.Expires > 0 && m.Expires <= now:
		case !inPlace(m.Labels, folder):
		case opts.Unread && m.Unread == 0:
		case opts.Read && m.Unread != 0:
		case opts.Starred && !hasLabel(m.Labels, labelStarred):
		case opts.HasAttachments && m.Attachments == 0:
		case opts.AddressID != "" && m.AddressID != opts.AddressID:
		case opts.ID != "" && m.ID != opts.ID:
		case !opts.After.IsZero() && m.Time < first, !opts.Before.IsZero() && m.Time > last:
		case !search.Matches(terms, keywordFields(m)...):
		case !search.Has(opts.From, m.SenderName, m.SenderAddress):
		case !search.Has(opts.To, m.recipients()...):
		case !search.Has(opts.Subject, m.Subject):
		default:
			out = append(out, m)
		}
	}
	return out
}

func keywordFields(m stored) []string {
	return append([]string{m.Subject, m.SenderName, m.SenderAddress, m.Body}, m.recipients()...)
}

func bounds(opts ListOptions) (first, last int64) {
	if !opts.After.IsZero() {
		first = opts.After.Unix()
		if opts.After.Nanosecond() > 0 {
			first++
		}
	}
	if !opts.Before.IsZero() {
		last = opts.Before.Unix()
		if opts.Before.Nanosecond() == 0 {
			last--
		}
	}
	return first, last
}

func sortMessages(msgs []stored) {
	sort.SliceStable(msgs, func(i, j int) bool {
		if msgs[i].Time != msgs[j].Time {
			return msgs[i].Time > msgs[j].Time
		}
		return msgs[i].Order > msgs[j].Order
	})
}

func orderMessages(msgs []stored, opts ListOptions) {
	sortMessages(msgs)
	if opts.Sort == SortBySize {
		sort.SliceStable(msgs, func(i, j int) bool { return msgs[i].Size > msgs[j].Size })
	}
	if opts.Reverse {
		slices.Reverse(msgs)
	}
}

func matchingThreads(in []stored, opts ListOptions) []Conversation {
	threads := threadsOf(in, matching(in, opts), listedIn(opts.Folder))
	if opts.Read {
		return slices.DeleteFunc(threads, func(c Conversation) bool { return c.NumUnread > 0 })
	}
	return threads
}

func orderThreads(threads []Conversation, opts ListOptions) {
	sort.SliceStable(threads, func(i, j int) bool { return threads[i].Time > threads[j].Time })
	if opts.Sort == SortBySize {
		sort.SliceStable(threads, func(i, j int) bool { return threads[i].Size > threads[j].Size })
	}
	if opts.Reverse {
		slices.Reverse(threads)
	}
}

func pageOf[T any](rows []T, opts ListOptions) ([]T, int) {
	total := len(rows)
	if opts.PageSize <= 0 {
		return rows, total
	}
	start := opts.Page * opts.PageSize
	if start >= total {
		return nil, total
	}
	return rows[start:min(start+opts.PageSize, total)], total
}

func threadsOf(all, matched []stored, listed string) []Conversation {
	wanted := make(map[string]bool, len(matched))
	order := make([]string, 0, len(matched))
	for _, m := range matched {
		if m.ConversationID == "" || wanted[m.ConversationID] {
			continue
		}
		wanted[m.ConversationID] = true
		order = append(order, m.ConversationID)
	}
	byThread := make(map[string][]stored, len(order))
	for _, m := range all {
		if wanted[m.ConversationID] {
			byThread[m.ConversationID] = append(byThread[m.ConversationID], m)
		}
	}
	out := make([]Conversation, 0, len(order))
	for _, id := range order {
		out = append(out, thread(id, byThread[id], listed))
	}
	return out
}

func thread(id string, msgs []stored, listed string) Conversation {
	sortMessages(msgs)
	c := Conversation{ID: id, NumMessages: len(msgs)}
	seenSender := map[string]bool{}
	seenRecipient := map[string]bool{}
	seenLabel := map[string]bool{}
	for i, m := range msgs {
		if i == 0 {
			c.Subject, c.Time = m.Subject, m.Time
		}
		c.NumUnread += m.Unread
		c.NumAttachments += m.Attachments
		c.Size += m.Size
		if m.Expires > 0 && inPlace(m.Labels, listed) && (c.Expires == 0 || m.Expires < c.Expires) {
			c.Expires, c.ExpiryByRetention = m.Expires, m.Flags&flagExpiryByRetention != 0
		}
		if !seenSender[m.SenderAddress] {
			seenSender[m.SenderAddress] = true
			c.Senders = append(c.Senders, map[string]any{"Name": m.SenderName, "Address": m.SenderAddress})
		}
		for _, p := range append(append(append([]addressee{}, m.To...), m.CC...), m.BCC...) {
			if !seenRecipient[p.Address] {
				seenRecipient[p.Address] = true
				c.Recipients = append(c.Recipients, map[string]any{"Name": p.Name, "Address": p.Address})
			}
		}
		for _, l := range m.Labels {
			if !seenLabel[l] {
				seenLabel[l] = true
				c.Labels = append(c.Labels, l)
			}
		}
	}
	return c
}
