// Package gitignore decides which paths a list of gitignore patterns leaves out,
// with git's own rules: the last pattern that matches decides, and nothing
// below a folder that is left out can be brought back.
package gitignore

import (
	"fmt"
	"regexp"
	"strings"
)

type Matcher struct{ rules []rule }

type rule struct {
	re      *regexp.Regexp
	negate  bool
	dirOnly bool
}

func New(patterns []string) (*Matcher, error) {
	m := &Matcher{}
	for _, line := range patterns {
		r, ok, err := compile(line)
		if err != nil {
			return nil, err
		}
		if ok {
			m.rules = append(m.rules, r)
		}
	}
	return m, nil
}

// Check says what is wrong with a pattern, or nothing.
func Check(pattern string) error {
	_, _, err := compile(pattern)
	return err
}

// Excluded reports whether path, relative and slash-separated, is left out.
func (m *Matcher) Excluded(path string, isDir bool) bool {
	if m == nil || len(m.rules) == 0 {
		return false
	}
	parts := strings.Split(path, "/")
	for i := 1; i < len(parts); i++ {
		if m.matches(strings.Join(parts[:i], "/"), true) {
			return true
		}
	}
	return m.matches(path, isDir)
}

func (m *Matcher) matches(path string, isDir bool) bool {
	excluded := false
	for _, r := range m.rules {
		if r.dirOnly && !isDir {
			continue
		}
		if r.re.MatchString(path) {
			excluded = !r.negate
		}
	}
	return excluded
}

func compile(line string) (rule, bool, error) {
	line = trimTrailingSpaces(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return rule{}, false, nil
	}
	var r rule
	if strings.HasPrefix(line, "!") {
		r.negate, line = true, line[1:]
	}
	if strings.HasSuffix(line, "/") && !strings.HasSuffix(line, `\/`) {
		r.dirOnly, line = true, strings.TrimSuffix(line, "/")
	}
	if line == "" {
		return rule{}, false, nil
	}
	anchored := strings.Contains(line, "/")
	line = strings.TrimPrefix(line, "/")
	body, err := translate(line)
	if err != nil {
		return rule{}, false, err
	}
	prefix := "^"
	if !anchored {
		prefix = "^(?:.*/)?"
	}
	re, err := regexp.Compile(prefix + body + "$")
	if err != nil {
		return rule{}, false, fmt.Errorf("%q is not a pattern: %w", line, err)
	}
	r.re = re
	return r, true, nil
}

func trimTrailingSpaces(line string) string {
	for strings.HasSuffix(line, " ") && !strings.HasSuffix(line, `\ `) {
		line = line[:len(line)-1]
	}
	return line
}

func translate(glob string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		switch {
		case c == '\\':
			if i+1 >= len(glob) {
				return "", fmt.Errorf("%q ends in a lone backslash", glob)
			}
			i++
			b.WriteString(regexp.QuoteMeta(string(glob[i])))
		case c == '*' && strings.HasPrefix(glob[i:], "**"):
			atStart := i == 0 || glob[i-1] == '/'
			end := i + 2
			for end < len(glob) && glob[end] == '*' {
				end++
			}
			switch {
			case atStart && end == len(glob):
				b.WriteString(".*")
			case atStart && glob[end] == '/':
				b.WriteString("(?:.*/)?")
				end++
			default:
				b.WriteString("[^/]*")
			}
			i = end - 1
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		case c == '[':
			class, next, ok := bracket(glob, i)
			if !ok {
				b.WriteString(regexp.QuoteMeta("["))
				continue
			}
			b.WriteString(class)
			i = next
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return b.String(), nil
}

func bracket(glob string, open int) (string, int, bool) {
	i := open + 1
	var b strings.Builder
	b.WriteByte('[')
	negated := i < len(glob) && (glob[i] == '!' || glob[i] == '^')
	if negated {
		b.WriteByte('^')
		i++
	}
	first := true
	for ; i < len(glob); i++ {
		c := glob[i]
		if c == ']' && !first {
			if negated {
				b.WriteByte('/')
			}
			b.WriteByte(']')
			return b.String(), i, true
		}
		first = false
		switch c {
		case '\\':
			if i+1 < len(glob) {
				i++
				b.WriteString(regexp.QuoteMeta(string(glob[i])))
			}
		case '[', ']', '^':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '/':
			return "", 0, false
		default:
			b.WriteByte(c)
		}
	}
	return "", 0, false
}
