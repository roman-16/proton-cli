package pass

import (
	"slices"
	"strings"
)

type typedField struct {
	label string
	types []string
}

var typedFields = func() map[string]typedField {
	out := map[string]typedField{
		"cvv":              {"security code", []string{"credit-card"}},
		"display-name":     {"display name", []string{"alias"}},
		"email":            {"email address", []string{"login", "identity"}},
		"expiry":           {"expiry date", []string{"credit-card"}},
		"holder":           {"cardholder name", []string{"credit-card"}},
		"mailbox":          {"mailbox", []string{"alias"}},
		"note":             {"note", nil},
		"number":           {"card number", []string{"credit-card"}},
		"password":         {"password", []string{"login", "wifi"}},
		"pin":              {"PIN", []string{"credit-card"}},
		"private-key":      {"private key", []string{"ssh-key"}},
		"public-key":       {"public key", []string{"ssh-key"}},
		"security":         {"Wi-Fi security", []string{"wifi"}},
		"simplelogin-note": {"SimpleLogin note", []string{"alias"}},
		"ssid":             {"network name", []string{"wifi"}},
		"totp-uri":         {"two-factor secret", []string{"login"}},
		"url":              {"URLs", []string{"login"}},
		"username":         {"username", []string{"login"}},
	}
	for _, f := range IdentityFields {
		if _, shared := out[f.Flag]; !shared {
			out[f.Flag] = typedField{strings.ToLower(f.Label), []string{"identity"}}
		}
	}
	return out
}()

func Lacking(itemType string, fields []string) []string {
	var out []string
	for _, field := range fields {
		f, typed := typedFields[field]
		if !typed || f.types == nil || slices.Contains(f.types, itemType) || slices.Contains(out, f.label) {
			continue
		}
		out = append(out, f.label)
	}
	return out
}

func Holders(field string) []string { return typedFields[field].types }

func FieldLabel(field string) string { return typedFields[field].label }
