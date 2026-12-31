package kit

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/roman-16/proton-cli/internal/app"
	"github.com/roman-16/proton-cli/internal/confirm"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/ui"
	"github.com/spf13/cobra"
)

func tree(verb string, body func() error) *cobra.Command {
	root := &cobra.Command{Use: Program}
	mail := &cobra.Command{Use: "mail"}
	messages := &cobra.Command{Use: "messages"}
	leaf := &cobra.Command{Use: verb, RunE: Run(nil, func(*Invocation) error { return body() })}
	messages.AddCommand(leaf)
	mail.AddCommand(messages)
	root.AddCommand(mail)
	return leaf
}

func gated(t *testing.T, policy, verb, answer string, yes bool) (ran bool, out string, err error) {
	t.Helper()
	source, parseErr := confirm.Parse(policy)
	if parseErr != nil {
		t.Fatalf("Parse(%q): %v", policy, parseErr)
	}
	var errb bytes.Buffer
	a := &app.App{
		Yes:     yes,
		Confirm: confirm.Policy{source},
		UI: ui.New(ui.Options{
			Out: &bytes.Buffer{}, Err: &errb,
			In:      strings.NewReader(answer),
			NoInput: answer == noTerminal,
		}),
	}
	leaf := tree(verb, func() error { ran = true; return nil })
	leaf.SetContext(app.WithApp(context.Background(), a))
	err = leaf.RunE(leaf, nil)
	return ran, errb.String(), err
}

func TestADeniedCommandNeverRuns(t *testing.T) {
	ran, _, err := gated(t, "reads=deny", "list", "y\n", false)
	if ran {
		t.Error("the body ran despite a deny")
	}
	var coder errs.ExitCoder
	if err == nil || !errors.As(err, &coder) || coder.ExitCode() != ExitRefused {
		t.Errorf("err = %v, want exit %d", err, ExitRefused)
	}
}

func TestYesDoesNotUnlockADeny(t *testing.T) {
	if ran, _, _ := gated(t, "reads=deny", "list", "y\n", true); ran {
		t.Error("--yes let a denied command through")
	}
}

func TestARefusalCarriesNoRemedy(t *testing.T) {
	_, _, err := gated(t, "reads=deny", "list", "", false)
	var hinter errs.Hinter
	if errors.As(err, &hinter) && len(hinter.Hints()) > 0 {
		t.Errorf("a refusal offered %v", hinter.Hints())
	}
}

func TestAReadIsAskedAboutByName(t *testing.T) {
	ran, out, err := gated(t, "reads", "list", "y\n", false)
	if !ran || err != nil {
		t.Fatalf("a yes should let it run: ran=%v err=%v", ran, err)
	}
	if want := "Would run " + Program + " mail messages list. Continue?"; !strings.Contains(out, want) {
		t.Errorf("prompt was %q, want it to contain %q", out, want)
	}
}

func TestAReadIsNotRunWithoutAYes(t *testing.T) {
	for _, answer := range []string{"\n", "n\n", "no\n", "maybe\n"} {
		if ran, _, _ := gated(t, "reads", "list", answer, false); ran {
			t.Errorf("%q let the command run", answer)
		}
	}
}

func TestAReadWithNobodyToAskIsRefused(t *testing.T) {
	ran, _, err := gated(t, "all", "list", noTerminal, false)
	if ran {
		t.Error("the body ran with nobody to ask")
	}
	var hinter errs.Hinter
	if !errors.As(err, &hinter) || !strings.Contains(strings.Join(hinter.Hints(), " "), "--yes") {
		t.Errorf("err = %v, want a hint naming --yes", err)
	}
}

func TestYesAnswersTheQuestionInAdvance(t *testing.T) {
	if ran, _, err := gated(t, "all", "list", noTerminal, true); !ran || err != nil {
		t.Errorf("--yes should have let it run: ran=%v err=%v", ran, err)
	}
}

func TestAMutationIsNotStoppedAtTheGate(t *testing.T) {
	if ran, _, err := gated(t, "mutations", "delete", noTerminal, false); !ran || err != nil {
		t.Errorf("a mutation should reach its body: ran=%v err=%v", ran, err)
	}
}

func TestNoPolicyLetsEverythingThrough(t *testing.T) {
	for _, verb := range []string{"list", "delete"} {
		if ran, _, err := gated(t, "", verb, noTerminal, false); !ran || err != nil {
			t.Errorf("%s: ran=%v err=%v", verb, ran, err)
		}
	}
}

