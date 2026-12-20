package app

import (
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/roman-16/proton-cli/internal/config"
	"github.com/roman-16/proton-cli/internal/localfile"
)

// installation is what this copy of proton calls itself to Proton when it
// uploads: made once, on the first upload, and kept with the configuration.
var installation = sync.OnceValue(func() string {
	dir, err := config.Dir()
	if err != nil {
		return ""
	}
	path := filepath.Join(dir, "installation")
	if b, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(b)); id != "" {
			return id
		}
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return ""
	}
	id := "proton-cli-" + base64.RawURLEncoding.EncodeToString(raw[:])
	if err := localfile.Publish(path, []byte(id+"\n"), time.Time{}); err != nil {
		return ""
	}
	return id
})
