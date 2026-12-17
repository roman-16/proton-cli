package drive

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"

	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/roman-16/proton-cli/internal/account/keys"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/errs"
)

// This file holds the node-key crypto for Drive: passphrase unlocking, name
// (de/re-)encryption, hash-key derivation and new-node key generation. Kept
// separate from the API surface in drive.go / items.go / trash.go.

// addressKeyRing is the key Proton publishes for an address, which is what a
// signature by that address is checked against. An address Proton publishes
// nothing for is refused with a sentence rather than an empty ring, so a caller
// cannot mistake "nobody vouches for this" for "this verified".
func (s *Service) addressKeyRing(ctx context.Context, email string) (*pgp.KeyRing, error) {
	kr, err := keys.Published(ctx, s.C, email)
	if err != nil {
		return nil, err
	}
	if kr == nil {
		return nil, errs.Problemf("Proton publishes no key for %s, so nothing can vouch for this.", email)
	}
	return kr, nil
}

func unlockNode(l *Link, parentKR, addrKR *pgp.KeyRing) (*pgp.KeyRing, error) {
	enc, err := pgp.NewPGPMessageFromArmored(l.NodePassphrase)
	if err != nil {
		return nil, err
	}
	dec, err := pgphelper.Decrypt(parentKR, nil, enc.Bytes(), pgp.Bytes)
	if err != nil {
		return nil, fmt.Errorf("decrypt node passphrase: %w", err)
	}
	if l.NodePassphraseSignature != "" && addrKR != nil {
		// Verified as text: the passphrase is signed as text at creation, so
		// verifying the binary form would spuriously fail. The surfaced verdict
		// lives on `info`; here we only log non-verification at debug level
		// (shared nodes are signed by a key we may not hold, which detached
		// verify can't tell from tampering).
		if v := pgphelper.VerifyTextStatus(addrKR, string(dec.Bytes()), l.NodePassphraseSignature); v != pgphelper.Verified {
			slog.Debug("drive: node passphrase signature not verified", "link", l.LinkID, "signer", l.SignatureEmail, "result", string(v))
		}
	}
	locked, err := pgp.NewKeyFromArmored(l.NodeKey)
	if err != nil {
		return nil, err
	}
	unlocked, err := locked.Unlock(dec.Bytes())
	if err != nil {
		return nil, fmt.Errorf("unlock node key: %w", err)
	}
	return pgp.NewKeyRing(unlocked)
}

func decryptName(encName string, parentKR *pgp.KeyRing) (string, error) {
	msg, err := pgp.NewPGPMessageFromArmored(encName)
	if err != nil {
		return "", err
	}
	dec, err := pgphelper.DecryptText(parentKR, nil, msg.Bytes(), pgp.Bytes)
	if err != nil {
		return "", err
	}
	return dec.String(), nil
}

func encryptName(name string, parentKR, addrKR *pgp.KeyRing) (string, error) {
	pub, err := parentKR.GetKey(0)
	if err != nil {
		return "", err
	}
	pubKR, err := pgp.NewKeyRing(pub)
	if err != nil {
		return "", err
	}
	enc, err := pgphelper.EncryptText(pubKR, addrKR, name)
	if err != nil {
		return "", err
	}
	return enc.Armor()
}

func reEncryptName(encryptedName, plainName string, oldKR, newKR, addrKR *pgp.KeyRing) (string, error) {
	msg, err := pgp.NewPGPMessageFromArmored(encryptedName)
	if err != nil {
		return "", err
	}
	sk, err := pgphelper.DecryptSessionKey(oldKR, msg.BinaryKeyPacket())
	if err != nil {
		return "", err
	}
	newKP, err := pgphelper.EncryptSessionKey(newKR, sk)
	if err != nil {
		return "", err
	}
	dataPacket, err := pgphelper.EncryptTextWithSessionKey(sk, addrKR, plainName)
	if err != nil {
		return "", err
	}
	return pgp.NewPGPSplitMessage(newKP, dataPacket).Armor()
}

