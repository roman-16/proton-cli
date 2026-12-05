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

func Window[T any](ctx context.Context, page, size, max int, fetch func(ctx context.Context, page, size int) ([]T, int, error)) ([]T, int, error) {
	if size > 0 && size <= max {
		return fetch(ctx, page, size)
	}

	from := page * size
	start := from - from%max
	var rows []T
	total := 0
	err := Pages(ctx, func(ctx context.Context, i int) (bool, error) {
		got, count, err := fetch(ctx, start/max+i, max)
		if err != nil {
			return false, err
		}
		rows = append(rows, got...)
		total = count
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
