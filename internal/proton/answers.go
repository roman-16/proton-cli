package proton

import (
	"context"
	"fmt"
	"log/slog"
)

type Status struct {
	Code  int
	Error string
}

func (s Status) Accepted() bool { return s.Code == 0 || Succeeded(s.Code) }

func (s Status) Refusal() string {
	if s.Error != "" {
		return s.Error
	}
	return "Proton did not accept it"
}

type Answer[T any] struct {
	Index    *int
	ID       string
	LinkID   string
	Response T
}

type Answers[T any] struct {
	Code      int
	Responses []Answer[T]
}

func (a Answers[T]) ByIndex(ctx context.Context, path string, n int, silent func(int) bool) ([]*T, error) {
	return a.match(ctx, path, n, silent, func(i int, answer Answer[T]) (int, bool) {
		if answer.Index == nil {
			return i, len(a.Responses) == n
		}
		return *answer.Index, true
	})
}

func (a Answers[T]) ByID(ctx context.Context, path string, ids []string) ([]*T, error) {
	at := make(map[string]int, len(ids))
	for i, id := range ids {
		at[id] = i
	}
	return a.match(ctx, path, len(ids), nil, func(i int, answer Answer[T]) (int, bool) {
		id := answer.ID
		if id == "" {
			id = answer.LinkID
		}
		if id == "" {
			return i, len(a.Responses) == len(ids)
		}
		place, ok := at[id]
		return place, ok
	})
}

func (a Answers[T]) match(ctx context.Context, path string, n int, silent func(int) bool, place func(int, Answer[T]) (int, bool)) ([]*T, error) {
	out := make([]*T, n)
	if len(a.Responses) == 0 && (a.Code == 0 || a.Code == okCode) {
		for i := range out {
			out[i] = new(T)
		}
		return out, nil
	}
	for i, answer := range a.Responses {
		at, ok := place(i, answer)
		if !ok || at < 0 || at >= n || out[at] != nil {
			return nil, a.unmatched(ctx, path, n)
		}
		out[at] = &answer.Response
	}
	for i, answer := range out {
		if answer == nil && (silent == nil || !silent(i)) {
			return nil, a.unmatched(ctx, path, n)
		}
	}
	return out, nil
}

func (a Answers[T]) unmatched(ctx context.Context, path string, n int) error {
	slog.ErrorContext(ctx, "an answer to a batch does not match what was sent",
		"path", path, "count", n, "answered", len(a.Responses))
	return fmt.Errorf("proton answered %d of %d items sent to %s", len(a.Responses), n, path)
}
