package pass

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sync"

	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/roman-16/proton-cli/internal/account/keys"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/fetch"
	"github.com/roman-16/proton-cli/internal/proton"
	"github.com/roman-16/proton-cli/internal/skip"
)

type Service struct {
	C         proton.Doer
	keys      keys.Get
	shareKeys fetch.Memo[*shareKeys]
	shareList fetch.Memo[[]Share]
	trees     fetch.Memo[*folderTree]
	placed    sync.Map
}

func New(c proton.Doer, k keys.Get) *Service { return &Service{C: c, keys: k} }

const (
	targetVault = 1
	targetItem  = 2
)

// Share is what links this account to something it can open, and says what it
// may do with it.
//
// Proton makes one per person per resource, so the vault you made and the copy
// you gave somebody are two shares of the same vault with different IDs, and an
// item somebody gave you is a share that points at that item alone.
type Share struct {
	ShareID            string
	VaultID            string
	TargetType         int
	TargetID           string
	Owner              bool
	Shared             bool
	Members            int
	AddressID          string
	Access             string
	Hidden             bool
	Content            string
	ContentKeyRotation int
}

func (sh Share) Vault() bool { return sh.TargetType == targetVault }

const shareHidden = 1 << 0

func (s *Service) shares(ctx context.Context) ([]Share, error) {
	return s.shareList.Do("", func() ([]Share, error) { return s.fetchShares(ctx) })
}

func (s *Service) fetchShares(ctx context.Context) ([]Share, error) {
	var raw []json.RawMessage
	if _, err := s.keys.Alongside(ctx, func(ctx context.Context) error {
		var err error
		raw, err = s.getShares(ctx)
		return err
	}); err != nil {
		return nil, err
	}
	out := make([]Share, 0, len(raw))
	for _, r := range raw {
		var sh struct {
			ShareID            string
			VaultID            string
			TargetType         int
			TargetID           string
			Owner              bool
			Shared             bool
			TargetMembers      int
			AddressID          string
			ShareRoleID        string
			Content            string
			ContentKeyRotation int
			Flags              int
		}
		if err := json.Unmarshal(r, &sh); err != nil {
			skip.Record(ctx, skip.KindVault, "", skip.Malformed, err)
			continue
		}
		out = append(out, Share{
			ShareID: sh.ShareID, VaultID: sh.VaultID,
			TargetType: sh.TargetType, TargetID: sh.TargetID,
			Owner: sh.Owner, Shared: sh.Shared, Members: sh.TargetMembers,
			AddressID: sh.AddressID, Access: roleWord(sh.ShareRoleID),
			Hidden:  sh.Flags&shareHidden != 0,
			Content: sh.Content, ContentKeyRotation: sh.ContentKeyRotation,
		})
	}
	return out, nil
}

func (s *Service) ShareAccess(ctx context.Context, shareID string) (string, error) {
	shares, err := s.shares(ctx)
	if err != nil {
		return "", err
	}
	for _, sh := range shares {
		if sh.ShareID == shareID {
			return sh.Access, nil
		}
	}
	return "", &errs.NotFound{Kind: "share", Ref: shareID}
}

type shareKeys struct{ keys map[int][]byte }

func (sk *shareKeys) latest() ([]byte, int) {
	max := -1
	for r := range sk.keys {
		if r > max {
			max = r
		}
	}
	return sk.keys[max], max
}

func (s *Service) getShares(ctx context.Context) ([]json.RawMessage, error) {
	var r struct{ Shares []json.RawMessage }
	if err := s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/pass/v1/share"}, &r); err != nil {
		return nil, err
	}
	return r.Shares, nil
}

type unopenedShare struct {
	shareID string
	reason  skip.Reason
}

func (e *unopenedShare) Error() string {
	return fmt.Sprintf("failed to decrypt share keys for %s: %s", e.shareID, e.reason)
}

func (e *unopenedShare) failed(reason skip.Reason) {
	switch {
	case e.reason == skip.NoKey:
		e.reason = reason
	case e.reason != reason:
		e.reason = skip.Undecryptable
	}
}

func (s *Service) decryptShareKeys(ctx context.Context, shareID string) (*shareKeys, error) {
	return s.shareKeys.Do(shareID, func() (*shareKeys, error) {
		var r struct {
			ShareKeys struct {
				Keys []json.RawMessage
			}
		}
		u, err := s.keys.Alongside(ctx, func(ctx context.Context) error {
			return s.C.Decode(ctx, proton.Request{Method: "GET", Path: "/pass/v1/share/" + shareID + "/key", Query: proton.Query("Page", "0")}, &r)
		})
		if err != nil {
			return nil, err
		}
		out := &shareKeys{keys: map[int][]byte{}}
		shut := &unopenedShare{shareID: shareID, reason: skip.NoKey}
		for _, raw := range r.ShareKeys.Keys {
			var k struct {
				Key         string
				KeyRotation int
			}
			if err := json.Unmarshal(raw, &k); err != nil {
				skip.Record(ctx, skip.KindKey, shareID, skip.Malformed, err)
				shut.failed(skip.Malformed)
				continue
			}
			kb, err := base64.StdEncoding.DecodeString(k.Key)
			if err != nil {
				skip.Record(ctx, skip.KindKey, shareID, skip.Malformed, err)
				shut.failed(skip.Malformed)
				continue
			}
			msg := pgp.NewPGPMessage(kb)
			dec, err := pgphelper.Decrypt(u.UserKR, u.UserKR, kb, pgp.Bytes)
			if err == nil {
				err = pgphelper.SignatureError(dec, u.UserKR)
			}
			if err != nil {
				reason := u.Shut(msg)
				skip.Record(ctx, skip.KindKey, shareID, reason, err)
				shut.failed(reason)
				continue
			}
			out.keys[k.KeyRotation] = dec.Bytes()
		}
		if len(out.keys) == 0 {
			return nil, shut
		}
		return out, nil
	})
}
