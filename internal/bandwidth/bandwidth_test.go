package bandwidth

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	cases := map[string]int64{
		"none":     0,
		"NONE":     0,
		"500KB/s":  500 * 1024,
		"5MB/s":    5 << 20,
		"1.5MB/s":  3 << 19,
		"1GB/s":    1 << 30,
		"2048B/s":  2048,
		"2048/s":   2048,
		" 5mb/s ":  5 << 20,
		"0.5KB/s ": 512,
	}
	for in, want := range cases {
		got, err := Parse(in)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "5MB", "fast", "-1MB/s", "0MB/s", "MB/s", "5 MB/s", "1e-9B/s"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) took it", bad)
		}
	}
}

func TestLimiterHoldsTheRate(t *testing.T) {
	t.Parallel()
	l := NewLimiter(256 * 1024)
	start := time.Now()
	for range 6 {
		if err := l.Wait(context.Background(), 32*1024); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(start); elapsed < 500*time.Millisecond {
		t.Errorf("192 KB at 256 KB/s took %s", elapsed)
	}
}

func TestNoLimiterNeverWaits(t *testing.T) {
	t.Parallel()
	var l *Limiter
	if NewLimiter(0) != nil {
		t.Fatal("a rate of 0 made a limiter")
	}
	start := time.Now()
	if err := l.Wait(context.Background(), 1<<30); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 100*time.Millisecond {
		t.Error("an absent cap waited")
	}
}

func TestWaitStopsWithTheContext(t *testing.T) {
	t.Parallel()
	l := NewLimiter(1024)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := l.Wait(ctx, 1<<20); err == nil {
		t.Error("a cancelled wait returned no error")
	}
}

func TestTransportCapsBothDirectionsAndReportsActivity(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), 64*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ := io.ReadAll(r.Body)
		_, _ = w.Write(got)
	}))
	defer srv.Close()
	Set(128*1024, 128*1024)
	defer Set(0, 0)

	moved := 0
	ctx := WithActivity(context.Background(), func() { moved++ })
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, bytes.NewReader(payload))
	client := &http.Client{Transport: Transport(nil)}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.Equal(got, payload) {
		t.Fatalf("got %d bytes back, sent %d", len(got), len(payload))
	}
	if elapsed := time.Since(start); elapsed < 400*time.Millisecond {
		t.Errorf("64 KB each way at 128 KB/s took %s", elapsed)
	}
	if moved == 0 {
		t.Error("no activity was reported")
	}
}
