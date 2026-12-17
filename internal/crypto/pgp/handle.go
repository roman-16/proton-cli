package pgp

import (
	"sync"

	"github.com/ProtonMail/gopenpgp/v3/constants"
	gopenpgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/ProtonMail/gopenpgp/v3/profile"
)

// The profile is the one Proton's own clients use, so what is written here is
// what they write.
var handle = gopenpgp.PGPWithProfile(profile.ProtonV1())

// go-crypto checks a key's self-signatures the first time the key is used and
// stores the verdict on the key without a lock, so two goroutines using one key
// race. Every use of a key goes through here, one at a time.
var keyUse sync.Mutex

func Use[T any](do func(*gopenpgp.PGPHandle) (T, error)) (T, error) {
	keyUse.Lock()
	defer keyUse.Unlock()
	return do(handle)
}

func Inspect[T any](look func() T) T {
	keyUse.Lock()
	defer keyUse.Unlock()
	return look()
}

func GenerateSessionKey() (*gopenpgp.SessionKey, error) { return handle.GenerateSessionKey() }

func LockKey(key *gopenpgp.Key, passphrase []byte) (*gopenpgp.Key, error) {
	keyUse.Lock()
	defer keyUse.Unlock()
	return handle.LockKey(key, passphrase)
}

// GenerateKey makes a key the way Proton's clients make one for an address,
// a calendar or a Drive node.
func GenerateKey(name, email string) (*gopenpgp.Key, error) {
	return handle.KeyGeneration().AddUserId(name, email).New().GenerateKey()
}

func EncryptText(to, signer *gopenpgp.KeyRing, text string) (*gopenpgp.PGPMessage, error) {
	keyUse.Lock()
	defer keyUse.Unlock()
	enc, err := handle.Encryption().Recipients(to).SigningKeys(signer).Utf8().New()
	if err != nil {
		return nil, err
	}
	return enc.Encrypt([]byte(text))
}

func EncryptBinary(to, signer *gopenpgp.KeyRing, data []byte) (*gopenpgp.PGPMessage, error) {
	keyUse.Lock()
	defer keyUse.Unlock()
	enc, err := handle.Encryption().Recipients(to).SigningKeys(signer).New()
	if err != nil {
		return nil, err
	}
	return enc.Encrypt(data)
}

func EncryptTextWithSessionKey(sk *gopenpgp.SessionKey, signer *gopenpgp.KeyRing, text string) ([]byte, error) {
	keyUse.Lock()
	defer keyUse.Unlock()
	enc, err := handle.Encryption().SessionKey(sk).SigningKeys(signer).Utf8().New()
	if err != nil {
		return nil, err
	}
	msg, err := enc.Encrypt([]byte(text))
	if err != nil {
		return nil, err
	}
	return msg.BinaryDataPacket(), nil
}

func EncryptBinaryWithSessionKey(sk *gopenpgp.SessionKey, signer *gopenpgp.KeyRing, data []byte) ([]byte, error) {
	keyUse.Lock()
	defer keyUse.Unlock()
	enc, err := handle.Encryption().SessionKey(sk).SigningKeys(signer).New()
	if err != nil {
		return nil, err
	}
	msg, err := enc.Encrypt(data)
	if err != nil {
		return nil, err
	}
	return msg.BinaryDataPacket(), nil
}

func EncryptSessionKey(to *gopenpgp.KeyRing, sk *gopenpgp.SessionKey) ([]byte, error) {
	keyUse.Lock()
	defer keyUse.Unlock()
	enc, err := handle.Encryption().Recipients(to).New()
	if err != nil {
		return nil, err
	}
	return enc.EncryptSessionKey(sk)
}

func DecryptSessionKey(kr *gopenpgp.KeyRing, keyPacket []byte) (*gopenpgp.SessionKey, error) {
	keyUse.Lock()
	defer keyUse.Unlock()
	dec, err := handle.Decryption().DecryptionKeys(kr).New()
	if err != nil {
		return nil, err
	}
	return dec.DecryptSessionKey(keyPacket)
}

func EncryptSessionKeyWithPassword(password []byte, sk *gopenpgp.SessionKey) ([]byte, error) {
	enc, err := handle.Encryption().Password(password).New()
	if err != nil {
		return nil, err
	}
	return enc.EncryptSessionKey(sk)
}

func DecryptSessionKeyWithPassword(password, keyPacket []byte) (*gopenpgp.SessionKey, error) {
	dec, err := handle.Decryption().Password(password).New()
	if err != nil {
		return nil, err
	}
	return dec.DecryptSessionKey(keyPacket)
}

func Decrypt(kr, verifier *gopenpgp.KeyRing, message []byte, encoding int8) (*gopenpgp.VerifiedDataResult, error) {
	keyUse.Lock()
	defer keyUse.Unlock()
	dec, err := handle.Decryption().DecryptionKeys(kr).VerificationKeys(verifier).New()
	if err != nil {
		return nil, err
	}
	return dec.Decrypt(message, encoding)
}

func DecryptText(kr, verifier *gopenpgp.KeyRing, message []byte, encoding int8) (*gopenpgp.VerifiedDataResult, error) {
	keyUse.Lock()
	defer keyUse.Unlock()
	dec, err := handle.Decryption().DecryptionKeys(kr).VerificationKeys(verifier).Utf8().New()
	if err != nil {
		return nil, err
	}
	return dec.Decrypt(message, encoding)
}

