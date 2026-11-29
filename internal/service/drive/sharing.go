package drive

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	srp "github.com/ProtonMail/go-srp"
	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/roman-16/proton-cli/internal/account/keys"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/fetch"
	"github.com/roman-16/proton-cli/internal/proton"
	"github.com/roman-16/proton-cli/internal/skip"
)

const (
	permView  = 4 // SHARE_URL_PERMISSIONS.VIEWER (READ)
	permEdit  = 6 // EDITOR (READ|WRITE)
	permWrite = 2 // the bit that tells the two apart, in a link's grant and in a membership alike

	flagGeneratedPassword          = 2 // GeneratedPasswordIncluded
	flagCustomAndGeneratedPassword = 3 // CustomPassword | GeneratedPasswordIncluded
	flagCustomPasswordBit          = 1 // CustomPassword

	generatedPasswordLen = 12
	passwordCharset      = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
)

type ItemInfo struct {
	Name         string `json:"name"`
	Path         string `json:"path"`
	Location     string `json:"location"`
	Type         string `json:"type"`
	MIMEType     string `json:"mime_type,omitempty"`
	CreatedBy    string `json:"created_by,omitempty"`
	Signature    string `json:"signature"`
	Uploaded     int64  `json:"uploaded"`
	Modified     int64  `json:"modified,omitempty"`
	Size         int64  `json:"size_bytes"`
	OriginalSize int64  `json:"original_size_bytes,omitempty"`
	SHA1         string `json:"sha1,omitempty"`
	Shared       bool   `json:"shared"`
	// URL is the public link the item was reached through, LinkAccess what that
	// link permits, and LinkPassword the password its owner set on it. All three
	// are empty for an item that was not reached through a link.
	URL          string `json:"url,omitempty"`
	LinkAccess   string `json:"link_access,omitempty"`
	LinkPassword string `json:"link_password,omitempty"`
	LinkID       string `json:"id"`
	ShareID      string `json:"share_id"`
	VolumeID     string `json:"volume_id"`
}

type ShareLink struct {
	ShareURLID     string `json:"share_url_id"`
	ShareID        string `json:"share_id"`
	Token          string `json:"token"`
	URL            string `json:"url"`
	CanEdit        bool   `json:"can_edit"`
	CustomPassword string `json:"custom_password,omitempty"`
	CreateTime     int64  `json:"create_time"`
	ExpireTime     *int64 `json:"expire_time,omitempty"`
	NumAccesses    int    `json:"num_accesses"`
}

type ShareStatus struct {
	// Ref is what the person called the thing: the path of a file or folder, the
	// name or ID of an album or a photo.
	Ref      string          `json:"ref"`
	Type     string          `json:"type"`
	Links    []ShareLink     `json:"public_links"`
	Members  []Member        `json:"members"`
	Invitees []PendingInvite `json:"pending_invitations"`
}

// Target is what a share is put on: the node, what the person called it, and
// the commands that act on its kind.
//
// A file is named by a path and a photo or an album by the reference its listing
// showed, and each has its own commands - so a refusal points at the ones the
// person is already using rather than at the ones for files.
type Target struct {
	// Node is the resolved link: its keys, the shares on it, and the tree it was
	// resolved in.
	Node *Resolved
	// Ref is what the person typed for it.
	Ref string
	// Sharing is the command family that shares this kind with named people.
	Sharing string
	// Linking is the command that makes a public link for this kind, and is empty
	// for an album, because Proton offers no public link for one.
	Linking string
}

// LinkOptions Set* fields record which options the caller explicitly provided,
// so an existing link is only modified on demand.
type LinkOptions struct {
	CanEdit        bool
	SetEdit        bool
	ExpireSeconds  int
	SetExpiry      bool
	CustomPassword string
	SetPassword    bool
}

func (o LinkOptions) modifies() bool { return o.SetEdit || o.SetExpiry || o.SetPassword }

// Access is what a share or a link permits, in the two words every screen, every
// response and --access itself says it in.
func Access(canEdit bool) string {
	if canEdit {
		return "editor"
	}
	return "viewer"
}

type shareURLResp struct {
	ShareURLID     string
	ShareID        string
	Token          string
	PublicUrl      string
	Password       string
	Permissions    int
	Flags          int
	CreateTime     int64
	ExpirationTime *int64
	NumAccesses    int
}

func (u shareURLResp) toShareLink(generated string) ShareLink {
	url := u.PublicUrl
	if generated != "" {
		url = u.PublicUrl + "#" + generated
	}
	return ShareLink{
		ShareURLID:  u.ShareURLID,
		ShareID:     u.ShareID,
		Token:       u.Token,
		URL:         url,
		CanEdit:     u.Permissions&permWrite != 0,
		CreateTime:  u.CreateTime,
		ExpireTime:  u.ExpirationTime,
		NumAccesses: u.NumAccesses,
	}
}

