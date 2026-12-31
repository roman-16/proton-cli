package kit

import (
	"strings"
	"unicode"

	"github.com/roman-16/proton-cli/internal/app"
	"github.com/roman-16/proton-cli/internal/config"
	"github.com/roman-16/proton-cli/internal/idcache"
	"github.com/roman-16/proton-cli/internal/profile"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type Argument struct {
	Name     string
	Optional bool
	Variadic bool
}

func Arguments(use string) []Argument {
	fields := strings.Fields(use)
	out := make([]Argument, 0, len(fields))
	for _, f := range fields[min(1, len(fields)):] {
		optional := strings.HasPrefix(f, "[")
		f = strings.Trim(f, "[]{}()")
		variadic := strings.HasSuffix(f, "...")
		f = strings.TrimSuffix(f, "...")
		if f == "" || f == "|" {
			continue
		}
		if f == strings.ToUpper(f) && strings.ContainsFunc(f, unicode.IsLetter) {
			out = append(out, Argument{Name: f, Optional: optional, Variadic: variadic})
		}
	}
	return out
}

func At(args []Argument, i int) Argument {
	if i < len(args) {
		return args[i]
	}
	if n := len(args); n > 0 && args[n-1].Variadic {
		return args[n-1]
	}
	return Argument{}
}

func Picks(c *cobra.Command, arg Argument) string {
	switch picks := Placeholders[arg.Name].Picks; picks {
	case "":
		return ""
	case PicksHolding:
		return Holding(c)
	case PicksAddressed:
		return Addressed(c)
	default:
		return picks
	}
}

func Holding(c *cobra.Command) string {
	if c == nil || c.Parent() == nil {
		return ""
	}
	return commandPath(c.Parent())
}

func Addressed(c *cobra.Command) string {
	if c == nil {
		return ""
	}
	if declared := c.Annotations[Addresses]; declared != "" {
		return declared
	}
	for n := c.Parent(); n != nil && n.Parent() != nil; n = n.Parent() {
		if listsWholly(n) {
			return commandPath(n)
		}
	}
	return ""
}

func listsWholly(c *cobra.Command) bool {
	for _, sub := range c.Commands() {
		if sub.Name() == "list" && len(Arguments(sub.Use)) == 0 {
			return true
		}
	}
	return false
}

func InstallArguments(root *cobra.Command) {
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			walk(sub)
		}
		if c.HasSubCommands() {
			return
		}
		installFlagCompletion(c)
		args := Arguments(c.Use)
		c.Args = counting(args, c.Args)
		if c.ValidArgsFunction != nil || len(c.ValidArgs) > 0 || !namesAnything(c, args) {
			return
		}
		c.ValidArgsFunction = func(cmd *cobra.Command, typed []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			return complete(cmd, At(args, len(typed)), toComplete)
		}
	}
	walk(root)
}

const (
	completionWords = "kit-completion-words"
	completionPicks = "kit-completion-picks"
)

func Completes(c *cobra.Command, flag string, words []string, collections ...string) {
	_ = c.Flags().SetAnnotation(flag, completionWords, words)
	if len(collections) > 0 {
		_ = c.Flags().SetAnnotation(flag, completionPicks, collections)
	}
}

func installFlagCompletion(c *cobra.Command) {
	c.LocalFlags().VisitAll(func(f *pflag.Flag) {
		words := f.Annotations[completionWords]
		collections := f.Annotations[completionPicks]
		if collections == nil {
			collections = Flags[f.Name].Picks
		}
		if _, answers := c.GetFlagCompletionFunc(f.Name); answers || len(words)+len(collections) == 0 {
			return
		}
		_ = c.RegisterFlagCompletionFunc(f.Name,
			func(cmd *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
				return offer(cmd, words, collections, toComplete)
			})
	})
}

func namesAnything(c *cobra.Command, args []Argument) bool {
	for _, a := range args {
		if Picks(c, a) != "" {
			return true
		}
	}
	return false
}

func complete(cmd *cobra.Command, arg Argument, toComplete string) ([]string, cobra.ShellCompDirective) {
	collection := Picks(cmd, arg)
	if collection == "" {
		return nil, cobra.ShellCompDirectiveDefault
	}
	return offer(cmd, nil, []string{collection}, toComplete)
}

func offer(cmd *cobra.Command, words, collections []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	var out []string
	seen := map[string]bool{}
	for _, w := range words {
		if strings.HasPrefix(strings.ToLower(w), strings.ToLower(toComplete)) && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	cache, remembered := seenBy(cmd)
	if !remembered {
		collections = nil
	}
	for _, collection := range collections {
		for _, c := range cache.Candidates(collection, toComplete) {
			if seen[c.Value] {
				continue
			}
			seen[c.Value] = true
			if c.About == "" {
				out = append(out, c.Value)
				continue
			}
			out = append(out, c.Value+"\t"+c.About)
		}
	}
	if len(out) == 0 {
		if toComplete != "" || len(collections) == 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return cobra.AppendActiveHelp(nil,
				"Nothing seen yet - run `"+Program+" "+collections[0]+" list` first"),
			cobra.ShellCompDirectiveNoFileComp
	}
	return out, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveKeepOrder
}

func seenBy(c *cobra.Command) (cache *idcache.Cache, remembered bool) {
	flag := ""
	if f := c.Flags().Lookup("profile"); f != nil {
		flag = f.Value.String()
	}
	var file *config.File
	if path, from, err := config.Path(configFlag(c)); err == nil {
		file, _, _ = config.Load(path, from)
	}
	name, err := config.Profile(file, flag)
	if err != nil {
		name = profile.Name{}
	}
	return app.Seen(name), !config.IDCacheOff(file, name, boolFlag(c, "no-id-cache"))
}

func boolFlag(c *cobra.Command, name string) *bool {
	if !c.Flags().Changed(name) {
		return nil
	}
	value, err := c.Flags().GetBool(name)
	if err != nil {
		return nil
	}
	return &value
}

func configFlag(c *cobra.Command) string {
	if f := c.Flags().Lookup("config"); f != nil {
		return f.Value.String()
	}
	return ""
}
