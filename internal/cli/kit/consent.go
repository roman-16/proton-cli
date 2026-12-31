package kit

import (
	"fmt"
	"strings"

	"github.com/roman-16/proton-cli/internal/confirm"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/ui"
	"github.com/spf13/cobra"
)

const ExitRefused = 6

func classify(cmd *cobra.Command) confirm.Command {
	if cmd == nil {
		return confirm.Command{}
	}
	return classified(strings.Fields(cmd.CommandPath())[1:])
}

func classified(path []string) confirm.Command {
	if len(path) == 0 {
		return confirm.Command{}
	}
	verb := path[len(path)-1]
	return confirm.Command{
		Path:         path,
		Mutating:     Mutating[verb] || Changes[strings.Join(path, " ")],
		Irreversible: Irreversible[verb],
	}
}

func gate(c *Invocation) error {
	cmd := classify(c.Cmd)
	decision := c.App.Confirm.Require(cmd)
	switch decision.Outcome {
	case confirm.Deny:
		return refused(c.Cmd, decision.Class)
	case confirm.Ask:
		if cmd.Mutating && !asksByName(c, cmd) {
			return nil
		}
		return askToRun(c, decision.Class)
	}
	return nil
}

func asksByName(c *Invocation, cmd confirm.Command) bool {
	return Opaque[c.Cmd.Name()] || (Changes[strings.Join(cmd.Path, " ")] && !c.App.DryRun)
}

func refused(cmd *cobra.Command, class confirm.Class) error {
	subject := class.Subject()
	if subject == "" {
		subject = "running " + named(cmd)
	}
	return errs.Problemf("%s is turned off by your confirmation policy.", subject).Exit(ExitRefused)
}

func askToRun(c *Invocation, class confirm.Class) error {
	if c.App.Yes || c.agreed {
		return nil
	}
	if !c.UI().CanPrompt() {
		return Fail("running %s needs confirmation. %s", invoked(c), policyAsks(class)).
			Hint("--yes to confirm.")
	}
	ok, err := c.UI().Confirm(fmt.Sprintf("Would run %s. Continue?", invoked(c)))
	if err != nil {
		return err
	}
	if !ok {
		return Fail("Cancelled.")
	}
	c.agreed = true
	return nil
}

func invoked(c *Invocation) string {
	name := named(c.Cmd)
	if c.Cmd == nil || !Opaque[c.Cmd.Name()] {
		return name
	}
	return strings.TrimSpace(name + " " + strings.Join(c.Args, " "))
}

func policyAsks(class confirm.Class) string {
	return fmt.Sprintf("Your confirmation policy asks about %s.", class)
}

func named(cmd *cobra.Command) string {
	if cmd == nil {
		return Program
	}
	return cmd.CommandPath()
}

func (c *Invocation) reach(other string) confirm.Decision {
	return c.App.Confirm.Require(classified(strings.Fields(other)))
}

func (c *Invocation) Blocks(other string) bool { return c.reach(other).Outcome == confirm.Deny }

func (c *Invocation) Unrestricted(other string) bool {
	return c.reach(other).Outcome == confirm.Allow
}

func TurnedOff(other string) string {
	return fmt.Sprintf("running %s %s is turned off by your confirmation policy", Program, other)
}

func Title(app string) string { return strings.ToUpper(app[:1]) + app[1:] }

func (c *Invocation) Through(other, doing string) error {
	decision := c.reach(other)
	switch decision.Outcome {
	case confirm.Deny:
		if doing == "" {
			return errs.Problemf("%s.", TurnedOff(other)).Exit(ExitRefused)
		}
		return errs.Problemf("%s, and %s.", doing, TurnedOff(other)).Exit(ExitRefused)
	case confirm.Ask:
		c.through = append(c.through, decision)
	}
	return nil
}

func (c *Invocation) asked() confirm.Decision {
	strongest := c.App.Confirm.Require(classify(c.Cmd))
	for _, d := range c.through {
		if d.Outcome > strongest.Outcome {
			strongest = d
		}
	}
	return strongest
}

func Within[T any](c *Invocation, parts []T, named bool, reads func(T) string, without func(T) string) ([]T, error) {
	kept := make([]T, 0, len(parts))
	for _, part := range parts {
		other := reads(part)
		if named || !c.Blocks(other) {
			if err := c.Through(other, ""); err != nil {
				return nil, err
			}
			kept = append(kept, part)
		}
	}
	if len(kept) == 0 && len(parts) > 0 {
		return nil, c.Through(reads(parts[0]), "")
	}
	if !c.App.DryRun {
		for _, d := range c.through {
			if err := askToRun(c, d.Class); err != nil {
				return nil, err
			}
		}
	}
	for _, part := range parts {
		if other := reads(part); c.Blocks(other) {
			c.Warn("%s: %s.", without(part), TurnedOff(other))
		}
	}
	return kept, nil
}

func Aside(c *Invocation, other string, spec ui.ResultSpec, unasked string, apply func() error) error {
	if c.App.DryRun {
		spec.DryRun = true
		ui.Aside(c.UI(), spec)
		return nil
	}
	switch c.reach(other).Outcome {
	case confirm.Deny:
		return c.Through(other, "")
	case confirm.Ask:
		if c.App.Yes {
			break
		}
		if !c.UI().CanPrompt() {
			c.Note("%s", unasked)
			return nil
		}
		if ok, err := ui.Confirm(c.UI(), spec); err != nil || !ok {
			return err
		}
	}
	if err := apply(); err != nil {
		return err
	}
	ui.Aside(c.UI(), spec)
	return nil
}
