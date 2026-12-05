package live

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/roman-16/proton-cli/tests/account"
)

// The domains an alias can be made on: Proton's own, and a domain of the
// account's own, which a plan gates.

// Every domain is listed whatever state it is in: Proton's own with no state to
// be in, and a custom one with the next thing its owner has to do.
func TestPassSettingsDomainsListReportsEveryState(t *testing.T) {
	lane(t)
	stdout := runOKPaid(t, "pass", "settings", "domains", "list")
	for _, header := range []string{"DOMAIN", "DEFAULT", "CUSTOM", "STATUS", "ALIASES"} {
		assertContains(t, stdout, header)
	}
	var protons int
	for _, row := range runJSONArrayPaid(t, "pass", "settings", "domains", "list") {
		d, _ := row.(map[string]interface{})
		custom, _ := d["custom"].(bool)
		if !custom {
			protons++
			if d["status"] != nil || d["id"] != nil {
				t.Errorf("one of Proton's domains carries a state or a number of its own: %v", d)
			}
			continue
		}
		switch d["status"] {
		case "active", "unverified", "unconfigured":
		default:
			t.Errorf("a custom domain came back in a state nothing declares: %v", d["status"])
		}
	}
	if protons == 0 {
		t.Fatal("no domain of Proton's was offered, so no alias could be made")
	}
}

// The default domain is written on the account, and put back exactly as it was
// found: chosen again where one was chosen, and unchosen again where none was.
func TestPassSettingsDomainsDefault(t *testing.T) {
	lane(t)
	var current, offered string
	for _, row := range runJSONArrayPaid(t, "pass", "settings", "domains", "list") {
		d, _ := row.(map[string]interface{})
		name, _ := d["domain"].(string)
		if isDefault, _ := d["default"].(bool); isDefault {
			current = name
		}
		if custom, _ := d["custom"].(bool); !custom && offered == "" {
			offered = name
		}
	}
	if current != "" {
		runOKPaid(t, "pass", "settings", "domains", "update", "--default", current)
		if !domainIsDefault(t, current) {
			t.Errorf("%s stopped being the default for having been chosen again", current)
		}
		return
	}
	if offered == "" {
		t.Fatal("no domain of Proton's was offered, so none could be made the default")
	}
	runOKPaid(t, "pass", "settings", "domains", "update", "--default", offered)
	// Only while it is still chosen: the test unchooses it itself, and asking
	// again would be refused for describing nothing.
	cleanup(t, "Leave no default alias domain chosen: proton pass settings domains update --default=false "+offered,
		func() error {
			current, err := defaultAliasDomain()
			if err != nil || current != offered {
				return err
			}
			_, stderr, code, err := runAs(account.Paid, nil, "--yes",
				"pass", "settings", "domains", "update", "--default=false", offered)
			if err != nil {
				return err
			}
			if code != 0 {
				return fmt.Errorf("exit %d: %s", code, stderr)
			}
			return nil
		})
	if !domainIsDefault(t, offered) {
		t.Errorf("%s was chosen and is not the default", offered)
	}
	runOKPaid(t, "pass", "settings", "domains", "update", "--default=false", offered)
	if domainIsDefault(t, offered) {
		t.Errorf("%s was unchosen and is still the default", offered)
	}
}

// Unchoosing a domain that is not the default is a command line that describes
// nothing, and is refused as one.
func TestPassSettingsDomainsOnlyTheDefaultCanBeUnchosen(t *testing.T) {
	lane(t)
	var other string
	for _, row := range runJSONArrayPaid(t, "pass", "settings", "domains", "list") {
		d, _ := row.(map[string]interface{})
		isDefault, _ := d["default"].(bool)
		custom, _ := d["custom"].(bool)
		if !isDefault && !custom {
			other, _ = d["domain"].(string)
			break
		}
	}
	if other == "" {
		t.Fatal("every domain of Proton's is the default, which should not be possible")
	}
	_, stderr, code := runPaid(t, "--yes", "pass", "settings", "domains", "update", "--default=false", other)
	if code != 1 {
		t.Errorf("unchoosing a domain that is not the default exits %d, want 1", code)
	}
	if !strings.Contains(stderr, "is not the default domain") {
		t.Errorf("the refusal does not say the domain is not the default: %s", truncateOutput(stderr))
	}
}

// domainIsDefault reads whether a domain is the one new aliases take.
func domainIsDefault(t *testing.T, name string) bool {
	t.Helper()
	current, err := defaultAliasDomain()
	if err != nil {
		t.Fatalf("could not read which domain is the default: %v", err)
	}
	return current == name
}

// defaultAliasDomain is the domain new aliases take, or "" when none is chosen.
// It has no *testing.T so a cleanup can ask it too.
func defaultAliasDomain() (string, error) {
	stdout, stderr, code, err := runAs(account.Paid, nil, "--output", "json",
		"pass", "settings", "domains", "list")
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", fmt.Errorf("exit %d: %s", code, stderr)
	}
	var data struct {
		Domains []struct {
			Domain  string `json:"domain"`
			Default bool   `json:"default"`
		} `json:"domains"`
	}
	if err := json.Unmarshal([]byte(stdout), &data); err != nil {
		return "", err
	}
	for _, d := range data.Domains {
		if d.Default {
			return d.Domain, nil
		}
	}
	return "", nil
}

// An account with no plan cannot bring a domain of its own, and is told what is
// missing before anything is sent to Proton about the domain.
func TestPassSettingsDomainsNeedAPlan(t *testing.T) {
	lane(t)
	name := testID() + ".example.com"
	_, stderr, code := run(t, "--yes", "pass", "settings", "domains", "create", name)
	if code != 1 {
		t.Errorf("a free account adding a custom domain exits %d, want 1", code)
	}
	if !strings.Contains(stderr, "need a paid Pass plan") {
		t.Errorf("the refusal does not say what is missing: %s", truncateOutput(stderr))
	}
}
