package mailaddr

import "strings"

var protonDomains = []string{"protonmail.com", "protonmail.ch", "pm.me", "proton.me"}

var gmailDomains = []string{"gmail.com", "googlemail.com", "google.com"}

var plusDomains = []string{"hotmail.com", "hotmail.co.uk", "hotmail.fr", "outlook.com", "yandex.ru", "mail.ru"}

func Internal(email string) string {
	local, domain, ok := split(email)
	if !ok {
		return strings.ToLower(email)
	}
	local = strings.NewReplacer(".", "", "-", "", "_", "").Replace(withoutPlus(local))
	return strings.ToLower(local) + "@" + strings.ToLower(domain)
}

func Guess(email string) string {
	local, domain, ok := split(email)
	if !ok {
		return strings.ToLower(email)
	}
	domain = strings.ToLower(domain)
	switch {
	case contains(protonDomains, domain):
		return Internal(email)
	case contains(gmailDomains, domain):
		return strings.ToLower(strings.ReplaceAll(withoutPlus(local), ".", "")) + "@" + domain
	case contains(plusDomains, domain):
		return strings.ToLower(withoutPlus(local)) + "@" + domain
	}
	return strings.ToLower(local) + "@" + domain
}

func split(email string) (local, domain string, ok bool) {
	email = strings.TrimSpace(email)
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return "", "", false
	}
	return email[:at], email[at+1:], true
}

func withoutPlus(local string) string {
	local, _, _ = strings.Cut(local, "+")
	return local
}

func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}
