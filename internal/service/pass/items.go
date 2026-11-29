package pass

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/roman-16/proton-cli/internal/crypto/aead"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/fetch"
	"github.com/roman-16/proton-cli/internal/passfile"
	"github.com/roman-16/proton-cli/internal/proton"
	"github.com/roman-16/proton-cli/internal/ref"
	pb "github.com/roman-16/proton-cli/internal/service/pass/proto"
	"github.com/roman-16/proton-cli/internal/skip"
	"google.golang.org/protobuf/proto"
)

// Item is what a listing knows about one item: what it is, where it lives, and
// the handles somebody addresses it by.
//
// It holds nothing that was locked away. A password, a card number, a private
// key and every hidden field are FullItem's, which is what `items get` reads and
// what says so in its own help - so a listing cannot spill a secret nobody asked
// for, whatever format it is printed in.
type Item struct {
	// ID is the reference a command takes: the share and the item as one token.
	ID         string `json:"id"`
	ShareID    string `json:"share_id"`
	ItemID     string `json:"item_id"`
	Revision   int    `json:"revision"`
	State      int    `json:"state"`
	Type       string `json:"type"`
	CreateTime int64  `json:"create_time,omitempty"`
	ModifyTime int64  `json:"modify_time,omitempty"`
	// LastUseTime is when a Pass app last filled the item in somewhere, and zero
	// for one never used.
	LastUseTime int64  `json:"last_use_time,omitempty"`
	Name        string `json:"name,omitempty"`
	Username    string `json:"username,omitempty"`
	Email       string `json:"email,omitempty"`
	// URLs are a login's addresses, each written the way --url takes it: with
	// the rule it fills under in front, unless that is the default.
	URLs []string `json:"urls"`
	// FolderID is the folder the item is in, and Folder that folder's path from
	// its vault. Both are empty for an item at the top of its vault.
	FolderID string `json:"folder_id,omitempty"`
	Folder   string `json:"folder,omitempty"`

	// Shares is how many people hold this item on its own, which is what makes it
	// one of the things you have shared.
	Shares int `json:"shares,omitempty"`
	// Access is what this account may do with an item somebody shared with it,
	// and is empty for an item in a vault of your own.
	Access string `json:"access,omitempty"`

	// alias: the address and whether it is receiving. The route behind it takes a
	// request of its own, so it is read with the item rather than listed.
	Alias       string `json:"alias,omitempty"`
	AliasStatus string `json:"alias_status,omitempty"`

	// Risk is what a password-health check found wrong with this login, and is
	// set only on the rows a listing that asked for one hands back.
	Risk Risk `json:"risk,omitempty"`
	// ReuseGroup ties together the logins that share one password, so two pairs
	// never read as one group of four. It is set only by the reuse check.
	ReuseGroup int `json:"reuse_group,omitempty"`

	// Excluded is the item being left out of Pass Monitor's checks, which for an
	// alias is also its address not being watched for breaches.
	Excluded bool `json:"excluded,omitempty"`

	// breached is whether an alias's address has turned up in a leak. Like
	// Excluded it is an item flag, so it is known without a request of its own.
	breached bool
	// rules are the login's addresses as Pass stores them, which is what says
	// whether one names a site.
	rules []passfile.URLRule
}

// FullItem is one item decrypted whole, secrets included.
type FullItem struct {
	Item
	Note       string `json:"note,omitempty"`
	Password   string `json:"password,omitempty"`
	TOTP       string `json:"totp,omitempty"`
	Holder     string `json:"holder,omitempty"`
	Number     string `json:"number,omitempty"`
	Expiry     string `json:"expiry,omitempty"`
	CVV        string `json:"cvv,omitempty"`
	PIN        string `json:"pin,omitempty"`
	SSID       string `json:"ssid,omitempty"`
	PublicKey  string `json:"public_key,omitempty"`
	PrivateKey string `json:"private_key,omitempty"`

	// Identity is what an identity item holds, keyed by the flag that sets it.
	// It is a map rather than thirty fields because Pass stores thirty and the
	// set is IdentityFields' to declare, not this struct's to repeat.
	Identity map[string]string `json:"identity"`

	// the route behind an alias: where its mail arrives, what it sends as, and
	// what it has carried.
	AliasMailboxes   []string       `json:"alias_mailboxes"`
	AliasDisplayName string         `json:"alias_display_name,omitempty"`
	AliasNote        string         `json:"alias_note,omitempty"`
	AliasActivity    *AliasActivity `json:"alias_activity,omitempty"`

	// extra custom fields (any item type)
	Fields []ItemField `json:"fields"`

	// Passkeys are the credentials a site registered against a login, which is
	// how one can be signed into with no password at all.
	Passkeys []Passkey `json:"passkeys"`

	// Attachments are the files the item carries, which a listing leaves out for
	// the reason it leaves the secrets out: reading them costs requests of their
	// own.
	Attachments []Attachment `json:"attachments"`

	raw *pb.Item
	// hasAttachments is the item saying it carries files, which is what lets a
	// backup read only the items that have any.
	hasAttachments bool
}

// Passkey is one credential a site registered against a login.
//
// It carries what names the passkey and nothing that signs with it. The key
// material is Pass's to use in a ceremony no terminal takes part in, so the only
// thing that reads it here is `pass export`, which writes the item whole.
type Passkey struct {
	KeyID       string `json:"id"`
	Domain      string `json:"domain,omitempty"`
	RPName      string `json:"rp_name,omitempty"`
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Created     int64  `json:"created,omitempty"`
	Note        string `json:"note,omitempty"`
	// Device is where the passkey was made and AppVersion which build of Pass made
	// it. Both are empty for one written before Pass recorded them.
	Device     string `json:"device,omitempty"`
	AppVersion string `json:"app_version,omitempty"`
}

func passkeyFromProto(p *pb.Passkey) Passkey {
	out := Passkey{
		KeyID:       p.GetKeyId(),
		Domain:      p.GetDomain(),
		RPName:      p.GetRpName(),
		Username:    p.GetUserName(),
		DisplayName: p.GetUserDisplayName(),
		Created:     int64(p.GetCreateTime()),
		Note:        p.GetNote(),
	}
	if made := p.GetCreationData(); made != nil {
		out.Device = strings.TrimSpace(made.GetOsName() + " " + made.GetOsVersion())
		out.AppVersion = made.GetAppVersion()
	}
	return out
}

// The item flags this CLI reads.
//
// skipHealthCheck is one bit with two names in Proton's own interface: it is
// what excludes a login from the password checks, and it is also what turns dark
// web monitoring off for an alias. One bit, so one thing here.
const (
	skipHealthCheck = 1 << 0
	emailBreached   = 1 << 1
	// aliasDisabled says an alias has been switched off, so whether an alias is
	// receiving is known from the item itself rather than from a request per
	// address.
	aliasDisabled = 1 << 2
)

