package mail

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/roman-16/proton-cli/internal/account/keys"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/mailtext"
	"github.com/roman-16/proton-cli/internal/proton"
	"github.com/roman-16/proton-cli/internal/ref"
)

type Draft struct {
	ID          string
	Version     string
	Content     Content
	Attachments []*draftAttachment
}

type draftAttachment struct {
	ID         string
	Name       string
	MIMEType   string
	ContentID  string
	Size       int64
	SessionKey *pgp.SessionKey
	Data       []byte
}

func (a *draftAttachment) isInline() bool { return a.ContentID != "" }

type DraftAttachment struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	MIMEType string `json:"mime_type"`
	Inline   bool   `json:"inline"`
}

func (d *Draft) AttachmentList() []DraftAttachment {
	out := make([]DraftAttachment, 0, len(d.Attachments))
	for _, a := range d.Attachments {
		out = append(out, DraftAttachment{
			ID: a.ID, Name: a.Name, Size: a.Size, MIMEType: a.MIMEType, Inline: a.isInline(),
		})
	}
	return out
}

func (s *Service) attachmentBytes(ctx context.Context, a *draftAttachment) ([]byte, error) {
	if a.Data != nil {
		return a.Data, nil
	}
	if a.SessionKey == nil {
		return nil, fmt.Errorf("attachment %s: no session key to decrypt with", a.Name)
	}
	resp, err := s.C.Do(ctx, proton.Request{Method: "GET", Path: "/mail/v4/attachments/" + a.ID})
	if err != nil {
		return nil, err
	}
	data, err := pgphelper.DecryptWithSessionKey(a.SessionKey, resp.Body)
	if err != nil {
		return nil, fmt.Errorf("decrypt attachment %s: %w", a.Name, err)
	}
	a.Data = data
	return a.Data, nil
}

func (s *Service) DraftsList(ctx context.Context, opts ListOptions) ([]Message, int, error) {
	opts.Folder = labelDrafts
	return s.List(ctx, opts)
}

func (s *Service) ResolveDraft(ctx context.Context, r string) (string, error) {
	return s.resolveIn(ctx, labelDrafts, "draft", r)
}

func (s *Service) ResolveUnsent(ctx context.Context, r string) (string, error) {
	if !ref.Full(r) {
		return s.ResolveDraft(ctx, r)
	}
	raw, err := s.fetchMessageRaw(ctx, r)
	if err != nil {
		return "", s.crossTableProbe(ctx, r, err, "messages")
	}
	return raw.ID, unsent(*raw)
}

func unsent(raw rawMessage) error {
	switch {
	case slices.Contains(raw.LabelIDs, labelScheduled):
		return &AlreadySent{Scheduled: true}
	case slices.Contains(raw.LabelIDs, labelDrafts):
		return nil
	case raw.isSent():
		return &AlreadySent{At: raw.Time}
	}
	return &errs.NotFound{Kind: "draft", Ref: raw.ID}
}

const versionLength = 16

func IsVersion(s string) bool {
	_, err := hex.DecodeString(s)
	return err == nil && len(s) == versionLength && s == strings.ToLower(s)
}

func versionOf(raw rawMessage, body string) string {
	type attached struct {
		ID, Name, ContentID string
		Size                int64
	}
	atts := make([]attached, 0, len(raw.Attachments))
	for _, a := range raw.Attachments {
		atts = append(atts, attached{ID: a.ID, Name: a.Name, ContentID: a.ContentID, Size: a.Size})
	}
	slices.SortFunc(atts, func(a, b attached) int { return strings.Compare(a.ID, b.ID) })
	content, _ := json.Marshal(struct {
		ID, AddressID, Sender, SenderName string
		To, CC, BCC                       []Recipient
		Subject, MIMEType, Body           string
		Receipt                           bool
		Attachments                       []attached
	}{
		ID: raw.ID, AddressID: raw.AddressID,
		Sender: senderAddress(raw.Sender), SenderName: senderName(raw.Sender),
		To: recipientsFromRaw(raw.ToList), CC: recipientsFromRaw(raw.CCList), BCC: recipientsFromRaw(raw.BCCList),
		Subject: raw.Subject, MIMEType: raw.MIMEType, Body: body,
		Receipt: raw.Flags&flagReceiptRequest != 0, Attachments: atts,
	})
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])[:versionLength]
}

