// Package drive provides Proton Drive operations.
package drive

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/roman-16/proton-cli/internal/account/keys"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/fetch"
	"github.com/roman-16/proton-cli/internal/proton"
	"github.com/roman-16/proton-cli/internal/ref"
	"github.com/roman-16/proton-cli/internal/search"
)

type Client interface {
	proton.Doer
	PublicLinkInfo(ctx context.Context, token string) (*proton.PublicLinkInfo, error)
	PublicLinkAuth(ctx context.Context, token string, info *proton.PublicLinkInfo, password string) (*proton.PublicLinkShare, error)
}

type Service struct {
	C    Client
	keys keys.Get

	index        *search.Store
	installation func() string
}

func New(c Client, k keys.Get) *Service { return &Service{C: c, keys: k} }

type Context struct {
	ShareID      string
	Token        string
	URL          string
	LinkPassword string
	ShareKR      *pgp.KeyRing
	Addr         keys.Rings
	AddrID       string
	AddrEmail    string
	addrKeys     []keys.Key
	VolumeID     string
	RootLinkID   string
	Expand       func(string) (string, error)
	// Permissions is what the tree permits whoever opened it, as Proton numbers
	// them: what a link grants its readers, or what your membership in somebody
	// else's share grants you. A tree of your own is nobody's to grant and
	// carries none.
	Permissions int
	Anonymous   bool
	// Type is the kind of share the tree hangs from, as Proton numbers them.
	Type int
	// RootName is what the tree is called: a computer's name, or the name of the
	// item somebody shared. It is empty for the volumes Proton's own clients
	// label rather than name, and for a root whose name will not decrypt.
	RootName string
	Creator  string
	Created  int64

	rootLink *Link

	// sharePassphrase unlocks the share key, memberKeyPacket is what opens it
	// for a member of somebody else's share, and linkProof is the whole password
	// a link was opened with. A report of abuse hands them to Proton, which is
	// how it reads what is reported.
	sharePassphrase []byte
	memberKeyPacket string
	linkProof       string
}

// Public reports whether this tree is a public link.
//
// Proton serves a link's tree under the token that names it, in place of the
// share ID nobody outside the share has, so the two are reached through
// endpoints of their own - for writing as much as for reading.
func (dc *Context) Public() bool { return dc.Token != "" }

func (dc *Context) CanEdit() bool {
	return dc.Permissions == 0 || dc.Permissions&permWrite != 0
}

func (dc *Context) handle() string {
	if dc.Public() {
		return dc.Token
	}
	return dc.ShareID
}

func (dc *Context) RootKR() (*pgp.KeyRing, error) {
	kr, err := unlockNode(dc.rootLink, dc.ShareKR, dc.Addr.Read)
	if err != nil {
		return nil, fmt.Errorf("unlock the root of share %s: %w", dc.handle(), err)
	}
	return kr, nil
}

// Resolve opens the tree your own files are in: the account's active files
// volume, which is the one Proton's own clients work in.
//
// A volume a password reset locked is passed over, whatever position it holds
// in the list; its files are reached by restoring it. An account with no active
// files volume has nothing to open, and says so as NoVolume.
func (s *Service) Resolve(ctx context.Context) (*Context, error) {
	var r struct{ Volumes []volumeRecord }
	if _, err := s.keys.Alongside(ctx, func(ctx context.Context) error {
		return s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/drive/volumes"}, &r)
	}); err != nil {
		return nil, err
	}
	for _, v := range r.Volumes {
		if v.Type == volumeFiles && v.State == volumeActive {
			return s.unlockShare(ctx, v.shareID(), v.Share.LinkID, v.id())
		}
	}
	slog.DebugContext(ctx, "drive: no active files volume", "volumes", len(r.Volumes))
	return nil, &NoVolume{}
}