// aliasStatus is the word for an alias's switch. Only an alias has one.
func aliasStatus(kind string, flags int) string {
	switch {
	case kind != "alias":
		return ""
	case flags&aliasDisabled != 0:
		return "disabled"
	default:
		return "enabled"
	}
}

// ItemField is a custom extra field attached to an item.
type ItemField struct {
	Name string `json:"name"`
	// Section is the heading the field sits under, or "" for one that sits on
	// its own. Only the types whose editor offers headings can carry them.
	Section string `json:"section,omitempty"`
	Value   string `json:"value,omitempty"`
	Type    string `json:"type"`
}

// Ref renders the field the way --field accepts it.
func (f ItemField) Ref() string { return FieldRef(f.Section, f.Name) }

// ItemsList reads what is in the vault named, or in every vault that is not
// hidden.
func (s *Service) ItemsList(ctx context.Context, vaultFilter string) ([]Item, error) {
	full, err := s.itemsFull(ctx, vaultFilter, browsed, false)
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(full))
	for _, it := range full {
		out = append(out, it.Item)
	}
	return out, nil
}

// ItemsTrashed is what the account holds in its trash, across every vault.
//
// Proton answers for a vault with its trash left out unless asked otherwise, so
// this is the only listing that sees one - which is what a restore and an
// emptying are for.
func (s *Service) ItemsTrashed(ctx context.Context) ([]Item, error) {
	full, err := s.itemsFull(ctx, "", browsed, true)
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0)
	for _, it := range full {
		if it.State == trashedState {
			out = append(out, it.Item)
		}
	}
	return out, nil
}

// reach is which vaults a read across them covers when none is named.
type reach int

const (
	// browsed is what a person looks through: every vault they have not hidden.
	browsed reach = iota
	// everything is every vault the account holds, hidden or not, which a backup
	// and the check for which alias addresses are still held both need.
	everything
)

// itemsFull reads every item whole.
//
// The vaults are read at the same time and their items joined in the order the
// vaults came in, so the answer does not depend on which vault replied first. A
// vault that cannot be read is left out.
//
// A vault named by vaultFilter is read whether it is hidden or not; with none
// named, r decides whether the hidden ones are.
//
// withTrashed says whether what is in the trash counts. A backup takes it, so
// that a restored one puts the trash back as it was, and so does the check for
// which alias addresses this account still holds - trashing an alias does not
// give its address up.
func (s *Service) itemsFull(ctx context.Context, vaultFilter string, r reach, withTrashed bool) ([]FullItem, error) {
	vaults, err := s.VaultsList(ctx)
	if err != nil {
		return nil, err
	}
	wanted := make([]Vault, 0, len(vaults))
	hidden := 0
	for _, v := range vaults {
		if vaultFilter != "" && v.ShareID != vaultFilter && v.Name != vaultFilter {
			continue
		}
		if vaultFilter == "" && r == browsed && v.Hidden {
			hidden++
			continue
		}
		wanted = append(wanted, v)
	}
	if hidden > 0 {
		// Recorded and not counted. Leaving a hidden vault out is what hiding it
		// asks for, so nothing is missing from the answer; the line is here so a
		// report says why a listing holds less than the account does.
		slog.DebugContext(ctx, "pass: hidden vaults left out of a read across vaults", "hidden", hidden)
	}

	perVault := make([][]FullItem, len(wanted))
	fetches := make([]func(context.Context) error, len(wanted))
	for i, v := range wanted {
		fetches[i] = func(ctx context.Context) error {
			sk, err := s.decryptShareKeys(ctx, v.ShareID)
			if err != nil {
				return nil
			}
			items, err := s.fetchItems(ctx, v.ShareID, sk, withTrashed)
			if err != nil {
				return nil
			}
			perVault[i] = items
			return nil
		}
	}
	_ = fetch.Together(ctx, fetches...)

	var out []FullItem
	for _, items := range perVault {
		out = append(out, items...)
	}
	return out, nil
}

// SharedWithMe reads the items somebody shared with this account on their own.
//
// They are not in a vault of yours - the share points at the item and nothing
// else - so they are listed apart from `items list` and addressed by the ID this
// prints.
func (s *Service) SharedWithMe(ctx context.Context) ([]Item, error) {
	shares, err := s.shares(ctx)
	if err != nil {
		return nil, err
	}
	var wanted []Share
	for _, sh := range shares {
		if !sh.Vault() {
			wanted = append(wanted, sh)
		}
	}

	out := make([]Item, len(wanted))
	fetches := make([]func(context.Context) error, len(wanted))
	for i, sh := range wanted {
		fetches[i] = func(ctx context.Context) error {
			it, err := s.ItemGet(ctx, sh.ShareID, sh.TargetID)
			if err != nil {
				// An item whose content will not open is still an item you have
				// been given, and saying so is what lets somebody act on it.
				out[i] = Item{Access: sh.Access}
				out[i].addressed(sh.ShareID, sh.TargetID)
				return nil
			}
			it.Access = sh.Access
			out[i] = it.Item
			return nil
		}
	}
	_ = fetch.Together(ctx, fetches...)
	return out, nil
}

// SharedByMe reads the items you have shared on their own.
//
// Proton counts an item's shares on the item itself, so this costs no request a
// listing does not already make. A vault you share is not one of these: it is in
// `vaults list`, with the members it has.
func (s *Service) SharedByMe(ctx context.Context) ([]Item, error) {
	items, err := s.ItemsList(ctx, "")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0)
	for _, it := range items {
		if it.Shares > 0 {
			out = append(out, it)
		}
	}
	return out, nil
}

// moveBatch is how many items go in one request, which is what the app sends.
const moveBatch = 10

// MoveRefusal is one item that did not move, and why.
type MoveRefusal struct {
	Name   string
	Reason string
}

// String names the item and what became of it.
func (r MoveRefusal) String() string {
	return fmt.Sprintf("%q did not move: %s.", r.Name, r.Reason)
}

