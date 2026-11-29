// Package skip is how the CLI admits that an answer is incomplete.
//
// Decryption happens on this machine, over data Proton hands back in bulk, and
// any single item in a listing can fail to open: a key that will not unlock, a
// blob that will not parse, a token this account cannot decrypt. The loop has to
// carry on - one damaged item is no reason to refuse the other forty-one - but
// carrying on quietly is how a listing comes to under-report and exit zero,
// which is a wrong answer dressed as a right one.
//
// So a skip is recorded rather than swallowed. It is written to the diagnostic
// log with the reason, and counted on the invocation so that whatever renders
// the answer can say a thing is missing. Both halves matter: the log is what
// makes it fixable, and the count is what stops the person at the terminal
// trusting a listing that is short.
package skip

import (
	"context"
	"log/slog"
	"sync"
)

type Reason string

const (
	// Inactive is a key Proton has marked as no longer in use.
	Inactive      Reason = "inactive"
	Locked        Reason = "sealed to a locked key"
	Malformed     Reason = "malformed"
	NoKey         Reason = "no key"
	Undecryptable Reason = "undecryptable"
	Unreadable    Reason = "unreadable"
	Unlockable    Reason = "unlockable"
	Untokenized   Reason = "token not decryptable by user key"
	// Unindexed is an event the calendar index holds without anything readable
	// in it, which reading it from Proton again would mend.
	Unindexed Reason = "held by the index without its contents"
)

type Kind string

const (
	KindAddress     Kind = "address"
	KindAlbum       Kind = "album"
	KindAttachment  Kind = "attachment"
	KindBookingPage Kind = "booking page"
	KindCalendar    Kind = "calendar"
	KindContact     Kind = "contact"
	KindEvent       Kind = "event"
	KindFolder      Kind = "folder"
	KindInvitation  Kind = "invitation"
	KindItem        Kind = "item"
	KindKey         Kind = "key"
	KindMeeting     Kind = "meeting"
	KindMember      Kind = "member"
	KindMessage     Kind = "message"
	KindProfile     Kind = "profile"
	KindReminder    Kind = "reminder"
	KindShare       Kind = "share"
	KindVault       Kind = "vault"
	KindVolume      Kind = "volume"
)

var Hides = map[Kind]bool{
	KindAlbum:    true,
	KindCalendar: true,
	KindFolder:   true,
	KindShare:    true,
	KindVault:    true,
}

type Tally struct {
	mu    sync.Mutex
	order []Kind
	by    map[Kind]*counts
}

type counts struct {
	all, locked, unindexed int
}

func (t *Tally) Count() int { return t.reported().all }

func (t *Tally) Locked() int { return t.reported().locked }

func (t *Tally) Unindexed() int { return t.reported().unindexed }

func (t *Tally) Kind() Kind {
	kind, _ := t.outermostLoss()
	return kind
}

func (t *Tally) Hides() bool { return Hides[t.Kind()] }

func (t *Tally) reported() counts {
	_, c := t.outermostLoss()
	return c
}

func (t *Tally) outermostLoss() (Kind, counts) {
	if t == nil {
		return "", counts{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, kind := range t.order {
		if Hides[kind] {
			return kind, *t.by[kind]
		}
	}
	var total counts
	for _, c := range t.by {
		total.all += c.all
		total.locked += c.locked
		total.unindexed += c.unindexed
	}
	if len(t.order) == 0 {
		return "", total
	}
	return t.order[0], total
}

func (t *Tally) add(kind Kind, reason Reason) {
	t.mu.Lock()
	defer t.mu.Unlock()
	c, seen := t.by[kind]
	if !seen {
		if t.by == nil {
			t.by = map[Kind]*counts{}
		}
		c = &counts{}
		t.by[kind] = c
		t.order = append(t.order, kind)
	}
	c.all++
	switch reason {
	case Locked:
		c.locked++
	case Unindexed:
		c.unindexed++
	}
}

type tallyKey struct{}

func With(ctx context.Context) (context.Context, *Tally) {
	t := &Tally{}
	return context.WithValue(ctx, tallyKey{}, t), t
}

func From(ctx context.Context) *Tally {
	t, _ := ctx.Value(tallyKey{}).(*Tally)
	return t
}

func Record(ctx context.Context, kind Kind, ref string, reason Reason, cause error) {
	slog.DebugContext(ctx, "not shown",
		"kind", string(kind), "reason", string(reason), "ref", ref, "error", cause)

	if t := From(ctx); t != nil {
		t.add(kind, reason)
	}
}