// ResolvePhotos opens the photo library, which Proton keeps on a share of its
// own, parallel to Resolve for the file tree.
func (s *Service) ResolvePhotos(ctx context.Context) (*Context, error) {
	shares, _, err := s.listShares(ctx)
	if err != nil {
		return nil, err
	}
	for _, sh := range shares {
		if sh.Type == shareTypePhotos && !sh.Locked {
			return s.unlockShare(ctx, sh.ShareID, sh.LinkID, sh.VolumeID)
		}
	}
	return nil, &errs.NotFound{Kind: "photos share"}
}

func (s *Service) unlockShare(ctx context.Context, shareID, rootLinkID, volumeID string) (*Context, error) {
	var sh struct {
		AddressID           string
		Key                 string
		Passphrase          string
		PassphraseSignature string
		Type                int
		Creator             string
		CreateTime          int64
		// Memberships is your own standing in the share, which Proton sends for a
		// share somebody shared with you and leaves empty for one of your own.
		Memberships []struct {
			Permissions int
			KeyPacket   string
		}
	}
	var rootLink *Link
	var u *keys.Unlocked
	if err := fetch.Together(ctx,
		func(ctx context.Context) error {
			return s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/drive/shares/" + shareID}, &sh)
		},
		func(ctx context.Context) error {
			var err error
			rootLink, err = s.getLink(ctx, shareID, rootLinkID)
			return err
		},
		func(ctx context.Context) error {
			var err error
			u, err = s.keys(ctx)
			return err
		},
	); err != nil {
		return nil, err
	}
	addrRings, ok := u.AddrRings(sh.AddressID)
	if !ok {
		return nil, fmt.Errorf("no key ring for address %s", sh.AddressID)
	}
	var addrEmail string
	var addrKeys []keys.Key
	for _, a := range u.Addresses {
		if a.ID == sh.AddressID {
			addrEmail, addrKeys = a.Email, a.Keys
			break
		}
	}
	enc, err := pgp.NewPGPMessageFromArmored(sh.Passphrase)
	if err != nil {
		return nil, err
	}
	dec, err := pgphelper.Decrypt(addrRings.Read, nil, enc.Bytes(), pgp.Bytes)
	if err != nil {
		return nil, u.Explain(fmt.Errorf("decrypt share passphrase: %w", err), "share", enc)
	}
	if v := pgphelper.VerifyTextStatus(addrRings.Read, string(dec.Bytes()), sh.PassphraseSignature); v != pgphelper.Verified {
		slog.Debug("drive: share passphrase signature not verified", "share", shareID, "result", string(v))
	}
	locked, err := pgp.NewKeyFromArmored(sh.Key)
	if err != nil {
		return nil, err
	}
	unlocked, err := locked.Unlock(dec.Bytes())
	if err != nil {
		return nil, fmt.Errorf("unlock share key: %w", err)
	}
	shareKR, err := pgp.NewKeyRing(unlocked)
	if err != nil {
		return nil, err
	}
	dc := &Context{
		ShareID: shareID, ShareKR: shareKR,
		Addr: addrRings, AddrID: sh.AddressID, AddrEmail: addrEmail, addrKeys: addrKeys,
		VolumeID: volumeID, RootLinkID: rootLinkID, rootLink: rootLink,
		Type: sh.Type, RootName: rootName(ctx, shareID, sh.Type, rootLink, shareKR),
		Creator: sh.Creator, Created: sh.CreateTime,
		sharePassphrase: dec.Bytes(),
	}
	if len(sh.Memberships) > 0 {
		dc.Permissions = sh.Memberships[0].Permissions
		dc.memberKeyPacket = sh.Memberships[0].KeyPacket
	}
	return dc, nil
}

type author struct {
	kr    *pgp.KeyRing
	email string
	id    string
}

// key is what a write is signed with.
//
// A write nobody is behind is signed with the key it hangs from - the parent's
// for a name or a passphrase, the file's own for its content - which is what
// Proton's own clients sign an anonymous upload with, and what leaves the
// signature checkable by everyone who can read the item at all.
func (a author) key(fallback *pgp.KeyRing) *pgp.KeyRing {
	if a.kr == nil {
		return fallback
	}
	return a.kr
}

