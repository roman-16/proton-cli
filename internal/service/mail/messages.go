package mail

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strconv"

	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/roman-16/proton-cli/internal/account/keys"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/proton"
	"github.com/roman-16/proton-cli/internal/skip"
)

type rawListMessage struct {
	ID             string
	ConversationID string
	Subject        string
	Unread         int
	Time           int64
	Sender         struct{ Name, Address string }
	ToList         []map[string]any
	CCList         []map[string]any
	BCCList        []map[string]any
	NumAttachments int
	LabelIDs       []string
	Flags          int64
	AddressID      string
	Size           int64
	Order          int64
	ExpirationTime int64
}

func toMessage(m rawListMessage) Message {
	v := verdicts(m.Flags)
	return Message{
		ID: m.ID, ConversationID: m.ConversationID,
		Subject: m.Subject, Unread: m.Unread, Time: m.Time,
		FromName: m.Sender.Name, FromAddress: m.Sender.Address,
		NumAttachments: m.NumAttachments, Labels: m.LabelIDs, Size: m.Size,
		Expires: m.ExpirationTime, ExpiryFixed: m.Flags&flagExpiryFixed != 0,
		ExpiryByRetention: m.Flags&flagExpiryByRetention != 0,
		DMARCFailed:       v.dmarcFailed, MarkedLegitimate: v.markedLegitimate,
		Phishing: v.phishing, Suspicious: v.suspicious,
	}
}

func (s *Service) List(ctx context.Context, opts ListOptions) ([]Message, int, error) {
	if opts.Starred {
		return starredOnly(ctx, opts, s.List, func(m Message) []string { return m.Labels })
	}
	q := listQuery(opts, false)
	return proton.Window(ctx, opts.Page, opts.PageSize, pageMax, func(ctx context.Context, p proton.Page[Message]) ([]Message, int, error) {
		q := paged(q, p, func(m Message) row { return row{id: m.ID, size: m.Size, time: m.Time} })
		var r struct {
			Total    int
			Messages []rawListMessage
		}
		if err := s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/mail/v4/messages", Query: q}, &r); err != nil {
			return nil, 0, err
		}
		out := make([]Message, 0, len(r.Messages))
		for _, m := range r.Messages {
			out = append(out, toMessage(m))
		}
		return out, r.Total, nil
	})
}

func listQuery(opts ListOptions, recipients bool) url.Values {
	folder := opts.Folder
	if folder == "" {
		folder = labelInbox
	}
	q := url.Values{}
	if isCategory(folder) {
		q.Add("LabelID[]", labelInbox)
		q.Add("LabelID[]", folder)
	} else {
		q.Set("LabelID", folder)
	}
	if opts.ID != "" {
		q.Set("ID", opts.ID)
	}
	q.Set("Sort", sortField(opts.Sort))
	// Both keys run from the interesting end, so the reversal a caller asks for is
	// the one Proton is not given.
	q.Set("Desc", map[bool]string{true: "0", false: "1"}[opts.Reverse])
	if opts.Unread {
		q.Set("Unread", "1")
	}
	if opts.Read {
		q.Set("Unread", "0")
	}
	if opts.HasAttachments {
		q.Set("Attachments", "1")
	}
	if opts.AddressID != "" {
		q.Set("AddressID", opts.AddressID)
	}
	if opts.Keyword != "" {
		q.Set("Keyword", opts.Keyword)
	}
	if opts.From != "" {
		q.Set("From", opts.From)
	}
	if opts.To != "" {
		if recipients {
			q.Set("Recipients", opts.To)
		} else {
			q.Set("To", opts.To)
		}
	}
	if opts.Subject != "" {
		q.Set("Subject", opts.Subject)
	}
	first, last := bounds(opts)
	if !opts.After.IsZero() {
		q.Set("Begin", strconv.FormatInt(first, 10))
	}
	if !opts.Before.IsZero() {
		q.Set("End", strconv.FormatInt(last, 10))
	}
	return q
}

type row struct {
	id         string
	size, time int64
}

func paged[T any](predicates url.Values, p proton.Page[T], read func(T) row) url.Values {
	q := maps.Clone(predicates)
	if p.After == nil {
		q.Set("Page", strconv.Itoa(p.Number))
		q.Set("PageSize", strconv.Itoa(p.Size))
		return q
	}
	last := read(*p.After)
	anchor := last.time
	if q.Get("Sort") == sortField(SortBySize) {
		anchor = last.size
	}
	q.Set("Anchor", strconv.FormatInt(anchor, 10))
	q.Set("AnchorID", last.id)
	q.Set("Limit", strconv.Itoa(p.Size))
	return q
}

