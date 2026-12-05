package passfile

import (
	"slices"
	"strings"
	"testing"

	"github.com/roman-16/proton-cli/internal/otp"
)

func TestWhatASingleIdentifierIs(t *testing.T) {
	cases := []struct{ value, email, username string }{
		{"jane@example.test", "jane@example.test", ""},
		{"jane.doe@sub.example.co.uk", "jane.doe@sub.example.co.uk", ""},
		{"jane", "", "jane"},
		{"@nobody", "", "@nobody"},
		{"jane@localhost", "", "jane@localhost"},
		{"jane doe@example.test", "", "jane doe@example.test"},
		{"", "", ""},
	}
	for _, c := range cases {
		email, username := identifier(c.value)
		if email != c.email || username != c.username {
			t.Errorf("%q split into (%q, %q), want (%q, %q)",
				c.value, email, username, c.email, c.username)
		}
	}
}

func TestAnItemWithNoNameIsCalledAfterItsSite(t *testing.T) {
	cases := []struct{ name, url, want string }{
		{"GitHub", "https://github.com/login", "GitHub"},
		{"", "https://github.com/login", "github.com"},
		{"", "github.com", "github.com"},
		{"", "", "Unnamed item"},
		{"  ", "", "Unnamed item"},
	}
	for _, c := range cases {
		entry := item{Name: c.name, URLs: []string{c.url}}.login()
		if entry.Name != c.want {
			t.Errorf("a login called %q for %q came back as %q", c.name, c.url, entry.Name)
		}
	}
}

func TestEveryKindOfItemHasAName(t *testing.T) {
	empty := item{}
	for _, entry := range []Entry{
		empty.note(), empty.card(), empty.identity(),
		empty.sshKey(), empty.wifi(), empty.custom(),
	} {
		if !strings.HasPrefix(entry.Name, "Unnamed ") {
			t.Errorf("a %s with no name came back as %q", entry.Kind, entry.Name)
		}
	}
}

func TestWhatASecretBecomes(t *testing.T) {
	uri := "otpauth://totp/GitHub:jane?secret=JBSWY3DPEHPK3PXP&period=30"
	in := item{Name: "x"}
	if got := in.totpURI(uri); got != uri {
		t.Errorf("a URI came back as %q", got)
	}

	for _, bare := range []string{"jbsw y3dp-ehpk_3pxp", "JBSWY3DPEHPK3PXP===="} {
		in := item{Name: "GitHub"}
		got := in.totpURI(bare)
		if got == "" || len(in.lost) > 0 {
			t.Fatalf("%q was dropped: %v", bare, in.lost)
		}
		secret, err := otp.Parse(got)
		if err != nil {
			t.Fatalf("what came out is not a secret: %v", err)
		}
		if secret.Label != "GitHub" {
			t.Errorf("the code is labelled %q", secret.Label)
		}
		for _, want := range []string{"secret=JBSWY3DPEHPK3PXP", "digits=6", "period=30"} {
			if !strings.Contains(got, want) {
				t.Errorf("%q leaves out %q", got, want)
			}
		}
		if strings.Contains(got, "%3D") {
			t.Errorf("%q keeps the padding", got)
		}
	}

	for _, value := range []string{"", "   "} {
		in := item{Name: "x"}
		if got := in.totpURI(value); got != "" || len(in.lost) > 0 {
			t.Errorf("%q was stored as %q, lost %v", value, got, in.lost)
		}
	}
}

func TestASecretThatIsNoSecretIsNamedAsLost(t *testing.T) {
	in := item{Name: "GitHub", TOTP: "not a secret at all!", Fields: []Field{{Name: "Backup", Value: "!!", TOTP: true}}}
	entry := in.login()
	if got := entry.Item.GetContent().GetLogin().GetTotpUri(); got != "" {
		t.Errorf("the login's TOTP was stored as %q", got)
	}
	if want := []string{"not valid base32", "not valid base32"}; !slices.Equal(entry.LostTOTP, want) {
		t.Errorf("LostTOTP = %v, want %v", entry.LostTOTP, want)
	}
}

func TestTheSameAddressTwiceIsOne(t *testing.T) {
	entry := item{Name: "x", URLs: []string{
		"https://example.test", "https://example.test", "", "  ", "https://other.test",
	}}.login()
	if got := LoginURLs(entry.Item.GetContent().GetLogin()); len(got) != 2 {
		t.Errorf("the URLs came back as %v", got)
	}
}

func TestAnEmptyFieldIsNotKept(t *testing.T) {
	entry := item{Name: "x", Fields: []Field{
		{Name: "", Value: ""},
		{Name: "Ticket", Value: "T-1"},
		{Name: "Blank", Value: ""},
	}}.note()
	if got := entry.Item.GetExtraFields(); len(got) != 2 {
		t.Errorf("the fields came back as %v", got)
	}
}
