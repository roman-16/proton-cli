//go:build !windows

package fido

import (
	"context"

	"github.com/telesma-app/ctap/authenticator"
	"github.com/telesma-app/ctap/backend"
	hidkeys "github.com/telesma-app/ctap/backend/hid"
	"github.com/telesma-app/ctap/protocol"
)

func assert(ctx context.Context, a authentication, clientData []byte, p Prompts) (Assertion, error) {
	return assertVia(ctx, hidkeys.Enumerate, a, clientData, p)
}

func assertVia(
	ctx context.Context, enumerate backend.Enumerator,
	a authentication, clientData []byte, p Prompts,
) (Assertion, error) {
	device, err := selected(ctx, enumerate, "Touch your security key.", p)
	if err != nil {
		return Assertion{}, err
	}
	defer func() { _ = device.Close() }()

	return attempt(ctx, device, a.terms, protocol.PermissionGetAssertion, p,
		func(token []byte) (Assertion, error) {
			return assertion(ctx, device, token, a, clientData)
		})
}

func assertion(
	ctx context.Context, device *authenticator.Device, token []byte,
	a authentication, clientData []byte,
) (Assertion, error) {
	var err error
	if a.allowCredentials, err = accepted(ctx, device, token, a.rpID, a.allowCredentials); err != nil {
		return Assertion{}, err
	}
	if len(a.allowCredentials) == 0 {
		return Assertion{}, ErrNoCredential
	}
	for resp, err := range device.GetAssertion(ctx, token, a.rpID, clientData, descriptors(a.allowCredentials),
		nil, map[protocol.Option]bool{protocol.OptionUserPresence: true}) {
		if err != nil {
			return Assertion{}, answered(err)
		}
		credentialID, err := a.credential(resp.Credential.ID)
		if err != nil {
			return Assertion{}, err
		}
		return Assertion{
			CredentialID:      credentialID,
			AuthenticatorData: resp.AuthDataRaw,
			Signature:         resp.Signature,
		}, nil
	}
	return Assertion{}, ErrNoCredential
}
