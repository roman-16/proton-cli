package app

import (
	"io"
	"os"
	"strings"

	"github.com/roman-16/proton-cli/internal/errs"
)

func ReadSecretFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", errs.Problemf("Could not read %s: %v", path, err)
	}
	v := withoutLineBreak(b)
	if strings.TrimSpace(v) == "" {
		return "", errs.Problemf("%s is empty.", path)
	}
	return v, nil
}

func ReadSecretStdin(r io.Reader) (string, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return "", errs.Problemf("Could not read from stdin: %v", err)
	}
	v := withoutLineBreak(b)
	if strings.TrimSpace(v) == "" {
		return "", errs.Problemf("Nothing arrived on stdin.")
	}
	return v, nil
}

func withoutLineBreak(b []byte) string {
	v, ended := strings.CutSuffix(string(b), "\n")
	if ended {
		v = strings.TrimSuffix(v, "\r")
	}
	return v
}
