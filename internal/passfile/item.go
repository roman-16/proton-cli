package passfile

import (
	"errors"
	"net/url"
	"strings"

	"github.com/roman-16/proton-cli/internal/otp"
	pb "github.com/roman-16/proton-cli/internal/service/pass/proto"
)

type item struct {
	Name       string
	Note       string
	Fields     []Field
	Trashed    bool
	CreateTime int64
	ModifyTime int64

	Email    string
	Username string
	Password string
	TOTP     string
	URLs     []string
	Modes    map[string]pb.AutofillUrl_Mode

	Holder string
	Number string
	CVV    string
	Expiry string
	PIN    string

	PrivateKey string
	PublicKey  string

	SSID     string
	Security pb.WifiSecurity

	Identity *pb.ItemIdentity
	Sections []*pb.CustomSection
	Alias    string

	lost []string
}

type Field struct {
	Name   string
	Value  string
	Hidden bool
	TOTP   bool
}

func (in item) entry(kind string, content *pb.Content) Entry {
	out := &pb.Item{
		Metadata:    &pb.Metadata{Name: in.Name, Note: in.Note},
		Content:     content,
		ExtraFields: in.extraFields(in.Fields),
	}
	return Entry{
		Item: out, Kind: kind, Name: in.Name,
		Trashed:    in.Trashed,
		CreateTime: in.CreateTime, ModifyTime: in.ModifyTime,
		AliasEmail: in.Alias,
		LostTOTP:   in.lost,
	}
}

func (in item) login() Entry {
	urls := cleanURLs(in.URLs)
	in.Name = named(in.Name, hostOf(urls), "Unnamed item")
	login := &pb.ItemLogin{
		ItemEmail:    in.Email,
		ItemUsername: in.Username,
		Password:     in.Password,
		TotpUri:      in.totpURI(in.TOTP),
	}
	rules := make([]URLRule, 0, len(urls))
	for _, u := range urls {
		rules = append(rules, URLRule{Value: u, Mode: in.Modes[u]})
	}
	SetLoginURLs(login, rules)
	return in.entry("login", &pb.Content{Content: &pb.Content_Login{Login: login}})
}

func (in item) note() Entry {
	in.Name = named(in.Name, "", "Unnamed note")
	return in.entry("note", &pb.Content{Content: &pb.Content_Note{Note: &pb.ItemNote{}}})
}

func (in item) card() Entry {
	in.Name = named(in.Name, "", "Unnamed credit card")
	return in.entry("credit-card", &pb.Content{Content: &pb.Content_CreditCard{CreditCard: &pb.ItemCreditCard{
		CardholderName:     in.Holder,
		Number:             in.Number,
		VerificationNumber: in.CVV,
		ExpirationDate:     in.Expiry,
		Pin:                in.PIN,
	}}})
}

func (in item) identity() Entry {
	in.Name = named(in.Name, "", "Unnamed identity")
	idn := in.Identity
	if idn == nil {
		idn = &pb.ItemIdentity{}
	}
	return in.entry("identity", &pb.Content{Content: &pb.Content_Identity{Identity: idn}})
}

func (in item) sshKey() Entry {
	in.Name = named(in.Name, "", "Unnamed SSH key")
	return in.entry("ssh-key", &pb.Content{Content: &pb.Content_SshKey{SshKey: &pb.ItemSSHKey{
		PrivateKey: in.PrivateKey, PublicKey: in.PublicKey, Sections: in.Sections,
	}}})
}

func (in item) wifi() Entry {
	in.Name = named(in.Name, "", "Unnamed Wi-Fi network")
	return in.entry("wifi", &pb.Content{Content: &pb.Content_Wifi{Wifi: &pb.ItemWifi{
		Ssid: in.SSID, Password: in.Password, Security: in.Security, Sections: in.Sections,
	}}})
}

func (in item) custom() Entry {
	in.Name = named(in.Name, "", "Unnamed custom item")
	return in.entry("custom", &pb.Content{Content: &pb.Content_Custom{Custom: &pb.ItemCustom{Sections: in.Sections}}})
}

func (in *item) extraFields(fields []Field) []*pb.ExtraField {
	var out []*pb.ExtraField
	for _, f := range fields {
		if f.Name == "" && f.Value == "" {
			continue
		}
		out = append(out, in.extraField(f))
	}
	return out
}

func (in *item) extraField(f Field) *pb.ExtraField {
	switch {
	case f.TOTP:
		return &pb.ExtraField{FieldName: f.Name, Content: &pb.ExtraField_Totp{Totp: &pb.ExtraTotp{TotpUri: in.totpURI(f.Value)}}}
	case f.Hidden:
		return &pb.ExtraField{FieldName: f.Name, Content: &pb.ExtraField_Hidden{Hidden: &pb.ExtraHiddenField{Content: f.Value}}}
	}
	return textField(f.Name, f.Value)
}

func textField(name, value string) *pb.ExtraField {
	return &pb.ExtraField{FieldName: name, Content: &pb.ExtraField_Text{Text: &pb.ExtraTextField{Content: value}}}
}

func (in *item) section(name string, fields []Field) []*pb.CustomSection {
	built := in.extraFields(fields)
	if len(built) == 0 {
		return nil
	}
	return []*pb.CustomSection{{SectionName: name, SectionFields: built}}
}

func named(name, fallback, unnamed string) string {
	for _, candidate := range []string{strings.TrimSpace(name), fallback} {
		if candidate != "" {
			return candidate
		}
	}
	return unnamed
}

func identifier(value string) (email, username string) {
	value = strings.TrimSpace(value)
	if isEmail(value) {
		return value, ""
	}
	return "", value
}

func isEmail(value string) bool {
	local, domain, found := strings.Cut(value, "@")
	if !found || local == "" || strings.ContainsAny(value, " \t") {
		return false
	}
	host, _, _ := strings.Cut(domain, ".")
	return host != "" && strings.Contains(domain, ".") && !strings.HasSuffix(domain, ".")
}

func cleanURLs(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range in {
		u := strings.TrimSpace(raw)
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	return out
}

func hostOf(urls []string) string {
	for _, raw := range urls {
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			return u.Hostname()
		}
	}
	return ""
}

func (in *item) totpURI(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if _, err := otp.Parse(value); err != nil {
		reason := err.Error()
		var unreadable *otp.Unreadable
		if errors.As(err, &unreadable) {
			reason = unreadable.Reason
		}
		in.lost = append(in.lost, reason)
		return ""
	}
	if strings.HasPrefix(strings.ToLower(value), "otpauth:") {
		return value
	}
	secret := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '_', '\t', '\n', '=':
			return -1
		}
		return r
	}, value)
	label := in.Name
	if label == "" {
		label = "Proton Pass"
	}
	q := url.Values{}
	q.Set("secret", strings.ToUpper(secret))
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return "otpauth://totp/" + url.PathEscape(label) + "?" + q.Encode()
}