// ItemsMove puts items in a vault, or in a folder inside one, and answers with
// the reference each moved item has afterwards.
//
// Each item's keys are sealed again under the key of where it goes. An item that
// stays in its vault keeps its ID; one that goes to another vault gets a new one,
// because in Pass an item is only unique with its vault. A batch Proton refuses
// is named, and the rest still move.
func (s *Service) ItemsMove(ctx context.Context, items []Item, to Place) ([]string, []MoveRefusal, error) {
	wrap, _, err := s.keyAt(ctx, to.ShareID, to.FolderID)
	if err != nil {
		return nil, nil, err
	}
	shares, err := s.shares(ctx)
	if err != nil {
		return nil, nil, err
	}
	ownVault := map[string]bool{}
	for _, sh := range shares {
		ownVault[sh.ShareID] = sh.Vault()
	}

	var bySource []string
	grouped := map[string][]Item{}
	var refused []MoveRefusal
	for _, it := range items {
		if !ownVault[it.ShareID] {
			refused = append(refused, MoveRefusal{Name: it.Name,
				Reason: "it was shared with you on its own, and only its owner can move it"})
			continue
		}
		s.place(it.ShareID, it.ItemID, it.FolderID)
		if _, seen := grouped[it.ShareID]; !seen {
			bySource = append(bySource, it.ShareID)
		}
		grouped[it.ShareID] = append(grouped[it.ShareID], it)
	}

	var moved []string
	for _, from := range bySource {
		for batch := range slices.Chunk(grouped[from], moveBatch) {
			ids, err := s.moveBatch(ctx, from, batch, to, wrap)
			if err != nil {
				// Proton refuses a batch whole, so every item in it stays where it
				// was and the run carries on with the next one. Recorded and not
				// counted: each item is named in the refusals the result carries.
				slog.DebugContext(ctx, "pass: a batch of items would not move",
					"count", len(batch), "error", err)
				for _, it := range batch {
					refused = append(refused, MoveRefusal{Name: it.Name, Reason: err.Error()})
				}
				continue
			}
			for _, id := range ids {
				s.place(to.ShareID, id, to.FolderID)
				moved = append(moved, ref.Join(to.ShareID, id))
			}
		}
	}
	return moved, refused, nil
}

// moveBatch moves one batch of items out of one vault.
//
// Every key the item has had is sealed under the destination's, each keeping
// the rotation it was made at, so a revision written before the last rotation
// still opens where it lands.
func (s *Service) moveBatch(ctx context.Context, from string, batch []Item, to Place, wrap []byte) ([]string, error) {
	entries := make([]map[string]any, 0, len(batch))
	for _, it := range batch {
		keys, err := s.itemKeys(ctx, from, it.ItemID)
		if err != nil {
			return nil, err
		}
		rotations := slices.Sorted(maps.Keys(keys))
		sealed := make([]map[string]any, 0, len(rotations))
		for _, r := range rotations {
			enc, err := aead.Encrypt(wrap, keys[r], []byte(aead.TagItemKey))
			if err != nil {
				return nil, err
			}
			sealed = append(sealed, map[string]any{
				"Key":         base64.StdEncoding.EncodeToString(enc),
				"KeyRotation": r,
			})
		}
		entry := map[string]any{"ItemID": it.ItemID, "ItemKeys": sealed}
		if from != to.ShareID {
			entry["DestinationFolderID"] = folderOrNull(to.FolderID)
		}
		entries = append(entries, entry)
	}

	var r struct{ Items []struct{ ItemID string } }
	req := proton.Request{
		Method: "PUT", Path: "/pass/v1/share/" + from + "/item/folder",
		Body: map[string]any{"FolderID": folderOrNull(to.FolderID), "Items": entries},
	}
	if from != to.ShareID {
		req = proton.Request{
			Method: "PUT", Path: "/pass/v1/share/" + from + "/item/share",
			Body: map[string]any{"ShareID": to.ShareID, "Items": entries},
		}
	}
	if err := s.C.Decode(ctx, req, &r); err != nil {
		return nil, err
	}
	if len(r.Items) != len(batch) {
		return nil, fmt.Errorf("%d of the %d items sent came back", len(r.Items), len(batch))
	}
	out := make([]string, 0, len(r.Items))
	for _, it := range r.Items {
		out = append(out, it.ItemID)
	}
	return out, nil
}

// folderOrNull is a folder ID as a request names it: null for the top of a
// vault.
func folderOrNull(folderID string) any {
	if folderID == "" {
		return nil
	}
	return folderID
}

func (s *Service) ItemGet(ctx context.Context, shareID, itemID string) (*FullItem, error) {
	sk, err := s.decryptShareKeys(ctx, shareID)
	if err != nil {
		return nil, err
	}
	var r struct {
		Item struct {
			ItemID           string
			Revision         int
			State            int
			Flags            int
			Content, ItemKey string
			KeyRotation      int
			FolderID         string
			CreateTime       int64
			ModifyTime       int64
			LastUseTime      int64
			AliasEmail       string
		}
	}
	if err := s.C.Decode(ctx, proton.Request{Method: "GET", Path: fmt.Sprintf("/pass/v1/share/%s/item/%s", shareID, itemID)}, &r); err != nil {
		return nil, err
	}
	s.place(shareID, itemID, r.Item.FolderID)
	wrap, folder, err := s.wrapping(ctx, shareID, sk, r.Item.FolderID, r.Item.KeyRotation)
	if err != nil {
		return nil, err
	}
	out, err := decodeItem(wrap, r.Item.Content, r.Item.ItemKey)
	if err != nil {
		return nil, err
	}
	out.addressed(shareID, r.Item.ItemID)
	out.inFolder(folder)
	out.Revision = r.Item.Revision
	out.State = r.Item.State
	out.CreateTime = r.Item.CreateTime
	out.ModifyTime = r.Item.ModifyTime
	out.LastUseTime = r.Item.LastUseTime
	out.Alias = r.Item.AliasEmail
	out.AliasStatus = aliasStatus(out.Type, r.Item.Flags)
	out.Excluded = r.Item.Flags&skipHealthCheck != 0
	out.breached = r.Item.Flags&emailBreached != 0
	if r.Item.Flags&hasFiles != 0 {
		// The item says whether it carries files, so an item with none costs no
		// request to find that out.
		files, err := s.Attachments(ctx, shareID, itemID)
		if err != nil {
			return nil, err
		}
		out.Attachments = files
	}
	if out.Type != "alias" {
		return out, nil
	}
	// An address with nothing behind it is half an answer, so reading an alias
	// reads its route too: where its mail arrives, what it sends as, and what it
	// has carried. Pass asks the same question when it opens one.
	detail, err := s.AliasDetails(ctx, shareID, itemID)
	if err != nil {
		return nil, err
	}
	for _, m := range detail.Mailboxes {
		out.AliasMailboxes = append(out.AliasMailboxes, m.Email)
	}
	out.AliasDisplayName = detail.DisplayName
	out.AliasNote = detail.Note
	out.AliasActivity = &detail.Activity
	return out, nil
}

