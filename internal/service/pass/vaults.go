package pass

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/roman-16/proton-cli/internal/crypto/aead"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/fetch"
	"github.com/roman-16/proton-cli/internal/proton"
	"github.com/roman-16/proton-cli/internal/ref"
	pb "github.com/roman-16/proton-cli/internal/service/pass/proto"
	"github.com/roman-16/proton-cli/internal/skip"
	"google.golang.org/protobuf/proto"
)

type Vault struct {
	ShareID     string `json:"id"`
	VaultID     string `json:"vault_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Owner       bool   `json:"owner"`
	Shared      bool   `json:"shared"`
	Members     int    `json:"members"`
	Hidden      bool   `json:"hidden"`
	AddressID   string `json:"address_id,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Color       string `json:"color,omitempty"`
}

func (s *Service) VaultsList(ctx context.Context) ([]Vault, error) {
	all, err := s.shares(ctx)
	if err != nil {
		return nil, err
	}
	var shares []Share
	for _, sh := range all {
		if sh.Vault() {
			shares = append(shares, sh)
		}
	}

	fetches := make([]func(context.Context) error, 0, len(shares))
	for _, sh := range shares {
		if sh.Content == "" {
			continue
		}
		fetches = append(fetches, func(ctx context.Context) error {
			_, _ = s.decryptShareKeys(ctx, sh.ShareID)
			return nil
		})
	}
	_ = fetch.Together(ctx, fetches...)

	var out []Vault
	for _, sh := range shares {
		v := Vault{
			ShareID: sh.ShareID, VaultID: sh.VaultID,
			Owner: sh.Owner, Shared: sh.Shared, Hidden: sh.Hidden,
			Members: sh.Members, AddressID: sh.AddressID,
		}
		if sh.Content != "" {
			if err := describe(ctx, s, sh, &v); err != nil {
				// Recorded and not counted. The row is on the screen with an empty
				// name, so nothing has gone missing from the answer - which is what
				// the tally is for. What is wrong is visible; why is in the log.
				slog.DebugContext(ctx, "pass: a vault's own record could not be read",
					"vault", sh.ShareID, "error", err)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// describe fills in what a vault's own encrypted record says about it: its
// name, its description and the icon and colour Proton shows it with.
func describe(ctx context.Context, s *Service, sh Share, v *Vault) error {
	sk, err := s.decryptShareKeys(ctx, sh.ShareID)
	if err != nil {
		return err
	}
	key, ok := sk.keys[sh.ContentKeyRotation]
	if !ok {
		return fmt.Errorf("no share key for rotation %d", sh.ContentKeyRotation)
	}
	vv, err := decryptVault(sh.Content, key)
	if err != nil {
		return err
	}
	v.Name = vv.Name
	v.Description = vv.Description
	if d := vv.GetDisplay(); d != nil {
		v.Icon = IconName(int(d.Icon))
		v.Color = ColorName(int(d.Color))
	}
	return nil
}

func (s *Service) VaultCreate(ctx context.Context, name string) (string, error) {
	u, err := s.keys(ctx)
	if err != nil {
		return "", err
	}
	vault := &pb.Vault{Name: name}
	rawKey, err := aead.NewKey()
	if err != nil {
		return "", err
	}
	// Sealed to the primary user key alone, as Proton's own client seals it:
	// every key the account ever had has to open old secrets, but a new one
	// under a retired key is a secret whose reach is wider than its owner thinks.
	ownKey, err := u.PrimaryUserKey()
	if err != nil {
		return "", err
	}
	encKey, err := pgphelper.EncryptBinary(ownKey, ownKey, rawKey)
	if err != nil {
		return "", err
	}
	encVaultKey := base64.StdEncoding.EncodeToString(encKey.Bytes())
	pbBytes, err := proto.Marshal(vault)
	if err != nil {
		return "", err
	}
	ct, err := aead.Encrypt(rawKey, pbBytes, []byte(aead.TagVaultContent))
	if err != nil {
		return "", err
	}
	_, addr, err := u.PrimaryAddr()
	if err != nil {
		return "", err
	}
	var r struct{ Share struct{ ShareID string } }
	if err := s.C.Decode(ctx, proton.Request{
		Method: "POST", Path: "/pass/v1/vault",
		Body: map[string]any{
			"AddressID":            addr.ID,
			"ContentFormatVersion": 1,
			"Content":              base64.StdEncoding.EncodeToString(ct),
			"EncryptedVaultKey":    encVaultKey,
		},
	}, &r); err != nil {
		return "", err
	}
	return r.Share.ShareID, nil
}

func (s *Service) VaultDelete(ctx context.Context, shareID string) error {
	return s.C.Decode(ctx, proton.Request{Method: "DELETE", Path: "/pass/v1/vault/" + shareID}, nil)
}

type VaultPatch struct {
	Name        *string
	Description *string
	Icon        *string
	Color       *string
}

// A vault's icon and colour are chosen from a grid, and the grid has names.
//
// Proton's own picker draws them as pictures with nothing written underneath,
// but the client knows what each one is: the icon is `pass-home`, `pass-work`,
// `pass-gift` and so on, and the colour is one of ten. Those names are what a
// person can type, guess and complete, so they are what --icon and --color take.
//
// The colour names are the plain English for the swatch. Proton's own names for
// them are a paint chart - heliotrope, mauvelous, de-york - which nobody can
// spell from looking at the colour.
var (
	vaultIcons = []string{
		"home", "work", "gift", "shop", "heart", "bear", "circles", "flower",
		"group", "pacman", "shopping-cart", "leaf", "shield", "basketball",
		"credit-card", "fish", "smile", "lock", "mushroom", "star", "fire",
		"wallet", "bookmark", "cream", "laptop", "json", "book", "box", "atom",
		"cheque",
	}
	vaultColors = []string{
		"violet", "pink", "yellow", "green", "blue", "magenta", "red", "orange",
		"grey", "teal",
	}
)

func VaultIcons() []string  { return append([]string(nil), vaultIcons...) }
func VaultColors() []string { return append([]string(nil), vaultColors...) }

const displayOffset = 2

func IconValue(name string) int  { return gridValue(vaultIcons, name) }
func ColorValue(name string) int { return gridValue(vaultColors, name) }

func IconName(v int) string  { return gridName(vaultIcons, v) }
func ColorName(v int) string { return gridName(vaultColors, v) }

func gridValue(grid []string, name string) int {
	for i, n := range grid {
		if n == name {
			return i + displayOffset
		}
	}
	return 0
}

func gridName(grid []string, v int) string {
	if i := v - displayOffset; i >= 0 && i < len(grid) {
		return grid[i]
	}
	return ""
}

func (s *Service) VaultEdit(ctx context.Context, shareID string, patch VaultPatch) error {
	shares, err := s.shares(ctx)
	if err != nil {
		return err
	}
	var content string
	var rotation int
	found := false
	for _, sh := range shares {
		if sh.ShareID == shareID && sh.Vault() {
			content, rotation, found = sh.Content, sh.ContentKeyRotation, true
			break
		}
	}
	if !found {
		return &errs.NotFound{Kind: "vault", Ref: shareID}
	}
	sk, err := s.decryptShareKeys(ctx, shareID)
	if err != nil {
		return err
	}
	shareKey, ok := sk.keys[rotation]
	if !ok {
		return fmt.Errorf("no share key for rotation %d", rotation)
	}
	pbBytes, err := patchedVault(content, shareKey, patch)
	if err != nil {
		return fmt.Errorf("edit vault %s: %w", shareID, err)
	}
	writeKey, writeRotation := sk.latest()
	if writeKey == nil {
		return fmt.Errorf("vault %s has no usable share key", shareID)
	}
	ct, err := aead.Encrypt(writeKey, pbBytes, []byte(aead.TagVaultContent))
	if err != nil {
		return err
	}
	return s.C.Decode(ctx, proton.Request{
		Method: "PUT", Path: "/pass/v1/vault/" + shareID,
		Body: map[string]any{
			"Content":              base64.StdEncoding.EncodeToString(ct),
			"ContentFormatVersion": 1,
			"KeyRotation":          writeRotation,
		},
	}, nil)
}

func (s *Service) VaultsSetHidden(ctx context.Context, hide, unhide []string) error {
	return s.C.Decode(ctx, proton.Request{
		Method: "PUT", Path: "/pass/v1/share/hide",
		Body: map[string]any{
			"SharesToHide":   append([]string{}, hide...),
			"SharesToUnhide": append([]string{}, unhide...),
		},
	}, nil)
}

type reach int

const (
	browsed reach = iota
	everything
)

func (s *Service) vaultsToRead(ctx context.Context, vaultFilter string, r reach) ([]Vault, error) {
	vaults, err := s.VaultsList(ctx)
	if err != nil {
		return nil, err
	}
	if vaultFilter != "" {
		shareID, err := s.ResolveVault(ctx, vaultFilter)
		if err != nil {
			return nil, err
		}
		for _, v := range vaults {
			if v.ShareID == shareID {
				return []Vault{v}, nil
			}
		}
		return nil, &errs.NotFound{Kind: "vault", Ref: vaultFilter}
	}
	if r == everything {
		return vaults, nil
	}
	wanted := make([]Vault, 0, len(vaults))
	for _, v := range vaults {
		if !v.Hidden {
			wanted = append(wanted, v)
		}
	}
	if hidden := len(vaults) - len(wanted); hidden > 0 {
		// Recorded and not counted. Leaving a hidden vault out is what hiding it
		// asks for, so nothing is missing from the answer; the line is here so a
		// report says why a listing holds less than the account does.
		slog.DebugContext(ctx, "pass: hidden vaults left out of a read across vaults", "hidden", hidden)
	}
	return wanted, nil
}

func eachVault[T any](ctx context.Context, vaults []Vault, read func(context.Context, Vault) ([]T, error)) ([]T, error) {
	perVault := make([][]T, len(vaults))
	reads := make([]func(context.Context) error, len(vaults))
	for i, v := range vaults {
		reads[i] = func(ctx context.Context) error {
			got, err := read(ctx, v)
			if err != nil {
				return vaultLost(ctx, v, err)
			}
			perVault[i] = got
			return nil
		}
	}
	if err := fetch.Together(ctx, reads...); err != nil {
		return nil, err
	}
	var out []T
	for _, got := range perVault {
		out = append(out, got...)
	}
	return out, nil
}

func vaultLost(ctx context.Context, v Vault, err error) error {
	if proton.RequestFailed(ctx, err) {
		return err
	}
	if proton.DoesNotExist(err) {
		// Recorded and not counted. A vault that went away while the others were
		// read is not missing from the answer: it is no longer there to be in it.
		slog.DebugContext(ctx, "pass: a vault went away before it was read", "vault", v.ShareID, "error", err)
		return nil
	}
	var shut *unopenedShare
	reason := skipReason(err)
	if errors.As(err, &shut) {
		reason = shut.reason
	}
	skip.Record(ctx, skip.KindVault, v.ShareID, reason, err)
	return nil
}

func (s *Service) ResolveVault(ctx context.Context, nameOrID string) (string, error) {
	vaults, err := s.VaultsList(ctx)
	if err != nil {
		return "", err
	}
	if nameOrID == "" {
		if len(vaults) == 0 {
			return "", &errs.NotFound{Kind: "vault"}
		}
		for _, v := range vaults {
			if !v.Hidden {
				return v.ShareID, nil
			}
		}
		return "", errs.Problemf("Every vault is hidden, so none is used unless you name it.").
			Hint("--vault Work")
	}
	for _, v := range vaults {
		if v.ShareID == nameOrID {
			return v.ShareID, nil
		}
	}
	var named []Vault
	for _, v := range vaults {
		if strings.EqualFold(v.Name, nameOrID) {
			named = append(named, v)
		}
	}
	v, err := ref.Pick("vault", nameOrID, named,
		func(v Vault) string { return v.ShareID },
		func(v Vault) string { return v.Name })
	if err != nil {
		return "", err
	}
	return v.ShareID, nil
}

func patchedVault(content string, shareKey []byte, patch VaultPatch) ([]byte, error) {
	if content == "" {
		return nil, fmt.Errorf("it has no stored content to change")
	}
	vault, err := decryptVault(content, shareKey)
	if err != nil {
		return nil, fmt.Errorf("its stored content could not be read: %w", err)
	}
	if patch.Name != nil {
		vault.Name = *patch.Name
	}
	if patch.Description != nil {
		vault.Description = *patch.Description
	}
	if patch.Icon != nil || patch.Color != nil {
		if vault.Display == nil {
			vault.Display = &pb.VaultDisplayPreferences{}
		}
		if patch.Icon != nil {
			vault.Display.Icon = pb.VaultIcon(IconValue(*patch.Icon))
		}
		if patch.Color != nil {
			vault.Display.Color = pb.VaultColor(ColorValue(*patch.Color))
		}
	}
	return proto.Marshal(vault)
}

func decryptVault(encContent string, shareKey []byte) (*pb.Vault, error) {
	data, err := base64.StdEncoding.DecodeString(encContent)
	if err != nil {
		return nil, err
	}
	plain, err := aead.Decrypt(shareKey, data, []byte(aead.TagVaultContent))
	if err != nil {
		return nil, err
	}
	var v pb.Vault
	if err := proto.Unmarshal(plain, &v); err != nil {
		return nil, err
	}
	return &v, nil
}
