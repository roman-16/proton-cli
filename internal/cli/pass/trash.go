package pass

import (
	stdctx "context"

	"github.com/roman-16/proton-cli/internal/cli/kit"
	passsvc "github.com/roman-16/proton-cli/internal/service/pass"
	"github.com/roman-16/proton-cli/internal/ui"
	"github.com/spf13/cobra"
)

func trashCmd() *cobra.Command {
	c := &cobra.Command{Use: "trash", Short: "Items you have removed but not yet deleted"}
	c.AddCommand(trashListCmd(), trashRestoreCmd(), trashEmptyCmd())
	return c
}

const (
	trashVaultUsage = "Match only this vault, by name or ID"
	trashScope      = "everything in the trash"
)

func trashed(c *kit.Invocation, vault string) ([]passsvc.Item, error) {
	vaultRef, err := kit.Expand(c.App, vault)
	if err != nil {
		return nil, err
	}
	return c.App.Pass.ItemsTrashed(c.Ctx, vaultRef)
}

func trashListCmd() *cobra.Command {
	var held kit.Held[passsvc.Item]
	var vault string
	c := &cobra.Command{
		Use:   "list",
		Short: "List what is in the trash",
		Long: "List what is in the trash.\n\n" +
			"What a hidden vault holds in its trash is left out unless --vault names it.",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			items, err := trashed(c, vault)
			if err != nil {
				return err
			}
			return held.Answer(c, ui.TableSpec[passsvc.Item]{
				Noun: "items", Columns: itemColumns(),
			}, items)
		}),
	}
	c.Flags().StringVar(&vault, "vault", "", trashVaultUsage)
	held.Register(c, "items",
		kit.Key[passsvc.Item]{Name: "name", Less: func(a, b passsvc.Item) int { return kit.Fold(a.Name, b.Name) }},
		kit.Key[passsvc.Item]{Name: "type", Less: func(a, b passsvc.Item) int { return kit.Fold(a.Type, b.Type) }},
		kit.Key[passsvc.Item]{Name: "modified", Less: func(a, b passsvc.Item) int { return kit.Ints(a.ModifyTime, b.ModifyTime) }},
	)
	return c
}

func trashRestoreCmd() *cobra.Command {
	var all bool
	var vault string
	filtered := func() bool { return all || vault != "" }
	c := &cobra.Command{
		Use:   "restore [REF...]",
		Short: "Put items back where they came from",
		Long: "Put items back where they came from.\n\n" +
			"What a hidden vault holds in its trash is left out of --all unless --vault\n" +
			"names it.",
		RunE: kit.Run([]kit.Step{kit.StepSelection(filtered, "--vault", trashScope), kit.StepExpand}, func(c *kit.Invocation) error {
			selector := kit.Selector[passsvc.Item]{
				Noun: "items", Columns: itemColumns(), IDOf: func(it passsvc.Item) string { return it.ID },
				FilterHint: "--vault", Scope: trashScope,
				ByRef: func(ctx stdctx.Context, reference string) (passsvc.Item, error) {
					shareID, itemID, err := resolveItem(c, reference)
					if err != nil {
						return passsvc.Item{}, err
					}
					it, err := c.App.Pass.ItemGet(ctx, shareID, itemID)
					if err != nil {
						return passsvc.Item{}, err
					}
					return it.Item, nil
				},
			}
			if filtered() {
				selector.ByFilter = func(stdctx.Context) ([]passsvc.Item, error) { return trashed(c, vault) }
			}
			sel, err := kit.Select(c, selector)
			if err != nil {
				return err
			}
			return kit.Mutate(c, ui.ResultSpec{
				Action: ui.Restored, Kind: "items", Count: sel.Len(),
				IDs: sel.IDs, Preview: sel.Preview(),
			}, func() error {
				for _, it := range sel.Rows {
					if err := c.App.Pass.ItemRestore(c.Ctx, it.ShareID, it.ItemID); err != nil {
						return err
					}
				}
				return nil
			})
		}),
	}
	c.Flags().StringVar(&vault, "vault", "", trashVaultUsage)
	kit.All(c.Flags(), &all)
	return c
}

func trashEmptyCmd() *cobra.Command {
	var vault string
	c := &cobra.Command{
		Use:   "empty",
		Short: "Delete everything in the trash, permanently",
		Long: "Delete everything in the trash, permanently.\n\n" +
			"What a hidden vault holds in its trash is left alone unless --vault names it.",
		RunE: kit.Run(nil, func(c *kit.Invocation) error {
			items, err := trashed(c, vault)
			if err != nil {
				return err
			}
			return kit.Mutate(c, ui.ResultSpec{
				Action: ui.Emptied, Kind: "items", Count: len(items),
				Detail: "from the trash", IDs: refsOf(items), Preview: previewOf(items),
			}, func() error {
				for _, it := range items {
					if err := c.App.Pass.ItemDelete(c.Ctx, it.ShareID, it.ItemID); err != nil {
						return err
					}
				}
				return nil
			})
		}),
	}
	c.Flags().StringVar(&vault, "vault", "", trashVaultUsage)
	return c
}

func refsOf(items []passsvc.Item) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func previewOf(items []passsvc.Item) func(*ui.UI) error {
	return kit.Preview("items", itemColumns(), items)
}