func (a author) address() any {
	if a.id == "" {
		return nil
	}
	return a.id
}

func (a author) attribute(body map[string]any) {
	if a.email == "" {
		return
	}
	body["SignatureAddress"] = a.email
}

// author is who the run writes into this tree as.
//
// A share was opened through one of the account's addresses, and that is the one
// its writes are signed with. A link was opened through no address at all, so a
// signed-in caller writes as their primary address - the one Proton's own
// clients use there - and a caller with no account writes as nobody.
func (s *Service) author(ctx context.Context, dc *Context) (author, error) {
	if !dc.Public() {
		return author{kr: dc.Addr.Write, email: dc.AddrEmail, id: dc.AddrID}, nil
	}
	if dc.Anonymous {
		return author{}, nil
	}
	u, err := s.keys(ctx)
	if err != nil {
		return author{}, err
	}
	rings, addr, err := u.PrimaryAddr()
	if err != nil {
		return author{}, err
	}
	return author{kr: rings.Write, email: addr.Email, id: addr.ID}, nil
}

// rootName reads what a tree is called.
//
// A root has no parent whose key could hold its name, so the name is sealed to
// the share key instead. The main volume and the photo volume are labelled by
// every Proton client rather than named, so what is stored on their roots is not
// read. A name that will not open leaves the tree unnamed rather than failing:
// recorded and not counted, because nothing goes missing from an answer - the
// tree is still listed, still addressable by ID, and the gap is on the screen.
func rootName(ctx context.Context, shareID string, shareType int, root *Link, shareKR *pgp.KeyRing) string {
	if shareType == shareTypeMain || shareType == shareTypePhotos || root == nil {
		return ""
	}
	name, err := decryptName(root.Name, shareKR)
	if err != nil {
		slog.DebugContext(ctx, "drive: a tree's own name could not be decrypted",
			"share", shareID, "error", err)
		return ""
	}
	return name
}

type Link struct {
	LinkID       string
	ParentLinkID string
	Type         int // 1=folder, 2=file, 3=album
	Size         int64
	Name         string
	// Hash is the name's lookup hash under the parent folder's hash key, which a
	// rename hands back so Proton can tell which name it is replacing. A root has
	// no parent to be hashed under and carries none.
	Hash                    string
	EncName                 string
	MIMEType                string
	NodeKey                 string
	NodePassphrase          string
	NodePassphraseSignature string
	SignatureEmail          string
	CreateTime              int64
	ModifyTime              int64
	RealModifyTime          int64
	Trashed                 int64
	XAttr                   string
	ShareIDs                []string
	ShareUrls               []struct{ ShareURLID string }
	FolderProperties        *FolderProperties
	AlbumProperties         *AlbumProperties
	PhotoProperties         *struct {
		Albums []struct{ AlbumLinkID string }
		Tags   []int
	}
	FileProperties *FileProperties
}

// FolderProperties and AlbumProperties each carry the key the names of what is
// inside are hashed under. Proton names them apart, so they are named apart.
type (
	FolderProperties struct{ NodeHashKey string }
	AlbumProperties  struct{ NodeHashKey string }
)

type FileProperties struct {
	ContentKeyPacket string
	ActiveRevision   struct {
		ID    string
		Photo struct {
			ContentHash          string
			RelatedPhotosLinkIDs []string
		}
	}
}

type Resolved struct {
	dc       *Context
	Parent   *Resolved
	LinkID   string
	ParentKR *pgp.KeyRing
	NodeKR   *pgp.KeyRing
	Name     string
	Path     string
	IsFolder bool
	Link     *Link
}

func (r *Resolved) Describe(path string) string {
	if strings.Trim(path, "/") == "" && r.Name != "" {
		return r.Name
	}
	return path
}

func (r *Resolved) IsRoot() bool { return r.Link != nil && r.Link.ParentLinkID == "" }

