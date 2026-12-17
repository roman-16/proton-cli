package keys

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"

	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/skip"
)

// delegatedTokenContext is the notation the token is signed under, so a
// signature over one cannot be read as a signature over anything else. Mirrors
// KEY_TOKEN_SIGNATURE_CONTEXT in WebClients
// (packages/account/delegatedAccess/crypto.ts).
const delegatedTokenContext = "account.key-token.delegated"

type DelegatedUserKey struct {
	UserKeyID  string `json:"UserKeyID"`
	PrivateKey string `json:"PrivateKey"`
}

func DelegatedToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate a delegated-access token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func SealDelegatedToken(token string, to, signWith *pgp.KeyRing) (string, error) {
	msg, err := pgphelper.Use(func(h *pgp.PGPHandle) (*pgp.PGPMessage, error) {
		enc, err := h.Encryption().Recipients(to).SigningKeys(signWith).SigningContext(pgp.NewSigningContext(delegatedTokenContext, true)).Utf8().New()
		if err != nil {
			return nil, err
		}
		return enc.Encrypt([]byte(token))
	})
	if err != nil {
		return "", fmt.Errorf("seal the delegated-access token: %w", err)
	}
	return msg.Armor()
}

func OpenDelegatedToken(armored string, decrypt, verify *pgp.KeyRing) (string, error) {
	plain, err := pgphelper.Use(func(h *pgp.PGPHandle) (*pgp.VerifiedDataResult, error) {
		dec, err := h.Decryption().DecryptionKeys(decrypt).VerificationKeys(verify).VerificationContext(pgp.NewVerificationContext(delegatedTokenContext, true, 0)).Utf8().New()
		if err != nil {
			return nil, err
		}
		return dec.Decrypt([]byte(armored), pgp.Armor)
	})
	if err != nil {
		return "", err
	}
	if err := pgphelper.SignatureError(plain, verify); err != nil {
		return "", err
	}
	return plain.String(), nil
}

func (u *Unlocked) UserKeysUnder(ctx context.Context, token string) ([]DelegatedUserKey, error) {
	byFingerprint := map[string]string{}
	for _, rec := range u.UserKeys {
		k, err := pgp.NewKeyFromArmored(rec.PrivateKey)
		if err != nil {
			slog.DebugContext(ctx, "keys: a user key record could not be read to hand a contact",
				"kind", string(skip.KindKey), "reason", string(skip.Malformed), "ref", rec.ID, "error", err.Error())
			continue
		}
		byFingerprint[k.GetFingerprint()] = rec.ID
	}
	var out []DelegatedUserKey
	for _, k := range u.UserKR.GetKeys() {
		id, ok := byFingerprint[k.GetFingerprint()]
		if !ok {
			continue
		}
		armored, err := LockAndArmor(k, []byte(token))
		if err != nil {
			return nil, fmt.Errorf("re-lock a user key under the delegated-access token: %w", err)
		}
		out = append(out, DelegatedUserKey{UserKeyID: id, PrivateKey: armored})
	}
	if len(out) == 0 {
		return nil, errs.Problemf("None of this account's user keys are open, so there is nothing to hand a contact.").
			Hint("proton account keys reactivate")
	}
	return out, nil
}
