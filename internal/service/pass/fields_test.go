package pass

import (
	"slices"
	"testing"
)

func TestAFieldBelongsToTheTypesThatHaveIt(t *testing.T) {
	for _, tc := range []struct {
		itemType string
		fields   []string
		want     []string
	}{
		{"note", []string{"name", "note", "field"}, nil},
		{"note", []string{"password", "username", "password"}, []string{"password", "username"}},
		{"login", []string{"username", "email", "url", "password", "totp-uri"}, nil},
		{"wifi", []string{"password", "ssid", "username"}, []string{"username"}},
		{"identity", []string{"email", "passport-number"}, nil},
		{"login", []string{"passport-number", "mailbox"}, []string{"passport number", "mailbox"}},
		{"alias", []string{"mailbox", "display-name", "simplelogin-note", "note"}, nil},
	} {
		if got := Lacking(tc.itemType, tc.fields); !slices.Equal(got, tc.want) {
			t.Errorf("a %s given %v lacks %v, want %v", tc.itemType, tc.fields, got, tc.want)
		}
	}
}

func TestEveryIdentityFieldIsAnIdentitys(t *testing.T) {
	for _, f := range IdentityFields {
		if !slices.Contains(Holders(f.Flag), "identity") {
			t.Errorf("--%s is not one an identity takes", f.Flag)
		}
	}
}
