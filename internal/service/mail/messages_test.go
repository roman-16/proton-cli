package mail

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	pgp "github.com/ProtonMail/gopenpgp/v3/crypto"
	"github.com/roman-16/proton-cli/internal/account/keys"
	pgphelper "github.com/roman-16/proton-cli/internal/crypto/pgp"
	"github.com/roman-16/proton-cli/internal/proton"
)

// Proton says what it made of a message in the flags of every envelope it sends,
// which is a bit position each. Reading the wrong one would report the wrong
// verdict about the honesty of somebody's mail, so each is pinned to the value
// the web client reads (MESSAGE_FLAGS in WebClients).
func TestVerdictsReadTheFlagsProtonSets(t *testing.T) {
	tests := []struct {
		name  string
		flags int64
		want  verdict
	}{
		{"an ordinary message carries no verdict", 0, verdict{}},
		{"dmarc failure", 1 << 26, verdict{dmarcFailed: true}},
		{"marked legitimate", 1 << 27, verdict{markedLegitimate: true}},
		{"flagged as phishing", 1 << 30, verdict{phishing: true}},
		{"flagged as suspicious", 1 << 33, verdict{suspicious: true}},
		{
			"phishing the reader has overruled",
			1<<30 | 1<<27,
			verdict{phishing: true, markedLegitimate: true},
		},
		{
			"every verdict at once, beside flags that mean other things",
			1<<1 | 1<<9 | 1<<26 | 1<<27 | 1<<30 | 1<<33,
			verdict{dmarcFailed: true, markedLegitimate: true, phishing: true, suspicious: true},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := verdicts(tc.flags); got != tc.want {
				t.Errorf("verdicts(%d) = %+v, want %+v", tc.flags, got, tc.want)
			}
		})
	}
}

// A listing row carries the verdict, which is what lets a listing mark a flagged
// message without asking Proton for anything more.
func TestToMessageCarriesTheVerdict(t *testing.T) {
	m := toMessage(rawListMessage{ID: "1", Flags: 1<<26 | 1<<30})
	if !m.DMARCFailed || !m.Phishing {
		t.Errorf("toMessage lost the verdict: %+v", m)
	}
	if m.MarkedLegitimate || m.Suspicious {
		t.Errorf("toMessage invented a verdict: %+v", m)
	}
}

// Flagged is what a reader is warned about, and the overrule reaches only half
// of it: saying a message is legitimate settles what the filters thought, and
// says nothing about a domain that would not vouch for it.
func TestFlaggedRespectsWhatAnOverruleCanSettle(t *testing.T) {
	tests := []struct {
		name string
		msg  Message
		want bool
	}{
		{"nothing against it", Message{}, false},
		{"phishing", Message{Phishing: true}, true},
		{"suspicious", Message{Suspicious: true}, true},
		{"phishing, overruled", Message{Phishing: true, MarkedLegitimate: true}, false},
		{"dmarc failed", Message{DMARCFailed: true}, true},
		{
			"dmarc failed, and the filters overruled",
			Message{DMARCFailed: true, Phishing: true, MarkedLegitimate: true},
			true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.msg.Flagged(); got != tc.want {
				t.Errorf("Flagged() = %v, want %v", got, tc.want)
			}
		})
	}
}

