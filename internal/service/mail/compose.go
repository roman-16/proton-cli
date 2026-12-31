package mail

import (
	"fmt"
	"net/mail"
	"strings"

	"github.com/roman-16/proton-cli/internal/mailtext"
)

const (
	mimeTypePlain = "text/plain"
	mimeTypeHTML  = "text/html"
)

// Draft actions Proton uses to thread a new message onto the one it answers.
// Passing them on createDraft is what makes the server write In-Reply-To and
// References and flag the parent as replied or forwarded.
const (
	ActionReply    = 0
	ActionReplyAll = 1
	ActionForward  = 2
)

type Recipient struct {
	Name    string `json:"name,omitempty"`
	Address string `json:"address"`
}

func ParseRecipient(s string) Recipient {
	s = strings.TrimSpace(s)
	if a, err := mail.ParseAddress(s); err == nil {
		return Recipient{Name: a.Name, Address: a.Address}
	}
	return Recipient{Address: s}
}

func ParseRecipients(ss []string) []Recipient {
	out := make([]Recipient, 0, len(ss))
	for _, s := range ss {
		if strings.TrimSpace(s) == "" {
			continue
		}
		out = append(out, ParseRecipient(s))
	}
	return out
}

func (r Recipient) String() string {
	if r.Name == "" {
		return r.Address
	}
	return fmt.Sprintf("%s <%s>", r.Name, r.Address)
}

type LocalAttachment struct {
	Filename  string
	MIMEType  string
	Data      []byte
	Inline    bool
	ContentID string
}

// CarriedAttachment is an attachment already stored on another message, kept on
// a forward. Only its identity and key travel: Proton copies the data packet
// itself once the re-wrapped session key proves we can read it, so the bytes are
// never uploaded a second time.
type CarriedAttachment struct {
	ID         string
	Name       string
	KeyPackets string
}

type Content struct {
	From        *Sender
	To, CC, BCC []Recipient
	Subject     string
	Body        string
	HTML        bool

	Attach []LocalAttachment
	Carry  []CarriedAttachment

	ParentID        string
	Action          *int
	ParentAddressID string

	Receipt bool
	flags   int64
}

func (c Content) flagWord() int64 {
	if c.Receipt {
		return c.flags | flagReceiptRequest
	}
	return c.flags &^ flagReceiptRequest
}

type Delivery struct {
	At               int64
	ExpiresInSeconds int
	EOPassword       string
	EOPasswordHint   string
	Contacts         map[string]*ContactSettings
	Version          string
}

func (c Content) mimeType() string {
	if c.HTML {
		return mimeTypeHTML
	}
	return mimeTypePlain
}

func (c Content) plainBody() string {
	if c.HTML {
		return mailtext.HTMLToText(c.Body)
	}
	return c.Body
}

func (c Content) RecipientAddresses() []string {
	seen := make(map[string]struct{})
	var out []string
	for _, list := range [][]Recipient{c.To, c.CC, c.BCC} {
		for _, r := range list {
			key := strings.ToLower(r.Address)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, r.Address)
		}
	}
	return out
}

func (c Content) HasRecipients() bool {
	return len(c.To)+len(c.CC)+len(c.BCC) > 0
}

func (c Content) AttachmentCount() int { return len(c.Attach) + len(c.Carry) }

func (c *Content) AppendSignature(signature, quote string) {
	sig := strings.TrimSpace(signature)
	separator := "\n\n"
	if c.HTML {
		separator = "<br><br>"
		if sig != "" {
			sig = `<div class="protonmail_signature_block">` + sig + `</div>`
		}
	} else if sig != "" {
		sig = mailtext.HTMLToText(sig)
	}
	var parts []string
	for _, part := range []string{c.Body, sig, quote} {
		if strings.TrimSpace(part) != "" {
			parts = append(parts, part)
		}
	}
	c.Body = strings.Join(parts, separator)
}

func recipientList(rs []Recipient) []map[string]string {
	out := make([]map[string]string, 0, len(rs))
	for _, r := range rs {
		name := r.Name
		if name == "" {
			name = r.Address
		}
		out = append(out, map[string]string{"Address": r.Address, "Name": name})
	}
	return out
}

func recipientsFromRaw(raw []map[string]any) []Recipient {
	out := make([]Recipient, 0, len(raw))
	for _, m := range raw {
		addr, _ := m["Address"].(string)
		if addr == "" {
			continue
		}
		name, _ := m["Name"].(string)
		out = append(out, Recipient{Name: name, Address: addr})
	}
	return out
}
