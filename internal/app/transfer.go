package app

import (
	"net/http"
	"time"

	"github.com/roman-16/proton-cli/internal/bandwidth"
)

// apiClient sends every request to Proton's API under the process's caps. A cap
// can hold back a large body for longer than the usual timeout allows, so the
// timeout grows by what the largest body Proton accepts takes under it.
func apiClient(upload, download int64) *http.Client {
	return &http.Client{
		Transport: bandwidth.Transport(nil),
		Timeout:   apiTimeout + heldBack(upload) + heldBack(download),
	}
}

const (
	apiTimeout  = 5 * time.Minute
	largestBody = 32 << 20
)

func heldBack(rate int64) time.Duration {
	if rate <= 0 {
		return 0
	}
	return time.Duration(largestBody/rate) * time.Second
}