// IsAlbum reports whether this is a photo album, which holds things the way a
// folder does and is shared the way anything else is - but has no public link,
// because Proton offers none for one.
func (r *Resolved) IsAlbum() bool { return r.Link != nil && r.Link.Type == protonAlbum }

func (s *Service) ResolvePath(ctx context.Context, dc *Context, path string) (*Resolved, error) {
	st, err := s.resolveTo(ctx, dc, path)
	if err != nil {
		return nil, err
	}
	if len(st.missing) == 0 {
		return st.at, nil
	}
	if id, ok, err := dc.linkID(path); err != nil || ok {
		if err != nil {
			return nil, err
		}
		return s.resolveID(ctx, dc, id, path)
	}
	if !st.at.IsFolder {
		return nil, errs.Naming(st.at.Name, errs.Problemf("%s is not a folder.", st.at.Name))
	}
	return nil, &errs.NotFound{Kind: "path", Ref: st.missing[0]}
}

func (s *Service) Located(ctx context.Context, dc *Context, dest string) (string, error) {
	id, ok, err := dc.linkID(dest)
	if err != nil || !ok {
		return dest, err
	}
	st, err := s.resolveTo(ctx, dc, dest)
	if err != nil {
		return "", err
	}
	if len(st.missing) == 0 {
		return dest, nil
	}
	res, err := s.resolveID(ctx, dc, id, dest)
	var missing *errs.NotFound
	if errors.As(err, &missing) {
		return dest, nil
	}
	if err != nil {
		return "", err
	}
	return res.Path, nil
}

func (dc *Context) linkID(path string) (string, bool, error) {
	id := strings.Trim(path, "/")
	if dc.Expand != nil {
		var err error
		if id, err = dc.Expand(id); err != nil {
			return "", false, err
		}
	}
	return id, ref.Full(id) && dc.Token == "", nil
}

func (s *Service) resolveID(ctx context.Context, dc *Context, id, typed string) (*Resolved, error) {
	res, err := s.ResolveRef(ctx, dc, id)
	if err == nil {
		if res.Link.Trashed != 0 {
			return nil, errs.Problemf("%s is in the trash.", typed).Hint("restore it with `drive trash restore`")
		}
		return res, nil
	}
	var missing *errs.NotFound
	if !proton.DoesNotExist(err) && !errors.As(err, &missing) {
		return nil, err
	}
	// Recorded and not counted: the refusal is on the screen, and this says
	// which of the ways an ID names nothing here it was.
	slog.DebugContext(ctx, "drive: an ID names nothing in this tree", "link", id, "error", err)
	return nil, &errs.NotFound{Kind: "item", Ref: typed}
}

func (s *Service) ResolveFile(ctx context.Context, dc *Context, path string) (*Resolved, error) {
	res, err := s.ResolvePath(ctx, dc, path)
	if err != nil {
		return nil, err
	}
	if res.IsFolder {
		return nil, errs.Problemf("%s is a folder, not a file.", res.Describe(path))
	}
	return res, nil
}

type stopped struct {
	at      *Resolved
	path    string
	missing []string
}

func (s *Service) resolveTo(ctx context.Context, dc *Context, path string) (*stopped, error) {
	rootKR, err := dc.RootKR()
	if err != nil {
		return nil, err
	}
	st := &stopped{
		at: &Resolved{
			dc: dc, LinkID: dc.RootLinkID, ParentKR: dc.ShareKR,
			NodeKR: rootKR, Name: dc.RootName, Path: "/", IsFolder: holds(dc.rootLink.Type),
			Link: dc.rootLink,
		},
		path: "/",
	}
	parts := components(path)
	for i, part := range parts {
		if !st.at.IsFolder {
			st.missing = parts[i:]
			return st, nil
		}
		child, err := s.childNamed(ctx, dc, st.at, part)
		if err != nil {
			return nil, err
		}
		if child == nil {
			st.missing = parts[i:]
			return st, nil
		}
		st.at, st.path = child, join(st.path, part)
	}
	return st, nil
}

