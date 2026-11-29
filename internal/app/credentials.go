package app

import (
	"io"

	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/ui"
)

const Stdin = "-"

// passwordSource says where a secret may be read from. A file path is the
// channel secret delivery already speaks - systemd's LoadCredential, Kubernetes
// secrets and Docker secrets all hand one over.
type passwordSource struct {
	file     string
	stdin    io.Reader
	declared bool
}

func (s passwordSource) hint(flag string) []string {
	if s.declared {
		return []string{"pass " + flag + ", or run this in a terminal"}
	}
	return []string{"proton account login", "or run this in a terminal"}
}

func (c *Credentials) from(src *passwordSource, flag, file string) error {
	src.declared = true
	if file != Stdin {
		src.file = file
		return nil
	}
	r, err := c.stdinOwner(flag + " " + Stdin)
	if err != nil {
		return err
	}
	src.stdin = r
	return nil
}

type Credentials struct {
	ui *ui.UI

	signedInAs string
	flagTOTP   string
	source     passwordSource
	passphrase struct {
		source passwordSource
		value  string
		have   bool
	}
	second struct {
		source passwordSource
		value  string
		have   bool
	}
	extra struct {
		source passwordSource
		value  string
		have   bool
	}
	previous struct {
		source passwordSource
		value  string
		have   bool
	}
	phrase struct {
		source passwordSource
		value  string
		have   bool
	}
	chosen struct {
		source passwordSource
		value  string
		have   bool
	}
	stdinOwner func(claim string) (io.Reader, error)

	prompt *ui.Prompter

	user, password, totp string
	haveUser             bool
	havePassword         bool
	haveTOTP             bool
}

const (
	labelEmail    = "Email"
	labelPassword = "Password"
	// labelSecondPassword is the secret that opens the keys of an account in
	// two-password mode. Proton's own sign-in calls it that, and it is the name
	// somebody has stored it under.
	labelSecondPassword = "Second password"
	// labelExtraPassword is what protects Pass and nothing else. Every Proton
	// client calls it the extra password, so this one does too.
	labelExtraPassword = "Extra password"
	labelConfirm       = "Confirm"
	// labelPreviousPassword is the password from before a reset, under the name
	// Proton's own recovery dialog gives it. labelCurrentPassword is what the
	// account password is called in a run that asks for two of them, so that
	// neither prompt can be taken for the other.
	labelPreviousPassword = "Previous password"
	labelCurrentPassword  = "Current password"
	// labelRecoveryPhrase is the twelve words, under Proton's name for them.
	labelRecoveryPhrase = "Recovery phrase"
	labelTOTP           = "Two-factor code"
	labelSecurityKeyPIN = "Security key PIN"
	labelPassphrase     = "Passphrase"
)

func newCredentials(u *ui.UI, signedInAs string) *Credentials {
	return &Credentials{ui: u, signedInAs: signedInAs}
}

func (c *Credentials) SupplyPassphrase(file string) error {
	return c.from(&c.passphrase.source, "--passphrase-file", file)
}

func (c *Credentials) Passphrase(reason string) (string, error) {
	if c.passphrase.have {
		return c.passphrase.value, nil
	}
	v, err := c.read(c.passphrase.source, labelPassphrase,
		errs.Problemf("A passphrase is required to %s.", reason).
			Hint("pass --passphrase-file, or run this in a terminal"))
	if err != nil {
		return "", err
	}
	c.passphrase.value, c.passphrase.have = v, true
	return v, nil
}

func (c *Credentials) Supply(passwordFile, totp string) error {
	c.flagTOTP = totp
	return c.from(&c.source, "--password-file", passwordFile)
}

func (c *Credentials) SupplySecondPassword(file string) error {
	return c.from(&c.second.source, "--second-password-file", file)
}

func (c *Credentials) SupplyExtraPassword(file string) error {
	return c.from(&c.extra.source, "--extra-password-file", file)
}

func (c *Credentials) ExtraPasswordOffered() bool {
	return c.extra.source.file != "" || c.extra.source.stdin != nil
}

