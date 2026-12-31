package mail

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/roman-16/proton-cli/internal/account/keys"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/mailtext"
	"github.com/roman-16/proton-cli/internal/proton"
	"github.com/roman-16/proton-cli/internal/ref"
	"github.com/roman-16/proton-cli/internal/search"
)

type WrongTableError struct {
	Kind string
	ID   string
}

func (e *WrongTableError) Error() string {
	return fmt.Sprintf("that ID is a %s, not a %s", e.Kind, OppositeKind(e.Kind))
}
func (e *WrongTableError) ExitCode() int { return 3 }

func OppositeKind(k string) string {
	if k == "conversation" {
		return "message"
	}
	return "conversation"
}

const (
	labelInbox     = "0"
	labelTrash     = "3"
	labelSpam      = "4"
	labelAllMail   = "5"
	labelArchive   = "6"
	labelSent      = "7"
	labelDrafts    = "8"
	labelStarred   = "10"
	labelScheduled = "12"
	labelSnoozed   = "16"

	labelAlmostAllMail = "15"
	labelSocial        = "20"
	labelPromotions    = "21"
	labelUpdates       = "22"
	labelPrimary       = "24"
	labelNewsletters   = "25"
	labelTransactions  = "26"
)

// mailboxBusy is Proton holding the mailbox for something it is already doing.
//
// Clearing a folder and running filters over mail that is already there are both
// carried out in the background and over the account rather than over a
// selection, so Proton takes one at a time and turns the next away until the
// first is done. That is a moment - a trash emptied while another job held it
// was taken three seconds later on one occasion and ten on another - but it is
// Proton's moment, not this run's, which is why the wait is bounded by how long
// such a job runs rather than by how long a client ought to be patient. Proton
// words it differently from one endpoint to the next ("Another action is
// currently in progress", "There is already an active operation on your folders
// or labels"), so the status is what this is recognised by.
var mailboxBusy = proton.Refusal{
	Status: 409,
	Within: time.Minute,
	Reason: "Proton is still finishing an earlier action on this mailbox",
}

type Service struct {
	C    proton.Doer
	keys keys.Get

	index *search.Store

	keyMu      sync.Mutex
	senderKeys map[string]*keys.Signers

	settingsOnce  sync.Once
	settingsCache mailSettings
	settingsErr   error
}

func New(c proton.Doer, k keys.Get) *Service { return &Service{C: c, keys: k} }

type Message struct {
	ID                string   `json:"id"`
	ConversationID    string   `json:"conversation_id,omitempty"`
	Subject           string   `json:"subject"`
	FromName          string   `json:"from_name,omitempty"`
	FromAddress       string   `json:"from_address"`
	Time              int64    `json:"time"`
	Unread            int      `json:"unread"`
	NumAttachments    int      `json:"num_attachments"`
	Labels            []string `json:"labels"`
	Size              int64    `json:"size,omitempty"`
	Expires           int64    `json:"expires,omitempty"`
	ExpiryFixed       bool     `json:"-"`
	ExpiryByRetention bool     `json:"-"`

	DMARCFailed      bool `json:"dmarc_failed,omitempty"`
	MarkedLegitimate bool `json:"marked_legitimate,omitempty"`
	Phishing         bool `json:"phishing,omitempty"`
	Suspicious       bool `json:"suspicious,omitempty"`
}

func (m Message) Starred() bool { return hasLabel(m.Labels, labelStarred) }

func (m Message) Countdown() int64 { return countdown(m.Expires, m.ExpiryByRetention) }

func (m Message) InTrashOrSpam() bool {
	return hasLabel(m.Labels, labelTrash) || hasLabel(m.Labels, labelSpam)
}

func countdown(expires int64, byRetention bool) int64 {
	if byRetention {
		return 0
	}
	return expires
}

func (m Message) Flagged() bool {
	return m.DMARCFailed || ((m.Phishing || m.Suspicious) && !m.MarkedLegitimate)
}