func TestClassifyReadsTheVerb(t *testing.T) {
	for _, tc := range []struct {
		verb                   string
		mutating, irreversible bool
	}{
		{"list", false, false},
		{"send", true, false},
		{"delete", true, true},
		{"empty", true, true},
	} {
		got := classify(tree(tc.verb, nil))
		if got.Mutating != tc.mutating || got.Irreversible != tc.irreversible {
			t.Errorf("%s: %+v, want mutating=%v irreversible=%v",
				tc.verb, got, tc.mutating, tc.irreversible)
		}
		if want := []string{"mail", "messages", tc.verb}; strings.Join(got.Path, " ") != strings.Join(want, " ") {
			t.Errorf("%s: path %v, want %v", tc.verb, got.Path, want)
		}
	}
}

func TestACreationIsAskedAboutUnderAnAskPolicy(t *testing.T) {
	source, err := confirm.Parse("mutations")
	if err != nil {
		t.Fatal(err)
	}
	a := &app.App{
		Confirm: confirm.Policy{source},
		UI:      ui.New(ui.Options{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}, NoInput: true}),
	}
	created := false
	leaf := &cobra.Command{Use: "send", RunE: Run(nil, func(c *Invocation) error {
		return Create(c, ui.ResultSpec{Action: ui.Sent, Kind: "messages", Name: "Atelier"}, func() (string, error) {
			created = true
			return "id", nil
		})
	})}
	root := &cobra.Command{Use: Program}
	root.AddCommand(leaf)
	leaf.SetContext(app.WithApp(context.Background(), a))
	err = leaf.RunE(leaf, nil)
	if created || err == nil {
		t.Errorf("created %v, err %v; want the send refused with nobody to ask", created, err)
	}
}

func TestAChangeThatLosesSomethingAsksWhateverItsVerb(t *testing.T) {
	applied, err := mutation(t, signedIn(&app.App{}), noTerminal, ui.ResultSpec{Action: ui.Updated, Kind: "events", Count: 1, Loses: true}, false)
	if applied || err == nil || !strings.Contains(err.Error(), "cannot be undone") {
		t.Errorf("applied %v, err %v; want a refusal saying it cannot be undone", applied, err)
	}
}

func reaching(t *testing.T, policy, answer string, yes bool, body func(*Invocation) error) (out string, err error) {
	t.Helper()
	return acting(t, "mail messages get", policy, answer, yes, false, body)
}

func acting(t *testing.T, command, policy, answer string, yes, dryRun bool, body func(*Invocation) error) (out string, err error) {
	t.Helper()
	source, parseErr := confirm.Parse(policy)
	if parseErr != nil {
		t.Fatalf("Parse(%q): %v", policy, parseErr)
	}
	var errb bytes.Buffer
	a := signedIn(&app.App{DryRun: dryRun, Yes: yes, Confirm: confirm.Policy{source}, UI: ui.New(ui.Options{
		Format: ui.FormatText, Out: &bytes.Buffer{}, Err: &errb,
		In: strings.NewReader(answer), NoInput: answer == noTerminal,
	})})
	parent := &cobra.Command{Use: Program}
	for _, word := range strings.Fields(command) {
		child := &cobra.Command{Use: word}
		parent.AddCommand(child)
		parent = child
	}
	parent.RunE = Run(nil, body)
	parent.SetContext(app.WithApp(context.Background(), a))
	err = parent.RunE(parent, nil)
	return errb.String(), err
}

func TestADenyCoversWhatACommandDoesInAnotherApp(t *testing.T) {
	for _, policy := range []string{"mutations=deny", "calendar:all=deny", "calendar events:mutations=deny", "calendar events update:all=deny"} {
		wrote := false
		_, err := reaching(t, policy, "y\n", true, func(c *Invocation) error {
			if !c.Blocks(ChangesEvents) {
				t.Errorf("%s does not block a change to an event", policy)
			}
			return Aside(c, ChangesEvents, ui.ResultSpec{Action: ui.Updated, Kind: "events", Count: 1}, "",
				func() error { wrote = true; return nil })
		})
		var coder errs.ExitCoder
		if wrote || !errors.As(err, &coder) || coder.ExitCode() != ExitRefused {
			t.Errorf("%s: wrote = %v, err = %v", policy, wrote, err)
		}
	}
}

func TestASideEffectOfAReadAsksWhereSomebodyCanAnswer(t *testing.T) {
	spec := ui.ResultSpec{Action: ui.Updated, Kind: "events", Count: 1, Name: "Design review"}
	for _, tc := range []struct {
		name, answer string
		yes, want    bool
		says         string
	}{
		{"yes", "y\n", false, true, "Would update event"},
		{"no", "n\n", false, false, "Would update event"},
		{"nobody there", noTerminal, false, false, "left alone"},
		{"answered in advance", noTerminal, true, true, "Updated event"},
	} {
		wrote := false
		out, err := reaching(t, "mutations", tc.answer, tc.yes, func(c *Invocation) error {
			return Aside(c, ChangesEvents, spec, "left alone", func() error { wrote = true; return nil })
		})
		if err != nil || wrote != tc.want || !strings.Contains(out, tc.says) {
			t.Errorf("%s: wrote = %v, err = %v, said %q", tc.name, wrote, err, out)
		}
	}
}