func (s *Service) Info(ctx context.Context, dc *Context, path string) (*ItemInfo, error) {
	res, err := s.ResolvePath(ctx, dc, path)
	if err != nil {
		return nil, err
	}
	link := res.Link
	name := res.Name
	if name == "" {
		name = "/"
	}
	typeLabel := "file"
	if link.Type == 1 {
		typeLabel = "folder"
	}
	modified := link.RealModifyTime
	if modified == 0 {
		modified = link.ModifyTime
	}
	info := &ItemInfo{
		Name:         name,
		Location:     dirOf(res.Path),
		Path:         res.Path,
		Type:         typeLabel,
		CreatedBy:    link.SignatureEmail,
		Uploaded:     link.CreateTime,
		Modified:     modified,
		Size:         link.Size,
		Shared:       dc.Public() || len(link.ShareUrls) > 0,
		URL:          dc.URL,
		LinkPassword: dc.LinkPassword,
		LinkAccess:   linkAccess(dc),
		LinkID:       res.LinkID,
		ShareID:      res.dc.ShareID,
		VolumeID:     dc.VolumeID,
	}
	if link.Type != 1 {
		info.MIMEType = link.MIMEType
		if x, err := decryptXAttr(link.XAttr, res.NodeKR); err == nil {
			info.OriginalSize = x.Common.Size
			info.SHA1 = x.Common.Digests.SHA1
		}
	}
	info.Signature = s.verifyCreator(ctx, dc, res, link)
	return info, nil
}

// linkAccess is what the link an item was reached through permits, and nothing
// at all for an item that was not reached through one.
func linkAccess(dc *Context) string {
	if !dc.Public() {
		return ""
	}
	return Access(dc.CanEdit())
}

func (s *Service) verifyCreator(ctx context.Context, dc *Context, res *Resolved, link *Link) string {
	if link.SignatureEmail == "" {
		return "anonymous"
	}
	enc, err := pgp.NewPGPMessageFromArmored(link.NodePassphrase)
	if err != nil {
		return "unknown"
	}
	dec, err := pgphelper.Decrypt(res.ParentKR, nil, enc.Bytes(), pgp.Bytes)
	if err != nil {
		return "unknown"
	}
	verKR := dc.Addr.Read
	if link.SignatureEmail != dc.AddrEmail {
		kr, err := s.addressKeyRing(ctx, link.SignatureEmail)
		if err != nil {
			// Recorded and not counted: the verdict is on the screen beside the
			// address whose key could not be read - which, behind a public link
			// opened without an account, is every address there is.
			slog.DebugContext(ctx, "drive: the key of who wrote an item could not be read",
				"share", dc.handle(), "signer", link.SignatureEmail, "error", err)
			return string(pgphelper.Unverified)
		}
		verKR = kr
	}
	// Verify against the text form: the passphrase is signed as text at
	// creation, so the binary form would spuriously fail.
	return string(pgphelper.VerifyTextStatus(verKR, string(dec.Bytes()), link.NodePassphraseSignature))
}

func (s *Service) EnsureLink(ctx context.Context, t Target, opts LinkOptions) (*ShareLink, error) {
	res := t.Node
	dc := res.dc
	linkShareID, sk, err := s.shareForLink(ctx, res)
	if err != nil {
		return nil, err
	}
	raws, err := s.fetchShareURLs(ctx, linkShareID)
	if err != nil {
		return nil, err
	}
	if len(raws) > 0 {
		u := raws[0]
		generated, custom := s.decryptURLPassword(dc, u)
		if !opts.modifies() {
			link := u.toShareLink(generated)
			link.CustomPassword = custom
			return &link, nil
		}
		return s.updateShareURL(ctx, dc, linkShareID, u, sk, generated, opts)
	}
	return s.createShareURL(ctx, dc, linkShareID, sk, opts)
}

func (s *Service) createShareURL(ctx context.Context, dc *Context, linkShareID string, sk *pgp.SessionKey, opts LinkOptions) (*ShareLink, error) {
	generated, err := randomPassword(generatedPasswordLen)
	if err != nil {
		return nil, err
	}
	full, flags, custom := composePassword(generated, opts)
	pw, err := s.buildPasswordFields(ctx, dc, sk, full)
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"Flags":                    flags,
		"Permissions":              permFor(opts.CanEdit),
		"MaxAccesses":              0,
		"CreatorEmail":             dc.AddrEmail,
		"SharePassphraseKeyPacket": pw.SharePassphraseKeyPacket,
		"SharePasswordSalt":        pw.SharePasswordSalt,
		"Password":                 pw.Password,
		"SRPModulusID":             pw.SRPModulusID,
		"SRPVerifier":              pw.SRPVerifier,
		"UrlPasswordSalt":          pw.UrlPasswordSalt,
		"ExpirationDuration":       expirationDuration(opts),
	}
	var r struct{ ShareURL shareURLResp }
	if err := s.C.Decode(ctx, proton.Request{Method: "POST", Path: "/drive/shares/" + linkShareID + "/urls", Body: body}, &r); err != nil {
		return nil, err
	}
	link := r.ShareURL.toShareLink(generated)
	link.CustomPassword = custom
	return &link, nil
}