func reEncryptNodePassphrase(l *Link, oldKR, newKR, addrKR *pgp.KeyRing) (string, string, error) {
	enc, err := pgp.NewPGPMessageFromArmored(l.NodePassphrase)
	if err != nil {
		return "", "", err
	}
	sk, err := pgphelper.DecryptSessionKey(oldKR, enc.BinaryKeyPacket())
	if err != nil {
		return "", "", err
	}
	dec, err := pgphelper.Decrypt(oldKR, nil, enc.Bytes(), pgp.Bytes)
	if err != nil {
		return "", "", err
	}
	newKP, err := pgphelper.EncryptSessionKey(newKR, sk)
	if err != nil {
		return "", "", err
	}
	// The passphrase goes back as it came: text stays text, and its signature is
	// made the same way.
	var dataPacket []byte
	var newSig string
	if meta := dec.Metadata(); meta != nil && meta.IsUtf8() {
		if dataPacket, err = pgphelper.EncryptTextWithSessionKey(sk, nil, string(dec.Bytes())); err == nil {
			newSig, err = pgphelper.SignTextArmored(addrKR, string(dec.Bytes()))
		}
	} else if dataPacket, err = pgphelper.EncryptBinaryWithSessionKey(sk, nil, dec.Bytes()); err == nil {
		newSig, err = pgphelper.SignBinaryArmored(addrKR, dec.Bytes())
	}
	if err != nil {
		return "", "", err
	}
	newPass, err := pgp.NewPGPSplitMessage(newKP, dataPacket).Armor()
	if err != nil {
		return "", "", err
	}
	return newPass, newSig, nil
}

func hashKeyOf(l *Link, nodeKR *pgp.KeyRing) ([]byte, error) {
	// Folders carry the hash key in FolderProperties; photo albums carry it in
	// AlbumProperties.
	armored := ""
	if l.AlbumProperties != nil && l.AlbumProperties.NodeHashKey != "" {
		armored = l.AlbumProperties.NodeHashKey
	} else if l.FolderProperties != nil && l.FolderProperties.NodeHashKey != "" {
		armored = l.FolderProperties.NodeHashKey
	}
	if armored == "" {
		return nil, fmt.Errorf("link has no hash key")
	}
	msg, err := pgp.NewPGPMessageFromArmored(armored)
	if err != nil {
		return nil, err
	}
	dec, err := pgphelper.Decrypt(nodeKR, nodeKR, msg.Bytes(), pgp.Bytes)
	if err != nil {
		return nil, err
	}
	if err := pgphelper.SignatureError(dec, nodeKR); err != nil {
		return nil, err
	}
	return dec.Bytes(), nil
}

func lookupHash(name string, hashKey []byte) (string, error) {
	mac := hmac.New(sha256.New, hashKey)
	mac.Write([]byte(name))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func genNodeKeys(parentKR, addrKR *pgp.KeyRing) (nodeKey, passphrase, passSig string, priv *pgp.Key, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", "", nil, err
	}
	phrase := base64.StdEncoding.EncodeToString(raw)
	key, err := pgphelper.GenerateKey("Drive key", "")
	if err != nil {
		return "", "", "", nil, err
	}
	locked, err := pgphelper.LockKey(key, []byte(phrase))
	if err != nil {
		return "", "", "", nil, err
	}
	armKey, err := locked.Armor()
	if err != nil {
		return "", "", "", nil, err
	}
	armPass, armSig, err := sealPassphrase(phrase, parentKR, addrKR)
	if err != nil {
		return "", "", "", nil, err
	}
	return armKey, armPass, armSig, key, nil
}

// sealPassphrase encrypts a node's passphrase to the key above it and signs it
// as the address, which is how every passphrase in the tree is written: the
// signature is detached, so what Proton stores is the passphrase and a
// signature beside it rather than one message holding both.
func sealPassphrase(phrase string, parentKR, addrKR *pgp.KeyRing) (passphrase, signature string, err error) {
	enc, err := pgphelper.EncryptText(parentKR, nil, phrase)
	if err != nil {
		return "", "", err
	}
	armored, err := enc.Armor()
	if err != nil {
		return "", "", err
	}
	armoredSig, err := pgphelper.SignTextArmored(addrKR, phrase)
	if err != nil {
		return "", "", err
	}
	return armored, armoredSig, nil
}

