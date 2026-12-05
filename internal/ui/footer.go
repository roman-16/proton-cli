package ui

import (
	"fmt"
	"strings"

	"github.com/roman-16/proton-cli/internal/inflect"
)

type FooterSpec struct {
	Noun           string
	Count          int
	Total          int
	Page, PageSize int
	Limit          int
	Filtered       bool
}

const (
	Unknown = -1
	Unpaged = -1
)

func Footer(s FooterSpec) string {
	if s.Count == 0 {
		if s.Filtered {
			return "No " + s.Noun + " match."
		}
		return "No " + s.Noun + "."
	}
	paged := s.Page >= 0 && s.PageSize > 0 && s.Total > s.Count
	switch {
	case paged && (s.Page+1)*s.PageSize < s.Total:
		return fmt.Sprintf("%d of %d %s. Next page: --page %d", s.Count, s.Total, s.Noun, s.Page+1)
	case paged:
		return fmt.Sprintf("%d of %d %s. (last page)", s.Count, s.Total, s.Noun)
	case s.Limit > 0 && s.Count >= s.Limit:
		return Quantity(s.Count, s.Noun) + ". " + MoreMayExist
	}
	return Quantity(s.Count, s.Noun) + "."
}

const MoreMayExist = "More may exist; raise --limit, or pass 0 for no cap."

func Quantity(n int, plural string) string {
	if n == 1 {
		return "1 " + inflect.Singular(plural)
	}
	return fmt.Sprintf("%d %s", n, plural)
}

func Listing(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func Key(noun string) string { return strings.ReplaceAll(noun, " ", "_") }