func (s *Service) ResolveItem(ctx context.Context, args []string) (string, string, error) {
	if len(args) == 2 {
		return args[0], args[1], nil
	}
	needle := strings.ToLower(args[0])
	items, err := s.ItemsList(ctx, "")
	if err != nil {
		return "", "", err
	}
	// An item somebody shared on its own is in no vault of yours, and a name is
	// the only handle it has: it is reachable here or not at all.
	shared, err := s.SharedWithMe(ctx)
	if err != nil {
		return "", "", err
	}
	items = append(items, shared...)
	// An exact item ID wins outright, wherever the item is: an ID names one thing,
	// so the trash and the hidden vaults a name is not looked for in are no reason
	// to miss it.
	for _, it := range items {
		if it.ItemID == args[0] {
			return it.ShareID, it.ItemID, nil
		}
	}
	if ref.Full(args[0]) {
		everywhere, err := s.itemsFull(ctx, "", everything, true)
		if err != nil {
			return "", "", err
		}
		for _, it := range everywhere {
			if it.ItemID == args[0] {
				return it.ShareID, it.ItemID, nil
			}
		}
	}
	var matches []Item
	for _, it := range items {
		if strings.Contains(strings.ToLower(it.Name), needle) {
			matches = append(matches, it)
			continue
		}
		if it.Alias != "" && strings.Contains(strings.ToLower(it.Alias), needle) {
			matches = append(matches, it)
			continue
		}
		for _, url := range it.URLs {
			if strings.Contains(strings.ToLower(url), needle) {
				matches = append(matches, it)
				break
			}
		}
	}
	it, err := ref.Pick("item", args[0], matches,
		func(i Item) string { return ref.Join(i.ShareID, i.ItemID) },
		func(i Item) string { return i.Type + "  " + i.Name })
	if err != nil {
		return "", "", err
	}
	return it.ShareID, it.ItemID, nil
}

type NewItem struct {
	Type                                  string
	Name, Username, Password, Email, Note string
	// URLs are a login's addresses, each with the rule it fills under.
	URLs []passfile.URLRule
	// Folder is the folder to put the item in, and "" for the top of the vault.
	Folder                           string
	TOTP                             string
	Holder, Number, Expiry, CVV, PIN string
	SSID, WifiSecurity               string
	PrivateKey, PublicKey            string
	// identity
	FullName, FirstName, LastName, PhoneNumber string
	Organization, JobTitle                     string
	StreetAddress, City, PostalCode, Country   string
	Birthdate, Website                         string
	// extra custom fields, each "NAME=VALUE"
	// ExtraFields are the custom fields the item carries beyond its type's own.
	ExtraFields ExtraFields
	// Identity is an identity item's fields, keyed by the flag that sets it.
	Identity map[string]string
	// Attach are local files to put on the item once it exists.
	Attach []Upload
}

func extraFieldToItem(section string, f *pb.ExtraField) ItemField {
	out := ItemField{Name: f.FieldName, Section: section, Type: "unknown"}
	switch c := f.Content.(type) {
	case *pb.ExtraField_Text:
		out.Value, out.Type = c.Text.Content, "text"
	case *pb.ExtraField_Hidden:
		out.Value, out.Type = c.Hidden.Content, "hidden"
	case *pb.ExtraField_Totp:
		out.Value, out.Type = c.Totp.TotpUri, "totp"
	}
	return out
}

// wifiSecurity maps a CLI security string to the protobuf enum; an unknown or
// empty value falls back to unspecified.
func wifiSecurity(s string) pb.WifiSecurity {
	switch strings.ToUpper(s) {
	case "WPA":
		return pb.WifiSecurity_WPA
	case "WPA2":
		return pb.WifiSecurity_WPA2
	case "WPA3":
		return pb.WifiSecurity_WPA3
	case "WEP":
		return pb.WifiSecurity_WEP
	default:
		return pb.WifiSecurity_UnspecifiedWifiSecurity
	}
}

func (s *Service) ItemCreate(ctx context.Context, shareID string, nc NewItem) (string, error) {
	wrap, rotation, err := s.keyAt(ctx, shareID, nc.Folder)
	if err != nil {
		return "", err
	}

	item := &pb.Item{Metadata: &pb.Metadata{Name: nc.Name, Note: nc.Note}, Content: &pb.Content{}}
	switch nc.Type {
	case "login":
		login := &pb.ItemLogin{
			ItemUsername: nc.Username, ItemEmail: nc.Email, Password: nc.Password, TotpUri: nc.TOTP,
		}
		passfile.SetLoginURLs(login, nc.URLs)
		item.Content.Content = &pb.Content_Login{Login: login}
	case "note":
		item.Content.Content = &pb.Content_Note{Note: &pb.ItemNote{}}
	case "credit-card":
		item.Content.Content = &pb.Content_CreditCard{CreditCard: &pb.ItemCreditCard{
			CardholderName: nc.Holder, Number: nc.Number, ExpirationDate: nc.Expiry,
			VerificationNumber: nc.CVV, Pin: nc.PIN,
		}}
	case "wifi":
		item.Content.Content = &pb.Content_Wifi{Wifi: &pb.ItemWifi{
			Ssid: nc.SSID, Password: nc.Password, Security: wifiSecurity(nc.WifiSecurity),
		}}
	case "ssh-key":
		item.Content.Content = &pb.Content_SshKey{SshKey: &pb.ItemSSHKey{
			PrivateKey: nc.PrivateKey, PublicKey: nc.PublicKey,
		}}
	case "identity":
		item.Content.Content = &pb.Content_Identity{Identity: buildIdentity(nc.Identity)}
	case "custom":
		item.Content.Content = &pb.Content_Custom{Custom: &pb.ItemCustom{}}
	default:
		return "", errs.Problemf("--type accepts: login, note, credit-card, wifi, ssh-key, identity, custom")
	}
	fields, err := parseExtraFields(nc.ExtraFields)
	if err != nil {
		return "", err
	}
	loose, sections := split(fields)
	item.ExtraFields = loose
	if len(sections) > 0 && !setSections(item.Content, sections) {
		return "", fmt.Errorf("a %s item has no sections to put a field under", nc.Type)
	}

	// The files go up before the item exists, so a refused upload leaves no item
	// behind to go and clean up.
	pending := make([]pendingFile, 0, len(nc.Attach))
	for _, up := range nc.Attach {
		file, err := s.uploadPending(ctx, up)
		if err != nil {
			return "", err
		}
		pending = append(pending, file)
	}

	itemID, err := s.putItem(ctx, shareID, wrap, rotation, nc.Folder, item)
	if err != nil {
		return "", err
	}
	s.place(shareID, itemID, nc.Folder)
	if _, err := s.linkFiles(ctx, shareID, itemID, 1, pending, nil); err != nil {
		return itemID, err
	}
	return itemID, nil
}

// activeState is what Proton calls an item that is not in the trash, and
// trashedState what it calls one that is.
const (
	activeState  = 1
	trashedState = 2
)

// contentFormatVersion is the version of the item protobuf this writes. It
// travels with every item, so a reader knows how to take the content apart, and
// an export says the same thing about the items it carries.
const contentFormatVersion = 7

