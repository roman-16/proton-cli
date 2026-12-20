package syncs

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/text/unicode/norm"
)

// ConflictName is what the copy of a file that reached Drive second is called:
// the name, then where it came from and when, then the extension.
func ConflictName(name, host string, day time.Time, n int) string {
	label := host + " " + day.Format(time.DateOnly)
	if n > 1 {
		label += fmt.Sprintf(" %d", n)
	}
	base, ext := name, ""
	if i := strings.LastIndex(name, "."); i > 0 && i < len(name)-1 {
		base, ext = name[:i], name[i:]
	}
	return base + " (" + label + ")" + ext
}

// Host is this computer's name, as a conflict copy names where it came from.
func Host() string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		return "this computer"
	}
	if i := strings.IndexByte(name, '.'); i > 0 {
		name = name[:i]
	}
	return name
}

// Usable reports whether a name from Drive can be a file's name here.
func Usable(name string) bool {
	return usableOn(runtime.GOOS, name)
}

func usableOn(goos, name string) bool {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return false
	}
	if goos != "windows" {
		return len(name) <= 255
	}
	if len(utf16.Encode([]rune(name))) > 255 || strings.ContainsAny(name, `<>:"\|?*`) ||
		strings.HasSuffix(name, " ") || strings.HasSuffix(name, ".") {
		return false
	}
	for _, r := range name {
		if r < 32 {
			return false
		}
	}
	stem := strings.ToUpper(name)
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	switch stem {
	case "CON", "PRN", "AUX", "NUL":
		return false
	}
	if len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) &&
		stem[3] >= '1' && stem[3] <= '9' {
		return false
	}
	return true
}

// Fold is the form two names take when this computer's disks cannot tell them
// apart: by case and Unicode form on macOS and Windows, not at all on Linux.
func Fold(path string) string {
	return foldOn(runtime.GOOS, path)
}

func foldOn(goos, path string) string {
	if goos != "darwin" && goos != "windows" {
		return path
	}
	return strings.ToLower(norm.NFC.String(path))
}