// openBody is the only thing that decrypts a body, so what it does when it
// cannot is what every reader inherits: an error to decide about, never a
// sentence standing where the message should be.
func TestOpenBodyReportsWhyItCouldNotOpenABody(t *testing.T) {
	kr := genMailKeyRing(t)
	other := genMailKeyRing(t)
	enc, err := pgphelper.EncryptText(kr, nil, "secret body")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	armored, err := enc.Armor()
	if err != nil {
		t.Fatalf("GetArmored: %v", err)
	}

	rings := func(kr *pgp.KeyRing) *keys.Unlocked {
		return &keys.Unlocked{
			Addresses: []keys.Address{{ID: "addr-1"}},
			AddrKRs:   map[string]keys.Rings{"addr-1": {Read: kr, Write: kr}},
		}
	}
	s := New(&fakeDoer{}, testKeys(nil))
	msg := rawMessage{ID: "m1", AddressID: "addr-1", Body: armored}

	t.Run("the body it can open", func(t *testing.T) {
		body, _, err := s.openBody(context.Background(), rings(kr), msg, false)
		if err != nil {
			t.Fatalf("openBody: %v", err)
		}
		if body != "secret body" {
			t.Errorf("body = %q", body)
		}
	})

	t.Run("a key that does not open it", func(t *testing.T) {
		_, _, err := s.openBody(context.Background(), rings(other), msg, false)
		if err == nil {
			t.Fatal("a body that would not decrypt came back as text")
		}
		if !strings.Contains(err.Error(), "decrypt message") {
			t.Errorf("err = %v, want it to say what failed", err)
		}
	})

	t.Run("no key at all", func(t *testing.T) {
		_, _, err := s.openBody(context.Background(), &keys.Unlocked{}, msg, false)
		if err == nil {
			t.Fatal("a message with no key to try came back as text")
		}
	})

	t.Run("a body that is not a PGP message", func(t *testing.T) {
		_, _, err := s.openBody(context.Background(), rings(kr), rawMessage{ID: "m2", AddressID: "addr-1", Body: "not armour"}, false)
		if err == nil {
			t.Fatal("a body that is not a message came back as text")
		}
	})
}

// The fallback is the first address that has keys, for a message whose own
// address this account no longer holds.
func TestOpenBodyFallsBackToTheFirstAddress(t *testing.T) {
	kr := genMailKeyRing(t)
	enc, err := pgphelper.EncryptText(kr, nil, "body")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	armored, err := enc.Armor()
	if err != nil {
		t.Fatalf("GetArmored: %v", err)
	}
	u := &keys.Unlocked{
		Addresses: []keys.Address{{ID: "addr-1"}},
		AddrKRs:   map[string]keys.Rings{"addr-1": {Read: kr, Write: kr}},
	}
	s := New(&fakeDoer{}, testKeys(nil))

	body, _, err := s.openBody(context.Background(), u, rawMessage{AddressID: "gone", Body: armored}, false)
	if err != nil {
		t.Fatalf("openBody: %v", err)
	}
	if body != "body" {
		t.Errorf("body = %q, want the message opened under the first address", body)
	}
}

// Reading one message is the one place a body that will not open is a failure:
// this is the message somebody asked for, and there is nothing else in the
// answer. A sentence standing in for it would be quoted, exported and piped as
// though it were the message.
func TestReadFailsOnABodyItCannotOpen(t *testing.T) {
	api := &recordingAPI{message: encryptedMessage(t, genMailKeyRing(t), "secret", mimeTypePlain)}
	s := New(api, testKeys(unlockedRings("addr-1", genMailKeyRing(t))))

	msg, err := s.Read(context.Background(), "m1")
	if err == nil {
		t.Fatalf("Read returned a message whose body never opened: %q", msg.Body)
	}
	if !strings.Contains(err.Error(), "decrypt") {
		t.Errorf("err = %v, want it to name what failed", err)
	}
}

// A decrypted message carries what Proton made of it, so the screen and the JSON
// have something to say it from.
func TestAsFullCarriesTheVerdict(t *testing.T) {
	full := asFull(rawMessage{ID: "m1", Flags: 1<<33 | 1<<27}, "body", "")
	if !full.Suspicious || !full.MarkedLegitimate {
		t.Errorf("asFull lost the verdict: %+v", full)
	}
	if full.Flagged() {
		t.Error("a suspicious message the reader overruled is still reported as flagged")
	}
	if !full.SpamFlagged() {
		t.Error("the filters' own verdict disappeared once it was overruled")
	}
}