func SignatureError(res *gopenpgp.VerifiedDataResult, verifier *gopenpgp.KeyRing) error {
	if err := res.SignatureError(); err != nil {
		return err
	}
	if signer := res.SignedByKey(); signer != nil && verifier != nil {
		for _, key := range verifier.GetKeys() {
			if key.GetFingerprint() == signer.GetFingerprint() {
				return nil
			}
		}
	}
	return gopenpgp.SignatureVerificationError{Status: constants.SIGNATURE_NO_VERIFIER, Message: "No matching signature"}
}

func DecryptWithSessionKey(sk *gopenpgp.SessionKey, dataPacket []byte) ([]byte, error) {
	dec, err := handle.Decryption().SessionKey(sk).New()
	if err != nil {
		return nil, err
	}
	res, err := dec.Decrypt(dataPacket, gopenpgp.Bytes)
	if err != nil {
		return nil, err
	}
	return res.Bytes(), nil
}

func DecryptTextWithSessionKey(sk *gopenpgp.SessionKey, dataPacket []byte) (string, error) {
	dec, err := handle.Decryption().SessionKey(sk).Utf8().New()
	if err != nil {
		return "", err
	}
	res, err := dec.Decrypt(dataPacket, gopenpgp.Bytes)
	if err != nil {
		return "", err
	}
	return res.String(), nil
}

func EncryptTextWithPassword(password []byte, text string) (string, error) {
	enc, err := handle.Encryption().Password(password).Utf8().New()
	if err != nil {
		return "", err
	}
	msg, err := enc.Encrypt([]byte(text))
	if err != nil {
		return "", err
	}
	return msg.Armor()
}

func DecryptTextWithPassword(password []byte, armored string) (string, error) {
	dec, err := handle.Decryption().Password(password).Utf8().New()
	if err != nil {
		return "", err
	}
	res, err := dec.Decrypt([]byte(armored), gopenpgp.Armor)
	if err != nil {
		return "", err
	}
	return res.String(), nil
}

func DecryptWithPassword(password, message []byte, encoding int8) ([]byte, error) {
	dec, err := handle.Decryption().Password(password).New()
	if err != nil {
		return nil, err
	}
	res, err := dec.Decrypt(message, encoding)
	if err != nil {
		return nil, err
	}
	return res.Bytes(), nil
}

func SignText(kr *gopenpgp.KeyRing, text string, encoding int8) ([]byte, error) {
	return SignTextInContext(kr, text, nil, encoding)
}

func SignTextInContext(kr *gopenpgp.KeyRing, text string, context *gopenpgp.SigningContext, encoding int8) ([]byte, error) {
	keyUse.Lock()
	defer keyUse.Unlock()
	signer, err := handle.Sign().SigningKeys(kr).SigningContext(context).Detached().Utf8().New()
	if err != nil {
		return nil, err
	}
	return signer.Sign([]byte(text), encoding)
}

func SignTextArmored(kr *gopenpgp.KeyRing, text string) (string, error) {
	sig, err := SignText(kr, text, gopenpgp.Armor)
	return string(sig), err
}

func SignBinary(kr *gopenpgp.KeyRing, data []byte, encoding int8) ([]byte, error) {
	return SignBinaryInContext(kr, data, nil, encoding)
}

func SignBinaryInContext(kr *gopenpgp.KeyRing, data []byte, context *gopenpgp.SigningContext, encoding int8) ([]byte, error) {
	keyUse.Lock()
	defer keyUse.Unlock()
	signer, err := handle.Sign().SigningKeys(kr).SigningContext(context).Detached().New()
	if err != nil {
		return nil, err
	}
	return signer.Sign(data, encoding)
}

func SignBinaryArmored(kr *gopenpgp.KeyRing, data []byte) (string, error) {
	sig, err := SignBinary(kr, data, gopenpgp.Armor)
	return string(sig), err
}

func VerifyText(kr *gopenpgp.KeyRing, text string, signature []byte, encoding int8) error {
	return VerifyTextInContext(kr, text, signature, encoding, nil)
}

func VerifyTextInContext(kr *gopenpgp.KeyRing, text string, signature []byte, encoding int8, context *gopenpgp.VerificationContext) error {
	keyUse.Lock()
	defer keyUse.Unlock()
	verifier, err := handle.Verify().VerificationKeys(kr).VerificationContext(context).Utf8().New()
	if err != nil {
		return err
	}
	res, err := verifier.VerifyDetached([]byte(text), signature, encoding)
	if err != nil {
		return err
	}
	return res.SignatureError()
}

func VerifyBinary(kr *gopenpgp.KeyRing, data, signature []byte, encoding int8) error {
	return VerifyBinaryInContext(kr, data, signature, encoding, nil)
}

func VerifyBinaryInContext(kr *gopenpgp.KeyRing, data, signature []byte, encoding int8, context *gopenpgp.VerificationContext) error {
	keyUse.Lock()
	defer keyUse.Unlock()
	verifier, err := handle.Verify().VerificationKeys(kr).VerificationContext(context).New()
	if err != nil {
		return err
	}
	res, err := verifier.VerifyDetached(data, signature, encoding)
	if err != nil {
		return err
	}
	return res.SignatureError()
}
