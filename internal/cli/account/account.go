package account

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/roman-16/proton-cli/internal/account/session"
	"github.com/roman-16/proton-cli/internal/app"
	"github.com/roman-16/proton-cli/internal/cli/kit"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/profile"
	"github.com/roman-16/proton-cli/internal/proton"
	acctsvc "github.com/roman-16/proton-cli/internal/service/account"
	"github.com/roman-16/proton-cli/internal/ui"
	"github.com/roman-16/proton-cli/internal/units"
	"github.com/spf13/cobra"
)

func New() *cobra.Command {
	c := &cobra.Command{
		Use:   "account",
		Short: "Your Proton account, its settings and your session",
	}
	c.AddCommand(breachesCmd(), deleteCmd(), exportCmd(), getCmd(), keysCmd(), loginCmd(), logoutCmd(),
		profilesCmd(), securityLogCmd(), sessionsCmd(), settingsCmd())
	return c
}

type state struct {
	*acctsvc.Account
	Profile  string   `json:"profile"`
	Session  string   `json:"session"`
	Unlocked bool     `json:"unlocked"`
	Scopes   []string `json:"scopes"`
}

func getCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get",
		Short: "Show the account, its storage and this machine's session",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			acct, err := c.App.Account.Get(c.Ctx)
			if err != nil {
				return err
			}
			st := state{Account: acct, Profile: c.App.Profile.String(), Session: "valid"}
			if sess, err := session.Load(c.App.Profile); err == nil {
				st.Unlocked = sess.Unlocked()
			} else {
				// Recorded and not counted: the record shows "Unlocked: no",
				// which is what a session that cannot be read amounts to. Without
				// this line the two causes are indistinguishable on screen.
				slog.DebugContext(c.Ctx, "session unreadable, reporting locked", "error", err.Error())
			}
			if scopes, err := proton.Scopes(c.Ctx, c.App.API); err == nil {
				st.Scopes = scopes
			} else {
				// Recorded and not counted: the field is omitted, which reads as
				// an account with no scopes. Anything judging a plan by them needs
				// to be able to tell that apart from the lookup having failed.
				slog.DebugContext(c.Ctx, "scopes unavailable, omitting them", "error", err.Error())
			}

			return kit.Show(c, ui.RecordSpec{
				Object: st,
				Fields: []ui.Field{
					{Label: "Email", Value: acct.Email},
					{Label: "Username", Value: acct.Username},
					{Label: "Name", Value: acct.DisplayName},
					{Label: "Storage", Value: storage(acct.UsedSpace, acct.MaxSpace)},
					{Label: "Max Upload", Value: units.Size(acct.MaxUpload)},
					{Label: "Profile", Value: st.Profile},
					{Label: "Session", Value: st.Session, Always: true},
					{Label: "Unlocked", Value: yesNo(st.Unlocked), Always: true},
					{Label: "Locked keys", Value: count(acct.LockedKeys), Role: ui.Caution},
					{Label: "ID", Value: acct.ID, ID: true},
				},
			})
		}),
	}
}

const storageBar = 20

func storage(used, max int64) string {
	if max <= 0 {
		return units.Size(used)
	}
	ratio := float64(used) / float64(max)
	filled := int(ratio * storageBar)
	if filled > storageBar {
		filled = storageBar
	}
	bar := strings.Repeat(ui.GlyphBarFilled, filled) +
		strings.Repeat(ui.GlyphBarPending, storageBar-filled)
	return fmt.Sprintf("%s  %3.0f%%  %s of %s", bar, ratio*100, units.Size(used), units.Size(max))
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func count(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%d", n)
}

func loginCmd() *cobra.Command {
	var (
		extra  kit.ExtraPassword
		qr     bool
		reauth kit.Reauth
		second kit.SecondPassword
		user   string
	)
	c := &cobra.Command{
		Use:         "login",
		Short:       "Sign in and save the session for this profile",
		Annotations: map[string]string{kit.SignedOut: "yes"},
		Long: "Sign in and save the session for this profile.\n\n" +
			"Signing in also unlocks your keys, so your password is needed once per\n" +
			"machine and not again. Anything a flag has not set is asked for, as long as\n" +
			"this is a terminal.\n\n" +
			"Security key: you are asked to touch it. If the account also has an\n" +
			"authenticator app, pressing Enter at the code prompt reaches for the key\n" +
			"instead. A key needs a person present, so unattended jobs want --totp.\n\n" +
			"Two-password mode: the second password is asked for after signing in. That\n" +
			"is the password your keys are locked with. A one-password account is never\n" +
			"asked for it.\n\n" +
			"Pass extra password: not asked for here. The first `pass` command asks, and\n" +
			"the session can then reach Pass for as long as it lives. Pass it now with\n" +
			"--extra-password-file when there is nobody to ask.\n\n" +
			"Human verification: Proton may ask you to prove you are human. The page is\n" +
			"printed and can be solved on any device, so a machine with no display signs\n" +
			"in like any other. A run that cannot ask prints the page and the token to\n" +
			"repeat the command with.\n\n" +
			"--qr asks for nothing at all. It prints a code to approve on a device that\n" +
			"is already signed in, and signs in as whoever approves it, so it takes none\n" +
			"of the flags that name an account or carry a secret. A code lasts nine\n" +
			"minutes.\n\n" +
			"Signing in again as the same account, with any of its addresses, changes\n" +
			"nothing, so an unattended job can run it first to recover from an expired\n" +
			"session.",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			if qr {
				if err := refuseCredentials(c); err != nil {
					return err
				}
			}
			would := signedIn(c, wouldSignInAs(c, user, qr))
			if c.App.DryRun {
				return kit.Mutate(c, would, func() error { return nil })
			}
			if err := kit.Agree(c, would); err != nil {
				return err
			}
			if err := reauth.Supply(c); err != nil {
				return err
			}
			if err := second.Supply(c); err != nil {
				return err
			}
			if err := extra.Supply(c); err != nil {
				return err
			}
			if err := signIn(c, qr, user); err != nil {
				return err
			}
			return kit.Mutate(c, signedIn(c, c.App.Email()), func() error { return nil })
		}),
	}
	c.Flags().StringVar(&user, "user", "", "Proton account email to sign in as")
	c.Flags().BoolVar(&qr, "qr", false, "Sign in by approving a code on another device")
	extra.Declare(c)
	reauth.Declare(c)
	second.Declare(c)
	return c
}

