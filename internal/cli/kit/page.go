package kit

import (
	"sort"
	"strings"

	"github.com/roman-16/proton-cli/internal/ui"
	"github.com/spf13/cobra"
)

type Page struct {
	Number int
	Size   int

	Default int

	capped bool
}

func (p *Page) Register(c *cobra.Command, noun string) {
	c.Flags().IntVar(&p.Number, "page", 0, "Which page of results, counting from zero")
	c.Flags().IntVar(&p.Size, "limit", p.Default, "How many "+noun+" per page; 0 for all of them")
	registerCheck(c, "page", nil, p)
}

func (p *Page) RegisterCap(c *cobra.Command, noun string) {
	p.capped = true
	c.Flags().IntVar(&p.Size, "limit", p.Default, "Most "+noun+" to affect; 0 for no cap")
	registerCheck(c, "limit", nil, p)
	own := c.Args
	c.Args = func(cmd *cobra.Command, args []string) error {
		if own != nil {
			if err := own(cmd, args); err != nil {
				return err
			}
		}
		if named := len(Dedupe(args)); p.Size > 0 && named > p.Size {
			return Fail("%s named, but --limit is %d.", ui.Quantity(named, noun), p.Size).
				Hint("raise --limit, or pass 0 for no cap.")
		}
		return nil
	}
}

func (p *Page) validate() error {
	switch {
	case p.Number < 0:
		return Fail("--page counts from zero.")
	case p.Size < 0 && p.capped:
		return Fail("--limit is a count; 0 lifts the cap.")
	case p.Size < 0:
		return Fail("--limit is a count; 0 lists all of them.")
	case p.Number > 0 && p.Size == 0:
		return Fail("--page %d asks for a page of a listing --limit 0 does not cut into.", p.Number)
	}
	return nil
}

func Slice[T any](p Page, rows []T) ([]T, int) {
	total := len(rows)
	if p.Size <= 0 {
		return rows, total
	}
	start := p.Number * p.Size
	if start >= total {
		return nil, total
	}
	end := min(start+p.Size, total)
	return rows[start:end], total
}

type Order struct {
	Desc bool
	key  *Enum
}

func (o *Order) Register(c *cobra.Command, keys ...string) {
	o.key = &Enum{Name: "sort", Usage: "Order by", Values: keys, Default: keys[0]}
	o.key.Register(c)
	c.Flags().BoolVar(&o.Desc, "desc", false, "Reverse the order")
}

func (o Order) Key() (string, error) {
	if o.key == nil {
		return "", nil
	}
	return o.key.Value()
}

type Comparators[T any] map[string]func(a, b T) int

func Sort[T any](o Order, rows []T, by Comparators[T]) error {
	key, err := o.key.Value()
	if err != nil {
		return err
	}
	cmp, ok := by[key]
	if !ok {
		return Fail("--sort offers %q but this collection cannot order by it", key)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if o.Desc {
			return cmp(rows[i], rows[j]) > 0
		}
		return cmp(rows[i], rows[j]) < 0
	})
	return nil
}

type Key[T any] struct {
	Name string
	Less func(a, b T) int
}

type Held[T any] struct {
	page  Page
	order Order
	by    Comparators[T]
}

func (h *Held[T]) Register(c *cobra.Command, noun string, keys ...Key[T]) {
	h.page.Register(c, noun)
	if len(keys) == 0 {
		return
	}
	h.by = make(Comparators[T], len(keys))
	names := make([]string, 0, len(keys))
	for _, k := range keys {
		h.by[k.Name] = k.Less
		names = append(names, k.Name)
	}
	h.order.Register(c, names...)
}

func (h *Held[T]) Answer(c *Invocation, spec ui.TableSpec[T], rows []T) error {
	if h.by != nil {
		if err := Sort(h.order, rows, h.by); err != nil {
			return err
		}
	}
	page, total := Slice(h.page, rows)
	spec.Total, spec.Page, spec.PageSize = total, h.page.Number, h.page.Size
	return List(c, spec, page)
}

func Fold(a, b string) int {
	if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

func Ints(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
