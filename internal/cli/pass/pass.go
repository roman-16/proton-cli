package pass

import (
	"errors"
	"log/slog"

	"github.com/roman-16/proton-cli/internal/cli/kit"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/ref"
	"github.com/roman-16/proton-cli/internal/secret"
	passsvc "github.com/roman-16/proton-cli/internal/service/pass"
	"github.com/roman-16/proton-cli/internal/ui"
	"github.com/spf13/cobra"
)

func New() *cobra.Command {
	c := &cobra.Command{
		Use:   "pass",
		Short: "Vaults, logins and secrets",
	}
	c.AddCommand(itemsCmd(), vaultsCmd(), foldersCmd(), aliasesCmd(), trashCmd(), generateCmd(), breachesCmd(), linksCmd(),
		invitationsCmd(), sharedCmd(), sharingCmd(), settingsCmd(),
		exportCmd(), importCmd())
	return c
}

func resolveItem(c *kit.Invocation, reference string) (shareID, itemID string, err error) {
	first, second, err := kit.ExpandPair(c.App, reference)
	if err != nil || first != "" {
		return first, second, err
	}
	shareID, itemID, err = c.App.Pass.ResolveItem(c.Ctx, []string{second})
	return shareID, itemID, pastHiddenVaults(c, second, err)
}

func resolveTrashed(c *kit.Invocation, reference string) (passsvc.Item, error) {
	shareID, itemID, err := kit.ExpandPair(c.App, reference)
	if err != nil {
		return passsvc.Item{}, err
	}
	it, err := c.App.Pass.ResolveTrashed(c.Ctx, shareID, itemID)
	return it, pastHiddenVaults(c, itemID, err)
}

func pastHiddenVaults(c *kit.Invocation, reference string, err error) error {
	var missing *errs.NotFound
	if !errors.As(err, &missing) || ref.Full(reference) {
		return err
	}
	vaults, listErr := c.App.Pass.VaultsList(c.Ctx)
	if listErr != nil {
		// Recorded and not counted. The refusal is on the screen either way; this
		// only costs it the hint about hidden vaults.
		slog.DebugContext(c.Ctx, "pass: whether hidden vaults were left out of a lookup is unknown",
			"error", listErr)
		return err
	}
	for _, v := range vaults {
		if v.Hidden {
			missing.Try = append(missing.Try, "hidden vaults are not searched: "+kit.Program+" pass vaults list")
			break
		}
	}
	return err
}

func resolveVault(c *kit.Invocation, ref string) (string, error) {
	expanded, err := kit.Expand(c.App, ref)
	if err != nil {
		return "", err
	}
	return c.App.Pass.ResolveVault(c.Ctx, expanded)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

type generator struct {
	o                         secret.Options
	noDigits, noSymbols, noUp bool
	separator                 *kit.Enum
}

func (g *generator) register(c *cobra.Command) {
	f := c.Flags()
	f.IntVar(&g.o.Length, "length", secret.DefaultLength, "How many characters")
	f.IntVar(&g.o.Words, "words", 0, "Make a passphrase of this many words instead")
	f.BoolVar(&g.noDigits, "no-digits", false, "Leave the digits out")
	f.BoolVar(&g.noSymbols, "no-symbols", false, "Leave the symbols out")
	f.BoolVar(&g.noUp, "no-uppercase", false, "Leave the capitals out")
	g.separator = &kit.Enum{
		Name: "separator", Usage: "What stands between the words of a passphrase",
		Values: secret.SeparatorNames(), Default: secret.DefaultSeparator,
	}
	g.separator.Register(c)
}

func (g *generator) make() (string, error) {
	separator, err := g.separator.Value()
	if err != nil {
		return "", err
	}
	o := g.o
	o.Separator = separator
	o.Digits, o.Symbols, o.Upper = !g.noDigits, !g.noSymbols, !g.noUp
	pw, err := secret.Make(o)
	if err != nil {
		return "", kit.Fail("%v", err)
	}
	return pw, nil
}

func generateCmd() *cobra.Command {
	var g generator
	c := &cobra.Command{
		Use:   "generate",
		Short: "Make a password",
		Long: "Make a password, without storing it anywhere.\n\n" +
			"Runs locally. It reaches no account and needs no session.\n\n" +
			"The alphabet leaves out i, o, l and their capitals, which are easily\n" +
			"misread. They are used only when letters are all the password may contain.\n\n" +
			"Every character kind you ask for is guaranteed to appear at least once.\n\n" +
			"--words makes a passphrase instead, from Proton's own wordlist. Each word is\n" +
			"capitalised and followed by a digit, unless --no-uppercase or --no-digits\n" +
			"says otherwise.",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			pw, err := g.make()
			if err != nil {
				return err
			}
			return kit.Show(c, ui.RecordSpec{
				Object: struct {
					Password string `json:"password"`
				}{pw},
				Fields: []ui.Field{{Label: "Password", Value: pw}},
			})
		}),
	}
	g.register(c)
	return c
}