// putItem seals one item under a fresh key of its own and stores it, at the top
// of the vault or in the folder named.
func (s *Service) putItem(ctx context.Context, shareID string, wrap []byte, rotation int, folderID string, item *pb.Item) (string, error) {
	sealed, err := sealItem(wrap, rotation, folderID, item)
	if err != nil {
		return "", err
	}
	var r struct{ Item struct{ ItemID string } }
	if err := s.C.Decode(ctx, proton.Request{
		Method: "POST", Path: "/pass/v1/share/" + shareID + "/item", Body: sealed,
	}, &r); err != nil {
		return "", err
	}
	return r.Item.ItemID, nil
}

type Patch struct {
	Scalars
	// Identity is an identity item's fields, keyed by the flag that sets it.
	Identity map[string]string
	// ExtraFields are custom fields to set, each NAME=VALUE or
	// SECTION/NAME=VALUE. One that names an existing field replaces its value;
	// the rest of them are left alone.
	ExtraFields ExtraFields
	// Attach are local files to put on the item, and Detach the files to take
	// off it, named by ID.
	Attach []Upload
	Detach []string
	// RemovePasskeys are the passkeys to take off a login, by key ID.
	RemovePasskeys []string
	// URLs replace every address a login carries, rules and all. Nil leaves
	// them as they are.
	URLs []passfile.URLRule
}

// Scalars are the single-valued fields a patch can carry. They are their own
// struct so that Empty can compare them, which a struct holding a map cannot do.
type Scalars struct {
	Name, Username, Password, Email, Note string
	TOTP                                  string
	Holder, Number, Expiry, CVV, PIN      string
	SSID, WifiSecurity                    string
	PrivateKey, PublicKey                 string
}

// Empty reports whether the patch changes nothing about the item, which is what
// an edit that only moved an alias's forwarding leaves behind.
func (p Patch) Empty() bool {
	return p.onlyFiles() && len(p.Attach) == 0 && len(p.Detach) == 0
}

// onlyFiles reports whether the patch leaves the item's own fields alone, which
// is what an edit that adds or removes a file and nothing else is.
func (p Patch) onlyFiles() bool {
	return p.Scalars == Scalars{} && len(p.Identity) == 0 && p.ExtraFields.Empty() &&
		len(p.RemovePasskeys) == 0 && p.URLs == nil
}

func (s *Service) ItemEdit(ctx context.Context, shareID, itemID string, patch Patch) error {
	if patch.Empty() {
		return nil
	}
	if patch.onlyFiles() {
		return s.editFiles(ctx, shareID, itemID, patch)
	}
	sk, err := s.decryptShareKeys(ctx, shareID)
	if err != nil {
		return err
	}
	var r struct {
		Item struct {
			Revision         int
			Content, ItemKey string
			KeyRotation      int
			FolderID         string
		}
	}
	if err := s.C.Decode(ctx, proton.Request{Method: "GET", Path: fmt.Sprintf("/pass/v1/share/%s/item/%s", shareID, itemID)}, &r); err != nil {
		return err
	}
	s.place(shareID, itemID, r.Item.FolderID)
	wrap, _, err := s.wrapping(ctx, shareID, sk, r.Item.FolderID, r.Item.KeyRotation)
	if err != nil {
		return err
	}
	read, err := decodeItem(wrap, r.Item.Content, r.Item.ItemKey)
	if err != nil {
		return err
	}
	it := read.raw
	if it.Metadata == nil {
		it.Metadata = &pb.Metadata{}
	}
	if patch.Name != "" {
		it.Metadata.Name = patch.Name
	}
	if patch.Note != "" {
		it.Metadata.Note = patch.Note
	}
	if err := patchExtraFields(it, patch); err != nil {
		return err
	}
	if it.Content != nil {
		switch content := it.Content.Content.(type) {
		case *pb.Content_Login:
			l := content.Login
			if patch.Username != "" {
				l.ItemUsername = patch.Username
			}
			if patch.Password != "" {
				l.Password = patch.Password
			}
			if patch.Email != "" {
				l.ItemEmail = patch.Email
			}
			if patch.URLs != nil {
				passfile.SetLoginURLs(l, patch.URLs)
			}
			if patch.TOTP != "" {
				l.TotpUri = patch.TOTP
			}
			if len(patch.RemovePasskeys) > 0 {
				l.Passkeys = keptPasskeys(l.GetPasskeys(), patch.RemovePasskeys)
			}
		case *pb.Content_CreditCard:
			cc := content.CreditCard
			if patch.Holder != "" {
				cc.CardholderName = patch.Holder
			}
			if patch.Number != "" {
				cc.Number = patch.Number
			}
			if patch.Expiry != "" {
				cc.ExpirationDate = patch.Expiry
			}
			if patch.CVV != "" {
				cc.VerificationNumber = patch.CVV
			}
			if patch.PIN != "" {
				cc.Pin = patch.PIN
			}
		case *pb.Content_Wifi:
			w := content.Wifi
			if patch.SSID != "" {
				w.Ssid = patch.SSID
			}
			if patch.Password != "" {
				w.Password = patch.Password
			}
			if patch.WifiSecurity != "" {
				w.Security = wifiSecurity(patch.WifiSecurity)
			}
		case *pb.Content_SshKey:
			k := content.SshKey
			if patch.PrivateKey != "" {
				k.PrivateKey = patch.PrivateKey
			}
			if patch.PublicKey != "" {
				k.PublicKey = patch.PublicKey
			}
		case *pb.Content_Identity:
			patchIdentity(content.Identity, patch.Identity)
		}
	}
	pbBytes, err := proto.Marshal(it)
	if err != nil {
		return err
	}

	// The rotation sent has to be the rotation of the key the content was encrypted
	// with. Encrypting with one key and naming another labels the ciphertext with a
	// key that cannot open it, which is what happens when a rotation lands between
	// reading the item and writing it back.
	writeKey, rotation, err := s.latestItemKey(ctx, sk, shareID, itemID)
	if err != nil {
		return err
	}
	ct, err := aead.Encrypt(writeKey, pbBytes, []byte(aead.TagItemContent))
	if err != nil {
		return err
	}
	var written struct{ Item struct{ Revision int } }
	if err := s.C.Decode(ctx, proton.Request{
		Method: "PUT", Path: fmt.Sprintf("/pass/v1/share/%s/item/%s", shareID, itemID),
		Body: map[string]any{
			"Content":              base64.StdEncoding.EncodeToString(ct),
			"ContentFormatVersion": contentFormatVersion,
			"KeyRotation":          rotation,
			"LastRevision":         r.Item.Revision,
		},
	}, &written); err != nil {
		return err
	}
	return s.applyFiles(ctx, shareID, itemID, written.Item.Revision, patch)
}

// editFiles is the edit that only adds or removes files, which leaves the item's
// own fields untouched and so writes no content.
func (s *Service) editFiles(ctx context.Context, shareID, itemID string, patch Patch) error {
	head, err := s.itemHead(ctx, shareID, itemID)
	if err != nil {
		return err
	}
	return s.applyFiles(ctx, shareID, itemID, head.Revision, patch)
}

