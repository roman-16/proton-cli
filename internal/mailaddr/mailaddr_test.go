package mailaddr

import "testing"

func TestInternalFoldsEveryDomainTheProtonWay(t *testing.T) {
	cases := map[string]string{
		"J.Smith+news@Proton.me":   "jsmith@proton.me",
		"jean_du-pont@example.org": "jeandupont@example.org",
		"no-at-sign":               "no-at-sign",
	}
	for in, want := range cases {
		if got := Internal(in); got != want {
			t.Errorf("Internal(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGuessFollowsEachProvidersRules(t *testing.T) {
	cases := map[string]string{
		"Jean.Du_Pont+x@pm.me":       "jeandupont@pm.me",
		"j.smith+promo@gmail.com":    "jsmith@gmail.com",
		"j.smith@google.com":         "jsmith@google.com",
		"j.smith+promo@outlook.com":  "j.smith@outlook.com",
		"j.smith+promo@mail.ru":      "j.smith@mail.ru",
		"J.Smith+promo@corp.example": "j.smith+promo@corp.example",
		"jean.dupont@example.org":    "jean.dupont@example.org",
		" Camille@Example.ORG ":      "camille@example.org",
	}
	for in, want := range cases {
		if got := Guess(in); got != want {
			t.Errorf("Guess(%q) = %q, want %q", in, got, want)
		}
	}
}