func (s *Service) updateShareURL(ctx context.Context, dc *Context, linkShareID string, u shareURLResp, sk *pgp.SessionKey, generated string, opts LinkOptions) (*ShareLink, error) {
	body := map[string]any{}
	if opts.SetEdit {
		body["Permissions"] = permFor(opts.CanEdit)
	}
	if opts.SetExpiry {
		body["ExpirationDuration"] = expirationDuration(opts)
	}
	custom := ""
	if opts.SetPassword {
		newGenerated, err := randomPassword(generatedPasswordLen)
		if err != nil {
			return nil, err
		}
		var full string
		var flags int
		full, flags, custom = composePassword(newGenerated, opts)
		pw, err := s.buildPasswordFields(ctx, dc, sk, full)
		if err != nil {
			return nil, err
		}
		generated = newGenerated
		body["Flags"] = flags
		body["Password"] = pw.Password
		body["SharePassphraseKeyPacket"] = pw.SharePassphraseKeyPacket
		body["SharePasswordSalt"] = pw.SharePasswordSalt
		body["SRPModulusID"] = pw.SRPModulusID
		body["SRPVerifier"] = pw.SRPVerifier
		body["UrlPasswordSalt"] = pw.UrlPasswordSalt
	}
	var r struct{ ShareURL shareURLResp }
	if err := s.C.Decode(ctx, proton.Request{
		Method: "PUT", Path: fmt.Sprintf("/drive/shares/%s/urls/%s", linkShareID, u.ShareURLID), Body: body,
	}, &r); err != nil {
		return nil, err
	}
	if r.ShareURL.PublicUrl == "" {
		r.ShareURL = u
	}
	link := r.ShareURL.toShareLink(generated)
	link.CustomPassword = custom
	return &link, nil
}

func (s *Service) RemoveLinks(ctx context.Context, t Target) (int, error) {
	res := t.Node
	dc := res.dc
	link := res.Link
	removed := 0
	for _, sid := range link.ShareIDs {
		if sid == dc.ShareID {
			continue
		}
		raws, err := s.fetchShareURLs(ctx, sid)
		if err != nil {
			return removed, err
		}
		for _, u := range raws {
			if err := s.C.Decode(ctx, proton.Request{
				Method: "DELETE", Path: fmt.Sprintf("/drive/shares/%s/urls/%s", u.ShareID, u.ShareURLID),
			}, nil); err != nil {
				return removed, fmt.Errorf("delete %s: %w", u.ShareURLID, err)
			}
			removed++
		}
	}
	return removed, nil
}

func (s *Service) CountLinks(ctx context.Context, t Target) (int, error) {
	res := t.Node
	dc := res.dc
	link := res.Link
	n := 0
	for _, sid := range link.ShareIDs {
		if sid == dc.ShareID {
			continue
		}
		raws, err := s.fetchShareURLs(ctx, sid)
		if err != nil {
			return n, err
		}
		n += len(raws)
	}
	return n, nil
}

func (s *Service) ShareStatusOf(ctx context.Context, t Target) (*ShareStatus, error) {
	res := t.Node
	dc := res.dc
	link := res.Link
	st := &ShareStatus{Ref: t.Ref, Type: linkType(link.Type)}
	for _, sid := range link.ShareIDs {
		if sid == dc.ShareID {
			continue
		}
		// A share that will not answer is recorded whole rather than in pieces:
		// what went missing is everybody and every link on it, and a screen that
		// showed the half that answered without saying so would be a wrong answer
		// about who can reach this file.
		raws, err := s.fetchShareURLs(ctx, sid)
		if err != nil {
			skip.Record(ctx, skip.KindShare, sid, skip.Unreadable, err)
			continue
		}
		members, invites, err := s.whoHolds(ctx, sid)
		if err != nil {
			skip.Record(ctx, skip.KindShare, sid, skip.Unreadable, err)
			continue
		}
		for _, u := range raws {
			gen, custom := s.decryptURLPassword(dc, u)
			link := u.toShareLink(gen)
			link.CustomPassword = custom
			st.Links = append(st.Links, link)
		}
		st.Members = append(st.Members, members...)
		st.Invitees = append(st.Invitees, invites...)
	}
	return st, nil
}

func (s *Service) shareForLink(ctx context.Context, res *Resolved) (string, *pgp.SessionKey, error) {
	dc := res.dc
	link := res.Link
	for _, sid := range link.ShareIDs {
		if sid == dc.ShareID {
			continue
		}
		sk, err := s.shareSessionKey(ctx, dc, sid, res)
		if err != nil {
			return "", nil, err
		}
		return sid, sk, nil
	}
	return s.createShare(ctx, dc, res, link)
}

