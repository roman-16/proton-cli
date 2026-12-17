package proton

import (
	"context"
	"testing"
)

func index(i int) *int { return &i }

func TestAnswersFollowTheirIndexNotTheirOrder(t *testing.T) {
	a := Answers[Status]{Code: multiCode, Responses: []Answer[Status]{
		{Index: index(1), Response: Status{Code: 2001, Error: "no"}},
		{Index: index(0), Response: Status{Code: okCode}},
	}}
	got, err := a.ByIndex(context.Background(), "/sync", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !got[0].Accepted() || got[1].Accepted() {
		t.Errorf("answers = %+v, want the refusal on the second item", got)
	}
}

func TestAnswersFollowTheirID(t *testing.T) {
	a := Answers[Status]{Code: multiCode, Responses: []Answer[Status]{
		{ID: "b", Response: Status{Code: 2001}},
		{LinkID: "a", Response: Status{Code: okCode}},
	}}
	got, err := a.ByID(context.Background(), "/label", []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if !got[0].Accepted() || got[1].Accepted() {
		t.Errorf("answers = %+v, want the refusal on b", got)
	}
}

func TestAnAnswerThatDoesNotAddUpIsABug(t *testing.T) {
	ctx := context.Background()
	cases := map[string]func() error{
		"short": func() error {
			_, err := Answers[Status]{Code: multiCode, Responses: []Answer[Status]{{ID: "a"}}}.ByID(ctx, "/x", []string{"a", "b"})
			return err
		},
		"duplicate": func() error {
			_, err := Answers[Status]{Code: multiCode, Responses: []Answer[Status]{{ID: "a"}, {ID: "a"}}}.ByID(ctx, "/x", []string{"a", "b"})
			return err
		},
		"unknown": func() error {
			_, err := Answers[Status]{Code: multiCode, Responses: []Answer[Status]{{ID: "a"}, {ID: "z"}}}.ByID(ctx, "/x", []string{"a", "b"})
			return err
		},
		"out of range": func() error {
			_, err := Answers[Status]{Code: multiCode, Responses: []Answer[Status]{{Index: index(0)}, {Index: index(5)}}}.ByIndex(ctx, "/x", 2, nil)
			return err
		},
		"nothing at all": func() error {
			_, err := Answers[Status]{Code: multiCode}.ByIndex(ctx, "/x", 2, nil)
			return err
		},
		"keyless and short": func() error {
			_, err := Answers[Status]{Code: multiCode, Responses: []Answer[Status]{{}}}.ByID(ctx, "/x", []string{"a", "b"})
			return err
		},
	}
	for name, run := range cases {
		if err := run(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestAWholeBatchDoneNeedsNoAnswerPerItem(t *testing.T) {
	got, err := Answers[Status]{Code: okCode}.ByID(context.Background(), "/x", []string{"a", "b"})
	if err != nil || len(got) != 2 || !got[0].Accepted() {
		t.Errorf("answers = %+v (%v), want both accepted", got, err)
	}
}

func TestAKeylessAnswerToOneItemIsThatItem(t *testing.T) {
	got, err := Answers[Status]{Code: multiCode, Responses: []Answer[Status]{{Response: Status{Code: 2001}}}}.ByID(context.Background(), "/x", []string{"a"})
	if err != nil || got[0].Accepted() {
		t.Errorf("answers = %+v (%v), want the one refusal", got, err)
	}
}

func TestAnItemAllowedToGoUnansweredMayBe(t *testing.T) {
	a := Answers[Status]{Code: multiCode, Responses: []Answer[Status]{{Index: index(1), Response: Status{Code: okCode}}}}
	silent := func(i int) bool { return i == 0 }
	got, err := a.ByIndex(context.Background(), "/sync", 2, silent)
	if err != nil || got[0] != nil || got[1] == nil {
		t.Errorf("answers = %v (%v), want none for the first and one for the second", got, err)
	}
	if _, err := a.ByIndex(context.Background(), "/sync", 2, nil); err == nil {
		t.Error("an unanswered item that needs an answer was let through")
	}
}