func (s *Service) childNamed(ctx context.Context, dc *Context, parent *Resolved, name string) (*Resolved, error) {
	children, err := s.listRawChildren(ctx, dc, parent.Link)
	if err != nil {
		return nil, err
	}
	for _, child := range children {
		if decrypted, err := decryptName(child.Name, parent.NodeKR); err != nil || decrypted != name {
			continue
		}
		childKR, err := unlockNode(&child, parent.NodeKR, dc.Addr.Read)
		if err != nil {
			return nil, fmt.Errorf("unlock %s: %w", name, err)
		}
		return &Resolved{
			dc: dc, Parent: parent, LinkID: child.LinkID,
			ParentKR: parent.NodeKR, NodeKR: childKR, Name: name, Path: join(parent.Path, name),
			IsFolder: holds(child.Type), Link: &child,
		}, nil
	}
	return nil, nil
}

func (s *Service) ResolveRef(ctx context.Context, dc *Context, linkID string) (*Resolved, error) {
	root, err := s.rootResolved(dc)
	if err != nil {
		return nil, err
	}
	if linkID == dc.RootLinkID {
		return root, nil
	}
	link, err := s.getLink(ctx, dc.ShareID, linkID)
	if err != nil {
		return nil, err
	}
	if link.ParentLinkID == "" && (link.PhotoProperties == nil || len(link.PhotoProperties.Albums) == 0) {
		return nil, &errs.NotFound{Kind: "item", Ref: linkID}
	}
	parent := root
	if id := heldBy(link, dc.RootLinkID); id != "" {
		if parent, err = s.ResolveRef(ctx, dc, id); err != nil {
			return nil, fmt.Errorf("open what %s is in: %w", linkID, err)
		}
	}
	nodeKR, err := unlockNode(link, parent.NodeKR, dc.Addr.Read)
	if err != nil {
		return nil, fmt.Errorf("unlock %s: %w", linkID, err)
	}
	name, err := decryptName(link.Name, parent.NodeKR)
	if err != nil {
		// Recorded and not counted: the caller addressed this by ID and every
		// screen it reaches names it by ID too, so nothing is missing from the
		// answer - only the name it would have been nicer to say.
		slog.DebugContext(ctx, "drive: the name of a referenced item could not be decrypted",
			"link", linkID, "share", dc.handle(), "error", err)
	}
	return &Resolved{
		dc: dc, Parent: parent, LinkID: linkID, ParentKR: parent.NodeKR, NodeKR: nodeKR,
		Name: name, Path: join(parent.Path, name), IsFolder: holds(link.Type), Link: link,
	}, nil
}

func (s *Service) rootResolved(dc *Context) (*Resolved, error) {
	rootKR, err := dc.RootKR()
	if err != nil {
		return nil, err
	}
	return &Resolved{
		dc: dc, LinkID: dc.RootLinkID, ParentKR: dc.ShareKR, NodeKR: rootKR,
		Name: dc.RootName, Path: "/", IsFolder: holds(dc.rootLink.Type), Link: dc.rootLink,
	}, nil
}

func heldBy(link *Link, rootLinkID string) string {
	if link.ParentLinkID != "" && link.ParentLinkID != rootLinkID {
		return link.ParentLinkID
	}
	if link.PhotoProperties != nil && len(link.PhotoProperties.Albums) > 0 {
		return link.PhotoProperties.Albums[0].AlbumLinkID
	}
	return ""
}

func components(path string) []string {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" || trimmed == "." {
		return nil
	}
	return strings.Split(trimmed, "/")
}

// linkBatch is how many links one request may name, matching BATCH_REQUEST_SIZE
// in the web clients. Proton answers such a request with a code per link, so a
// batch that succeeded as a whole can still have refused some of what it named.
const linkBatch = 50

type Refused struct {
	Name   string `json:"name,omitempty"`
	LinkID string `json:"link_id"`
	Reason string `json:"reason"`
}

