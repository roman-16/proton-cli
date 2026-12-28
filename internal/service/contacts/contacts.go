package contacts

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	gopenpgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/roman-16/proton-cli/internal/account/keys"
	"github.com/roman-16/proton-cli/internal/contentline"
	"github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/proton"
	"github.com/roman-16/proton-cli/internal/ref"
	"github.com/roman-16/proton-cli/internal/skip"
	"github.com/roman-16/proton-cli/internal/vcard"
)

type Service struct {
	C    proton.Doer
	keys keys.Get
}

func New(c proton.Doer, k keys.Get) *Service { return &Service{C: c, keys: k} }

type Contact struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	created   int64
	Email     string   `json:"email,omitempty"`
	Phone     string   `json:"phone,omitempty"`
	Emails    []string `json:"emails"`
	Phones    []string `json:"phones"`
	Addresses []string `json:"addresses"`
	URLs      []string `json:"urls"`

	FirstName     string   `json:"first_name,omitempty"`
	LastName      string   `json:"last_name,omitempty"`
	Nicknames     []string `json:"nicknames"`
	Organizations []string `json:"organizations"`
	JobTitles     []string `json:"job_titles"`
	Roles         []string `json:"roles"`
	Notes         []string `json:"notes"`
	Languages     []string `json:"languages"`
	Timezones     []string `json:"timezones"`
	Birthday      string   `json:"birthday,omitempty"`
	Anniversary   string   `json:"anniversary,omitempty"`
	Gender        string   `json:"gender,omitempty"`
	Photo         string   `json:"photo,omitempty"`

	Cards []string `json:"cards"`

	Signature pgp.VerifyResult `json:"signature,omitempty"`

	signed, clear string
}

func (c Contact) EmailAddresses() []string {
	out := make([]string, 0, len(c.Emails))
	for _, raw := range c.Emails {
		out = append(out, vcard.ParseTyped("EMAIL", raw).Value)
	}
	return out
}

func typedTexts(values []vcard.Typed) []string {
	if len(values) == 0 {
		return nil
	}
	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, v.Text())
	}
	return out
}

type Detail string

const (
	DetailFirstName    Detail = "first-name"
	DetailLastName     Detail = "last-name"
	DetailNickname     Detail = "nickname"
	DetailEmail        Detail = "email"
	DetailPhone        Detail = "phone"
	DetailAddress      Detail = "address"
	DetailWebsite      Detail = "website"
	DetailOrganization Detail = "organization"
	DetailJobTitle     Detail = "job-title"
	DetailRole         Detail = "role"
	DetailBirthday     Detail = "birthday"
	DetailAnniversary  Detail = "anniversary"
	DetailGender       Detail = "gender"
	DetailLanguage     Detail = "language"
	DetailTimezone     Detail = "timezone"
	DetailNote         Detail = "note"
	DetailPhoto        Detail = "photo"
)

type NewContact struct {
	Name      string
	Emails    []string
	Phones    []string
	Addresses []string
	URLs      []string

	Nicknames     []string
	Organizations []string
	JobTitles     []string
	Roles         []string
	Notes         []string
	Languages     []string
	Timezones     []string

	FirstName   string
	LastName    string
	Birthday    string
	Anniversary string
	Gender      string
	Photo       string

	Clear map[Detail]bool
}

func (s *Service) writeKey(ctx context.Context) (*gopenpgp.KeyRing, error) {
	u, err := s.keys(ctx)
	if err != nil {
		return nil, err
	}
	return u.PrimaryUserKey()
}

