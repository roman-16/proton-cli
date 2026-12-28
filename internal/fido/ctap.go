//go:build !windows

package fido

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"

	"github.com/telesma-app/ctap/authenticator"
	"github.com/telesma-app/ctap/backend"
	"github.com/telesma-app/ctap/credential"
	"github.com/telesma-app/ctap/protocol"
	"github.com/telesma-app/ctap/transport"
)

// Choosing between two connected keys is itself done by touching one, so the
// touch is announced before the search.
func selected(
	ctx context.Context, enumerate backend.Enumerator, instruction string, p Prompts,
) (*authenticator.Device, error) {
	p.touch(instruction)
	device, err := authenticator.Select(ctx, enumerate)
	if err != nil {
		return nil, found(ctx, err)
	}
	return device, nil
}

// A key may demand its PIN only once the command arrives, whatever its
// capabilities and the relying party said. One with a PIN set does so for every
// new credential.
func attempt[T any](
	ctx context.Context, device *authenticator.Device, t terms,
	permission protocol.Permission, p Prompts, ask func(token []byte) (T, error),
) (T, error) {
	var zero T
	token, err := verification(ctx, device, t, permission, p)
	if err != nil {
		return zero, err
	}
	out, err := ask(token)
	if errors.Is(err, errNeedsPIN) && token == nil {
		if token, err = pinToken(ctx, device, t, permission, p); err != nil {
			return zero, err
		}
		return ask(token)
	}
	return out, err
}

var errNeedsPIN = errors.New("security key requires verification")

func verification(
	ctx context.Context, device *authenticator.Device, t terms,
	permission protocol.Permission, p Prompts,
) ([]byte, error) {
	info, err := device.GetInfo(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the security key: %w", err)
	}
	if !t.needsVerification() && !info.Options[protocol.OptionAlwaysUv] {
		return nil, nil
	}
	if set, supported := info.Options[protocol.OptionClientPIN]; !supported || !set {
		return nil, nil
	}
	return pinToken(ctx, device, t, permission, p)
}

func pinToken(
	ctx context.Context, device *authenticator.Device, t terms,
	permission protocol.Permission, p Prompts,
) ([]byte, error) {
	pin, err := p.pin()
	if err != nil {
		return nil, err
	}
	token, err := device.GetPinUvAuthTokenUsingPIN(ctx, pin, permission, t.rpID)
	if err != nil {
		return nil, answered(err)
	}
	return token, nil
}

// accepted is as many of the account's credentials as the key takes in one
// command. CTAP has a longer list offered in parts first, with user presence
// off, and the part the key recognises is then the only one worth naming.
func accepted(
	ctx context.Context, device *authenticator.Device, token []byte, rpID string, ids [][]byte,
) ([][]byte, error) {
	info, err := device.GetInfo(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the security key: %w", err)
	}
	limit := int(info.MaxCredentialCountInList)
	if limit == 0 || len(ids) <= limit {
		return ids, nil
	}
	slog.DebugContext(ctx, "offering the credentials in parts, as many at once as the security key takes",
		"count", len(ids), "limit", limit)
	for part := range slices.Chunk(ids, limit) {
		recognised, err := recognises(ctx, device, token, rpID, part)
		if err != nil {
			return nil, err
		}
		if recognised {
			return part, nil
		}
	}
	return nil, nil
}

func recognises(
	ctx context.Context, device *authenticator.Device, token []byte, rpID string, ids [][]byte,
) (bool, error) {
	withoutTouch := map[protocol.Option]bool{protocol.OptionUserPresence: false}
	for _, err := range device.GetAssertion(ctx, token, rpID, nil, descriptors(ids), nil, withoutTouch) {
		if err = answered(err); errors.Is(err, ErrNoCredential) {
			return false, nil
		}
		return err == nil, err
	}
	return false, nil
}

func descriptors(ids [][]byte) []credential.PublicKeyCredentialDescriptor {
	out := make([]credential.PublicKeyCredentialDescriptor, 0, len(ids))
	for _, id := range ids {
		out = append(out, credential.PublicKeyCredentialDescriptor{
			Type: credential.PublicKeyCredentialTypePublicKey,
			ID:   id,
		})
	}
	return out
}

func found(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, fs.ErrPermission) {
		return ErrPermission
	}
	return ErrNoDevice
}

func answered(err error) error {
	// The library refuses some commands on the key's behalf, so a demand for
	// verification arrives either as a status or as this.
	if errors.Is(err, authenticator.ErrPinUvAuthTokenRequired) {
		return errNeedsPIN
	}
	var status *transport.CTAPError
	if !errors.As(err, &status) {
		return err
	}
	switch status.StatusCode {
	case transport.CTAP2_ERR_NO_CREDENTIALS:
		return ErrNoCredential
	case transport.CTAP2_ERR_CREDENTIAL_EXCLUDED:
		return ErrRegistered
	case transport.CTAP2_ERR_OPERATION_DENIED, transport.CTAP2_ERR_ACTION_TIMEOUT, transport.CTAP1_ERR_TIMEOUT:
		return ErrDenied
	case transport.CTAP2_ERR_PUAT_REQUIRED:
		return errNeedsPIN
	case transport.CTAP2_ERR_PIN_INVALID:
		return ErrPINWrong
	case transport.CTAP2_ERR_PIN_BLOCKED, transport.CTAP2_ERR_PIN_AUTH_BLOCKED, transport.CTAP2_ERR_UV_BLOCKED:
		return ErrPINBlocked
	}
	return err
}
