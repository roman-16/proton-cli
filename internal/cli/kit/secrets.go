package kit

import (
	"io"
	"strings"

	"github.com/roman-16/proton-cli/internal/app"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/spf13/cobra"
)

type Secrets struct {
	files      []string
	stdinField string
	stdin      io.Reader
}

const SecretFileUsage = "Read a secret field from a file, as NAME=FILE; - is stdin (repeatable)"

const SecretFields = "secret-fields"

func (s *Secrets) Declare(c *cobra.Command, fields []string) {
	c.Flags().StringArrayVar(&s.files, "secret-file", nil, SecretFileUsage)
	_ = c.Flags().SetAnnotation("secret-file", SecretFields, fields)
}

func (s *Secrets) Supply(c *Invocation) error {
	for _, pair := range s.files {
		field, path, err := splitSecret(pair)
		if err != nil {
			return err
		}
		if path != app.Stdin {
			continue
		}
		if s.stdinField != "" {
			return errs.Problemf("%s and %s both read standard input, which can only be read once.",
				"--secret-file "+s.stdinField+"=-", "--secret-file "+field+"=-").
				Hint("read one of them from a path rather than -")
		}
		r, err := c.App.Stdin("--secret-file " + field + "=" + app.Stdin)
		if err != nil {
			return err
		}
		s.stdinField, s.stdin = field, r
	}
	return nil
}

func (s *Secrets) Names() []string {
	var out []string
	for _, pair := range s.files {
		if field, _, err := splitSecret(pair); err == nil {
			out = append(out, field)
		}
	}
	return out
}

func splitSecret(pair string) (field, path string, err error) {
	field, path, ok := strings.Cut(pair, "=")
	field, path = strings.TrimSpace(field), strings.TrimSpace(path)
	if !ok || field == "" || path == "" {
		return "", "", errs.Problemf("--secret-file takes NAME=FILE, and %q is not one.", pair).
			Hint("--secret-file password=/run/secrets/github")
	}
	return field, path, nil
}

func (s *Secrets) Values() (map[string]string, error) {
	out := make(map[string]string, len(s.files))
	for _, pair := range s.files {
		field, path, err := splitSecret(pair)
		if err != nil {
			return nil, err
		}
		read := func() (string, error) { return app.ReadSecretFile(path) }
		if path == app.Stdin {
			read = func() (string, error) { return app.ReadSecretStdin(s.stdin) }
		}
		v, err := read()
		if err != nil {
			return nil, err
		}
		out[field] = v
	}
	return out, nil
}