func (c *Credentials) ExtraPassword() (string, error) {
	if c.extra.have {
		return c.extra.value, nil
	}
	v, err := c.read(c.extra.source, labelExtraPassword,
		errs.Problemf("Pass is protected with an extra password, and there is nobody here to ask.").
			Hint(extraPasswordHint(c.extra.source)...).Exit(2))
	if err != nil {
		return "", err
	}
	c.extra.value, c.extra.have = v, true
	return v, nil
}

func (c *Credentials) ChooseExtraPassword() (string, error) {
	if c.extra.have {
		return c.extra.value, nil
	}
	missing := errs.Problemf("An extra password is required to protect Pass with one.").
		Hint(extraPasswordHint(c.extra.source)...)
	typed := !c.ExtraPasswordOffered()
	if typed && c.ui.CanPrompt() {
		c.ui.Instruct("Choose at least eight characters and keep them safe: " +
			"without them nothing opens Pass, on any device.")
	}
	v, err := c.read(c.extra.source, labelExtraPassword, missing)
	if err != nil {
		return "", err
	}
	if typed {
		again, err := c.ask(labelConfirm, true, missing)
		if err != nil {
			return "", err
		}
		if again != v {
			return "", errs.Problemf("The two extra passwords differ.")
		}
	}
	c.extra.value, c.extra.have = v, true
	return v, nil
}

func extraPasswordHint(src passwordSource) []string {
	if src.declared {
		return []string{"pass --extra-password-file, or run this in a terminal"}
	}
	return []string{"proton account login --extra-password-file FILE", "or run this in a terminal"}
}

func (c *Credentials) User() (string, error) {
	if c.haveUser {
		return c.user, nil
	}
	v := c.signedInAs
	if v == "" {
		var err error
		v, err = c.ask(labelEmail, false, errs.Problemf("An account email is required.").
			Hint("proton account login"))
		if err != nil {
			return "", err
		}
	}
	c.user, c.haveUser = v, true
	return v, nil
}

func (c *Credentials) Password(reason string) (string, error) {
	if c.havePassword {
		return c.password, nil
	}
	v, err := c.readPassword(reason)
	if err != nil {
		return "", err
	}
	c.password, c.havePassword = v, true
	return v, nil
}

type PasswordKind struct{ label, purpose string }

var (
	AccountPassword = PasswordKind{"New password", "change your password"}
	LoginPassword   = PasswordKind{"New login password", "change your login password"}
	SecondPassword  = PasswordKind{"New second password", "change your second password"}
)

func (c *Credentials) SupplyNewPassword(file string) error {
	return c.from(&c.chosen.source, "--new-password-file", file)
}

// NewPasswordOffered reports whether one arrived on the command line, which is
// what lets a command judge it before it asks Proton anything.
func (c *Credentials) NewPasswordOffered() bool {
	return c.chosen.source.file != "" || c.chosen.source.stdin != nil
}

func (c *Credentials) ChoosePassword(kind PasswordKind) (string, error) {
	if c.chosen.have {
		return c.chosen.value, nil
	}
	missing := errs.Problemf("A new password is required to %s.", kind.purpose).
		Hint("pass --new-password-file, or run this in a terminal")
	typed := !c.NewPasswordOffered()
	v, err := c.read(c.chosen.source, kind.label, missing)
	if err != nil {
		return "", err
	}
	if typed {
		again, err := c.ask(labelConfirm, true, missing)
		if err != nil {
			return "", err
		}
		if again != v {
			return "", errs.Problemf("The two passwords differ.")
		}
	}
	c.chosen.value, c.chosen.have = v, true
	return v, nil
}

func (c *Credentials) PasswordOffered() bool {
	return c.source.file != "" || c.source.stdin != nil
}

func (c *Credentials) readPassword(reason string) (string, error) {
	label := labelPassword
	if c.previous.have || c.chosen.source.declared {
		label = labelCurrentPassword
	}
	return c.read(c.source, label,
		errs.Problemf("Your password is required to %s.", reason).
			Hint(c.source.hint("--password-file")...))
}

func (c *Credentials) SupplyPreviousPassword(file string) error {
	return c.from(&c.previous.source, "--previous-password-file", file)
}