// String says what was refused. A refusal Proton made names the link ID: by then
// the item may have no path left to name it by.
func (r Refused) String() string {
	if r.Name != "" {
		return fmt.Sprintf("%s %s", r.Name, r.Reason)
	}
	return fmt.Sprintf("Refused %s: %s", r.LinkID, r.Reason)
}

func (r Refused) SkippedID() string { return r.LinkID }

// linkBatches acts on many links a batch at a time, collecting what Proton
// refused. request builds the call for one batch, because the endpoints differ
// in method and path but answer the same way.
func (s *Service) linkBatches(ctx context.Context, linkIDs []string,
	request func(batch []string) proton.Request,
) ([]Refused, error) {
	var refused []Refused
	for _, batch := range chunk(linkIDs, linkBatch) {
		var r proton.Answers[proton.Status]
		req := request(batch)
		if err := s.C.Decode(ctx, req, &r); err != nil {
			return refused, err
		}
		answers, err := r.ByID(ctx, req.Path, batch)
		if err != nil {
			return refused, err
		}
		for i, answer := range answers {
			if !answer.Accepted() {
				refused = append(refused, Refused{LinkID: batch[i], Reason: answer.Refusal()})
			}
		}
	}
	return refused, nil
}

func (s *Service) getLink(ctx context.Context, shareID, linkID string) (*Link, error) {
	var r struct{ Link Link }
	if err := s.C.Decode(ctx, proton.Request{Method: "GET", Path: fmt.Sprintf("/drive/shares/%s/links/%s", shareID, linkID)}, &r); err != nil {
		return nil, err
	}
	return &r.Link, nil
}

const childrenPageSize = 150

// listRawChildren reads what a folder holds, of whichever endpoints serve the
// tree it is in.
//
// An album holds things too, and Proton serves what is in one from the photo
// volume rather than from the share - so an album somebody shared is a tree
// like any other here, and everything that lists, walks or downloads one works
// on it without knowing.
func (s *Service) listRawChildren(ctx context.Context, dc *Context, parent *Link) ([]Link, error) {
	linkID := parent.LinkID
	if parent.Type == protonAlbum {
		return s.albumChildren(ctx, dc, linkID)
	}
	if dc.Public() {
		return s.linkChildren(ctx, dc, linkID)
	}
	return proton.All(ctx, func(ctx context.Context, page int) ([]Link, bool, error) {
		q := url.Values{}
		q.Set("Page", fmt.Sprintf("%d", page))
		q.Set("PageSize", fmt.Sprintf("%d", childrenPageSize))
		var r struct{ Links []Link }
		if err := s.C.Decode(ctx, proton.Request{
			Method: "GET", Query: q,
			Path: fmt.Sprintf("/drive/shares/%s/folders/%s/children", dc.ShareID, linkID),
		}, &r); err != nil {
			return nil, false, err
		}
		return r.Links, proton.Full(r.Links, childrenPageSize), nil
	})
}

// linkDetailsBatch is how many items one reading of a link's tree asks about,
// matching API_NODES_BATCH_SIZE in Proton's Drive SDK.
const linkDetailsBatch = 100

func (s *Service) linkChildren(ctx context.Context, dc *Context, linkID string) ([]Link, error) {
	ids, err := s.linkChildIDs(ctx, dc, linkID)
	if err != nil {
		return nil, err
	}
	out := make([]Link, 0, len(ids))
	for _, batch := range chunk(ids, linkDetailsBatch) {
		found, err := s.linkDetails(ctx, dc, batch)
		if err != nil {
			return nil, err
		}
		for _, details := range found {
			link, finished := details.link()
			if !finished {
				// Recorded and not counted: an upload nobody finished is not an item,
				// and Proton's own clients leave one out of a listing too.
				slog.DebugContext(ctx, "drive: an unfinished upload is not listed",
					"link", details.Link.LinkID, "parent", linkID)
				continue
			}
			out = append(out, link)
		}
	}
	return out, nil
}