// applyFiles puts the patch's files on the item and takes its removals off.
func (s *Service) applyFiles(ctx context.Context, shareID, itemID string, revision int, patch Patch) error {
	if len(patch.Attach) == 0 && len(patch.Detach) == 0 {
		return nil
	}
	pending := make([]pendingFile, 0, len(patch.Attach))
	for _, up := range patch.Attach {
		file, err := s.uploadPending(ctx, up)
		if err != nil {
			return err
		}
		pending = append(pending, file)
	}
	_, err := s.linkFiles(ctx, shareID, itemID, revision, pending, patch.Detach)
	return err
}

// latestItemKey opens the item's newest key and returns it with its rotation, so a
// write re-encrypts under the key that is current rather than the one the revision
// happened to be stored with.
func (s *Service) latestItemKey(ctx context.Context, sk *shareKeys, shareID, itemID string) ([]byte, int, error) {
	folderID, err := s.itemFolder(ctx, shareID, itemID)
	if err != nil {
		return nil, 0, err
	}
	var r struct {
		Key struct {
			Key         string
			KeyRotation int
		}
	}
	if err := s.C.Decode(ctx, proton.Request{
		Method: "GET", Path: fmt.Sprintf("/pass/v1/share/%s/item/%s/key/latest", shareID, itemID),
	}, &r); err != nil {
		return nil, 0, fmt.Errorf("get the item's latest key: %w", err)
	}
	wrap, _, err := s.wrapping(ctx, shareID, sk, folderID, r.Key.KeyRotation)
	if err != nil {
		return nil, 0, err
	}
	encoded, err := base64.StdEncoding.DecodeString(r.Key.Key)
	if err != nil {
		return nil, 0, fmt.Errorf("decode the item's latest key: %w", err)
	}
	itemKey, err := aead.Decrypt(wrap, encoded, []byte(aead.TagItemKey))
	if err != nil {
		return nil, 0, fmt.Errorf("open the item's latest key: %w", err)
	}
	return itemKey, r.Key.KeyRotation, nil
}

func (s *Service) ItemTrash(ctx context.Context, shareID, itemID string) error {
	head, err := s.itemHead(ctx, shareID, itemID)
	if err != nil {
		return err
	}
	return s.C.Decode(ctx, proton.Request{
		Method: "POST", Path: "/pass/v1/share/" + shareID + "/item/trash",
		Body: map[string]any{"Items": []map[string]any{{"ItemID": itemID, "Revision": head.Revision}}},
	}, nil)
}

func (s *Service) ItemRestore(ctx context.Context, shareID, itemID string) error {
	head, err := s.itemHead(ctx, shareID, itemID)
	if err != nil {
		return err
	}
	return s.C.Decode(ctx, proton.Request{
		Method: "POST", Path: "/pass/v1/share/" + shareID + "/item/untrash",
		Body: map[string]any{"Items": []map[string]any{{"ItemID": itemID, "Revision": head.Revision}}},
	}, nil)
}

// ItemDelete must trash an active item first; the API rejects deleting one
// that isn't already in the trash.
func (s *Service) ItemDelete(ctx context.Context, shareID, itemID string) error {
	head, err := s.itemHead(ctx, shareID, itemID)
	if err != nil {
		return err
	}
	if head.State != trashedState {
		if err := s.ItemTrash(ctx, shareID, itemID); err != nil {
			return err
		}
		if head, err = s.itemHead(ctx, shareID, itemID); err != nil {
			return err
		}
	}
	return s.C.Decode(ctx, proton.Request{
		Method: "DELETE", Path: "/pass/v1/share/" + shareID + "/item",
		Body: map[string]any{"Items": []map[string]any{{"ItemID": itemID, "Revision": head.Revision}}},
	}, nil)
}

// itemHead is what Proton says about an item beside its content: the revision
// a write has to name, whether it is in the trash, and the folder it is in.
type itemHead struct {
	Revision int
	State    int
	FolderID string
}

func (s *Service) itemHead(ctx context.Context, shareID, itemID string) (itemHead, error) {
	var r struct{ Item itemHead }
	if err := s.C.Decode(ctx, proton.Request{Method: "GET", Path: fmt.Sprintf("/pass/v1/share/%s/item/%s", shareID, itemID)}, &r); err != nil {
		return itemHead{}, err
	}
	s.place(shareID, itemID, r.Item.FolderID)
	return r.Item, nil
}

func (s *Service) fetchItems(ctx context.Context, shareID string, sk *shareKeys, withTrashed bool) ([]FullItem, error) {
	// Proton pages this by the token the previous answer ended with.
	var since string
	return proton.All(ctx, func(ctx context.Context, _ int) ([]FullItem, bool, error) {
		qv := proton.Query()
		if since != "" {
			qv.Set("Since", since)
		}
		var r struct {
			Items struct {
				RevisionsData []json.RawMessage
				LastToken     string
			}
		}
		if err := s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/pass/v1/share/" + shareID + "/item", Query: qv}, &r); err != nil {
			return nil, false, err
		}
		out := make([]FullItem, 0, len(r.Items.RevisionsData))
		for _, raw := range r.Items.RevisionsData {
			var enc struct {
				ItemID           string
				Revision         int
				State            int
				Flags            int
				Content, ItemKey string
				KeyRotation      int
				FolderID         string
				CreateTime       int64
				ModifyTime       int64
				LastUseTime      int64
				AliasEmail       string
				ShareCount       int
			}
			if err := json.Unmarshal(raw, &enc); err != nil {
				skip.Record(ctx, skip.KindItem, "", skip.Malformed, err)
				continue
			}
			if enc.State != activeState && !withTrashed {
				continue
			}
			s.place(shareID, enc.ItemID, enc.FolderID)
			wrap, folder, err := s.wrapping(ctx, shareID, sk, enc.FolderID, enc.KeyRotation)
			switch {
			case errors.Is(err, errFolderShut):
				// Recorded and not counted: the folder that would not open is, and
				// the warning says that nothing inside it is listed.
				slog.DebugContext(ctx, "pass: an item inside a folder that could not be opened",
					"item", enc.ItemID, "parent", enc.FolderID)
				continue
			case err != nil:
				skip.Record(ctx, skip.KindItem, enc.ItemID, skipReason(err), err)
				continue
			}
			ikBytes, err := base64.StdEncoding.DecodeString(enc.ItemKey)
			if err != nil {
				skip.Record(ctx, skip.KindItem, enc.ItemID, skip.Malformed, err)
				continue
			}
			itemKey, err := aead.Decrypt(wrap, ikBytes, []byte(aead.TagItemKey))
			if err != nil {
				skip.Record(ctx, skip.KindItem, enc.ItemID, skip.Undecryptable, err)
				continue
			}
			cBytes, err := base64.StdEncoding.DecodeString(enc.Content)
			if err != nil {
				skip.Record(ctx, skip.KindItem, enc.ItemID, skip.Malformed, err)
				continue
			}
			plain, err := aead.Decrypt(itemKey, cBytes, []byte(aead.TagItemContent))
			if err != nil {
				skip.Record(ctx, skip.KindItem, enc.ItemID, skip.Undecryptable, err)
				continue
			}
			var it pb.Item
			if err := proto.Unmarshal(plain, &it); err != nil {
				skip.Record(ctx, skip.KindItem, enc.ItemID, skip.Malformed, err)
				continue
			}
			item := itemFromProto(&it)

			item.addressed(shareID, enc.ItemID)
			item.inFolder(folder)
			item.Revision = enc.Revision
			item.State = enc.State
			item.CreateTime = enc.CreateTime
			item.ModifyTime = enc.ModifyTime
			item.LastUseTime = enc.LastUseTime
			item.Alias = enc.AliasEmail
			item.AliasStatus = aliasStatus(item.Type, enc.Flags)
			item.Shares = enc.ShareCount
			item.Excluded = enc.Flags&skipHealthCheck != 0
			item.breached = enc.Flags&emailBreached != 0
			item.hasAttachments = enc.Flags&hasFiles != 0
			out = append(out, *item)
		}
		since = r.Items.LastToken
		return out, r.Items.LastToken != "" && len(r.Items.RevisionsData) > 0, nil
	})
}