func TestATabIsAskedForBesideTheInbox(t *testing.T) {
	q := listQuery(ListOptions{Folder: labelSocial}, false)
	if got := q["LabelID[]"]; !reflect.DeepEqual(got, []string{labelInbox, labelSocial}) {
		t.Errorf("LabelID[] = %v, want the inbox and the tab", got)
	}
	if q.Has("LabelID") {
		t.Errorf("a tab also sent LabelID=%q", q.Get("LabelID"))
	}
	if q := listQuery(ListOptions{Folder: labelArchive}, false); q.Get("LabelID") != labelArchive || q.Has("LabelID[]") {
		t.Errorf("a folder is asked for alone, got %v", q)
	}
}

// senderKeysAPI answers the key lookup for a sender with the keys given, each
// with the flags its owner's list carries.
type senderKeysAPI struct{ keys []map[string]any }

func (a senderKeysAPI) Do(context.Context, proton.Request) (*proton.Response, error) {
	return &proton.Response{Status: 200, Body: []byte(`{"Code":1000}`)}, nil
}

func (a senderKeysAPI) Decode(_ context.Context, req proton.Request, out any) error {
	if req.Path != "/core/v4/keys/all" {
		return nil
	}
	answer, err := json.Marshal(map[string]any{"Code": 1000, "Address": map[string]any{"Keys": a.keys}})
	if err != nil {
		return err
	}
	return json.Unmarshal(answer, out)
}

// A signature by a key its owner marked compromised is one Proton's clients do
// not take as theirs, so it reads as invalid rather than as verified - and one by
// a key nobody vouches for either way stays unverified.
func TestASignatureByACompromisedKeyIsInvalid(t *testing.T) {
	address := genMailKeyRing(t)
	trusted, compromised, stranger := genMailKeyRing(t), genMailKeyRing(t), genMailKeyRing(t)
	public := func(kr *pgp.KeyRing) string {
		armored, err := kr.GetKeys()[0].GetArmoredPublicKey()
		if err != nil {
			t.Fatalf("GetArmoredPublicKey: %v", err)
		}
		return armored
	}
	s := &Service{C: senderKeysAPI{keys: []map[string]any{
		{"PublicKey": public(trusted), "Primary": 1, "Flags": 3},
		{"PublicKey": public(compromised), "Primary": 0, "Flags": 0},
	}}}
	u := &keys.Unlocked{AddrKRs: map[string]keys.Rings{"address": {Read: address, Write: address}}}

	for _, tc := range []struct {
		name   string
		signer *pgp.KeyRing
		want   pgphelper.VerifyResult
	}{
		{"a trusted key", trusted, pgphelper.Verified},
		{"a compromised key", compromised, pgphelper.Invalid},
		{"a key the sender does not publish", stranger, pgphelper.Unverified},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sealed, err := pgphelper.EncryptText(address, tc.signer, "the body")
			if err != nil {
				t.Fatalf("Encrypt: %v", err)
			}
			armored, err := sealed.Armor()
			if err != nil {
				t.Fatalf("GetArmored: %v", err)
			}
			body, verdict, err := s.openBody(context.Background(), u, rawMessage{
				AddressID: "address", Body: armored, Sender: map[string]any{"Address": "jane@proton.me"},
			}, true)
			if err != nil {
				t.Fatalf("openBody: %v", err)
			}
			if body != "the body" || verdict != tc.want {
				t.Errorf("opened %q as %s, want the body as %s", body, verdict, tc.want)
			}
		})
	}
}

type folderDoer struct {
	kind  string
	rows  []rawListMessage
	asked []url.Values
	then  func(b *folderDoer, served string)
}

func (b *folderDoer) Do(context.Context, proton.Request) (*proton.Response, error) {
	return nil, errors.New("folderDoer only decodes")
}

