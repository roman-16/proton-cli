// Package bandwidth caps how fast this process sends and receives.
//
// A cap belongs to the machine's line rather than to one transfer, so there is
// one limiter per direction for the whole process, and every byte any client
// moves passes through it.
package bandwidth

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Limiter struct {
	mu     sync.Mutex
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
}

func NewLimiter(rate int64) *Limiter {
	if rate <= 0 {
		return nil
	}
	burst := max(float64(rate)/8, chunk)
	return &Limiter{rate: float64(rate), burst: burst, tokens: burst, last: time.Now()}
}

// Many transfers share one cap, so each takes a little at a time and they move
// together rather than one after another.
const chunk = 32 * 1024

func (l *Limiter) Wait(ctx context.Context, n int) error {
	return l.wait(ctx, n, nil)
}

// wait holds n bytes back for as long as the rate needs, saying every second
// that the transfer is held rather than stalled.
func (l *Limiter) wait(ctx context.Context, n int, holding func()) error {
	if l == nil || n <= 0 {
		return ctx.Err()
	}
	l.mu.Lock()
	now := time.Now()
	l.tokens = min(l.burst, l.tokens+now.Sub(l.last).Seconds()*l.rate)
	l.last = now
	l.tokens -= float64(n)
	wait := time.Duration(0)
	if l.tokens < 0 {
		wait = time.Duration(-l.tokens / l.rate * float64(time.Second))
	}
	l.mu.Unlock()
	for wait > 0 {
		step := min(wait, time.Second)
		t := time.NewTimer(step)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		}
		wait -= step
		if holding != nil {
			holding()
		}
	}
	return ctx.Err()
}

var (
	mu   sync.RWMutex
	up   *Limiter
	down *Limiter
)

func Set(upload, download int64) {
	mu.Lock()
	defer mu.Unlock()
	up, down = NewLimiter(upload), NewLimiter(download)
}

func limiters() (*Limiter, *Limiter) {
	mu.RLock()
	defer mu.RUnlock()
	return up, down
}

type activityKey struct{}

func WithActivity(ctx context.Context, touch func()) context.Context {
	return context.WithValue(ctx, activityKey{}, touch)
}

func touched(ctx context.Context) {
	if touch, ok := ctx.Value(activityKey{}).(func()); ok {
		touch()
	}
}

func Transport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &transport{base: base}
}

type transport struct{ base http.RoundTripper }

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	upload, download := limiters()
	ctx := req.Context()
	if req.Body != nil && req.Body != http.NoBody {
		limited := req.Clone(ctx)
		limited.Body = &reader{ctx: ctx, r: req.Body, limit: upload, closer: req.Body}
		req = limited
	}
	resp, err := t.base.RoundTrip(req)
	if err != nil || resp.Body == nil {
		return resp, err
	}
	resp.Body = &reader{ctx: ctx, r: resp.Body, limit: download, closer: resp.Body}
	return resp, nil
}

type reader struct {
	ctx    context.Context
	r      io.Reader
	limit  *Limiter
	closer io.Closer
}

func (r *reader) Read(p []byte) (int, error) {
	if len(p) > chunk {
		p = p[:chunk]
	}
	n, err := r.r.Read(p)
	if n > 0 {
		if werr := r.limit.wait(r.ctx, n, func() { touched(r.ctx) }); werr != nil {
			return n, werr
		}
		touched(r.ctx)
	}
	return n, err
}

func (r *reader) Close() error { return r.closer.Close() }

func Parse(s string) (int64, error) {
	text := strings.TrimSpace(s)
	if strings.EqualFold(text, "none") {
		return 0, nil
	}
	amount, ok := strings.CutSuffix(strings.ToUpper(text), "/S")
	if !ok || amount == "" {
		return 0, fmt.Errorf("%q is not a rate", s)
	}
	mult := int64(1)
	for _, unit := range []struct {
		suffix string
		mult   int64
	}{{"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"B", 1}} {
		if rest, found := strings.CutSuffix(amount, unit.suffix); found {
			amount, mult = rest, unit.mult
			break
		}
	}
	value, err := strconv.ParseFloat(amount, 64)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%q is not a rate", s)
	}
	rate := int64(value * float64(mult))
	if rate < 1 {
		return 0, fmt.Errorf("%q is not a rate", s)
	}
	return rate, nil
}