func itemFromProto(it *pb.Item) *FullItem {
	item := &FullItem{raw: it}
	item.Type = itemTypeName(it)
	if it.Metadata != nil {
		item.Name = it.Metadata.Name
		item.Note = it.Metadata.Note
	}
	if it.Content == nil || it.Content.Content == nil {
		return item
	}
	switch c := it.Content.Content.(type) {
	case *pb.Content_Login:
		item.Username = c.Login.ItemUsername
		item.Email = c.Login.ItemEmail
		item.Password = c.Login.Password
		item.TOTP = c.Login.TotpUri
		item.rules = passfile.LoginURLs(c.Login)
		for _, r := range item.rules {
			item.URLs = append(item.URLs, r.String())
		}
		for _, p := range c.Login.GetPasskeys() {
			item.Passkeys = append(item.Passkeys, passkeyFromProto(p))
		}
	case *pb.Content_CreditCard:
		item.Holder = c.CreditCard.CardholderName
		item.Number = c.CreditCard.Number
		item.Expiry = c.CreditCard.ExpirationDate
		item.CVV = c.CreditCard.VerificationNumber
		item.PIN = c.CreditCard.Pin
	case *pb.Content_Wifi:
		item.SSID = c.Wifi.Ssid
		item.Password = c.Wifi.Password
	case *pb.Content_SshKey:
		item.PrivateKey = c.SshKey.PrivateKey
		item.PublicKey = c.SshKey.PublicKey
	case *pb.Content_Identity:
		item.Identity = readIdentity(c.Identity)
	}
	for _, f := range it.ExtraFields {
		item.Fields = append(item.Fields, extraFieldToItem("", f))
	}
	for _, s := range sectionsOf(it.Content) {
		for _, f := range s.GetSectionFields() {
			item.Fields = append(item.Fields, extraFieldToItem(s.GetSectionName(), f))
		}
	}
	return item
}

func (it *Item) addressed(shareID, itemID string) {
	it.ShareID, it.ItemID = shareID, itemID
	it.ID = ref.Join(shareID, itemID)
}

// inFolder records the folder an item is in, which is nil for one at the top of
// its vault.
func (it *Item) inFolder(f *Folder) {
	if f == nil {
		return
	}
	it.FolderID, it.Folder = f.FolderID, f.Path
}

// keptPasskeys is the login's passkeys with the named ones gone.
//
// A key ID nothing matches cannot reach here: the command resolves every
// reference against the listing before it asks for the edit.
func keptPasskeys(have []*pb.Passkey, remove []string) []*pb.Passkey {
	out := make([]*pb.Passkey, 0, len(have))
	for _, p := range have {
		if !slices.Contains(remove, p.GetKeyId()) {
			out = append(out, p)
		}
	}
	return out
}

func itemTypeName(it *pb.Item) string {
	if it.Content == nil || it.Content.Content == nil {
		return "unknown"
	}
	switch it.Content.Content.(type) {
	case *pb.Content_Login:
		return "login"
	case *pb.Content_Note:
		return "note"
	case *pb.Content_Alias:
		return "alias"
	case *pb.Content_CreditCard:
		return "credit-card"
	case *pb.Content_Identity:
		return "identity"
	case *pb.Content_SshKey:
		return "ssh-key"
	case *pb.Content_Wifi:
		return "wifi"
	case *pb.Content_Custom:
		return "custom"
	}
	return "unknown"
}

// ── pinning ──

// ItemPin puts an item at the top of the list, and ItemUnpin takes it back down.
//
// Pinning carries no content, so nothing is encrypted or re-encrypted: it is the
// vault recording that one of its items is wanted often.
func (s *Service) ItemPin(ctx context.Context, shareID, itemID string, pinned bool) error {
	method := "POST"
	if !pinned {
		method = "DELETE"
	}
	return s.C.Decode(ctx, proton.Request{
		Method: method,
		Path:   fmt.Sprintf("/pass/v1/share/%s/item/%s/pin", shareID, itemID),
	}, nil)
}

// ── history ──

// Revision is one earlier state of an item.
//
// Pass keeps every edit, so a password changed by mistake is recoverable by
// reading what it was. The content is decrypted the same way the current item is,
// because a revision is the item as it stood.
type Revision struct {
	Revision   int   `json:"revision"`
	CreateTime int64 `json:"create_time,omitempty"`
	ModifyTime int64 `json:"modify_time,omitempty"`
	// Item is what the revision was, without what it kept: reading one of those
	// back is `revisions get`, one revision at a time.
	Item *Item `json:"item"`
}

// ItemHistory reads what an item used to be, newest first.
func (s *Service) ItemHistory(ctx context.Context, shareID, itemID string) ([]Revision, error) {
	full, err := s.itemHistory(ctx, shareID, itemID)
	if err != nil {
		return nil, err
	}
	out := make([]Revision, 0, len(full))
	for _, rev := range full {
		row := Revision{Revision: rev.Revision, CreateTime: rev.CreateTime, ModifyTime: rev.ModifyTime}
		if rev.Item != nil {
			row.Item = &rev.Item.Item
		}
		out = append(out, row)
	}
	return out, nil
}