func (s *Service) linkDetails(ctx context.Context, dc *Context, linkIDs []string) ([]linkDetails, error) {
	var r struct{ Links []linkDetails }
	if err := s.C.Decode(ctx, proton.Request{
		Method: "POST", Reads: true,
		Path: fmt.Sprintf("/drive/unauth/v2/volumes/%s/links", dc.VolumeID),
		Body: map[string]any{"LinkIDs": linkIDs},
	}, &r); err != nil {
		return nil, err
	}
	return r.Links, nil
}

func (s *Service) linkChildIDs(ctx context.Context, dc *Context, linkID string) ([]string, error) {
	anchor := ""
	return proton.All(ctx, func(ctx context.Context, _ int) ([]string, bool, error) {
		req := proton.Request{
			Method: "GET",
			Path:   fmt.Sprintf("/drive/unauth/v2/volumes/%s/folders/%s/children", dc.VolumeID, linkID),
		}
		if anchor != "" {
			req.Query = proton.Query("AnchorID", anchor)
		}
		var r struct {
			LinkIDs  []string
			AnchorID string
			More     bool
		}
		if err := s.C.Decode(ctx, req, &r); err != nil {
			return nil, false, err
		}
		anchor = r.AnchorID
		return r.LinkIDs, r.More && r.AnchorID != "", nil
	})
}

type linkDetails struct {
	Link struct {
		LinkID                  string
		ParentLinkID            string
		Type                    int
		CreateTime              int64
		ModifyTime              int64
		TrashTime               int64
		Name                    string
		NameHash                string
		NodeKey                 string
		NodePassphrase          string
		NodePassphraseSignature string
		SignatureEmail          string
	}
	Folder *struct {
		NodeHashKey string
		XAttr       string
	}
	File *struct {
		ContentKeyPacket string
		MediaType        string
		ActiveRevision   *struct {
			RevisionID    string
			EncryptedSize int64
			XAttr         string
		}
	}
	Sharing *struct{ ShareID, ShareURLID string }
}

func (d linkDetails) link() (Link, bool) {
	l := Link{
		LinkID: d.Link.LinkID, ParentLinkID: d.Link.ParentLinkID, Type: d.Link.Type,
		Name: d.Link.Name, Hash: d.Link.NameHash, NodeKey: d.Link.NodeKey,
		NodePassphrase: d.Link.NodePassphrase, NodePassphraseSignature: d.Link.NodePassphraseSignature,
		SignatureEmail: d.Link.SignatureEmail, CreateTime: d.Link.CreateTime,
		ModifyTime: d.Link.ModifyTime, Trashed: d.Link.TrashTime,
	}
	if d.Sharing != nil && d.Sharing.ShareURLID != "" {
		l.ShareUrls = []struct{ ShareURLID string }{{ShareURLID: d.Sharing.ShareURLID}}
	}
	switch {
	case d.Folder != nil:
		l.FolderProperties = &FolderProperties{NodeHashKey: d.Folder.NodeHashKey}
		l.XAttr = d.Folder.XAttr
	case d.File == nil:
	case d.File.ActiveRevision == nil:
		return Link{}, false
	default:
		l.MIMEType = d.File.MediaType
		l.Size = d.File.ActiveRevision.EncryptedSize
		l.XAttr = d.File.ActiveRevision.XAttr
		l.FileProperties = &FileProperties{ContentKeyPacket: d.File.ContentKeyPacket}
		l.FileProperties.ActiveRevision.ID = d.File.ActiveRevision.RevisionID
	}
	return l, true
}

func dirOf(path string) string {
	p := strings.TrimRight(path, "/")
	i := strings.LastIndex(p, "/")
	if i <= 0 {
		return "/"
	}
	return p[:i]
}

func baseOf(path string) string {
	p := strings.TrimRight(path, "/")
	i := strings.LastIndex(p, "/")
	return p[i+1:]
}