// storedCards are the cards one contact is stored as: the signed card always,
// the encrypted card when it says anything, and the clear card when it does.
//
// Whether a card is worth storing is the same question for a contact being
// created, one being edited and one being read out of a file, so it is asked
// here and of the rendered card rather than of whatever went into it. The clear
// card is the one Proton stores in the open - group membership, as CATEGORIES -
// and goes in as it was handed over, unsigned, which is how Proton's own client
// writes it.
func storedCards(ctx context.Context, kr *gopenpgp.KeyRing, signed, encrypted, clear string) ([]any, error) {
	signedCard, err := pgp.SignCard(signed, kr)
	if err != nil {
		return nil, err
	}
	out, kinds := []any{signedCard}, []string{"signed"}
	if vcard.HasProperties(encrypted) {
		ec, err := pgp.EncryptAndSignCard(encrypted, kr, kr)
		if err != nil {
			return nil, err
		}
		out, kinds = append(out, ec), append(kinds, "encrypted+signed")
	}
	if vcard.HasProperties(clear) {
		out, kinds = append(out, &pgp.Card{Type: pgp.CardClear, Data: clear}), append(kinds, "clear")
	}
	// Which cards a write carried is what tells apart a request Proton refused
	// for one card from one it refused for another, and it is not recoverable
	// from the answer.
	slog.DebugContext(ctx, "contacts: cards written", "cards", strings.Join(kinds, ","))
	return out, nil
}

// contactWriteRefused is the code Proton turns a contact write away with when
// it will still take it a moment later.
//
// It is neither rate limiting, which arrives as 429, nor a card Proton could not
// read. The same bytes are taken on one attempt and refused on the next, writes
// three seconds apart are never refused, and back-to-back ones are refused about
// two in five times - so it is about pace. The code is Proton's general "invalid
// input", which is why this is declared on the one endpoint that answers with it
// for that reason rather than read as a meaning the code carries: a card that is
// genuinely unreadable is refused with it too, every time, and is still reported
// once the waiting is done.
const contactWriteRefused = 2001

func contactWrite(id string, cards []any) proton.Request {
	return proton.Request{
		Method: "PUT", Path: "/contacts/v4/contacts/" + id,
		Body:       map[string]any{"Cards": cards},
		Repeatable: true,
		Transient: []proton.Refusal{{
			Status: 400, Code: contactWriteRefused, Within: 10 * time.Second,
			Reason: "Proton is not taking this contact write yet",
		}},
	}
}

func encryptedPart(nc NewContact, previous vcard.Encrypted) vcard.Encrypted {
	f := previous
	for _, group := range []struct {
		detail   Detail
		property string
		raw      []string
		into     *[]vcard.Typed
	}{
		{DetailPhone, "TEL", nc.Phones, &f.Phones},
		{DetailAddress, "ADR", nc.Addresses, &f.Addresses},
		{DetailWebsite, "URL", nc.URLs, &f.URLs},
	} {
		if nc.Clear[group.detail] {
			*group.into = nil
			continue
		}
		if group.raw == nil {
			continue
		}
		values := make([]vcard.Typed, 0, len(group.raw))
		for _, raw := range group.raw {
			if t := vcard.ParseTyped(group.property, raw); t.Value != "" {
				values = append(values, t)
			}
		}
		*group.into = values
	}
	for _, list := range []struct {
		detail Detail
		raw    []string
		into   *[]string
	}{
		{DetailNickname, nc.Nicknames, &f.Nicknames},
		{DetailOrganization, nc.Organizations, &f.Organizations},
		{DetailJobTitle, nc.JobTitles, &f.Titles},
		{DetailRole, nc.Roles, &f.Roles},
		{DetailNote, nc.Notes, &f.Notes},
		{DetailLanguage, nc.Languages, &f.Languages},
		{DetailTimezone, nc.Timezones, &f.Timezones},
	} {
		switch {
		case nc.Clear[list.detail]:
			*list.into = nil
		case list.raw != nil:
			*list.into = nonEmpty(list.raw)
		}
	}
	for _, text := range []struct {
		detail Detail
		value  string
		into   *string
	}{
		{DetailFirstName, nc.FirstName, &f.FirstName},
		{DetailLastName, nc.LastName, &f.LastName},
		{DetailBirthday, nc.Birthday, &f.Birthday},
		{DetailAnniversary, nc.Anniversary, &f.Anniversary},
		{DetailGender, nc.Gender, &f.Gender},
		{DetailPhoto, nc.Photo, &f.Photo},
	} {
		switch {
		case nc.Clear[text.detail]:
			*text.into = ""
		case text.value != "":
			*text.into = text.value
		}
	}
	return f
}

func nonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func signedPart(name, uid string, emails []string, previous ...vcard.Signed) vcard.Signed {
	model := vcard.Signed{Name: name, UID: uid}
	for _, raw := range emails {
		if raw == "" {
			continue
		}
		// The kind has to come off before the address is stored, or Proton is
		// handed "work:jane@example.com" and refuses it.
		typed := vcard.ParseTyped("EMAIL", raw)
		e := vcard.SignedEmail{}
		for _, card := range previous {
			if prev := card.FindEmail(typed.Value); prev != nil {
				e = *prev
				break
			}
		}
		e.Address, e.Kind = typed.Value, typed.Kind
		model.Emails = append(model.Emails, e)
	}
	return model
}

const contactsPageSize = 50

func (s *Service) List(ctx context.Context) ([]Contact, error) {
	return proton.All(ctx, func(ctx context.Context, page int) ([]Contact, bool, error) {
		var r struct {
			Contacts []struct {
				ID         string
				CreateTime int64
				Cards      []map[string]any
			}
		}
		q := proton.Query("Page", fmt.Sprintf("%d", page), "PageSize", fmt.Sprintf("%d", contactsPageSize))
		u, err := s.keys.Alongside(ctx, func(ctx context.Context) error {
			return s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/contacts/v4/contacts/export", Query: q}, &r)
		})
		if err != nil {
			return nil, false, err
		}
		out := make([]Contact, 0, len(r.Contacts))
		for _, c := range r.Contacts {
			ct, err := openContact(c.ID, c.Cards, u)
			if err != nil {
				skip.Record(ctx, skip.KindContact, c.ID, u.Shut(sealedCard(c.Cards)), err)
				continue
			}
			ct.created = c.CreateTime
			out = append(out, ct)
		}
		return out, proton.Full(r.Contacts, contactsPageSize), nil
	})
}

func (s *Service) Get(ctx context.Context, id string) (*Contact, error) {
	var r struct {
		Contact struct {
			ID    string
			Cards []map[string]any
		}
	}
	u, err := s.keys.Alongside(ctx, func(ctx context.Context) error {
		return s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/contacts/v4/contacts/" + id}, &r)
	})
	if err != nil {
		return nil, err
	}
	c, err := openContact(r.Contact.ID, r.Contact.Cards, u)
	if err != nil {
		return nil, u.Explain(err, "contact", sealedCard(r.Contact.Cards))
	}
	return &c, nil
}

func sealedCard(raw []map[string]any) *gopenpgp.PGPMessage {
	for _, m := range raw {
		t, _ := m["Type"].(float64)
		if int(t) != pgp.CardEncrypted && int(t) != pgp.CardEncryptedSigned {
			continue
		}
		data, _ := m["Data"].(string)
		if msg, err := gopenpgp.NewPGPMessageFromArmored(data); err == nil {
			return msg
		}
	}
	return nil
}

// openContact decrypts a contact's cards and reads the contact out of them.
//
// The cards come back in the order Proton sent them, so which text was the
// signed card and which the clear one is known here and nowhere later; both are
// kept apart for the readers and writers that need them by type.
func openContact(id string, raw []map[string]any, u *keys.Unlocked) (Contact, error) {
	cards, verdicts, err := pgp.DecryptCardsRaw(raw, u.UserKR, u.UserKR, nil)
	if err != nil {
		return Contact{}, err
	}
	c := contactFromCards(id, cards)
	c.Cards = cards
	c.Signature = pgp.Aggregate(verdicts...)
	for i, m := range raw {
		switch t, _ := m["Type"].(float64); int(t) {
		case pgp.CardSigned:
			if c.signed == "" {
				c.signed = cards[i]
			}
		case pgp.CardClear:
			if c.clear == "" {
				c.clear = cards[i]
			}
		}
	}
	return c, nil
}