func (s *Service) createShare(ctx context.Context, dc *Context, res *Resolved, link *Link) (string, *pgp.SessionKey, error) {
	shareKey, sharePass, sharePassSig, sharePriv, shareSessionKey, err := genShareKeys(res.NodeKR, dc.Addr.Write)
	if err != nil {
		return "", nil, err
	}
	shareKR, err := pgp.NewKeyRing(sharePriv)
	if err != nil {
		return "", nil, err
	}
	passphraseKP, err := reEncryptSessionKeyTo(link.NodePassphrase, res.ParentKR, shareKR)
	if err != nil {
		return "", nil, fmt.Errorf("re-encrypt passphrase: %w", err)
	}
	nameKP, err := reEncryptSessionKeyTo(link.Name, res.ParentKR, shareKR)
	if err != nil {
		return "", nil, fmt.Errorf("re-encrypt name: %w", err)
	}
	var r struct{ Share struct{ ID string } }
	if err := s.C.Decode(ctx, proton.Request{
		Method: "POST", Path: "/drive/volumes/" + dc.VolumeID + "/shares",
		Body: map[string]any{
			"AddressID":                dc.AddrID,
			"RootLinkID":               res.LinkID,
			"ShareKey":                 shareKey,
			"SharePassphrase":          sharePass,
			"SharePassphraseSignature": sharePassSig,
			"PassphraseKeyPacket":      passphraseKP,
			"NameKeyPacket":            nameKP,
		},
	}, &r); err != nil {
		return "", nil, err
	}
	return r.Share.ID, shareSessionKey, nil
}

func (s *Service) shareSessionKey(ctx context.Context, dc *Context, shareID string, res *Resolved) (*pgp.SessionKey, error) {
	var sh struct{ Passphrase string }
	if err := s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/drive/shares/" + shareID}, &sh); err != nil {
		return nil, err
	}
	enc, err := pgp.NewPGPMessageFromArmored(sh.Passphrase)
	if err != nil {
		return nil, err
	}
	kp := enc.BinaryKeyPacket()
	// Modern shares wrap the passphrase to the link node key; legacy shares to
	// the address key.
	if sk, err := pgphelper.DecryptSessionKey(res.NodeKR, kp); err == nil {
		return sk, nil
	}
	return pgphelper.DecryptSessionKey(dc.Addr.Read, kp)
}

func (s *Service) fetchShareURLs(ctx context.Context, shareID string) ([]shareURLResp, error) {
	var r struct{ ShareURLs []shareURLResp }
	if err := s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/drive/shares/" + shareID + "/urls"}, &r); err != nil {
		return nil, err
	}
	return r.ShareURLs, nil
}

func (s *Service) decryptURLPassword(dc *Context, u shareURLResp) (generated, custom string) {
	if u.Password == "" {
		return "", ""
	}
	msg, err := pgp.NewPGPMessageFromArmored(u.Password)
	if err != nil {
		return "", ""
	}
	dec, err := pgphelper.DecryptText(dc.Addr.Read, nil, msg.Bytes(), pgp.Bytes)
	if err != nil {
		return "", ""
	}
	full := dec.String()
	if u.Flags&flagGeneratedPassword != 0 && len(full) >= generatedPasswordLen {
		generated = full[:generatedPasswordLen]
		if u.Flags&flagCustomPasswordBit != 0 {
			custom = full[generatedPasswordLen:]
		}
		return generated, custom
	}
	return full, ""
}

type passwordFields struct {
	SharePassphraseKeyPacket string
	SharePasswordSalt        string
	Password                 string
	SRPModulusID             string
	SRPVerifier              string
	UrlPasswordSalt          string
}

func (s *Service) buildPasswordFields(ctx context.Context, dc *Context, sk *pgp.SessionKey, fullPassword string) (*passwordFields, error) {
	shareSalt := make([]byte, 16)
	if _, err := rand.Read(shareSalt); err != nil {
		return nil, err
	}
	hashed, err := srp.MailboxPassword([]byte(fullPassword), shareSalt)
	if err != nil {
		return nil, err
	}
	// Proton's key password is the last 31 bytes of the bcrypt hash, not the
	// whole thing.
	kp, err := pgphelper.EncryptSessionKeyWithPassword(hashed[len(hashed)-31:], sk)
	if err != nil {
		return nil, err
	}
	encPass, err := pgphelper.EncryptBinary(dc.Addr.Write, nil, []byte(fullPassword))
	if err != nil {
		return nil, err
	}
	armPass, err := encPass.Armor()
	if err != nil {
		return nil, err
	}
	modulus, err := proton.FetchModulus(ctx, s.C)
	if err != nil {
		return nil, err
	}
	v, err := modulus.Verifier([]byte(fullPassword))
	if err != nil {
		return nil, err
	}
	return &passwordFields{
		SharePassphraseKeyPacket: base64.StdEncoding.EncodeToString(kp),
		SharePasswordSalt:        base64.StdEncoding.EncodeToString(shareSalt),
		Password:                 armPass,
		SRPModulusID:             v.ModulusID,
		SRPVerifier:              v.Value,
		UrlPasswordSalt:          v.Salt,
	}, nil
}