type Full struct {
	ID                string                 `json:"id,omitempty"`
	ConversationID    string                 `json:"conversation_id,omitempty"`
	Subject           string                 `json:"subject"`
	Sender            map[string]any         `json:"from"`
	ToList            []map[string]any       `json:"to"`
	CCList            []map[string]any       `json:"cc"`
	BCCList           []map[string]any       `json:"bcc"`
	Time              int64                  `json:"time,omitempty"`
	Expires           int64                  `json:"expires,omitempty"`
	ExpiryByRetention bool                   `json:"-"`
	Body              string                 `json:"body"`
	MIMEType          string                 `json:"mime_type"`
	AddressID         string                 `json:"address_id,omitempty"`
	Attachments       []Attachment           `json:"attachments"`
	Signature         pgphelper.VerifyResult `json:"signature,omitempty"`

	DMARCFailed      bool `json:"dmarc_failed,omitempty"`
	MarkedLegitimate bool `json:"marked_legitimate,omitempty"`
	Phishing         bool `json:"phishing,omitempty"`
	Suspicious       bool `json:"suspicious,omitempty"`

	ReceiptRequested bool `json:"receipt_requested,omitempty"`
	ReceiptSent      bool `json:"receipt_sent,omitempty"`
	ReceiptDue       bool `json:"receipt_due,omitempty"`

	LinksCleaned int `json:"links_cleaned,omitempty"`

	Version string `json:"version,omitempty"`
}

func (f *Full) BlockTracking() {
	body, links := mailtext.CleanLinks(f.Body, mailtext.IsHTML(f.MIMEType))
	f.Body, f.LinksCleaned = body, len(links)
}

func (f Full) Flagged() bool {
	return f.DMARCFailed || ((f.Phishing || f.Suspicious) && !f.MarkedLegitimate)
}

func (f Full) SpamFlagged() bool { return f.Phishing || f.Suspicious }

func (f Full) Countdown() int64 { return countdown(f.Expires, f.ExpiryByRetention) }

type Conversation struct {
	ID                string           `json:"id"`
	Subject           string           `json:"subject"`
	NumMessages       int              `json:"num_messages"`
	NumUnread         int              `json:"num_unread"`
	NumAttachments    int              `json:"num_attachments"`
	Size              int64            `json:"size,omitempty"`
	Time              int64            `json:"time"`
	Senders           []map[string]any `json:"senders"`
	Recipients        []map[string]any `json:"recipients"`
	Labels            []string         `json:"labels"`
	Expires           int64            `json:"expires,omitempty"`
	ExpiryByRetention bool             `json:"-"`
}

func (c Conversation) Starred() bool { return hasLabel(c.Labels, labelStarred) }

func (c Conversation) Countdown() int64 { return countdown(c.Expires, c.ExpiryByRetention) }

func hasLabel(labels []string, want string) bool {
	for _, l := range labels {
		if l == want {
			return true
		}
	}
	return false
}

type ConversationFull struct {
	Conversation Conversation `json:"conversation"`
	Messages     []Full       `json:"messages"`
}

type Attachment struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	MIMEType    string `json:"mime_type"`
	Disposition string `json:"disposition"`
	KeyPackets  string `json:"-"`
}

func (a Attachment) IsInline() bool { return a.Disposition == "inline" }

func FilterInline(atts []Attachment) []Attachment {
	out := make([]Attachment, 0, len(atts))
	for _, a := range atts {
		if !a.IsInline() {
			out = append(out, a)
		}
	}
	return out
}

type ListOptions struct {
	Folder                     string
	Keyword, From, To, Subject string
	After, Before              time.Time
	Unread                     bool
	Read                       bool
	Starred                    bool
	HasAttachments             bool
	AddressID                  string

	Sort    string
	Reverse bool

	Page, PageSize int

	ID string
}

const (
	SortByTime = "time"
	SortBySize = "size"
)

func SortKeys() []string { return []string{SortByTime, SortBySize} }

// pageMax is how many rows Proton returns for one listing request, whatever
// larger number is asked for.
const pageMax = 150

func (o ListOptions) Narrowed() bool {
	return o.Keyword != "" || o.From != "" || o.To != "" || o.Subject != "" ||
		!o.After.IsZero() || !o.Before.IsZero() || o.Unread || o.Read || o.Starred ||
		o.HasAttachments || o.AddressID != ""
}

func decryptBody(armored string, decKR, verKR *pgp.KeyRing) (string, pgphelper.VerifyResult, error) {
	msg, err := pgp.NewPGPMessageFromArmored(armored)
	if err != nil {
		return "", pgphelper.Unverified, fmt.Errorf("parse message: %w", err)
	}
	dec, err := pgphelper.DecryptText(decKR, verKR, msg.Bytes(), pgp.Bytes)
	if err != nil {
		return "", pgphelper.Unverified, fmt.Errorf("decrypt message: %w", err)
	}
	if verKR == nil {
		return dec.String(), pgphelper.Unverified, nil
	}
	return dec.String(), pgphelper.Classify(pgphelper.SignatureError(dec, verKR)), nil
}