func (b *folderDoer) Decode(_ context.Context, r proton.Request, out any) error {
	b.asked = append(b.asked, r.Query)
	key := func(m rawListMessage) int64 {
		if r.Query.Get("Sort") == "Size" {
			return m.Size
		}
		return m.Time
	}
	rows := slices.Clone(b.rows)
	slices.SortFunc(rows, func(x, y rawListMessage) int {
		return cmp.Or(cmp.Compare(key(y), key(x)), strings.Compare(y.ID, x.ID))
	})
	number := func(name string) int {
		n, _ := strconv.Atoi(r.Query.Get(name))
		return n
	}
	start, size := number("Page")*number("PageSize"), number("PageSize")
	if id := r.Query.Get("AnchorID"); id != "" {
		anchor := int64(number("Anchor"))
		start, size = len(rows), number("Limit")
		for i, m := range rows {
			if key(m) < anchor || (key(m) == anchor && m.ID < id) {
				start = i
				break
			}
		}
	}
	start = min(start, len(rows))
	page := rows[start:min(start+size, len(rows))]
	raw, err := json.Marshal(map[string]any{"Total": len(rows), b.kind: page})
	if err != nil {
		return err
	}
	if b.then != nil {
		b.then(b, page[0].ID)
		b.then = nil
	}
	return json.Unmarshal(raw, out)
}

func filled(kind string, n int) *folderDoer {
	b := &folderDoer{kind: kind}
	for i := range n {
		b.rows = append(b.rows, rawListMessage{ID: fmt.Sprintf("id-%04d", i), Time: int64(1000 + i/3), Size: int64(i % 7)})
	}
	return b
}

func TestAListingMissesNothingWhenTheFolderChangesUnderIt(t *testing.T) {
	const held = 400
	removal := func(b *folderDoer, served string) {
		b.rows = slices.DeleteFunc(b.rows, func(m rawListMessage) bool { return m.ID == served })
	}
	arrival := func(b *folderDoer, _ string) {
		b.rows = append(b.rows, rawListMessage{ID: "id-9999", Time: 9000, Size: 9})
	}
	list := map[string]func(*folderDoer, ListOptions) ([]string, int, error){
		"Messages": func(b *folderDoer, opts ListOptions) ([]string, int, error) {
			rows, total, err := New(b, testKeys(nil)).List(t.Context(), opts)
			ids := make([]string, 0, len(rows))
			for _, m := range rows {
				ids = append(ids, m.ID)
			}
			return ids, total, err
		},
		"Conversations": func(b *folderDoer, opts ListOptions) ([]string, int, error) {
			rows, total, err := New(b, testKeys(nil)).ConversationsList(t.Context(), opts)
			ids := make([]string, 0, len(rows))
			for _, c := range rows {
				ids = append(ids, c.ID)
			}
			return ids, total, err
		},
	}
	for kind, read := range list {
		for change, then := range map[string]func(*folderDoer, string){"nothing": nil, "a removal": removal, "an arrival": arrival} {
			for _, sort := range SortKeys() {
				b := filled(kind, held)
				b.then = then
				ids, total, err := read(b, ListOptions{Sort: sort})
				if err != nil {
					t.Fatalf("%s, %s, by %s: %v", kind, change, sort, err)
				}
				seen := map[string]int{}
				for _, id := range ids {
					seen[id]++
				}
				if len(ids) != held || len(seen) != held || total != held {
					t.Errorf("%s, %s, by %s: %d rows, %d of them different, total %d; want %d of each",
						kind, change, sort, len(ids), len(seen), total, held)
				}
			}
		}
	}
}

func TestAListingContinuesFromItsLastRow(t *testing.T) {
	b := filled("Messages", 200)
	if _, _, err := New(b, testKeys(nil)).List(t.Context(), ListOptions{Unread: true}); err != nil {
		t.Fatal(err)
	}
	if len(b.asked) != 2 {
		t.Fatalf("asked %d times, want 2", len(b.asked))
	}
	first, second := b.asked[0], b.asked[1]
	if first.Get("Page") != "0" || first.Get("PageSize") != "150" || first.Has("AnchorID") {
		t.Errorf("first = %v", first)
	}
	if second.Has("Page") || second.Get("AnchorID") != "id-0050" || second.Get("Limit") != "150" || second.Get("Unread") != "1" {
		t.Errorf("second = %v, want the same predicates from the last row on", second)
	}
}
