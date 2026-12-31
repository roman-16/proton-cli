package proton

import (
	"context"

	"github.com/roman-16/proton-cli/internal/errs"
)

const pageLimit = 1000

func Pages(ctx context.Context, fetch func(ctx context.Context, page int) (bool, error)) error {
	for page := range pageLimit {
		if err := ctx.Err(); err != nil {
			return err
		}
		more, err := fetch(ctx, page)
		if err != nil {
			return err
		}
		if !more {
			return nil
		}
	}
	return errs.Problemf("Proton was still answering after %d pages, so this stopped without a complete answer.", pageLimit)
}

func All[T any](ctx context.Context, fetch func(ctx context.Context, page int) ([]T, bool, error)) ([]T, error) {
	var all []T
	err := Pages(ctx, func(ctx context.Context, page int) (bool, error) {
		rows, more, err := fetch(ctx, page)
		if err != nil {
			return false, err
		}
		all = append(all, rows...)
		return more, nil
	})
	if err != nil {
		return nil, err
	}
	return all, nil
}

func Full[T any](rows []T, size int) bool { return size > 0 && len(rows) >= size }

type Page[T any] struct {
	Number int
	Size   int
	After  *T
}

func Window[T any](ctx context.Context, page, size, max int, fetch func(ctx context.Context, p Page[T]) ([]T, int, error)) ([]T, int, error) {
	if size > 0 && size <= max {
		return fetch(ctx, Page[T]{Number: page, Size: size})
	}

	from := page * size
	start := from - from%max
	var rows []T
	total := 0
	err := Pages(ctx, func(ctx context.Context, i int) (bool, error) {
		next := Page[T]{Number: start/max + i, Size: max}
		if len(rows) > 0 {
			next.After = &rows[len(rows)-1]
		}
		got, count, err := fetch(ctx, next)
		if err != nil {
			return false, err
		}
		if i == 0 {
			total = count
		}
		rows = append(rows, got...)
		if !Full(got, max) {
			return false, nil
		}
		return size == 0 || start+len(rows) < from+size, nil
	})
	if err != nil {
		return nil, 0, err
	}

	rows = rows[min(from-start, len(rows)):]
	if size > 0 {
		rows = rows[:min(size, len(rows))]
	}
	return rows, total, nil
}