func prepareBody(c *Content) (string, error) {
	if err := assignInlineContentIDs(c); err != nil {
		return "", err
	}
	enc, err := pgphelper.EncryptText(c.From.Keys.Write, c.From.Keys.Write, c.Body)
	if err != nil {
		return "", fmt.Errorf("encrypt draft: %w", err)
	}
	return enc.Armor()
}

func draftPayload(c Content, armoredBody string) map[string]any {
	name := c.From.Address.DisplayName
	if name == "" {
		name = c.From.Address.Email
	}
	out := map[string]any{
		"ToList":    recipientList(c.To),
		"CCList":    recipientList(c.CC),
		"BCCList":   recipientList(c.BCC),
		"Subject":   c.Subject,
		"Sender":    map[string]string{"Address": c.From.Address.Email, "Name": name},
		"Body":      armoredBody,
		"MIMEType":  c.mimeType(),
		"AddressID": c.From.Address.ID,
		"Flags":     c.flagWord(),
	}
	return out
}

func (s *Service) DraftCreate(ctx context.Context, c Content) (*Draft, error) {
	armored, err := prepareBody(&c)
	if err != nil {
		return nil, err
	}
	u, err := s.keys(ctx)
	if err != nil {
		return nil, err
	}
	packets, err := s.rekeyCarried(u, c)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"Message": draftPayload(c, armored)}
	if c.ParentID != "" {
		body["ParentID"] = c.ParentID
	}
	if c.Action != nil {
		body["Action"] = *c.Action
	}
	if len(packets) > 0 {
		body["AttachmentKeyPackets"] = packets
	}
	var resp struct {
		Message struct {
			ID          string
			Attachments []rawAttachment
		}
	}
	if err := s.C.Decode(ctx, proton.Request{Method: "POST", Path: "/mail/v4/messages", Body: body}, &resp); err != nil {
		return nil, err
	}
	d := &Draft{ID: resp.Message.ID, Content: c}
	for _, a := range resp.Message.Attachments {
		att, err := draftAttachmentFrom(c.From.Keys.Read, a)
		if err != nil {
			s.discard(ctx, d.ID)
			return nil, err
		}
		d.Attachments = append(d.Attachments, att)
	}
	uploaded, err := s.uploadAttachments(ctx, c.From.Keys.Write, d.ID, c.Attach)
	if err != nil {
		s.discard(ctx, d.ID)
		return nil, err
	}
	d.Attachments = append(d.Attachments, uploaded...)
	return d, nil
}

func (s *Service) DraftUpdate(ctx context.Context, id string, c Content) (*Draft, error) {
	armored, err := prepareBody(&c)
	if err != nil {
		return nil, err
	}
	if err := s.C.Decode(ctx, proton.Request{
		Method: "PUT", Path: "/mail/v4/messages/" + id,
		Body: map[string]any{"Message": draftPayload(c, armored)},
	}, nil); err != nil {
		return nil, err
	}
	if _, err := s.uploadAttachments(ctx, c.From.Keys.Write, id, c.Attach); err != nil {
		return nil, err
	}
	return s.DraftLoad(ctx, id)
}