func sortField(key string) string {
	if key == SortBySize {
		return "Size"
	}
	return "Time"
}

func starredOnly[T any](ctx context.Context, opts ListOptions,
	list func(context.Context, ListOptions) ([]T, int, error), labels func(T) []string,
) ([]T, int, error) {
	within := opts.Folder
	starred := opts
	starred.Starred = false
	starred.Folder = labelStarred
	starred.Page, starred.PageSize = 0, 0
	rows, _, err := list(ctx, starred)
	if err != nil {
		return nil, 0, err
	}
	if within != "" && within != labelStarred {
		kept := make([]T, 0, len(rows))
		for _, row := range rows {
			if inPlace(labels(row), within) {
				kept = append(kept, row)
			}
		}
		rows = kept
	}
	page, total := pageOf(rows, opts)
	return page, total, nil
}

type rawMessage struct {
	ID                 string
	ConversationID     string
	Subject            string
	Sender             map[string]any
	ToList             []map[string]any
	CCList             []map[string]any
	BCCList            []map[string]any
	ReplyTos           []map[string]any
	Time               int64
	Body               string
	MIMEType           string
	AddressID          string
	ExternalID         string
	ExpirationTime     int64
	Flags              int64
	LabelIDs           []string
	Header             string
	ParsedHeaders      map[string]any
	Attachments        []rawAttachment
	UnsubscribeMethods rawUnsubscribeMethods
}

type rawAttachment struct {
	ID, Name, MIMEType, KeyPackets, Disposition, ContentID string
	Size                                                   int64
	Headers                                                map[string]any
}

func (a rawAttachment) header(name string) string {
	value, _ := a.Headers[name].(string)
	return value
}

// Message flags the CLI acts on, from Proton's MESSAGE_FLAGS.
//
// The last four are what Proton concluded about a message's honesty: whether the
// sender's domain vouched for it, what the spam filters made of it, and whether
// the reader has since overruled them.
const (
	flagSent           = 1 << 1
	flagImported       = 1 << 9
	flagReceiptSent    = 1 << 11
	flagReceiptRequest = 1 << 16
	flagDMARCFail      = 1 << 26
	flagHamManual      = 1 << 27
	flagPhishingAuto   = 1 << 30
	flagSuspicious     = 1 << 33
)

const (
	flagExpiryFixed       = 1 << 32
	flagExpiryByRetention = 1 << 38
)

type verdict struct {
	dmarcFailed, markedLegitimate, phishing, suspicious bool
}

func verdicts(flags int64) verdict {
	return verdict{
		dmarcFailed:      flags&flagDMARCFail != 0,
		markedLegitimate: flags&flagHamManual != 0,
		phishing:         flags&flagPhishingAuto != 0,
		suspicious:       flags&flagSuspicious != 0,
	}
}

func (m rawMessage) isSent() bool { return m.Flags&flagSent != 0 }

func (m rawMessage) parsedHeader(name string) string {
	v, ok := m.ParsedHeaders[name]
	if !ok {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case []any:
		if len(x) > 0 {
			if s, ok := x[0].(string); ok {
				return s
			}
		}
	}
	return ""
}

func (s *Service) openBody(ctx context.Context, u *keys.Unlocked, m rawMessage, verify bool) (string, pgphelper.VerifyResult, error) {
	rings, ok := u.AddrRings(m.AddressID)
	if !ok {
		first, _, err := u.FirstAddr()
		if err != nil {
			return "", pgphelper.Unverified, err
		}
		rings = first
	}
	if rings.Read == nil {
		return "", pgphelper.Unverified, fmt.Errorf("no address key available")
	}
	if !verify {
		return decryptBody(m.Body, rings.Read, nil)
	}
	signers := s.senderKeyRing(ctx, senderAddress(m.Sender))
	if signers == nil {
		return decryptBody(m.Body, rings.Read, nil)
	}
	body, verdict, err := decryptBody(m.Body, rings.Read, signers.Trusted)
	if err != nil || verdict != pgphelper.Unverified || signers.Compromised == nil {
		return body, verdict, err
	}
	// Proton's clients treat a signature by a key its owner marked compromised
	// as one that does not hold.
	if _, again, err := decryptBody(m.Body, rings.Read, signers.Compromised); err == nil && again == pgphelper.Verified {
		return body, pgphelper.Invalid, nil
	}
	return body, verdict, nil
}