// genShareKeys differs from genNodeKeys: it encrypts the passphrase to a
// combined key ring (node key first, then address key) and returns the
// passphrase session key, which the link and invite flows wrap for recipients.
func genShareKeys(nodeKR, addrKR *pgp.KeyRing) (nodeKey, passphrase, passSig string, priv *pgp.Key, sessionKey *pgp.SessionKey, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", "", nil, nil, err
	}
	phrase := base64.StdEncoding.EncodeToString(raw)
	key, err := pgphelper.GenerateKey("Drive key", "")
	if err != nil {
		return "", "", "", nil, nil, err
	}
	locked, err := pgphelper.LockKey(key, []byte(phrase))
	if err != nil {
		return "", "", "", nil, nil, err
	}
	armKey, err := locked.Armor()
	if err != nil {
		return "", "", "", nil, nil, err
	}
	combined, err := combinedKeyRing(nodeKR, addrKR)
	if err != nil {
		return "", "", "", nil, nil, err
	}
	sk, err := pgphelper.GenerateSessionKey()
	if err != nil {
		return "", "", "", nil, nil, err
	}
	enc, err := pgphelper.Use(func(h *pgp.PGPHandle) (*pgp.PGPMessage, error) {
		sealer, err := h.Encryption().Recipients(combined).SessionKey(sk).Utf8().New()
		if err != nil {
			return nil, err
		}
		return sealer.Encrypt([]byte(phrase))
	})
	if err != nil {
		return "", "", "", nil, nil, err
	}
	armPass, err := enc.Armor()
	if err != nil {
		return "", "", "", nil, nil, err
	}
	armSig, err := pgphelper.SignTextArmored(addrKR, phrase)
	if err != nil {
		return "", "", "", nil, nil, err
	}
	return armKey, armPass, armSig, key, sk, nil
}

// combinedKeyRing holds the node key followed by the address key; the order is
// significant (node key must come first).
func combinedKeyRing(nodeKR, addrKR *pgp.KeyRing) (*pgp.KeyRing, error) {
	nk, err := nodeKR.GetKey(0)
	if err != nil {
		return nil, err
	}
	combined, err := pgp.NewKeyRing(nk)
	if err != nil {
		return nil, err
	}
	ak, err := addrKR.GetKey(0)
	if err != nil {
		return nil, err
	}
	if err := combined.AddKey(ak); err != nil {
		return nil, err
	}
	return combined, nil
}

func reEncryptSessionKeyTo(armored string, oldKR, newKR *pgp.KeyRing) (string, error) {
	msg, err := pgp.NewPGPMessageFromArmored(armored)
	if err != nil {
		return "", err
	}
	sk, err := pgphelper.DecryptSessionKey(oldKR, msg.BinaryKeyPacket())
	if err != nil {
		return "", err
	}
	kp, err := pgphelper.EncryptSessionKey(newKR, sk)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(kp), nil
}

// xAttr is a file's own record of itself, sealed to its node key: what the bytes
// were before they were encrypted and cut into blocks.
//
// Proton cannot read it and never fills it in, so it is what one client tells
// the next - and what a revision has to carry for the endpoints a public link is
// served under to accept it.
type xAttr struct {
	Common struct {
		// ModificationTime is when the file was last changed where it came from, in
		// the form every Proton client writes it. A stream came from nowhere and has
		// none.
		ModificationTime string `json:",omitempty"`
		Size             int64
		BlockSizes       []int
		Digests          struct{ SHA1 string }
	}
}

// xAttrTime is the shape a modification time is written in: what JavaScript's
// toISOString produces, which is what every other Proton client reads.
const xAttrTime = "2006-01-02T15:04:05.000Z07:00"

// encryptXAttr seals a file's record of itself to its node key, signed by
// whoever wrote the file.
func encryptXAttr(x xAttr, nodeKR, signKR *pgp.KeyRing) (string, error) {
	raw, err := json.Marshal(x)
	if err != nil {
		return "", err
	}
	enc, err := pgphelper.EncryptText(nodeKR, signKR, string(raw))
	if err != nil {
		return "", err
	}
	return enc.Armor()
}

func decryptXAttr(armored string, nodeKR *pgp.KeyRing) (*xAttr, error) {
	msg, err := pgp.NewPGPMessageFromArmored(armored)
	if err != nil {
		return nil, err
	}
	dec, err := pgphelper.Decrypt(nodeKR, nil, msg.Bytes(), pgp.Bytes)
	if err != nil {
		return nil, err
	}
	var x xAttr
	if err := json.Unmarshal(dec.Bytes(), &x); err != nil {
		return nil, err
	}
	return &x, nil
}

// genNodeHashKey makes the key a folder's children are named under, returning
// it both ways: as itself, for hashing the names of children written in the
// same breath, and sealed to the folder, which is how Proton is told about it.
func genNodeHashKey(nodeKR, signingKR *pgp.KeyRing) ([]byte, string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, "", err
	}
	hashKey := base64.StdEncoding.EncodeToString(raw)
	enc, err := pgphelper.EncryptText(nodeKR, signingKR, hashKey)
	if err != nil {
		return nil, "", err
	}
	armored, err := enc.Armor()
	if err != nil {
		return nil, "", err
	}
	return []byte(hashKey), armored, nil
}
