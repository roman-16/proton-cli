package ref

import (
	"errors"
	"strings"
	"testing"

	"github.com/roman-16/proton-cli/internal/errs"
)

type row struct{ id, label string }

func idOf(r row) string    { return r.id }
func labelOf(r row) string { return r.label }

func labelHolds(needle string) func(row) bool {
	return func(r row) bool { return strings.Contains(strings.ToLower(r.label), strings.ToLower(needle)) }
}

const (
	janeID = "aZ3kQ9xLmP2vR7tYbN4cW8eH1jF6gD0sU5iO3pA9zXqLmK2vB7nC4xS8dE1fG6hJ0kL3zXcV5bN9mQ2wE7rT4yU8iO1pA6s=="
	johnID = "Qw8eR2tY6uI0oP4aS8dF2gH6jK0lZ4xC8vB2nM6qW0eR4tY8uI2oP6aS0dF4gH8jK2lZ6xC0vB4nM8qW2eR6tY0uI4oPx=="
)

func TestPickNone(t *testing.T) {
	_, err := Pick("contact", "nobody", []row(nil), idOf, labelOf, labelHolds("nobody"))
	var nf *errs.NotFound
	if !errors.As(err, &nf) {
		t.Fatalf("err = %v, want *errs.NotFound", err)
	}
	if nf.Kind != "contact" || nf.Ref != "nobody" {
		t.Errorf("NotFound = %+v, want kind=contact ref=nobody", nf)
	}
}

func TestPickOne(t *testing.T) {
	got, err := Pick("contact", "jane", []row{{id: "ID1", label: "Jane"}}, idOf, labelOf, labelHolds("jane"))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got.id != "ID1" {
		t.Errorf("got %+v, want the sole match", got)
	}
}

func TestPickMany(t *testing.T) {
	_, err := Pick("contact", "j", []row{{"ID1", "Jane"}, {"ID2", "John"}}, idOf, labelOf, labelHolds("j"))
	var amb *errs.Ambiguous
	if !errors.As(err, &amb) {
		t.Fatalf("err = %v, want *errs.Ambiguous", err)
	}
	if len(amb.Candidates) != 2 {
		t.Fatalf("candidates = %d, want 2", len(amb.Candidates))
	}
	if amb.Candidates[0].ID != "ID1" || amb.Candidates[0].Label != "Jane" {
		t.Errorf("candidate[0] = %+v", amb.Candidates[0])
	}
	if amb.ExitCode() != 4 {
		t.Errorf("Ambiguous exit = %d, want 4", amb.ExitCode())
	}
}

func TestPickFindsAShortIDNoCacheHolds(t *testing.T) {
	rows := []row{{janeID, "Jane"}, {johnID, "John"}}
	got, err := Pick("contact", Shorten(johnID), rows, idOf, labelOf, labelHolds(Shorten(johnID)))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got.id != johnID {
		t.Errorf("got %s, want John", got.label)
	}
}

func TestPickPrefersTheIDOverANameHoldingIt(t *testing.T) {
	short := Shorten(janeID)
	rows := []row{{janeID, "Jane"}, {johnID, "Notes on " + short}}
	got, err := Pick("contact", short, rows, idOf, labelOf, labelHolds(short))
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got.id != janeID {
		t.Errorf("got %s, want the row the ID names", got.label)
	}
}

func TestPickMatchesNoIDByFewerCharactersThanAShortOne(t *testing.T) {
	_, err := Pick("contact", janeID[:4], []row{{janeID, "Jane"}}, idOf, labelOf, labelHolds(janeID[:4]))
	var nf *errs.NotFound
	if !errors.As(err, &nf) {
		t.Fatalf("err = %v, want *errs.NotFound for four characters of an ID", err)
	}
}

func TestNamesReadsEveryShapeOfReference(t *testing.T) {
	pair := Join(janeID, johnID)
	for _, tc := range []struct {
		full, r string
		want    bool
	}{
		{janeID, janeID, true},
		{janeID, Shorten(janeID), true},
		{janeID, Shorten(johnID), false},
		{pair, Shorten(pair), true},
		{pair, Shorten(johnID), true},
		{pair, Shorten(janeID), false},
		{pair, Join(Shorten(johnID), Shorten(janeID)), false},
		{janeID, "Personal", false},
		{"trash", "trash", true},
	} {
		if got := Names(tc.full, tc.r); got != tc.want {
			t.Errorf("Names(%.12s…, %q) = %v, want %v", tc.full, tc.r, got, tc.want)
		}
	}
}