func (s *Service) crossTableProbe(ctx context.Context, id string, err error, callerKind string) error {
	var apiErr *proton.APIError
	if !errors.As(err, &apiErr) || apiErr.HTTPStatus != 422 {
		return err
	}
	var otherPath, otherKind string
	switch callerKind {
	case "messages":
		otherPath = "/mail/v4/conversations/" + id
		otherKind = "conversation"
	case "conversations":
		otherPath = "/mail/v4/messages/" + id
		otherKind = "message"
	default:
		return err
	}
	if probeErr := s.C.Decode(ctx, proton.Request{Method: "GET", Path: otherPath}, nil); probeErr == nil {
		return &WrongTableError{Kind: otherKind, ID: id}
	}
	return err
}

func msgID(m Message) string    { return m.ID }
func msgLabel(m Message) string { return m.FromAddress + "  " + m.Subject }

func convSenderAddr(c Conversation) string {
	if len(c.Senders) > 0 {
		if a, ok := c.Senders[0]["Address"].(string); ok {
			return a
		}
	}
	return ""
}

func (s *Service) Resolve(ctx context.Context, r string) (string, error) {
	if ref.Full(r) {
		return r, nil
	}
	m, err := s.FindMessage(ctx, r)
	if err != nil {
		return "", err
	}
	return m.ID, nil
}

func foundBySearch[T any](T) bool { return true }

func (s *Service) FindMessage(ctx context.Context, r string) (Message, error) {
	if ref.Full(r) {
		msgs, _, err := s.List(ctx, ListOptions{ID: r, Folder: labelAllMail, PageSize: 1})
		if err != nil {
			return Message{}, err
		}
		if len(msgs) == 1 {
			return msgs[0], nil
		}
		return Message{ID: r}, nil
	}
	msgs, _, err := s.List(ctx, ListOptions{Keyword: r, Folder: labelAllMail, PageSize: 20})
	if err != nil {
		return Message{}, err
	}
	return ref.Pick("message", r, msgs, msgID, msgLabel, foundBySearch[Message])
}

func (s *Service) ResolveScheduled(ctx context.Context, r string) (string, error) {
	return s.resolveIn(ctx, labelScheduled, "scheduled message", r)
}

func (s *Service) resolveIn(ctx context.Context, folder, kind, r string) (string, error) {
	if ref.Full(r) {
		raw, err := s.fetchMessageRaw(ctx, r)
		if err != nil {
			return "", s.crossTableProbe(ctx, r, err, "messages")
		}
		if !slices.Contains(raw.LabelIDs, folder) {
			return "", &errs.NotFound{Kind: kind, Ref: r}
		}
		return raw.ID, nil
	}
	msgs, _, err := s.List(ctx, ListOptions{Keyword: r, Folder: folder, PageSize: 20})
	if err != nil {
		return "", err
	}
	m, err := ref.Pick(kind, r, msgs, msgID, msgLabel, foundBySearch[Message])
	if err != nil {
		return "", err
	}
	return m.ID, nil
}

func (s *Service) ResolveConversation(ctx context.Context, r string) (string, error) {
	if ref.Full(r) {
		return r, nil
	}
	c, err := s.FindConversation(ctx, r)
	if err != nil {
		return "", err
	}
	return c.ID, nil
}

func (s *Service) FindConversation(ctx context.Context, r string) (Conversation, error) {
	if ref.Full(r) {
		convs, _, err := s.ConversationsList(ctx, ListOptions{ID: r, Folder: labelAllMail, PageSize: 1})
		if err != nil {
			return Conversation{}, err
		}
		if len(convs) == 1 {
			return convs[0], nil
		}
		return Conversation{ID: r}, nil
	}
	convs, _, err := s.ConversationsList(ctx, ListOptions{Keyword: r, Folder: labelAllMail, PageSize: 20})
	if err != nil {
		return Conversation{}, err
	}
	return ref.Pick("conversation", r, convs,
		func(c Conversation) string { return c.ID },
		func(c Conversation) string { return convSenderAddr(c) + "  " + c.Subject },
		foundBySearch[Conversation])
}