func (c *Credentials) PreviousPassword() (string, error) {
	if c.previous.have {
		return c.previous.value, nil
	}
	v, err := c.read(c.previous.source, labelPreviousPassword,
		errs.Problemf("The password from before the reset is required to reactivate your keys.").
			Hint(c.previous.source.hint("--previous-password-file")...))
	if err != nil {
		return "", err
	}
	c.previous.value, c.previous.have = v, true
	return v, nil
}

func (c *Credentials) SupplyRecoveryPhrase(file string) error {
	return c.from(&c.phrase.source, "--recovery-phrase-file", file)
}

func (c *Credentials) RecoveryPhrase() (string, error) {
	if c.phrase.have {
		return c.phrase.value, nil
	}
	v, err := c.read(c.phrase.source, labelRecoveryPhrase,
		errs.Problemf("The recovery phrase is required to reactivate your keys with it.").
			Hint(c.phrase.source.hint("--recovery-phrase-file")...))
	if err != nil {
		return "", err
	}
	c.phrase.value, c.phrase.have = v, true
	return v, nil
}

// KeyPassword returns the secret the account's keys are locked with.
//
// Two-password mode keeps that secret apart from the one that signs in, so which
// of the two is asked for is the account's to decide - it is answered by Proton
// rather than by the command, and reaches here as twoPassword.
func (c *Credentials) KeyPassword(twoPassword bool) (string, error) {
	if twoPassword {
		return c.secondPassword()
	}
	return c.Password("unlock your keys")
}

func (c *Credentials) secondPassword() (string, error) {
	if c.second.have {
		return c.second.value, nil
	}
	v, err := c.read(c.second.source, labelSecondPassword,
		errs.Problemf("This account uses two-password mode, so your second password is required.").
			Hint(c.second.source.hint("--second-password-file")...))
	if err != nil {
		return "", err
	}
	c.second.value, c.second.have = v, true
	return v, nil
}

func (c *Credentials) read(src passwordSource, label string, missing error) (string, error) {
	if src.file != "" {
		return ReadSecretFile(src.file)
	}
	if src.stdin != nil {
		return ReadSecretStdin(src.stdin)
	}
	return c.ask(label, true, missing)
}

func (c *Credentials) TOTP() (string, error) {
	if c.haveTOTP {
		return c.totp, nil
	}
	v := c.flagTOTP
	if v == "" {
		var err error
		v, err = c.ask(labelTOTP, false,
			errs.Problemf("This account has two-factor authentication enabled, so a code is required.").
				Hint("pass --totp, or run this in a terminal").Exit(2))
		if err != nil {
			return "", err
		}
	}
	c.totp, c.haveTOTP = v, true
	return v, nil
}

func (c *Credentials) SecurityKeyPIN() (string, error) {
	return c.ask(labelSecurityKeyPIN, true,
		errs.Problemf("This security key asks for its PIN, and there is nobody here to ask.").
			Hint("run this in a terminal, or sign in with --totp instead").Exit(2))
}

func (c *Credentials) prefersSecurityKey(alsoTOTP bool) bool {
	switch {
	case !alsoTOTP:
		return true
	case c.haveTOTP || c.flagTOTP != "":
		return false
	case !c.ui.CanPrompt():
		return false
	}
	c.ui.Instruct("This account also has a security key. Press Enter to use it instead of a code.")
	code, err := c.prompter().Line(labelTOTP)
	if err != nil || code == "" {
		return true
	}
	c.totp, c.haveTOTP = code, true
	return false
}

func (c *Credentials) prompter() *ui.Prompter {
	if c.prompt == nil {
		c.prompt = c.ui.Ask()
	}
	return c.prompt
}

func (c *Credentials) ask(label string, secret bool, missing error) (string, error) {
	if !c.ui.CanPrompt() {
		return "", missing
	}
	p := c.prompter()
	var (
		v   string
		err error
	)
	if secret {
		v, err = p.Secret(label)
	} else {
		v, err = p.Line(label)
	}
	if err != nil {
		return "", err
	}
	if v == "" {
		return "", missing
	}
	return v, nil
}