func sealed(body string) *pgp.PGPMessage {
	msg, err := pgp.NewPGPMessageFromArmored(body)
	if err != nil {
		return nil
	}
	return msg
}

func asFull(m rawMessage, body string, sig pgphelper.VerifyResult) Full {
	atts := make([]Attachment, 0, len(m.Attachments))
	for _, a := range m.Attachments {
		atts = append(atts, Attachment{
			ID: a.ID, Name: a.Name, Size: a.Size, MIMEType: a.MIMEType,
			Disposition: a.Disposition, KeyPackets: a.KeyPackets,
		})
	}
	v := verdicts(m.Flags)
	r := receiptOf(m)
	version := ""
	if slices.Contains(m.LabelIDs, labelDrafts) {
		version = versionOf(m, body)
	}
	return Full{
		Version: version,
		ID:      m.ID, ConversationID: m.ConversationID, Subject: m.Subject, Sender: m.Sender,
		ToList: m.ToList, CCList: m.CCList, BCCList: m.BCCList,
		Time: m.Time, Expires: m.ExpirationTime, ExpiryByRetention: m.Flags&flagExpiryByRetention != 0,
		Body: body, MIMEType: m.MIMEType, AddressID: m.AddressID, Attachments: atts, Signature: sig,
		DMARCFailed: v.dmarcFailed, MarkedLegitimate: v.markedLegitimate,
		Phishing: v.phishing, Suspicious: v.suspicious,
		ReceiptRequested: r.Requested, ReceiptSent: r.Sent, ReceiptDue: r.Answerable(),
	}
}

func senderAddress(sender map[string]any) string {
	if s, ok := sender["Address"].(string); ok {
		return s
	}
	return ""
}

func (s *Service) senderKeyRing(ctx context.Context, email string) *keys.Signers {
	if email == "" {
		return nil
	}
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if s.senderKeys == nil {
		s.senderKeys = map[string]*keys.Signers{}
	}
	if signers, ok := s.senderKeys[email]; ok {
		return signers
	}
	s.senderKeys[email] = s.fetchSenderKeyRing(ctx, email)
	return s.senderKeys[email]
}

func (s *Service) fetchSenderKeyRing(ctx context.Context, email string) *keys.Signers {
	signers, err := keys.Signing(ctx, s.C, email)
	if err != nil {
		// Recorded and not counted: nothing is missing from the answer that the
		// answer does not already state. The message is shown whole, and its
		// Signature line says the sender could not be verified.
		slog.DebugContext(ctx, "mail: the sender's key could not be fetched",
			"kind", string(skip.KindKey), "reason", string(skip.Unreadable),
			"signer", email, "error", err)
		return nil
	}
	return signers
}

func (s *Service) Read(ctx context.Context, id string) (*Full, error) {
	raw, u, err := s.messageAndKeys(ctx, id)
	if err != nil {
		return nil, err
	}
	body, sig, err := s.openBody(ctx, u, *raw, true)
	if err != nil {
		return nil, u.Explain(err, "message", sealed(raw.Body))
	}
	full := asFull(*raw, body, sig)
	return &full, nil
}

func (s *Service) messageAndKeys(ctx context.Context, id string) (*rawMessage, *keys.Unlocked, error) {
	var raw *rawMessage
	var fetchErr error
	u, err := s.keys.Alongside(ctx, func(ctx context.Context) error {
		raw, fetchErr = s.fetchMessageRaw(ctx, id)
		return fetchErr
	})
	if fetchErr != nil {
		return nil, nil, s.crossTableProbe(ctx, id, fetchErr, "messages")
	}
	if err != nil {
		return nil, nil, err
	}
	return raw, u, nil
}

func (s *Service) fetchMessageRaw(ctx context.Context, id string) (*rawMessage, error) {
	var r struct{ Message rawMessage }
	if err := s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/mail/v4/messages/" + id}, &r); err != nil {
		return nil, err
	}
	return &r.Message, nil
}

func (s *Service) AssertMessageKind(ctx context.Context, id string) error {
	err := s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/mail/v4/messages/" + id}, nil)
	if err == nil {
		return nil
	}
	return s.crossTableProbe(ctx, id, err, "messages")
}
