package otp

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"hash"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Unreadable struct{ Reason string }

func (e *Unreadable) Error() string { return "the TOTP secret is " + e.Reason }

// Proton's defaults, from OTP_DEFAULTS in its own client. A URI that states none
// of these means all of them.
const (
	defaultAlgorithm = "SHA1"
	defaultDigits    = 6
	defaultPeriod    = 30
)

type Secret struct {
	Key       []byte
	Algorithm string
	Digits    int
	Period    int
	Issuer    string
	Label     string
}

func Parse(raw string) (*Secret, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, &Unreadable{Reason: "empty"}
	}
	if !strings.HasPrefix(strings.ToLower(raw), "otpauth:") {
		key, err := decodeSecret(raw)
		if err != nil {
			return nil, err
		}
		return &Secret{
			Key: key, Algorithm: defaultAlgorithm,
			Digits: defaultDigits, Period: defaultPeriod,
		}, nil
	}

	u, err := url.Parse(raw)
	if err != nil {
		return nil, &Unreadable{Reason: "not an otpauth:// URI"}
	}
	q := u.Query()
	key, err := decodeSecret(q.Get("secret"))
	if err != nil {
		return nil, err
	}
	s := &Secret{
		Key:       key,
		Algorithm: defaultAlgorithm,
		Digits:    defaultDigits,
		Period:    defaultPeriod,
		Issuer:    q.Get("issuer"),
	}
	if a := strings.ToUpper(strings.TrimSpace(q.Get("algorithm"))); a != "" {
		s.Algorithm = a
	}
	if n, err := strconv.Atoi(q.Get("digits")); err == nil && n > 0 {
		s.Digits = n
	}
	if n, err := strconv.Atoi(q.Get("period")); err == nil && n > 0 {
		s.Period = n
	}
	path := strings.TrimPrefix(u.Path, "/")
	if decoded, err := url.PathUnescape(path); err == nil {
		path = decoded
	}
	if issuer, label, found := strings.Cut(path, ":"); found {
		s.Label = strings.TrimSpace(label)
		if s.Issuer == "" {
			s.Issuer = strings.TrimSpace(issuer)
		}
	} else {
		s.Label = strings.TrimSpace(path)
	}
	return s, nil
}

func decodeSecret(raw string) ([]byte, error) {
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '_', '\t', '\n':
			return -1
		}
		return r
	}, raw)
	cleaned = strings.TrimRight(cleaned, "=")
	if cleaned == "" {
		return nil, &Unreadable{Reason: "empty"}
	}
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).
		DecodeString(strings.ToUpper(cleaned))
	if err != nil {
		return nil, &Unreadable{Reason: "not valid base32"}
	}
	return key, nil
}

type Code struct {
	Code    string `json:"code"`
	Expires int    `json:"expires_in_seconds"`
}

func (s *Secret) At(t time.Time) (Code, error) {
	counter := uint64(t.Unix()) / uint64(s.Period)
	mac, err := s.mac()
	if err != nil {
		return Code{}, err
	}
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)
	mac.Write(buf[:])
	sum := mac.Sum(nil)

	// RFC 6238 dynamic truncation: the low nibble of the last byte says where to
	// read the four bytes from.
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	mod := uint32(math.Pow10(s.Digits))
	remaining := s.Period - int(uint64(t.Unix())%uint64(s.Period))
	return Code{
		Code:    fmt.Sprintf("%0*d", s.Digits, value%mod),
		Expires: remaining,
	}, nil
}

func (s *Secret) Now() (Code, error) { return s.At(time.Now()) }

func (s *Secret) mac() (hash.Hash, error) {
	switch s.Algorithm {
	case "SHA1", "":
		return hmac.New(sha1.New, s.Key), nil
	case "SHA256":
		return hmac.New(sha256.New, s.Key), nil
	case "SHA512":
		return hmac.New(sha512.New, s.Key), nil
	}
	return nil, fmt.Errorf("unsupported TOTP algorithm %q", s.Algorithm)
}