func composePassword(generated string, opts LinkOptions) (full string, flags int, custom string) {
	if opts.SetPassword && opts.CustomPassword != "" {
		return generated + opts.CustomPassword, flagCustomAndGeneratedPassword, opts.CustomPassword
	}
	return generated, flagGeneratedPassword, ""
}

func permFor(canEdit bool) int {
	if canEdit {
		return permEdit
	}
	return permView
}

func expirationDuration(opts LinkOptions) any {
	if opts.SetExpiry && opts.ExpireSeconds > 0 {
		return opts.ExpireSeconds
	}
	return nil
}

func randomPassword(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, n)
	for i := range b {
		out[i] = passwordCharset[int(b[i])%len(passwordCharset)]
	}
	return string(out), nil
}

// ── what other people have shared with you ──

// Share types, as Proton numbers them. A share is how Drive grants access to a
// subtree, so the one you own and the one somebody granted you differ only in
// who created it.
const (
	shareTypeMain     = 1
	shareTypeStandard = 2
	shareTypeDevice   = 3
	shareTypePhotos   = 4
)

// SharedItem is a file or folder somebody else shared with you.
//
// It has no path, because it does not live in your tree: it is the root of a
// share of theirs that you were granted. So it is addressed by ID, the way
// trashed items and photos are.
type SharedItem struct {
	ShareID  string `json:"share_id,omitempty"`
	LinkID   string `json:"link_id"`
	VolumeID string `json:"volume_id,omitempty"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Size     int64  `json:"size,omitempty"`
	// SharedBy is the address that granted the access, and is empty for a public
	// link: a link says nothing about who sent it.
	SharedBy string `json:"shared_by,omitempty"`
	// Role is what the grant lets you do with it: a viewer lists and downloads, an
	// editor uploads as well. It is empty for something of your own.
	Role string `json:"role,omitempty"`
	// Token names the public link this is, and URL is that link. Both are empty
	// for an item somebody shared with you directly.
	Token string `json:"token,omitempty"`
	URL   string `json:"url,omitempty"`
	// LinkPassword is the password the link's owner set on it. It is kept out of
	// every listing: what a listing is for is finding the thing, and `items get`
	// is where one item is looked at in full.
	LinkPassword string `json:"-"`
	Created      int64  `json:"create_time,omitempty"`
}

// IsLink reports whether this is a public link somebody sent you rather than a
// share you are a member of. The two are removed differently and what each one
// permits is its own, so nothing may assume.
func (i SharedItem) IsLink() bool { return i.Token != "" }

// MarshalJSON writes the item with its reference as its id.
func (i SharedItem) MarshalJSON() ([]byte, error) {
	type plain SharedItem
	return json.Marshal(struct {
		ID string `json:"id"`
		plain
	}{i.Ref(), plain(i)})
}

// Ref is what addresses the item on a command line. A link is named by its
// token, which is the only name Proton has for it and the one every request
// about it carries; everything else by the ID of the item shared.
func (i SharedItem) Ref() string {
	if i.IsLink() {
		return i.Token
	}
	return i.LinkID
}

// SharedWithMe lists what other people have granted you.
//
// Two things arrive that way and both belong in the one answer: a share you were
// invited into and accepted, and a public link you saved. They are addressed
// alike, by `--shared REF`, and differ in what may be done with them - which
// each item says of itself, in the role it carries.
//
// A share is somebody else's when its creator is not one of your own addresses.
// The main share, the photos share and the desktop client's device shares are
// yours by definition and are left out.
//
// An album somebody shared is answered for on an endpoint of its own as well,
// so both are read and matched up by share: an album in both is one album.
func (s *Service) SharedWithMe(ctx context.Context) ([]SharedItem, error) {
	var shares []rawShare
	var mine map[string]bool
	var saved []SharedItem
	var albums []sharedAlbum
	if err := fetch.Together(ctx,
		func(ctx context.Context) error {
			var err error
			shares, mine, err = s.listShares(ctx)
			return err
		},
		func(ctx context.Context) error {
			var err error
			saved, err = s.savedLinks(ctx)
			return err
		},
		func(ctx context.Context) error {
			// Albums are the one half of this answer that can go missing on its
			// own, so it is recorded as short rather than failing the listing that
			// holds everything else somebody shared.
			var err error
			if albums, err = s.albumsSharedWithMe(ctx); err != nil {
				skip.Record(ctx, skip.KindAlbum, "shared with me", skip.Unreadable, err)
				albums = nil
			}
			return nil
		},
	); err != nil {
		return nil, err
	}
	out := saved
	seen := make(map[string]bool, len(shares))
	for _, sh := range shares {
		if sh.Locked || sh.Type != shareTypeStandard || mine[strings.ToLower(sh.Creator)] {
			continue
		}
		seen[sh.ShareID] = true
		out = append(out, s.shared(ctx, sh))
	}
	for _, a := range albums {
		if a.Locked || a.ShareID == "" || seen[a.ShareID] {
			continue
		}
		out = append(out, s.shared(ctx, rawShare{ShareID: a.ShareID, LinkID: a.LinkID, VolumeID: a.VolumeID}))
	}
	return out, nil
}

// shared is one thing somebody granted you, as a listing shows it.
//
// A share whose key will not open is reported by its identity rather than
// dropped: knowing it is there is what lets somebody act on it.
func (s *Service) shared(ctx context.Context, sh rawShare) SharedItem {
	item, err := s.describeShare(ctx, sh)
	if err != nil {
		slog.DebugContext(ctx, "drive: could not read a share", "share", sh.ShareID, "error", err)
		return SharedItem{
			ShareID: sh.ShareID, LinkID: sh.LinkID, VolumeID: sh.VolumeID,
			SharedBy: sh.Creator, Created: sh.CreateTime,
		}
	}
	return *item
}

// SharedByMe lists the items you have handed to named people.
//
// `share get PATH` answers the question for one item; this answers the one a
// person actually has, which is "who did I let in". A public link is the other
// mechanism and has a collection of its own, so it is not counted here: a row
// meaning "somebody holds this" and a row meaning "a URL opens this" call for
// different next steps.
func (s *Service) SharedByMe(ctx context.Context) ([]SharedItem, error) {
	out, _, err := s.mine(ctx)
	return out, err
}

// PublicLink is one link the account has made, beside the item it opens.
type PublicLink struct {
	// ID is the item the link opens, which is what `links get` and `links revoke`
	// take: Drive keeps one link on an item at a time.
	ID string `json:"id"`
	ShareLink
	Name string `json:"name"`
	Type string `json:"type"`
}

// LinksMade lists every public link the account has open.
//
// Drive puts one link on an item at a time, so in practice this is a row per
// item - but the row is about the link, because that is what expires, what has a
// password and what has been opened a number of times.
func (s *Service) LinksMade(ctx context.Context) ([]PublicLink, error) {
	_, links, err := s.mine(ctx)
	return links, err
}

// mine walks the shares this account created once, and sorts what it finds into
// the two mechanisms: people who hold the thing, and links that open it.
//
// One walk, because the two listings ask Proton one question and differ only in
// which half of the answer they keep. A share that will not open is reported by
// its identity rather than dropped: leaving it out would understate what is
// shared, which is the one direction this question must not be wrong in.
func (s *Service) mine(ctx context.Context) ([]SharedItem, []PublicLink, error) {
	shares, mine, err := s.listShares(ctx)
	if err != nil {
		return nil, nil, err
	}
	var items []SharedItem
	var links []PublicLink
	for _, sh := range shares {
		if sh.Locked || sh.Type != shareTypeStandard || !mine[strings.ToLower(sh.Creator)] {
			continue
		}
		dc, err := s.unlockShare(ctx, sh.ShareID, sh.LinkID, sh.VolumeID)
		if err != nil || dc.rootLink == nil {
			slog.DebugContext(ctx, "drive: could not read a share of mine", "share", sh.ShareID, "error", err)
			items = append(items, SharedItem{
				ShareID: sh.ShareID, LinkID: sh.LinkID, VolumeID: sh.VolumeID,
				Created: sh.CreateTime,
			})
			continue
		}
		item := SharedItem{
			ShareID: sh.ShareID, LinkID: sh.LinkID, VolumeID: sh.VolumeID,
			Name: dc.RootName, Type: linkType(dc.rootLink.Type), Size: dc.rootLink.Size,
			Role: grantedRole(dc.Permissions), Created: sh.CreateTime,
		}
		raws, err := s.fetchShareURLs(ctx, sh.ShareID)
		if err != nil {
			skip.Record(ctx, skip.KindShare, sh.ShareID, skip.Unreadable, err)
			continue
		}
		for _, u := range raws {
			gen, custom := s.decryptURLPassword(dc, u)
			l := u.toShareLink(gen)
			l.CustomPassword = custom
			links = append(links, PublicLink{ID: sh.LinkID, ShareLink: l, Name: item.Name, Type: item.Type})
		}
		members, invites, err := s.whoHolds(ctx, sh.ShareID)
		if err != nil {
			skip.Record(ctx, skip.KindShare, sh.ShareID, skip.Unreadable, err)
			continue
		}
		if len(members) > 0 || len(invites) > 0 {
			items = append(items, item)
		}
	}
	return items, links, nil
}

type rawShare struct {
	ShareID    string
	LinkID     string
	VolumeID   string
	AddressID  string
	Creator    string
	Type       int
	State      int
	Locked     bool
	CreateTime int64
}

// fetchShares reads every share the account can see, the locked ones included.
func (s *Service) fetchShares(ctx context.Context) ([]rawShare, error) {
	var r struct{ Shares []rawShare }
	q := url.Values{}
	q.Set("ShowAll", "1")
	if err := s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/drive/shares", Query: q}, &r); err != nil {
		return nil, err
	}
	return r.Shares, nil
}

// listShares reads every share the account can see, and the addresses that
// decide which of them are its own. The two are asked for together: neither
// answer is needed to ask for the other.
func (s *Service) listShares(ctx context.Context) ([]rawShare, map[string]bool, error) {
	var shares []rawShare
	var u *keys.Unlocked
	if err := fetch.Together(ctx,
		func(ctx context.Context) error {
			var err error
			shares, err = s.fetchShares(ctx)
			return err
		},
		func(ctx context.Context) error {
			var err error
			u, err = s.keys(ctx)
			return err
		},
	); err != nil {
		return nil, nil, err
	}
	mine := make(map[string]bool, len(u.Addresses))
	for _, a := range u.Addresses {
		mine[strings.ToLower(a.Email)] = true
	}
	return shares, mine, nil
}

// describeShare opens a share and reads what it grants.
//
// Who made it and when come from the share itself rather than from the listing
// that named it, because not every share reaches this from a listing: an album
// somebody shared arrives with nothing but its identity.
func (s *Service) describeShare(ctx context.Context, sh rawShare) (*SharedItem, error) {
	dc, err := s.unlockShare(ctx, sh.ShareID, sh.LinkID, sh.VolumeID)
	if err != nil {
		return nil, err
	}
	root := dc.rootLink
	if root == nil {
		return nil, fmt.Errorf("share %s has no root", sh.ShareID)
	}
	return &SharedItem{
		ShareID: sh.ShareID, LinkID: sh.LinkID, VolumeID: sh.VolumeID,
		Name: dc.RootName, Type: linkType(root.Type), Size: root.Size,
		SharedBy: dc.Creator, Role: grantedRole(dc.Permissions), Created: dc.Created,
	}, nil
}

// OpenShared opens what somebody shared with you, so a path can start from it.
//
// The item is the top of the tree rather than something in it, which is why it
// is `/` there: a shared folder holds the paths below it, and a shared file is
// that path itself.
func (s *Service) OpenShared(ctx context.Context, item SharedItem) (*Context, error) {
	if item.IsLink() {
		_, urlPassword, err := ParseLink(item.URL)
		if err != nil {
			return nil, err
		}
		return s.openLink(ctx, item.Token, urlPassword, item.LinkPassword)
	}
	return s.unlockShare(ctx, item.ShareID, item.LinkID, item.VolumeID)
}

// ── public links you saved ──

// A saved link is a link somebody sent you, kept in the account so opening it
// again needs neither the URL nor the password.
//
// What is stored is the password, encrypted to your own address key and signed
// with it; Proton keeps the token beside it and serves the link's own share
// alongside, which is why a listing can name what each one points at without
// opening anything.

// savedLinks reads the links this account has saved.
func (s *Service) savedLinks(ctx context.Context) ([]SharedItem, error) {
	var r struct {
		Bookmarks []struct {
			EncryptedUrlPassword string
			CreateTime           int64
			Token                struct {
				Token             string
				LinkID            string
				LinkType          int
				Name              string
				Permissions       int
				Size              int64
				ShareKey          string
				SharePassphrase   string
				SharePasswordSalt string
			}
		}
	}
	var u *keys.Unlocked
	if err := fetch.Together(ctx,
		func(ctx context.Context) error {
			return s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/drive/v2/shared-bookmarks"}, &r)
		},
		func(ctx context.Context) error {
			var err error
			u, err = s.keys(ctx)
			return err
		},
	); err != nil {
		return nil, err
	}
	out := make([]SharedItem, 0, len(r.Bookmarks))
	for _, b := range r.Bookmarks {
		item := SharedItem{
			Token: b.Token.Token, LinkID: b.Token.LinkID,
			Type: linkType(b.Token.LinkType), Size: b.Token.Size,
			Role: grantedRole(b.Token.Permissions), Created: b.CreateTime,
		}
		password, err := decryptSavedPassword(u, b.EncryptedUrlPassword)
		if err != nil {
			// A link whose password will not open is listed by its token rather than
			// dropped, the way a share that will not open is: knowing it is saved is
			// what lets somebody remove it, and the empty name says as much.
			slog.DebugContext(ctx, "drive: a saved link's password could not be decrypted",
				"share", b.Token.Token, "error", err)
			out = append(out, item)
			continue
		}
		urlPassword, custom := splitLinkPassword(password)
		item.URL, item.LinkPassword = LinkURL(b.Token.Token, urlPassword), custom
		shareKR, _, err := unlockLinkShare(&proton.PublicLinkShare{
			ShareKey: b.Token.ShareKey, SharePassphrase: b.Token.SharePassphrase,
			SharePasswordSalt: b.Token.SharePasswordSalt,
		}, password)
		if err != nil {
			slog.DebugContext(ctx, "drive: a saved link's share key could not be opened",
				"share", b.Token.Token, "error", err)
			out = append(out, item)
			continue
		}
		if name, err := decryptName(b.Token.Name, shareKR); err == nil {
			item.Name = name
		} else {
			slog.DebugContext(ctx, "drive: a saved link's name could not be decrypted",
				"share", b.Token.Token, "error", err)
		}
		out = append(out, item)
	}
	return out, nil
}

// splitLinkPassword takes the two halves of a saved password apart: what the URL
// carried, and what the link's owner set after it.
func splitLinkPassword(password string) (urlPassword, custom string) {
	if len(password) <= generatedPasswordLen {
		return password, ""
	}
	return password[:generatedPasswordLen], password[generatedPasswordLen:]
}

// decryptSavedPassword opens a saved link's password with whichever of the
// account's addresses it was written to.
func decryptSavedPassword(u *keys.Unlocked, armored string) (string, error) {
	if armored == "" {
		return "", fmt.Errorf("the saved link carries no password")
	}
	msg, err := pgp.NewPGPMessageFromArmored(armored)
	if err != nil {
		return "", err
	}
	for _, addr := range u.Addresses {
		rings, ok := u.AddrRings(addr.ID)
		if !ok {
			continue
		}
		if dec, err := pgphelper.DecryptText(rings.Read, nil, msg.Bytes(), pgp.Bytes); err == nil {
			return dec.String(), nil
		}
	}
	return "", fmt.Errorf("no address key opens it")
}

// SaveLink keeps an open link, so it can be opened again by name alone.
func (s *Service) SaveLink(ctx context.Context, dc *Context) (string, error) {
	if !dc.Public() {
		return "", fmt.Errorf("only a public link can be saved")
	}
	_, urlPassword, err := ParseLink(dc.URL)
	if err != nil {
		return "", err
	}
	if urlPassword == "" {
		return "", errs.Problemf("This link is too old to be saved.").
			Hint("Open it with --link each time, or ask whoever sent it for a new link.")
	}
	addrID, keyID, addrKR, err := s.savingAddress(ctx)
	if err != nil {
		return "", err
	}
	sealed, err := sealLinkPassword(urlPassword+dc.LinkPassword, addrKR)
	if err != nil {
		return "", err
	}
	body := map[string]any{"BookmarkShareURL": map[string]any{
		"EncryptedUrlPassword": sealed,
		"AddressID":            addrID,
		"AddressKeyID":         keyID,
	}}
	if err := s.C.Decode(ctx, proton.Request{
		Method: "POST", Path: "/drive/v2/urls/" + dc.Token + "/bookmark", Body: body,
	}, nil); err != nil {
		return "", err
	}
	return dc.Token, nil
}

// ForgetLink takes a saved link out of the account. The link itself is not
// touched: it is its owner's, and it goes on working for everyone they sent it
// to.
func (s *Service) ForgetLink(ctx context.Context, item SharedItem) error {
	return s.C.Decode(ctx, proton.Request{
		Method: "DELETE", Path: "/drive/v2/urls/" + item.Token + "/bookmark",
	}, nil)
}

// LeaveShare gives up membership of something somebody shared with you.
//
// Only its owner can put it back, which is what makes this the one thing in this
// collection worth stopping for.
func (s *Service) LeaveShare(ctx context.Context, item SharedItem) error {
	var sh struct {
		Memberships []struct{ MemberID string }
	}
	if err := s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/drive/shares/" + item.ShareID}, &sh); err != nil {
		return err
	}
	if len(sh.Memberships) == 0 {
		return errs.Problemf("You are not a member of that share, so there is nothing to leave.")
	}
	return s.C.Decode(ctx, proton.Request{
		Method: "DELETE",
		Path:   fmt.Sprintf("/drive/v2/shares/%s/members/%s", item.ShareID, sh.Memberships[0].MemberID),
	}, nil)
}

// savingAddress is the address a saved link is written to: your own, and its
// primary key.
//
// Which address it is decides nothing afterwards - a saved link is read back by
// trying every address the account holds - so it is the account's main address
// rather than the one a share happens to hang from, and saving a link therefore
// needs no volume.
func (s *Service) savingAddress(ctx context.Context) (addrID, keyID string, kr *pgp.KeyRing, err error) {
	u, err := s.keys(ctx)
	if err != nil {
		return "", "", nil, err
	}
	rings, addr, err := u.PrimaryAddr()
	if err != nil {
		return "", "", nil, err
	}
	keyID, err = primaryKeyID(addr.Keys, addr.ID)
	if err != nil {
		return "", "", nil, err
	}
	return addr.ID, keyID, rings.Write, nil
}

// sealLinkPassword encrypts a link's password to your own address key and signs
// it with the same, which is what makes a saved link yours to read back.
func sealLinkPassword(password string, addrKR *pgp.KeyRing) (string, error) {
	enc, err := pgphelper.EncryptText(addrKR, addrKR, password)
	if err != nil {
		return "", err
	}
	return enc.Armor()
}