func TestAMutationIsAskedAboutOnceForEverythingItReaches(t *testing.T) {
	wrote := false
	out, err := reaching(t, "mail:mutations, meet:mutations", "y\n", false, func(c *Invocation) error {
		for _, other := range []string{SendsMail, MakesMeetings} {
			if err := c.Through(other, ""); err != nil {
				return err
			}
		}
		return Mutate(c, ui.ResultSpec{Action: ui.Created, Kind: "events", Count: 1}, func() error { wrote = true; return nil })
	})
	if err != nil || !wrote || strings.Count(out, "Continue?") != 1 {
		t.Errorf("wrote = %v, err = %v, asked %q", wrote, err, out)
	}
}

func TestWhatACommandCannotReachIsLeftOutUnlessItWasNamed(t *testing.T) {
	reads := func(app string) string {
		return map[string]string{"mail": ReadsMail, "drive": DownloadsFiles}[app]
	}
	without := func(app string) string { return Title(app) + " is left alone" }
	run := func(policy string, named bool, apps ...string) (kept []string, out string, err error) {
		out, err = reaching(t, policy, noTerminal, false, func(c *Invocation) error {
			var err error
			kept, err = Within(c, apps, named, reads, without)
			return err
		})
		return kept, out, err
	}

	kept, out, err := run("drive:all=deny", false, "mail", "drive")
	if err != nil || len(kept) != 1 || kept[0] != "mail" ||
		!strings.Contains(out, "Drive is left alone: running proton drive items download is turned off") {
		t.Errorf("kept %v, err %v, said %q", kept, err, out)
	}
	for name, refused := range map[string]func() ([]string, string, error){
		"a named app":  func() ([]string, string, error) { return run("drive:all=deny", true, "mail", "drive") },
		"nothing left": func() ([]string, string, error) { return run("mail:all=deny, drive:all=deny", false, "mail", "drive") },
	} {
		kept, _, err := refused()
		var coder errs.ExitCoder
		if len(kept) != 0 || !errors.As(err, &coder) || coder.ExitCode() != ExitRefused {
			t.Errorf("%s: kept %v, err %v", name, kept, err)
		}
	}
	if kept, _, err := run("drive:all=deny", false); err != nil || len(kept) != 0 {
		t.Errorf("nothing to reach: kept %v, err %v", kept, err)
	}
}

func TestWhatWasAgreedToBeforeTheWorkIsNotAskedAboutAfterIt(t *testing.T) {
	would := ui.ResultSpec{Action: ui.Indexed, Count: 1, Name: "mail"}
	for _, tc := range []struct {
		name, policy, answer string
		yes, works           bool
		asked                int
	}{
		{"yes", "mutations", "y\n", false, true, 1},
		{"no", "mutations", "n\n", false, false, 1},
		{"nobody there", "mutations", noTerminal, false, false, 0},
		{"answered in advance", "mutations", noTerminal, true, true, 0},
		{"no policy", "", noTerminal, false, true, 0},
	} {
		worked := false
		out, err := acting(t, "index create", tc.policy, tc.answer, tc.yes, false, func(c *Invocation) error {
			if err := Agree(c, would); err != nil {
				return err
			}
			worked = true
			return Mutate(c, ui.ResultSpec{Action: ui.Indexed, Kind: "messages", Count: 8}, func() error { return nil })
		})
		if worked != tc.works || (err == nil) != tc.works || strings.Count(out, "Would index mail. Continue?") != tc.asked || strings.Count(out, "Continue?") != tc.asked {
			t.Errorf("%s: worked = %v, err = %v, said %q", tc.name, worked, err, out)
		}
	}
}

func TestAWatchThatChangesThingsAsksByNameUnlessItOnlyPreviews(t *testing.T) {
	for _, tc := range []struct {
		name, answer string
		dryRun, runs bool
		says         string
	}{
		{"yes", "y\n", false, true, "Would run proton drive sync watch. Continue?"},
		{"no", "n\n", false, false, "Would run proton drive sync watch. Continue?"},
		{"a preview", noTerminal, true, true, ""},
	} {
		ran := false
		out, err := acting(t, "drive sync watch", "mutations", tc.answer, false, tc.dryRun, func(*Invocation) error { ran = true; return nil })
		if ran != tc.runs || (err == nil) != tc.runs || !strings.Contains(out, tc.says) {
			t.Errorf("%s: ran = %v, err = %v, said %q", tc.name, ran, err, out)
		}
	}
}
