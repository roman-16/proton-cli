package search

import (
	"context"
	"errors"
	"fmt"
	"os"

	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/roman-16/proton-cli/internal/crypto/aead"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
)

type KeyRing = pgp.KeyRing

// signedFor binds the index key's signature to what the key is for, so a
// message this account signed for something else cannot be presented as the key
// that opens its mail. It is critical, so a verifier that does not understand
// the notation refuses rather than shrugging - the same shape Proton's own
// clients seal their search keys under.
const signedFor = "proton-cli.search.index"

func (s *Store) indexKey(ctx context.Context) ([]byte, error) {
	if s.key != nil {
		return s.key, nil
	}
	rings, err := s.keys(ctx)
	if err != nil {
		return nil, err
	}
	armored, err := os.ReadFile(s.keyPath())
	switch {
	case err == nil:
		key, err := unsealKey(string(armored), rings)
		if err != nil {
			return nil, err
		}
		s.key = key
		return key, nil
	case errors.Is(err, os.ErrNotExist):
		return s.newKey(rings)
	default:
		return nil, err
	}
}

func (s *Store) newKey(rings Keys) ([]byte, error) {
	key, err := aead.NewKey()
	if err != nil {
		return nil, err
	}
	armored, err := sealKey(key, rings)
	if err != nil {
		return nil, err
	}
	if err := s.ensureDir(); err != nil {
		return nil, err
	}
	if err := writeFile(s.keyPath(), []byte(armored)); err != nil {
		return nil, err
	}
	s.key = key
	return key, nil
}

func (s *Store) keys(ctx context.Context) (Keys, error) {
	if s.unlock == nil {
		return Keys{}, errors.New("search: no account keys available")
	}
	rings, err := s.unlock(ctx)
	if err != nil {
		return Keys{}, err
	}
	if rings.Open == nil || rings.Seal == nil {
		return Keys{}, errors.New("search: no account keys available")
	}
	return rings, nil
}

func sealKey(key []byte, rings Keys) (string, error) {
	msg, err := pgphelper.Use(func(h *pgp.PGPHandle) (*pgp.PGPMessage, error) {
		enc, err := h.Encryption().Recipients(rings.Seal).SigningKeys(rings.Seal).SigningContext(pgp.NewSigningContext(signedFor, true)).New()
		if err != nil {
			return nil, err
		}
		return enc.Encrypt(key)
	})
	if err != nil {
		return "", fmt.Errorf("search: seal index key: %w", err)
	}
	return msg.Armor()
}

func unsealKey(armored string, rings Keys) ([]byte, error) {
	plain, err := pgphelper.Use(func(h *pgp.PGPHandle) (*pgp.VerifiedDataResult, error) {
		dec, err := h.Decryption().DecryptionKeys(rings.Open).VerificationKeys(rings.Open).VerificationContext(pgp.NewVerificationContext(signedFor, true, 0)).New()
		if err != nil {
			return nil, err
		}
		return dec.Decrypt([]byte(armored), pgp.Armor)
	})
	if err != nil {
		return nil, fmt.Errorf("search: open index key: %w", err)
	}
	if err := pgphelper.SignatureError(plain, rings.Open); err != nil {
		return nil, fmt.Errorf("search: open index key: %w", err)
	}
	key := plain.Bytes()
	if len(key) != aead.KeyLen {
		return nil, fmt.Errorf("search: index key is %d bytes, want %d", len(key), aead.KeyLen)
	}
	return key, nil
}

func (s *Store) aad(app App) []byte {
	account := ""
	if s.account != nil {
		account = s.account()
	}
	return []byte(signedFor + "." + string(app) + "." + account)
}
