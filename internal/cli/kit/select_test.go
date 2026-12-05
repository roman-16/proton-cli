package kit

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/spf13/cobra"
)

func TestAnAgeIsCutAtTheMomentItNames(t *testing.T) {
	before := time.Now()
	olderThan, newerThan, err := (&Range{OlderThan: "1h", NewerThan: "30d"}).Cuts()
	if err != nil {
		t.Fatal(err)
	}
	after := time.Now()
	if olderThan.Before(before.Add(-time.Hour)) || olderThan.After(after.Add(-time.Hour)) {
		t.Errorf("--older-than 1h cut at %v, want an hour before %v", olderThan, before)
	}
	if want := before.AddDate(0, 0, -30); newerThan.Sub(want).Abs() > time.Hour {
		t.Errorf("--newer-than 30d cut at %v, want about %v", newerThan, want)
	}
	if olderThan, newerThan, err := (&Range{}).Cuts(); err != nil || !olderThan.IsZero() || !newerThan.IsZero() {
		t.Errorf("no ages = %v, %v, %v; want both open", olderThan, newerThan, err)
	}
	if _, _, err := (&Range{NewerThan: "soon"}).Cuts(); err == nil {
		t.Error("--newer-than soon was taken")
	}
}

func capped(limit int, refs []string, matched []string) (Selection[string], *Invocation, error) {
	c := &Invocation{Ctx: context.Background(), Args: refs}
	s := Selector[string]{
		Noun: "messages", IDOf: func(id string) string { return id }, Limit: limit,
		ByRef: func(_ context.Context, ref string) (string, error) { return ref, nil },
	}
	if matched != nil {
		s.ByFilter = func(context.Context) ([]string, error) { return matched, nil }
	}
	sel, err := Select(c, s)
	return sel, c, err
}

func TestASelectionThatFillsItsCapSaysMoreMayExist(t *testing.T) {
	for _, tc := range []struct {
		name          string
		refs, matched []string
		ids           []string
		limited       bool
	}{
		{"a filter under the cap", nil, []string{"a", "b"}, []string{"a", "b"}, false},
		{"a filter at the cap", nil, []string{"a", "b", "c"}, []string{"a", "b", "c"}, true},
		{"a filter past the cap", nil, []string{"a", "b", "c", "d"}, []string{"a", "b", "c"}, true},
		{"references filling the cap", []string{"x", "y", "z"}, nil, []string{"x", "y", "z"}, false},
		{"references first, then the filter", []string{"x", "y"}, []string{"a", "b"}, []string{"x", "y", "a"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sel, c, err := capped(3, tc.refs, tc.matched)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(sel.IDs, tc.ids) {
				t.Errorf("selected %v, want %v", sel.IDs, tc.ids)
			}
			if c.limited != tc.limited {
				t.Errorf("limited = %v, want %v", c.limited, tc.limited)
			}
			if previewed := sel.limit > 0; previewed != tc.limited {
				t.Errorf("the preview says more may exist: %v, want %v", previewed, tc.limited)
			}
		})
	}
}

func TestReferencesPastTheCapAreRefusedBeforeTheCommandRuns(t *testing.T) {
	ran := false
	cmd := &cobra.Command{Use: "trash", RunE: func(*cobra.Command, []string) error { ran = true; return nil }}
	page := Page{Default: 2}
	page.RegisterCap(cmd, "messages")
	cmd.SetArgs([]string{"a", "b", "c"})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	err := cmd.Execute()
	var problem *errs.Problem
	if !errors.As(err, &problem) || ran {
		t.Fatalf("three references under --limit 2 = %v, ran %v; want a refusal before the run", err, ran)
	}
	if want := "3 messages named, but --limit is 2."; problem.Error() != want {
		t.Errorf("refusal = %q, want %q", problem.Error(), want)
	}
	for _, args := range [][]string{{"a", "b", "a"}, {"a", "b", "c", "--limit", "0"}, {"a", "b", "c", "--limit", "3"}} {
		ran = false
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil || !ran {
			t.Errorf("%v = %v, ran %v; want it to run", args, err, ran)
		}
	}
}