// RevisionGet reads one earlier state whole.
//
// It is the command for reading a password an item used to have, so it decrypts
// that revision and nothing else: the history beside it stays a list of what
// changed and when.
func (s *Service) RevisionGet(ctx context.Context, shareID, itemID string, revision int) (*FullItem, error) {
	history, err := s.itemHistory(ctx, shareID, itemID)
	if err != nil {
		return nil, err
	}
	for _, rev := range history {
		if rev.Revision != revision {
			continue
		}
		if rev.Item == nil {
			return nil, fmt.Errorf("revision %d was written under a key this account no longer holds", revision)
		}
		return rev.Item, nil
	}
	return nil, &errs.NotFound{Kind: "revision", Ref: strconv.Itoa(revision)}
}

// RevisionRestore makes an earlier version of an item the current one.
//
// It is written as a new revision rather than by discarding the ones since, so
// the history keeps everything, this restore included. The item's files are left
// as they are: Proton numbers a file being attached as a revision of its own and
// lists none of them here, so there is no version of an item that a person could
// have read the files of before asking for it back.
func (s *Service) RevisionRestore(ctx context.Context, shareID, itemID string, revision int) error {
	history, err := s.itemHistory(ctx, shareID, itemID)
	if err != nil {
		return err
	}
	var wanted *fullRevision
	for i, rev := range history {
		if rev.Revision == revision {
			wanted = &history[i]
			break
		}
	}
	if wanted == nil {
		return &errs.NotFound{Kind: "revision", Ref: strconv.Itoa(revision)}
	}
	if wanted.Item == nil || wanted.Item.raw == nil {
		return fmt.Errorf("revision %d was written under a key this account no longer holds", revision)
	}

	sk, err := s.decryptShareKeys(ctx, shareID)
	if err != nil {
		return err
	}
	key, rotation, err := s.latestItemKey(ctx, sk, shareID, itemID)
	if err != nil {
		return err
	}
	pbBytes, err := proto.Marshal(wanted.Item.raw)
	if err != nil {
		return err
	}
	ct, err := aead.Encrypt(key, pbBytes, []byte(aead.TagItemContent))
	if err != nil {
		return err
	}
	// The revision to write against is the item's own, which runs ahead of the
	// newest one this history lists whenever a file has been attached since.
	current, err := s.itemHead(ctx, shareID, itemID)
	if err != nil {
		return err
	}
	return s.C.Decode(ctx, proton.Request{
		Method: "PUT", Path: fmt.Sprintf("/pass/v1/share/%s/item/%s", shareID, itemID),
		Body: map[string]any{
			"Content":              base64.StdEncoding.EncodeToString(ct),
			"ContentFormatVersion": contentFormatVersion,
			"KeyRotation":          rotation,
			"LastRevision":         current.Revision,
		},
	}, nil)
}

// fullRevision is one earlier state with its content still in it.
type fullRevision struct {
	Revision   int
	CreateTime int64
	ModifyTime int64
	Item       *FullItem
}

// revisionsPageSize is how many earlier states one request asks for.
const revisionsPageSize = 50

func (s *Service) itemHistory(ctx context.Context, shareID, itemID string) ([]fullRevision, error) {
	sk, err := s.decryptShareKeys(ctx, shareID)
	if err != nil {
		return nil, err
	}
	// Proton pages this by the token the previous answer ended with, so an item
	// edited more often than a page holds still has its whole history read.
	var since string
	out, err := proton.All(ctx, func(ctx context.Context, _ int) ([]fullRevision, bool, error) {
		var r struct {
			Revisions struct {
				RevisionsData []struct {
					ItemID           string
					Revision         int
					State            int
					Flags            int
					Content, ItemKey string
					KeyRotation      int
					FolderID         string
					CreateTime       int64
					ModifyTime       int64
					AliasEmail       string
				}
				LastToken string
			}
		}
		q := proton.Query("PageSize", fmt.Sprintf("%d", revisionsPageSize))
		if since != "" {
			q.Set("Since", since)
		}
		if err := s.C.Decode(ctx, proton.Request{
			Method: "GET",
			Path:   fmt.Sprintf("/pass/v1/share/%s/item/%s/revision", shareID, itemID),
			Query:  q,
		}, &r); err != nil {
			return nil, false, err
		}
		page := make([]fullRevision, 0, len(r.Revisions.RevisionsData))
		for _, rev := range r.Revisions.RevisionsData {
			wrap, _, err := s.wrapping(ctx, shareID, sk, rev.FolderID, rev.KeyRotation)
			if err != nil {
				skip.Record(ctx, skip.KindItem, itemID, skipReason(err), err)
				continue
			}
			item, err := decodeItem(wrap, rev.Content, rev.ItemKey)
			if err != nil {
				// A revision written under a key this account no longer holds is
				// still part of the history, so it is reported by its number rather
				// than dropped.
				page = append(page, fullRevision{
					Revision: rev.Revision, CreateTime: rev.CreateTime,
					ModifyTime: rev.ModifyTime,
				})
				continue
			}
			item.addressed(shareID, rev.ItemID)
			item.Revision, item.State = rev.Revision, rev.State
			item.CreateTime, item.ModifyTime = rev.CreateTime, rev.ModifyTime
			item.Alias = rev.AliasEmail
			item.AliasStatus = aliasStatus(item.Type, rev.Flags)
			page = append(page, fullRevision{
				Revision: rev.Revision, CreateTime: rev.CreateTime,
				ModifyTime: rev.ModifyTime, Item: item,
			})
		}
		since = r.Revisions.LastToken
		return page, r.Revisions.LastToken != "" && len(r.Revisions.RevisionsData) > 0, nil
	})
	if err != nil {
		return nil, err
	}
	// Newest first, which is the order somebody looking for "what did it used to
	// be" reads in. Sorted rather than reversed, so the answer does not depend on
	// which way round Proton happened to send the page.
	slices.SortFunc(out, func(a, b fullRevision) int { return b.Revision - a.Revision })
	return out, nil
}

// decodeItem unwraps one item's content with the key its own key is sealed
// under. The current item and every revision of it are stored the same way, so
// both read through here.
func decodeItem(wrap []byte, content, itemKey string) (*FullItem, error) {
	ikBytes, err := base64.StdEncoding.DecodeString(itemKey)
	if err != nil {
		return nil, err
	}
	key, err := aead.Decrypt(wrap, ikBytes, []byte(aead.TagItemKey))
	if err != nil {
		return nil, err
	}
	cBytes, err := base64.StdEncoding.DecodeString(content)
	if err != nil {
		return nil, err
	}
	plain, err := aead.Decrypt(key, cBytes, []byte(aead.TagItemContent))
	if err != nil {
		return nil, err
	}
	var it pb.Item
	if err := proto.Unmarshal(plain, &it); err != nil {
		return nil, err
	}
	return itemFromProto(&it), nil
}