func signIn(c *kit.Invocation, qr bool, user string) error {
	if !qr {
		return c.App.Login(c.Ctx, user)
	}
	return c.App.LoginQR(c.Ctx, func(code string) error { return showCode(c, code) })
}

func showCode(c *kit.Invocation, code string) error {
	u := c.UI()
	u.Instruct("Scan this with a Proton app on a device that is already signed in:")
	u.Break()
	if err := u.QR(code); err != nil {
		return err
	}
	u.Break()
	u.Instruct("In Proton Mail on a phone: Settings, then Sign in on another device.")
	u.Instruct("Without a camera, run this on a device that is already signed in:")
	u.Break()
	u.Instruct("  " + kit.Program + " account sessions create " + code)
	u.Break()
	u.Instruct("Waiting for approval. Ctrl+C stops.")
	return nil
}

func signedIn(c *kit.Invocation, account string) ui.ResultSpec {
	return ui.ResultSpec{
		Action: ui.SignedIn, Count: 1, Name: account,
		Detail: fmt.Sprintf("(profile %q)", c.App.Profile),
	}
}

func wouldSignInAs(c *kit.Invocation, user string, qr bool) string {
	switch {
	case qr:
		return "whoever approves the code"
	case user != "":
		return user
	case c.App.Email() != "":
		return c.App.Email()
	}
	return "the account you name"
}

func refuseCredentials(c *kit.Invocation) error {
	for _, flag := range []string{"password-file", "second-password-file", "totp"} {
		if c.Changed(flag) {
			return kit.Fail("--qr proves the account on the other device, so --%s has nothing to prove here.", flag)
		}
	}
	if c.Changed("user") {
		return kit.Fail("--qr signs in as whoever approves the code, so it cannot be told which account to expect.")
	}
	return nil
}

func logoutCmd() *cobra.Command {
	var all, local bool
	c := &cobra.Command{
		Use:   "logout",
		Short: "Sign out, ending the session at Proton",
		Long: "Sign out, ending the session at Proton and removing it from this machine.\n\n" +
			"When Proton cannot be reached, the profile keeps its session and nothing\n" +
			"after it is signed out. Run the command again, or pass --local to remove\n" +
			"the session from this machine only, leaving it valid at Proton.",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			targets := []profile.Name{c.App.Profile}
			if all {
				profiles, err := session.Profiles(c.Ctx)
				if err != nil {
					return err
				}
				names := make([]string, 0, len(profiles))
				for _, p := range profiles {
					names = append(names, p.Name)
				}
				if targets, err = profile.Names(names); err != nil {
					return err
				}
			}
			refs := make([]string, 0, len(targets))
			for _, t := range targets {
				refs = append(refs, t.String())
			}
			if len(targets) == 0 {
				return kit.Mutate(c, ui.ResultSpec{Action: ui.SignedOut, Kind: "profiles"},
					func() error { return nil })
			}

			return kit.Mutate(c, ui.ResultSpec{
				Action: ui.SignedOut, Kind: "profiles", Count: len(targets),
				Name: single(refs), IDs: refs,
			}, func() error {
				for _, name := range targets {
					if err := c.App.SignOut(c.Ctx, name, local); err != nil {
						return revokeFailed(err, logoutAgain(c.App.Profile, all))
					}
				}
				return nil
			})
		}),
	}
	kit.All(c.Flags(), &all)
	c.Flags().BoolVar(&local, "local", false, "Remove the session from this machine only, leaving it valid at Proton")
	return c
}

func logoutAgain(current profile.Name, all bool) string {
	switch {
	case all:
		return kit.Program + " account logout --all"
	case current.IsDefault():
		return kit.Program + " account logout"
	}
	return kit.Program + " account logout --profile " + current.String()
}

func revokeFailed(err error, again string) error {
	var refused *app.RevokeError
	if !errors.As(err, &refused) {
		return err
	}
	code := 1
	var coder errs.ExitCoder
	if errors.As(refused.Err, &coder) {
		code = coder.ExitCode()
	}
	return kit.Fail("Could not revoke the session of profile %q: %v", refused.Profile, refused.Err).
		Hint(again, again+" --local").Exit(code)
}

func single(ss []string) string {
	if len(ss) == 1 {
		return ss[0]
	}
	return ""
}
