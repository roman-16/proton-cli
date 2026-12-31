package pass

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/roman-16/proton-cli/internal/account/keys"
	"github.com/roman-16/proton-cli/internal/crypto/aead"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/proton"
	pb "github.com/roman-16/proton-cli/internal/service/pass/proto"
)

type keyDoer struct {
	body  []byte
	err   error
	paths []string
}

func (d *keyDoer) Do(context.Context, proton.Request) (*proton.Response, error) { return nil, nil }

func (d *keyDoer) Decode(_ context.Context, r proton.Request, out any) error {
	d.paths = append(d.paths, r.Path)
	if d.err != nil {
		return d.err
	}
	return json.Unmarshal(d.body, out)
}

func latestKeyJSON(t *testing.T, shareKey, itemKey []byte, rotation int) []byte {
	t.Helper()
	wrapped, err := aead.Encrypt(shareKey, itemKey, []byte(aead.TagItemKey))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(map[string]any{"Key": map[string]any{
		"Key":         base64.StdEncoding.EncodeToString(wrapped),
		"KeyRotation": rotation,
	}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLatestItemKeyReturnsTheKeyItOpenedAndItsOwnRotation(t *testing.T) {
	shareKey := vaultKey()
	itemKey := make([]byte, 32)
	for i := range itemKey {
		itemKey[i] = byte(255 - i)
	}
	d := &keyDoer{body: latestKeyJSON(t, shareKey, itemKey, 4)}
	sk := &shareKeys{keys: map[int][]byte{2: make([]byte, 32), 4: shareKey}}

	got, rotation, err := New(d, testKeys(nil)).latestItemKey(context.Background(), sk, "share", "item")
	if err != nil {
		t.Fatal(err)
	}
	if rotation != 4 {
		t.Errorf("rotation = %d, want the one the key came with", rotation)
	}
	if string(got) != string(itemKey) {
		t.Error("the key returned is not the key that was wrapped")
	}
	ct, err := aead.Encrypt(got, []byte("content"), []byte(aead.TagItemContent))
	if err != nil {
		t.Fatal(err)
	}
	back, err := aead.Decrypt(itemKey, ct, []byte(aead.TagItemContent))
	if err != nil || string(back) != "content" {
		t.Errorf("content encrypted with the returned key does not open with it: %v", err)
	}
}

func TestLatestItemKeyRefusesWhatItCannotOpen(t *testing.T) {
	shareKey := vaultKey()
	itemKey := make([]byte, 32)

	t.Run("a rotation the share has no key for", func(t *testing.T) {
		d := &keyDoer{body: latestKeyJSON(t, shareKey, itemKey, 9)}
		sk := &shareKeys{keys: map[int][]byte{1: shareKey}}
		if _, _, err := New(d, testKeys(nil)).latestItemKey(context.Background(), sk, "share", "item"); err == nil {
			t.Error("accepted a rotation with no matching share key")
		}
	})

	t.Run("a key wrapped to a different share key", func(t *testing.T) {
		d := &keyDoer{body: latestKeyJSON(t, shareKey, itemKey, 1)}
		sk := &shareKeys{keys: map[int][]byte{1: make([]byte, 32)}}
		if _, _, err := New(d, testKeys(nil)).latestItemKey(context.Background(), sk, "share", "item"); err == nil {
			t.Error("accepted a key it could not open")
		}
	})

	t.Run("a key that is not base64", func(t *testing.T) {
		body, _ := json.Marshal(map[string]any{"Key": map[string]any{"Key": "not base64!!", "KeyRotation": 1}})
		d := &keyDoer{body: body}
		sk := &shareKeys{keys: map[int][]byte{1: shareKey}}
		if _, _, err := New(d, testKeys(nil)).latestItemKey(context.Background(), sk, "share", "item"); err == nil {
			t.Error("accepted a key that is not base64")
		}
	})

	t.Run("a request that failed", func(t *testing.T) {
		d := &keyDoer{err: context.DeadlineExceeded}
		sk := &shareKeys{keys: map[int][]byte{1: shareKey}}
		if _, _, err := New(d, testKeys(nil)).latestItemKey(context.Background(), sk, "share", "item"); err == nil {
			t.Error("a failed request was treated as an answer")
		}
	})
}

func TestIdentityFieldsRoundTripThroughTheDeclaration(t *testing.T) {
	values := make(map[string]string, len(IdentityFields))
	for i, f := range IdentityFields {
		values[f.Flag] = fmt.Sprintf("value-%d", i)
	}

	idn := buildIdentity(values)
	got := readIdentity(idn)
	if len(got) != len(IdentityFields) {
		t.Fatalf("wrote %d fields and read back %d", len(IdentityFields), len(got))
	}
	for flag, want := range values {
		if got[flag] != want {
			t.Errorf("%s round-tripped as %q, want %q", flag, got[flag], want)
		}
	}
}

func TestIdentityFieldsAreDistinct(t *testing.T) {
	seenFlag := map[string]bool{}
	for _, f := range IdentityFields {
		if seenFlag[f.Flag] {
			t.Errorf("two identity fields both use --%s", f.Flag)
		}
		seenFlag[f.Flag] = true
		if f.Label == "" {
			t.Errorf("--%s has no label", f.Flag)
		}
	}
	for _, f := range IdentityFields {
		idn := buildIdentity(map[string]string{f.Flag: "only-this"})
		for _, other := range IdentityFields {
			if other.Flag == f.Flag {
				continue
			}
			if other.Get(idn) != "" {
				t.Errorf("setting --%s also set --%s; they share a storage slot",
					f.Flag, other.Flag)
			}
		}
	}
}

func TestAPatchChangesOnlyWhatItNames(t *testing.T) {
	it := &pb.Item{Content: &pb.Content{Content: &pb.Content_Identity{
		Identity: buildIdentity(map[string]string{"first-name": "Jane", "city": "Vienna", "phone": "+43 1"}),
	}}}
	if err := applyPatch(it, Patch{Identity: map[string]string{"city": "Graz"}, Clear: []string{"phone"}}); err != nil {
		t.Fatal(err)
	}
	got := readIdentity(it.GetContent().GetIdentity())
	if got["city"] != "Graz" || got["first-name"] != "Jane" || got["phone"] != "" {
		t.Errorf("identity = %v, want the city changed, the phone gone and the first name kept", got)
	}
}

func TestAClearedFieldIsEmptied(t *testing.T) {
	it := &pb.Item{
		Metadata: &pb.Metadata{Name: "Bank", Note: "codes"},
		Content: &pb.Content{Content: &pb.Content_Login{Login: &pb.ItemLogin{
			ItemUsername: "roman", Password: "s3cret", TotpUri: "otpauth://totp/x?secret=JBSWY3DP", Urls: []string{"bank.at"},
		}}},
		ExtraFields: []*pb.ExtraField{{FieldName: "Security question"}, {FieldName: "PIN hint"}},
	}
	patch := Patch{Clear: []string{"note", "totp-uri", "url"}, RemoveFields: []string{"Security question"}}
	if err := applyPatch(it, patch); err != nil {
		t.Fatal(err)
	}
	l := it.GetContent().GetLogin()
	if it.GetMetadata().GetNote() != "" || l.GetTotpUri() != "" || len(l.GetUrls()) != 0 {
		t.Errorf("note %q, totp %q, urls %v: want all three gone", it.GetMetadata().GetNote(), l.GetTotpUri(), l.GetUrls())
	}
	if l.GetItemUsername() != "roman" || l.GetPassword() != "s3cret" || it.GetMetadata().GetName() != "Bank" {
		t.Error("clearing three fields changed one that was not named")
	}
	if len(it.GetExtraFields()) != 1 || it.GetExtraFields()[0].GetFieldName() != "PIN hint" {
		t.Errorf("fields = %v, want only PIN hint left", it.GetExtraFields())
	}
	if err := applyPatch(it, Patch{RemoveFields: []string{"Security question"}}); err == nil {
		t.Error("removing a field the item does not have went through")
	}
}

func TestOnlyTheTrashIsSearchedForWhatToRestore(t *testing.T) {
	const hiddenID = "hiddenhiddenhiddenhidd"
	vault := vaultKey()
	stored := func(id, name, url, alias string, state int) map[string]any {
		item, err := sealItem(vault, 1, "", &pb.Item{
			Metadata: &pb.Metadata{Name: name},
			Content:  &pb.Content{Content: &pb.Content_Login{Login: &pb.ItemLogin{Urls: []string{url}}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		item["ItemID"], item["State"], item["AliasEmail"] = id, state, alias
		return item
	}
	held := map[string][]map[string]any{
		"work": {
			stored("active", "GitHub", "", "", activeState),
			stored("bank", "Bank", "https://bank.example", "", trashedState),
			stored("mail-1", "Mail one", "", "one@passmail.net", trashedState),
			stored("mail-2", "Mail two", "", "", trashedState),
		},
		"archive": {stored(hiddenID, "Old router", "", "", trashedState)},
	}
	answers := map[string]func(out any) error{}
	serve := func(path string, body any) {
		answers[path] = func(out any) error {
			raw, err := json.Marshal(body)
			if err != nil {
				return err
			}
			return json.Unmarshal(raw, out)
		}
	}
	for share, items := range held {
		serve("/pass/v1/share/"+share+"/item", map[string]any{"Items": map[string]any{"RevisionsData": items}})
		for _, item := range items {
			serve(fmt.Sprintf("/pass/v1/share/%s/item/%s", share, item["ItemID"]), map[string]any{"Item": item})
		}
	}
	s := New(&answeringDoer{shareDoer: &shareDoer{shares: archiveHiddenWorkVisible}, answers: answers}, testKeys(&keys.Unlocked{}))
	answers["/pass/v1/share/work/item/deleted"] = func(any) error {
		return &proton.APIError{HTTPStatus: 422, Code: 2501, Message: "Item does not exist"}
	}
	for share := range held {
		_, _ = s.shareKeys.Do(share, func() (*shareKeys, error) { return &shareKeys{keys: map[int][]byte{1: vault}}, nil })
	}

	for _, tc := range []struct{ name, shareID, reference, want string }{
		{"a name", "", "bank", "bank"},
		{"a website", "", "bank.example", "bank"},
		{"an alias", "", "one@passmail.net", "mail-1"},
		{"the ID of an item in a hidden vault", "", hiddenID, hiddenID},
		{"both halves of a reference", "work", "bank", "bank"},
	} {
		if got, err := s.ResolveTrashed(t.Context(), tc.shareID, tc.reference); err != nil || got.ItemID != tc.want {
			t.Errorf("%s: %q, %v; want %q", tc.name, got.ItemID, err, tc.want)
		}
	}
	for _, tc := range []struct{ name, shareID, reference string }{
		{"a name only an active item has", "", "GitHub"},
		{"a name in a hidden vault", "", "Old router"},
		{"an active item, by reference", "work", "active"},
		{"an item deleted for good, by reference", "work", "deleted"},
	} {
		_, err := s.ResolveTrashed(t.Context(), tc.shareID, tc.reference)
		var missing *errs.NotFound
		if want := fmt.Sprintf("No item in the trash matching %q.", tc.reference); !errors.As(err, &missing) || err.Error() != want {
			t.Errorf("%s: %v, want %s", tc.name, err, want)
		}
	}
	_, err := s.ResolveTrashed(t.Context(), "", "mail")
	var ambiguous *errs.Ambiguous
	if !errors.As(err, &ambiguous) || len(ambiguous.Candidates) != 2 {
		t.Errorf("a name two items have: %v, want both offered", err)
	}
}
