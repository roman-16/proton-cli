package keys

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp/packet"
	openpgp "github.com/ProtonMail/go-crypto/openpgp/v2"
	"github.com/ProtonMail/gopenpgp/v3/armor"
	"github.com/ProtonMail/gopenpgp/v3/constants"
	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/mailaddr"
	"github.com/roman-16/proton-cli/internal/proton"
	"github.com/roman-16/proton-cli/internal/skip"
)

// Keeping an address's earlier key lists checkable once its primary changes.
//
// Key Transparency keeps every list an address has published, and the account's
// own audit checks each one against the key that signed it. A list signed by a
// key the address later deletes or marks compromised is one nothing can check
// any more, so when the primary changes Proton's clients sign the address's
// earlier lists again with the new primary, dated when the old one signed them
// (resignSKLWithPrimaryKey, packages/key-transparency/lib/shared). Only the lists
// published since the last epoch the account verified are asked for: the ones
// before it are already vouched for.
//
// It is best effort, as it is for Proton's clients. The change it follows has
// already been made, and a list that keeps its first signature stays checkable
// for as long as the key that made it lasts.

// verifiedEpochContext is the notation an account signs the epoch it verified
// under. Mirrors KT_VE_VERIFICATION_CONTEXT in WebClients
// (packages/key-transparency/lib/constants/constants.ts).
const verifiedEpochContext = "key-transparency.verified-epoch.1"

type pastList struct {
	Data      string
	Signature string
	Revision  int
}

func (u *Unlocked) resignHistory(ctx context.Context, c proton.Doer, addr Address, former, current []*pgp.Key) {
	after := u.verifiedRevision(ctx, c, addr)
	var r struct{ SignedKeyLists []pastList }
	if err := c.Decode(ctx, proton.Request{
		Method: "GET", Path: "/core/v4/keys/signedkeylists",
		Query: proton.Query("AfterRevision", strconv.Itoa(after), "Identifier", mailaddr.Internal(addr.Email)),
	}, &r); err != nil {
		// Recorded and not counted: the change this follows has been made, and
		// the earlier lists keep the signatures they had.
		slog.DebugContext(ctx, "keys: the address's earlier key lists could not be fetched",
			"kind", string(skip.KindAddress), "reason", string(skip.Unreadable), "ref", addr.ID, "error", err.Error())
		return
	}
	signers := openpgp.EntityList{}
	for _, k := range former {
		signers = append(signers, k.GetEntity())
	}
	var resigned int
	for _, list := range r.SignedKeyLists {
		if list.Data == "" || list.Signature == "" {
			continue
		}
		at := pgphelper.Inspect(func() pastSigning {
			signed, ok := signedAt(signers, list)
			return pastSigning{signed, ok}
		})
		signed, ok := at.when, at.ok
		if !ok || createdAfter(current, signed) {
			continue
		}
		signature, err := signKeyList(list.Data, current, func() time.Time { return signed })
		if err != nil {
			slog.DebugContext(ctx, "keys: an earlier key list could not be signed again",
				"kind", string(skip.KindAddress), "reason", string(skip.Unlockable), "ref", addr.ID, "error", err.Error())
			continue
		}
		if err := c.Decode(ctx, proton.Request{
			Method: "PUT", Path: "/core/v4/keys/signedkeylists/signature",
			Body: map[string]any{"AddressID": addr.ID, "Revision": list.Revision, "Signature": signature},
		}, nil); err != nil {
			slog.DebugContext(ctx, "keys: Proton refused an earlier key list's new signature",
				"kind", string(skip.KindAddress), "reason", string(skip.Unreadable), "ref", addr.ID, "error", err.Error())
			continue
		}
		resigned++
	}
	slog.DebugContext(ctx, "keys: signed earlier key lists again",
		"ref", addr.ID, "count", len(r.SignedKeyLists), "keys_resigned", resigned)
}

func (u *Unlocked) verifiedRevision(ctx context.Context, c proton.Doer, addr Address) int {
	var r struct{ Data, Signature string }
	if err := c.Decode(ctx, proton.Request{
		Method: "GET", Path: "/kt/v1/verifiedepoch/" + addr.ID,
	}, &r); err != nil {
		// Recorded and not counted: with no verified epoch every earlier list is
		// asked for, which is what Proton's clients ask for too.
		slog.DebugContext(ctx, "keys: no verified epoch for the address",
			"kind", string(skip.KindAddress), "reason", string(skip.Unreadable), "ref", addr.ID, "error", err.Error())
		return 0
	}
	err := pgphelper.VerifyTextInContext(u.UserKR, r.Data, []byte(r.Signature), pgp.Armor,
		pgp.NewVerificationContext(verifiedEpochContext, true, 0))
	var epoch struct{ Revision int }
	if err == nil {
		err = json.Unmarshal([]byte(r.Data), &epoch)
	}
	if err != nil {
		// Recorded and not counted: an epoch the account's own keys do not vouch
		// for is one a password reset left behind, and every earlier list is asked
		// for instead.
		slog.DebugContext(ctx, "keys: the address's verified epoch is not the account's",
			"kind", string(skip.KindAddress), "reason", string(skip.Undecryptable), "ref", addr.ID, "error", err.Error())
		return 0
	}
	return epoch.Revision
}

type pastSigning struct {
	when time.Time
	ok   bool
}

func signedAt(signers openpgp.EntityList, list pastList) (time.Time, bool) {
	signature, err := armor.Unarmor(list.Signature)
	if err != nil {
		return time.Time{}, false
	}
	config := &packet.Config{
		Time:           func() time.Time { return time.Time{} },
		KnownNotations: map[string]bool{constants.SignatureContextName: true},
	}
	sig, _, err := openpgp.VerifyDetachedSignature(signers,
		strings.NewReader(list.Data), bytes.NewReader(signature), config)
	if err != nil || sig == nil {
		return time.Time{}, false
	}
	return sig.CreationTime, true
}

func createdAfter(keys []*pgp.Key, moment time.Time) bool {
	for _, k := range keys {
		if k.GetEntity().PrimaryKey.CreationTime.After(moment) {
			return true
		}
	}
	return false
}