func (s *Service) Resolve(ctx context.Context, r string) (string, error) {
	if ref.Full(r) {
		return r, nil
	}
	contacts, err := s.List(ctx)
	if err != nil {
		return "", err
	}
	needle := strings.ToLower(r)
	c, err := ref.Pick("contact", r, contacts,
		func(c Contact) string { return c.ID },
		func(c Contact) string { return fmt.Sprintf("%s <%s>", c.Name, c.Email) },
		func(c Contact) bool {
			if strings.Contains(strings.ToLower(c.Name), needle) {
				return true
			}
			for _, e := range c.EmailAddresses() {
				if strings.Contains(strings.ToLower(e), needle) {
					return true
				}
			}
			return false
		})
	if err != nil {
		return "", err
	}
	return c.ID, nil
}

func (s *Service) Create(ctx context.Context, nc NewContact) (string, error) {
	if nc.Name == "" && len(nc.Emails) == 0 {
		return "", fmt.Errorf("name or email is required")
	}
	name := nc.Name
	if name == "" {
		name = vcard.ParseTyped("EMAIL", nc.Emails[0]).Value
	}
	kr, err := s.writeKey(ctx)
	if err != nil {
		return "", err
	}
	stored, err := storedCards(ctx, kr,
		vcard.BuildSigned(signedPart(name, vcard.UID(), nc.Emails)),
		vcard.BuildEncrypted(encryptedPart(nc, vcard.Encrypted{})), "")
	if err != nil {
		return "", err
	}
	body := map[string]any{
		"Contacts":  []map[string]any{{"Cards": stored}},
		"Overwrite": 0,
		"Labels":    0,
	}
	var r proton.Answers[struct {
		proton.Status
		Contact struct{ ID string }
	}]
	path := "/contacts/v4/contacts"
	if err := s.C.Decode(ctx, proton.Request{Method: "POST", Path: path, Body: body}, &r); err != nil {
		return "", err
	}
	if len(r.Responses) == 0 {
		return "", fmt.Errorf("nothing came back about the contact")
	}
	answers, err := r.ByIndex(ctx, path, 1, nil)
	if err != nil {
		return "", err
	}
	if answers[0].Contact.ID == "" {
		if answers[0].Error != "" {
			return "", fmt.Errorf("%s", answers[0].Error)
		}
		return "", fmt.Errorf("the contact was refused, and no reason was given")
	}
	return answers[0].Contact.ID, nil
}

func (s *Service) Update(ctx context.Context, id string, patch NewContact) (pgp.VerifyResult, error) {
	existing, err := s.Get(ctx, id)
	if err != nil {
		return "", err
	}
	joined := strings.Join(existing.Cards, "\n")
	uid := vcard.Field(joined, "UID")
	if uid == "" {
		uid = vcard.UID()
	}
	emails := pickSlice(patch.Emails, existing.Emails)
	if patch.Clear[DetailEmail] {
		emails = nil
	}
	name := firstNonEmpty(patch.Name, existing.Name)
	if name == "" && len(emails) > 0 {
		name = vcard.ParseTyped("EMAIL", emails[0]).Value
	}
	kr, err := s.writeKey(ctx)
	if err != nil {
		return "", err
	}
	signed := vcard.BuildSigned(signedPart(name, uid, emails, vcard.ParseSigned(existing.signed)))
	stored, err := storedCards(ctx, kr, signed,
		vcard.BuildEncrypted(encryptedPart(patch, vcard.ParseEncrypted(joined))),
		vcard.BuildClear(signed, vcard.StoredMembership(existing.signed, existing.clear)))
	if err != nil {
		return "", err
	}
	return existing.Signature, s.C.Decode(ctx, contactWrite(id, stored), nil)
}

func (s *Service) Delete(ctx context.Context, ids []string) error {
	return s.C.Decode(ctx, proton.Request{Method: "PUT", Path: "/contacts/v4/contacts/delete", Body: map[string]any{"IDs": ids}}, nil)
}

