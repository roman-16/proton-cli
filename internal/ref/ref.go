// Package ref resolves a user-supplied reference to a single resource, producing
// the CLI's standard typed NotFound (exit 3) and Ambiguous (exit 4) errors.
// Centralizing this guarantees every service reports the same shapes for "no
// match" and "too many matches", and reads a reference the same way.
package ref

import "github.com/roman-16/proton-cli/internal/errs"

func Pick[T any](kind, r string, rows []T, id func(T) string, label func(T) string, named func(T) bool) (T, error) {
	var matches []T
	for _, row := range rows {
		if Names(id(row), r) {
			matches = append(matches, row)
		}
	}
	if len(matches) == 0 {
		for _, row := range rows {
			if named(row) {
				matches = append(matches, row)
			}
		}
	}
	var zero T
	switch len(matches) {
	case 0:
		return zero, &errs.NotFound{Kind: kind, Ref: r}
	case 1:
		return matches[0], nil
	default:
		cands := make([]errs.Candidate, 0, len(matches))
		for _, m := range matches {
			cands = append(cands, errs.Candidate{ID: id(m), Label: label(m)})
		}
		return zero, &errs.Ambiguous{Kind: kind, Ref: r, Candidates: cands}
	}
}

func Names(full, r string) bool {
	if full == r {
		return true
	}
	if !idShaped(r) {
		return false
	}
	fulls, _ := Split(full)
	parts, _ := Split(r)
	switch {
	case len(parts) == len(fulls):
		for i := range parts {
			if !Matches(fulls[i], parts[i]) {
				return false
			}
		}
		return true
	case len(parts) == 1:
		return Matches(fulls[len(fulls)-1], parts[0])
	}
	return false
}

func idShaped(r string) bool {
	parts, occurrence := Split(r)
	if occurrence != "" {
		return false
	}
	for _, p := range parts {
		if !Short(p) && !Full(p) {
			return false
		}
	}
	return true
}
