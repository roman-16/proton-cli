package errs

import (
	"errors"
	"fmt"
	"strings"

	"github.com/roman-16/proton-cli/internal/inflect"
)

type ExitCoder interface {
	ExitCode() int
}

const ExitBug = 7

func Bug(err error) error {
	if err == nil {
		return nil
	}
	var coder ExitCoder
	if errors.As(err, &coder) {
		return err
	}
	return &Exit{Code: ExitBug, Err: err}
}

// ExitUnsupported is what a Proton feature this build does not implement exits
// with.
//
// Nothing about the command was wrong and there is nothing to report: what it
// reached for is a gap somebody has already written down, so neither a retry nor
// different arguments changes the answer. That is what separates it from the
// mistake exit 1 describes and the bug exit 7 asks to be told about.
const ExitUnsupported = 8

func Unsupportedf(format string, a ...any) *Problem {
	return &Problem{Msg: Sentence(fmt.Sprintf(format, a...)), Code: ExitUnsupported}
}

const ExitUnconfirmed = 9

type Hinter interface {
	Hints() []string
}

type Problem struct {
	Msg  string
	Try  []string
	Code int
}

func Problemf(format string, a ...any) *Problem {
	return &Problem{Msg: Sentence(fmt.Sprintf(format, a...)), Code: 1}
}

func (p *Problem) Hint(lines ...string) *Problem {
	p.Try = append(p.Try, lines...)
	return p
}

func (p *Problem) Exit(code int) *Problem {
	p.Code = code
	return p
}

func (p *Problem) Error() string { return p.Msg }
func (p *Problem) Hints() []string {
	return p.Try
}

func (p *Problem) ExitCode() int {
	if p.Code == 0 {
		return 1
	}
	return p.Code
}

type NotFound struct {
	Kind  string
	Ref   string
	Where string
	Try   []string
}

func (e *NotFound) Error() string {
	looked := strings.TrimSpace(e.Kind + " " + e.Where)
	if e.Ref == "" {
		if e.Where == "" {
			return fmt.Sprintf("No %s found.", looked)
		}
		return fmt.Sprintf("No %s.", looked)
	}
	return fmt.Sprintf("No %s matching %q.", looked, e.Ref)
}
func (e *NotFound) ExitCode() int   { return 3 }
func (e *NotFound) Hints() []string { return e.Try }

type Exists struct {
	Kind    string
	Name    string
	Where   string
	Answers []string
}

func (e *Exists) Hints() []string { return e.Answers }

func (e *Exists) Error() string {
	return fmt.Sprintf("%s already has %s called %q.", e.Where, indefinite(e.Kind), e.Name)
}

func indefinite(noun string) string {
	if noun == "" {
		return noun
	}
	switch noun[0] {
	case 'a', 'e', 'i', 'o', 'u':
		return "an " + noun
	}
	return "a " + noun
}
func (e *Exists) ExitCode() int { return 4 }

type Candidate struct {
	ID    string
	Label string
}

type Ambiguous struct {
	Kind       string
	Ref        string
	Candidates []Candidate
}

func (e *Ambiguous) Error() string {
	noun := e.Kind
	if len(e.Candidates) != 1 {
		noun = inflect.Plural(e.Kind)
	}
	return fmt.Sprintf("%q matches %d %s.", e.Ref, len(e.Candidates), noun)
}

func (e *Ambiguous) ExitCode() int { return 4 }

type Exit struct {
	Code int
	Err  error
}

func (e *Exit) Error() string { return e.Err.Error() }
func (e *Exit) Unwrap() error { return e.Err }
func (e *Exit) ExitCode() int { return e.Code }

func WithExit(code int, err error) error {
	if err == nil {
		return nil
	}
	return &Exit{Code: code, Err: err}
}

const nameStandIn = "<name>"

type Private struct {
	Name string
	Err  error
}

func (p *Private) Error() string {
	msg := p.Err.Error()
	if p.Name == "" || strings.Contains(msg, p.Name) {
		return msg
	}
	return p.Name + ": " + msg
}
func (p *Private) Unwrap() error { return p.Err }

func Naming(name string, err error) error {
	if err == nil {
		return nil
	}
	return &Private{Name: name, Err: err}
}

func Shown(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	for e := err; e != nil; e = errors.Unwrap(e) {
		p, ok := e.(*Private)
		if !ok || p.Name == "" {
			continue
		}
		if rest, named := strings.CutPrefix(msg, p.Name+": "); named {
			return p.Name + ": " + Sentence(rest)
		}
	}
	return Sentence(msg)
}

func Withheld(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	for e := err; e != nil; e = errors.Unwrap(e) {
		if p, ok := e.(*Private); ok && p.Name != "" {
			msg = strings.ReplaceAll(msg, p.Name, nameStandIn)
		}
	}
	return msg
}

func Sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	r := []rune(s)
	if r[0] >= 'a' && r[0] <= 'z' && !opensWithIdentifier(s) {
		r[0] -= 'a' - 'A'
	}
	s = string(r)
	switch s[len(s)-1] {
	case '.', '!', '?', ':':
		return s
	}
	return s + "."
}

func opensWithIdentifier(s string) bool {
	if strings.HasPrefix(s, "-") {
		return true
	}
	first, _, _ := strings.Cut(s, " ")
	return strings.ContainsAny(first, "-_/=.@0123456789")
}