func contactFromCards(id string, cards []string) Contact {
	joined := strings.Join(cards, "\n")
	f := vcard.ParseEncrypted(joined)
	var emails []string
	for _, e := range vcard.ParseSigned(joined).Emails {
		emails = append(emails, e.Text())
	}
	c := Contact{
		ID:            id,
		Name:          vcard.Field(joined, "FN"),
		FirstName:     f.FirstName,
		LastName:      f.LastName,
		Emails:        emails,
		Phones:        typedTexts(f.Phones),
		Addresses:     typedTexts(f.Addresses),
		URLs:          typedTexts(f.URLs),
		Nicknames:     f.Nicknames,
		Organizations: f.Organizations,
		JobTitles:     f.Titles,
		Roles:         f.Roles,
		Notes:         f.Notes,
		Languages:     f.Languages,
		Timezones:     f.Timezones,
		Birthday:      f.Birthday,
		Anniversary:   f.Anniversary,
		Gender:        f.Gender,
		Photo:         f.Photo,
	}
	if len(emails) > 0 {
		c.Email = emails[0]
	}
	if len(c.Phones) > 0 {
		c.Phone = c.Phones[0]
	}
	return c
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func pickSlice(a, b []string) []string {
	if len(a) > 0 {
		return a
	}
	return b
}

type ImportOptions struct {
	Groups     bool
	GroupColor string
}

type ImportResult struct {
	Imported      []string         `json:"imported"`
	Skipped       []SkippedContact `json:"skipped"`
	Grouped       int              `json:"grouped"`
	GroupsUsed    []string         `json:"groups_used"`
	GroupsCreated []string         `json:"groups_created"`
	GroupsFailed  []GroupFailure   `json:"groups_failed"`
}

type GroupFailure struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

func (f GroupFailure) String() string {
	return fmt.Sprintf("The addresses meant for %q were not put in it: %s.", f.Name, f.Reason)
}

type SkippedContact struct {
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason"`
}

func (s SkippedContact) String() string {
	if s.Name == "" {
		return fmt.Sprintf("Skipped a card: %s.", s.Reason)
	}
	return fmt.Sprintf("Skipped %q: %s.", s.Name, s.Reason)
}

// Import writes vCards into the address book.
//
// Each card goes in whole rather than through the CLI's own field list, so a
// property this tool has no flag for - a logo, a related person, a custom X-
// property - survives the trip instead of being quietly dropped on the way in.
//
// The split between what is signed, what is encrypted and what is clear is
// Proton's, not the file's: the identity properties are signed so a recipient
// can verify them, the groups are clear so the server can read them, and the
// rest is encrypted. A card that says nothing Proton can identify is skipped
// and named.
//
// The groups a file names are applied the way Proton's own importer applies
// them: a contact is written, the addresses it came back with are put in the
// groups the file gave them, and a group the account does not have is created.
// Membership lives on the label; the CATEGORIES in the clear card is a copy of
// it, so both are written.
func (s *Service) Import(ctx context.Context, documents []string, opts ImportOptions) (*ImportResult, error) {
	kr, err := s.writeKey(ctx)
	if err != nil {
		return nil, err
	}
	res := &ImportResult{}
	// Proton takes contacts in batches, and its own client caps them well below
	// the request limit because each one is encrypted before it is sent.
	const batch = 10
	type offered struct {
		name   string
		groups vcard.Membership
	}
	pending := make([]map[string]any, 0, batch)
	offers := make([]offered, 0, batch)
	wanted := map[string][]string{}

	flush := func() error {
		if len(pending) == 0 {
			return nil
		}
		var r proton.Answers[struct {
			proton.Status
			Contact struct {
				ID            string
				ContactEmails []struct{ ID, Email string }
			}
		}]
		// Overwrite, because a card carries the UID of the contact it is, and a
		// file being read back is the same contact rather than a second one with
		// the same name. This is what makes an export a backup: edit the file,
		// import it, and the address book says what the file says. Proton's own
		// importer sends exactly this, and labels afterwards as this does.
		body := map[string]any{"Contacts": pending, "Overwrite": 1, "Import": 1, "Labels": 0}
		if err := s.C.Decode(ctx, proton.Request{
			Method: "POST", Path: "/contacts/v4/contacts", Body: body,
		}, &r); err != nil {
			return err
		}
		answers, err := r.ByIndex(ctx, "/contacts/v4/contacts", len(pending), nil)
		if err != nil {
			return err
		}
		for i, answer := range answers {
			offer := offers[i]
			ct := answer.Contact
			if ct.ID == "" {
				res.Skipped = append(res.Skipped, SkippedContact{Name: offer.name, Reason: answer.Refusal()})
				continue
			}
			res.Imported = append(res.Imported, ct.ID)
			for _, e := range ct.ContactEmails {
				for _, name := range offer.groups[canonicalEmail(e.Email)] {
					wanted[name] = append(wanted[name], e.ID)
				}
			}
		}
		pending, offers = pending[:0], offers[:0]
		return nil
	}

	for _, raw := range documents {
		card, ok := vcard.EnsureIdentity(raw)
		if !ok {
			res.Skipped = append(res.Skipped, SkippedContact{
				Reason: "no name and no email, so there is nothing to file it under",
			})
			continue
		}
		signed, encrypted, clear := vcard.SplitForStorage(card)
		if !opts.Groups {
			clear = ""
		}
		stored, err := storedCards(ctx, kr, signed, encrypted, clear)
		if err != nil {
			res.Skipped = append(res.Skipped, SkippedContact{
				Name: vcard.Field(card, "FN"), Reason: err.Error(),
			})
			continue
		}
		pending = append(pending, map[string]any{"Cards": stored})
		offers = append(offers, offered{name: vcard.Field(card, "FN"), groups: vcard.StoredMembership(signed, clear)})
		if len(pending) == batch {
			if err := flush(); err != nil {
				return nil, err
			}
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	if len(wanted) > 0 {
		s.applyGroups(ctx, wanted, opts.GroupColor, res)
	}
	return res, nil
}

func (s *Service) applyGroups(ctx context.Context, wanted map[string][]string, color string, res *ImportResult) {
	names := make([]string, 0, len(wanted))
	for name := range wanted {
		names = append(names, name)
	}
	sort.Strings(names)
	ids, created, err := s.groupsNamed(ctx, names, color)
	res.GroupsCreated = created
	if err != nil {
		for _, name := range names {
			if _, ok := ids[name]; !ok {
				res.GroupsFailed = append(res.GroupsFailed, GroupFailure{Name: name, Reason: err.Error()})
			}
		}
	}
	for _, name := range names {
		id, ok := ids[name]
		if !ok {
			continue
		}
		addresses := dedupe(wanted[name])
		if err := s.GroupAddEmails(ctx, id, addresses); err != nil {
			res.GroupsFailed = append(res.GroupsFailed, GroupFailure{Name: name, Reason: err.Error()})
			continue
		}
		res.Grouped += len(addresses)
		res.GroupsUsed = append(res.GroupsUsed, name)
	}
}

func dedupe(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

type Duplicate struct {
	Email    string    `json:"email"`
	Contacts []Contact `json:"contacts"`
}

func Duplicates(all []Contact) []Duplicate {
	byEmail := map[string][]Contact{}
	order := []string{}
	listed := map[string]bool{}
	for _, ct := range all {
		if listed[ct.ID] {
			continue
		}
		listed[ct.ID] = true
		seen := map[string]bool{}
		for _, raw := range ct.EmailAddresses() {
			addr := canonicalEmail(raw)
			if addr == "" || seen[addr] {
				continue
			}
			seen[addr] = true
			if _, ok := byEmail[addr]; !ok {
				order = append(order, addr)
			}
			byEmail[addr] = append(byEmail[addr], ct)
		}
	}
	var out []Duplicate
	claimed := map[string]bool{}
	for _, addr := range order {
		group := byEmail[addr]
		if len(group) < 2 {
			continue
		}
		fresh := make([]Contact, 0, len(group))
		for _, ct := range group {
			if claimed[ct.ID] {
				continue
			}
			fresh = append(fresh, ct)
		}
		if len(fresh) < 2 {
			continue
		}
		for _, ct := range fresh {
			claimed[ct.ID] = true
		}
		sort.SliceStable(fresh, func(i, j int) bool { return fresh[i].created < fresh[j].created })
		out = append(out, Duplicate{Email: addr, Contacts: fresh})
	}
	return out
}

func canonicalEmail(raw string) string {
	addr := raw
	if i := strings.Index(addr, ":"); i >= 0 && !strings.Contains(addr[:i], "@") {
		addr = addr[i+1:]
	}
	return strings.ToLower(strings.TrimSpace(addr))
}

func (s *Service) Merge(ctx context.Context, group Duplicate) (string, error) {
	if len(group.Contacts) < 2 {
		return "", fmt.Errorf("nothing to merge")
	}
	keep := group.Contacts[0]
	var drop []string
	for _, ct := range group.Contacts[1:] {
		if ct.ID != keep.ID && !slices.Contains(drop, ct.ID) {
			drop = append(drop, ct.ID)
		}
	}
	if len(drop) == 0 {
		return "", fmt.Errorf("nothing to merge")
	}
	merged := mergeCards(group.Contacts)

	wanted, names, err := s.groupsOf(ctx, append([]string{keep.ID}, drop...))
	if err != nil {
		return "", err
	}
	uid := vcard.Field(strings.Join(keep.Cards, "\n"), "UID")
	if uid == "" {
		uid = vcard.UID()
	}
	kr, err := s.writeKey(ctx)
	if err != nil {
		return "", err
	}
	previous := make([]vcard.Signed, 0, len(group.Contacts))
	for _, ct := range group.Contacts {
		previous = append(previous, vcard.ParseSigned(ct.signed))
	}
	signed := vcard.BuildSigned(signedPart(firstNonEmpty(keep.Name, merged.name), uid, merged.emails, previous...))
	stored, err := storedCards(ctx, kr, signed,
		vcard.BuildEncrypted(merged.encrypted),
		vcard.BuildClear(signed, membershipNamed(wanted, names, vcard.StoredMembership(keep.signed, keep.clear))))
	if err != nil {
		return "", err
	}
	if err := s.C.Decode(ctx, contactWrite(keep.ID, stored), nil); err != nil {
		return "", err
	}
	if err := s.carryGroups(ctx, keep.ID, wanted); err != nil {
		return keep.ID, err
	}
	if err := s.Delete(ctx, drop); err != nil {
		return keep.ID, err
	}
	return keep.ID, nil
}

func (s *Service) groupsOf(ctx context.Context, contactIDs []string) (map[string][]string, map[string]string, error) {
	all, err := s.contactEmails(ctx, url.Values{})
	if err != nil {
		return nil, nil, err
	}
	wanted := map[string][]string{}
	for _, e := range all {
		if !slices.Contains(contactIDs, e.ContactID) {
			continue
		}
		addr := canonicalEmail(e.Email)
		for _, g := range e.Groups {
			if !slices.Contains(wanted[addr], g) {
				wanted[addr] = append(wanted[addr], g)
			}
		}
	}
	names := map[string]string{}
	if len(wanted) == 0 {
		return wanted, names, nil
	}
	groups, err := s.GroupsList(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, g := range groups {
		names[g.ID] = g.Name
	}
	return wanted, names, nil
}

func membershipNamed(wanted map[string][]string, names map[string]string, stored vcard.Membership) vcard.Membership {
	out := vcard.Membership{}
	for addr, groups := range stored {
		out[addr] = append(out[addr], groups...)
	}
	for addr, ids := range wanted {
		for _, id := range ids {
			if name, ok := names[id]; ok && !slices.Contains(out[addr], name) {
				out[addr] = append(out[addr], name)
			}
		}
	}
	return out
}

func (s *Service) carryGroups(ctx context.Context, keepID string, wanted map[string][]string) error {
	if len(wanted) == 0 {
		return nil
	}
	missing, addr, err := s.missingGroups(ctx, keepID, wanted)
	if err != nil {
		return err
	}
	if len(missing) == 0 {
		return unreached(addr)
	}
	for group, emailIDs := range missing {
		if err := s.GroupAddEmails(ctx, group, emailIDs); err != nil {
			return err
		}
	}
	_, addr, err = s.missingGroups(ctx, keepID, wanted)
	if err != nil {
		return err
	}
	return unreached(addr)
}

func unreached(addr string) error {
	if addr == "" {
		return nil
	}
	return fmt.Errorf("the groups of %s did not reach the kept contact, so no duplicate was deleted", addr)
}

func (s *Service) missingGroups(ctx context.Context, keepID string, wanted map[string][]string) (map[string][]string, string, error) {
	emails, err := s.ContactEmails(ctx, keepID)
	if err != nil {
		return nil, "", err
	}
	missing := map[string][]string{}
	short := ""
	for addr, groups := range wanted {
		held := false
		for _, e := range emails {
			if canonicalEmail(e.Email) != addr {
				continue
			}
			held = true
			for _, g := range groups {
				if !slices.Contains(e.Groups, g) {
					missing[g] = append(missing[g], e.ID)
					short = addr
				}
			}
		}
		if !held {
			short = addr
		}
	}
	return missing, short, nil
}

type mergedContact struct {
	name      string
	emails    []string
	encrypted vcard.Encrypted
}

func mergeCards(contacts []Contact) mergedContact {
	var out mergedContact
	seenEmail := map[string]bool{}
	seen := map[string]bool{}
	seenText := map[string]bool{}

	for _, ct := range contacts {
		joined := strings.Join(ct.Cards, "\n")
		f := vcard.ParseEncrypted(joined)
		if out.name == "" {
			out.name = ct.Name
		}
		for _, addr := range vcard.Values(joined, "EMAIL") {
			key := canonicalEmail(addr)
			if key == "" || seenEmail[key] {
				continue
			}
			seenEmail[key] = true
			out.emails = append(out.emails, addr)
		}
		for _, group := range []struct {
			from []vcard.Typed
			into *[]vcard.Typed
		}{
			{f.Phones, &out.encrypted.Phones},
			{f.Addresses, &out.encrypted.Addresses},
			{f.URLs, &out.encrypted.URLs},
		} {
			for _, v := range group.from {
				key := strings.ToLower(strings.TrimSpace(v.Value))
				if key == "" || seen[key] {
					continue
				}
				seen[key] = true
				*group.into = append(*group.into, v)
			}
		}
		for _, list := range []struct {
			property string
			from     []string
			into     *[]string
		}{
			{"NICKNAME", f.Nicknames, &out.encrypted.Nicknames},
			{"ORG", f.Organizations, &out.encrypted.Organizations},
			{"TITLE", f.Titles, &out.encrypted.Titles},
			{"ROLE", f.Roles, &out.encrypted.Roles},
			{"NOTE", f.Notes, &out.encrypted.Notes},
			{"LANG", f.Languages, &out.encrypted.Languages},
			{"TZ", f.Timezones, &out.encrypted.Timezones},
		} {
			for _, v := range list.from {
				key := list.property + ":" + strings.ToLower(strings.TrimSpace(v))
				if seenText[key] {
					continue
				}
				seenText[key] = true
				*list.into = append(*list.into, v)
			}
		}
		for _, kv := range []struct {
			value string
			into  *string
		}{
			{f.Birthday, &out.encrypted.Birthday},
			{f.Anniversary, &out.encrypted.Anniversary},
			{f.Gender, &out.encrypted.Gender},
			{f.FirstName, &out.encrypted.FirstName},
			{f.LastName, &out.encrypted.LastName},
		} {
			if *kv.into == "" {
				*kv.into = kv.value
			}
		}
		switch {
		case out.encrypted.Photo == "":
			out.encrypted.Photo = f.Photo
		case f.Photo != "" && f.Photo != out.encrypted.Photo:
			out.encrypted.Rest = append(out.encrypted.Rest, contentline.Line{Name: "PHOTO", Value: f.Photo})
		}
		out.encrypted.Rest = append(out.encrypted.Rest, f.Rest...)
	}
	return out
}
