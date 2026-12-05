package kit

import (
	"math"
	"time"

	"github.com/spf13/cobra"
)

const dayLayout = "2006-01-02"

const (
	AfterUsage  = "First day to include (YYYY-MM-DD)"
	BeforeUsage = "Last day to include (YYYY-MM-DD)"
)

type DayRange struct {
	first, last string
}

func (d *DayRange) Register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&d.first, "after", "", AfterUsage)
	cmd.Flags().StringVar(&d.last, "before", "", BeforeUsage)
	registerCheck(cmd, "after", nil, d)
}

func (d *DayRange) Set() bool { return d.first != "" || d.last != "" }

func (d *DayRange) Days() (first, last time.Time) {
	first, _ = parseDay(d.first)
	last, _ = parseDay(d.last)
	return first, last
}

func (d *DayRange) Window() (from, until time.Time) {
	first, last := d.Days()
	if !last.IsZero() {
		until = last.AddDate(0, 0, 1)
	}
	return first, until
}

func (d *DayRange) Or(first, last time.Time) (time.Time, time.Time) {
	span := spanDays(first, last)
	asked, askedLast := d.Days()
	switch {
	case !asked.IsZero() && !askedLast.IsZero():
		return asked, askedLast
	case !asked.IsZero():
		return asked, asked.AddDate(0, 0, span)
	case !askedLast.IsZero():
		return askedLast.AddDate(0, 0, -span), askedLast
	}
	return first, last
}

func spanDays(first, last time.Time) int {
	return int(math.Round(last.Sub(first).Hours() / 24))
}

func (d *DayRange) validate() error {
	first, err := parseDay(d.first)
	if err != nil {
		return Fail("--after expects YYYY-MM-DD.")
	}
	last, err := parseDay(d.last)
	if err != nil {
		return Fail("--before expects YYYY-MM-DD.")
	}
	if !first.IsZero() && !last.IsZero() && last.Before(first) {
		return Fail("--before is earlier than --after.")
	}
	return nil
}

func parseDay(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.ParseInLocation(dayLayout, s, time.Local)
}
