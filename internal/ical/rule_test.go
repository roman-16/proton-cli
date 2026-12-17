package ical

import "testing"

// A rule is edited as text so that reading and re-saving an event cannot rewrite
// a rule somebody else authored.
func TestRuleWithPreservesEverythingElseVerbatim(t *testing.T) {
	const rule = "FREQ=WEEKLY;WKST=SU;BYDAY=MO,TH;INTERVAL=2"
	if got := RuleWith(rule, "COUNT", "5"); got != rule+";COUNT=5" {
		t.Errorf("RuleWith = %q", got)
	}
	if got := RuleWith(rule+";COUNT=9", "COUNT", "5"); got != rule+";COUNT=5" {
		t.Errorf("RuleWith did not replace in place: %q", got)
	}
}

func TestRuleValueIsCaseInsensitive(t *testing.T) {
	if got := RuleValue("freq=weekly;count=3", "COUNT"); got != "3" {
		t.Errorf("RuleValue = %q", got)
	}
	if got := RuleValue("FREQ=WEEKLY", "COUNT"); got != "" {
		t.Errorf("RuleValue on an absent part = %q", got)
	}
}

func TestRuleWithoutRemovesOnlyWhatItIsAsked(t *testing.T) {
	got := RuleWithout("FREQ=WEEKLY;COUNT=3;UNTIL=20261231;INTERVAL=2", "COUNT", "UNTIL")
	if got != "FREQ=WEEKLY;INTERVAL=2" {
		t.Errorf("RuleWithout = %q", got)
	}
}

func TestRuleCountIgnoresANonNumericValue(t *testing.T) {
	if n := ruleCount("FREQ=WEEKLY;COUNT=oops"); n != 0 {
		t.Errorf("ruleCount = %d, want 0 for a value that is not a number", n)
	}
	if n := ruleCount("FREQ=WEEKLY;COUNT=12"); n != 12 {
		t.Errorf("ruleCount = %d", n)
	}
}

func TestParseRuleJudgesARuleBeforeItIsStored(t *testing.T) {
	good := map[string]string{
		"FREQ=WEEKLY;COUNT=10":         "FREQ=WEEKLY;COUNT=10",
		" rrule:freq=daily;interval=2": "FREQ=DAILY;INTERVAL=2",
		"":                             "",
	}
	for in, want := range good {
		if got, err := ParseRule(in); err != nil || got != want {
			t.Errorf("ParseRule(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{
		"FREQ=WEEKLY;COUNT=0",
		"FREQ=WEEKLY;COUNT=4;UNTIL=20270301T000000Z",
		"COUNT=4",
		"FREQ=WEEKLY;BYDAY=XX",
		"FREQ=WEEKLY;FREQ=DAILY",
		"FREQ=WEEKLY;COUNT=99999999999999999999",
		"FREQ=WEEKLY\nDTSTART:20270101",
	} {
		if _, err := ParseRule(bad); err == nil {
			t.Errorf("ParseRule(%q) accepted it", bad)
		}
	}
}