func (s *Service) DraftLoad(ctx context.Context, id string) (*Draft, error) {
	raw, u, err := s.messageAndKeys(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.draftOf(ctx, raw, u)
}

func (s *Service) draftOf(ctx context.Context, raw *rawMessage, u *keys.Unlocked) (*Draft, error) {
	sender, err := resolveSender(u, SenderRequest{ParentAddressID: raw.AddressID})
	if err != nil {
		return nil, err
	}
	rings, ok := u.AddrRings(raw.AddressID)
	if !ok {
		rings = sender.Keys
	}
	body, _, err := s.openBody(ctx, u, *raw, false)
	if err != nil {
		return nil, fmt.Errorf("decrypt draft: %w", err)
	}
	d := &Draft{
		ID:      raw.ID,
		Version: versionOf(*raw, body),
		Content: Content{
			From:    sender,
			To:      recipientsFromRaw(raw.ToList),
			CC:      recipientsFromRaw(raw.CCList),
			BCC:     recipientsFromRaw(raw.BCCList),
			Subject: raw.Subject,
			Body:    body,
			HTML:    mailtext.IsHTML(raw.MIMEType),
			Receipt: raw.Flags&flagReceiptRequest != 0,
			flags:   raw.Flags,
		},
	}
	for _, a := range raw.Attachments {
		att, err := draftAttachmentFrom(rings.Read, a)
		if err != nil {
			att = &draftAttachment{
				ID: a.ID, Name: a.Name, MIMEType: a.MIMEType,
				ContentID: normalizeContentID(a.ContentID), Size: a.Size,
			}
		}
		d.Attachments = append(d.Attachments, att)
	}
	return d, nil
}

func (s *Service) DraftDetach(ctx context.Context, draftID, attachmentID string) error {
	return s.C.Decode(ctx, proton.Request{
		Method: "DELETE", Path: "/mail/v4/attachments/" + attachmentID,
		Query: proton.Query("MessageID", draftID),
	}, nil)
}

func (s *Service) discard(ctx context.Context, ids ...string) {
	_, err := s.C.Do(ctx, proton.Request{
		Method: "PUT", Path: "/mail/v4/messages/delete",
		Body: map[string]any{"IDs": ids},
	})
	if err != nil {
		// Recorded and not counted: the send that failed is what the command
		// reports, and the draft it leaves stays where the user can see it.
		slog.DebugContext(ctx, "mail: a draft that was not sent could not be discarded", "count", len(ids), "error", err.Error())
	}
}

func (s *Service) rekeyCarried(u *keys.Unlocked, c Content) (map[string]string, error) {
	if len(c.Carry) == 0 {
		return nil, nil
	}
	parentRings, ok := u.AddrRings(c.ParentAddressID)
	if !ok {
		parentRings = c.From.Keys
	}
	packets := make(map[string]string, len(c.Carry))
	for _, a := range c.Carry {
		sk, err := decodeSessionKey(parentRings.Read, a.KeyPackets)
		if err != nil {
			return nil, fmt.Errorf("carry attachment %s: %w", a.Name, err)
		}
		wrapped, err := pgphelper.EncryptSessionKey(c.From.Keys.Write, sk)
		if err != nil {
			return nil, fmt.Errorf("carry attachment %s: %w", a.Name, err)
		}
		packets[a.ID] = base64.StdEncoding.EncodeToString(wrapped)
	}
	return packets, nil
}

func draftAttachmentFrom(kr *pgp.KeyRing, a rawAttachment) (*draftAttachment, error) {
	sk, err := decodeSessionKey(kr, a.KeyPackets)
	if err != nil {
		return nil, fmt.Errorf("attachment %s: %w", a.Name, err)
	}
	return &draftAttachment{
		ID: a.ID, Name: a.Name, MIMEType: a.MIMEType, Size: a.Size,
		ContentID: normalizeContentID(a.ContentID), SessionKey: sk,
	}, nil
}

func decodeSessionKey(kr *pgp.KeyRing, keyPackets string) (*pgp.SessionKey, error) {
	if keyPackets == "" {
		return nil, fmt.Errorf("no key packets")
	}
	raw, err := base64.StdEncoding.DecodeString(keyPackets)
	if err != nil {
		return nil, fmt.Errorf("decode key packets: %w", err)
	}
	return pgphelper.DecryptSessionKey(kr, raw)
}

func normalizeContentID(cid string) string {
	return strings.Trim(cid, "<>")
}
