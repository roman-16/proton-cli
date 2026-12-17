package ical

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/teambition/rrule-go"
)

type rulePart struct{ key, value string }

func ruleParts(rule string) []rulePart {
	var out []rulePart
	for _, part := range strings.Split(rule, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		out = append(out, rulePart{key: strings.TrimSpace(key), value: value})
	}
	return out
}

func joinRule(parts []rulePart) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, p.key+"="+p.value)
	}
	return strings.Join(out, ";")
}

func RuleValue(rule, key string) string {
	for _, p := range ruleParts(rule) {
		if strings.EqualFold(p.key, key) {
			return p.value
		}
	}
	return ""
}

func RuleWith(rule, key, value string) string {
	parts := ruleParts(rule)
	for i := range parts {
		if strings.EqualFold(parts[i].key, key) {
			parts[i].value = value
			return joinRule(parts)
		}
	}
	return joinRule(append(parts, rulePart{key: key, value: value}))
}

func RuleWithout(rule string, keys ...string) string {
	parts := ruleParts(rule)
	kept := parts[:0]
	for _, p := range parts {
		drop := false
		for _, k := range keys {
			if strings.EqualFold(p.key, k) {
				drop = true
				break
			}
		}
		if !drop {
			kept = append(kept, p)
		}
	}
	return joinRule(kept)
}

func ruleCount(rule string) int {
	n, err := strconv.ParseUint(RuleValue(rule, "COUNT"), 10, 31)
	if err != nil {
		return 0
	}
	return int(n)
}

func ParseRule(input string) (string, error) {
	rule := strings.ToUpper(strings.TrimSpace(input))
	rule = strings.TrimPrefix(rule, "RRULE:")
	if rule == "" {
		return "", nil
	}
	if strings.ContainsAny(rule, "\r\n") || strings.Contains(rule, "DTSTART") {
		return "", fmt.Errorf("give the rule alone, as FREQ=WEEKLY;COUNT=10")
	}
	seen := map[string]bool{}
	for _, part := range strings.Split(rule, ";") {
		key, value, ok := strings.Cut(part, "=")
		if !ok || key == "" || value == "" {
			return "", fmt.Errorf("%q is not a KEY=VALUE part", part)
		}
		if seen[key] {
			return "", fmt.Errorf("%s is given twice", key)
		}
		seen[key] = true
		if key == "COUNT" || key == "INTERVAL" {
			if n, err := strconv.ParseUint(value, 10, 31); err != nil || n == 0 {
				return "", fmt.Errorf("%s must be a whole number of at least 1", key)
			}
		}
	}
	if !seen["FREQ"] {
		return "", fmt.Errorf("FREQ is missing, as in FREQ=WEEKLY")
	}
	if seen["COUNT"] && seen["UNTIL"] {
		return "", fmt.Errorf("COUNT and UNTIL can't be used together")
	}
	if _, err := rrule.StrToROption(rule); err != nil {
		return "", err
	}
	return rule, nil
}
