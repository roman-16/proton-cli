// Package credcheck asks whether a password appears in the public corpus of
// leaked credentials Proton publishes, without telling anybody the password.
//
// The corpus is split into buckets by the first six hexadecimal characters of a
// password's SHA-1, and a bucket holds the remaining thirty-four characters of
// every hash in it. So what is sent is the bucket - one of sixteen million - and
// what comes back is a list this machine matches against locally. Neither the
// password nor its whole hash ever leaves.
//
// SHA-1 is the corpus's index, not a security decision here. The password is not
// being stored, compared or authenticated against - it is being looked up, and a
// lookup has to use the key the index was built with, so no other algorithm can
// answer the question at all. Nothing rests on the hash being hard to invert or
// free of collisions, only on a bucket being too crowded to point at anybody.
//
// A static analyser reads "password into SHA-1" and reports weak password
// hashing. Both halves of that are true and the conclusion is not; there is
// nothing to harden, because the only alternative to this hash is not asking.
//
// It is the only thing in this CLI that talks to a host which is not the Proton
// API, so it takes its own client and holds no session: the corpus is public and
// answers an unauthenticated request.
package credcheck

import (
	"compress/gzip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/roman-16/proton-cli/internal/errs"
)

const Host = "credential-check.protonweb.com"

const base = "https://" + Host

const prefixLength = 6

const maxBucket = 8 << 20

func Compromised(ctx context.Context, client *http.Client, password string) (bool, error) {
	sum := sha1.Sum([]byte(password))
	hash := strings.ToUpper(hex.EncodeToString(sum[:]))
	prefix, suffix := hash[:prefixLength], hash[prefixLength:]

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, bucketURL(prefix), nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Add-Padding", "true")

	res, err := client.Do(req)
	if err != nil {
		var located *url.Error
		if errors.As(err, &located) {
			err = located.Err
		}
		return false, errs.Problemf("Couldn't reach %s: %v.", Host, err).Exit(5)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if res.StatusCode != http.StatusOK {
		return false, errs.Problemf("%s answered %s.", Host, res.Status).Exit(5)
	}

	found, err := holds(res.Body, suffix)
	if err != nil {
		if errors.Is(err, errOversized) {
			return false, err
		}
		return false, errs.Problemf("Couldn't read the answer from %s: %v.", Host, err).Exit(5)
	}
	return found, nil
}

var errOversized = fmt.Errorf("the bucket is larger than the %d bytes one can be", maxBucket)

type limited struct {
	r io.Reader
	n int
}

func (l *limited) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	l.n += n
	return n, err
}

func (l *limited) or(err error) error {
	if l.n > maxBucket {
		return errOversized
	}
	return err
}

func bucketURL(prefix string) string {
	return fmt.Sprintf("%s/split/sha1/%s/%s/%s/%s.gz",
		base, prefix[0:2], prefix[2:4], prefix[4:6], prefix)
}

func holds(body io.Reader, suffix string) (bool, error) {
	sealed := &limited{r: io.LimitReader(body, maxBucket+1)}
	gz, err := gzip.NewReader(sealed)
	if err != nil {
		return false, sealed.or(err)
	}
	defer func() { _ = gz.Close() }()
	text, err := io.ReadAll(io.LimitReader(gz, maxBucket+1))
	if err != nil {
		return false, sealed.or(err)
	}
	if len(text) > maxBucket || sealed.n > maxBucket {
		return false, errOversized
	}
	for line := range strings.Lines(string(text)) {
		candidate, _, _ := strings.Cut(strings.TrimSpace(line), ":")
		if strings.EqualFold(candidate, suffix) {
			return true, nil
		}
	}
	return false, nil
}
