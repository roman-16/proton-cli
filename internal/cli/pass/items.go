package pass

import (
	stdctx "context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/roman-16/proton-cli/internal/cli/kit"
	"github.com/roman-16/proton-cli/internal/credcheck"
	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/otp"
	"github.com/roman-16/proton-cli/internal/passfile"
	passsvc "github.com/roman-16/proton-cli/internal/service/pass"
	pb "github.com/roman-16/proton-cli/internal/service/pass/proto"
	"github.com/roman-16/proton-cli/internal/ui"
	"github.com/roman-16/proton-cli/internal/units"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// itemTypes are the kinds of item Pass stores, spelled the way a CLI spells
// things. Proton's own names are camelCase (creditCard, sshKey); kebab-case is the
// convention everywhere else here, so these are the CLI's spelling of the same set.
var itemTypes = []string{"login", "note", "credit-card", "wifi", "ssh-key", "identity", "alias", "custom"}

func itemsCmd() *cobra.Command {
	c := &cobra.Command{Use: "items", Short: "Logins, notes, cards and the rest"}
	c.AddCommand(attachmentsCmd(), passkeysCmd(), itemsListCmd(), itemsGetCmd(), itemsCreateCmd(), itemsUpdateCmd(),
		itemsMoveCmd(), itemsRevisionsCmd(), itemsTOTPCmd(), itemsShareCmd(),
		itemsPinCmd("pin", "Keep items at the top of the list", ui.Pinned, true),
		itemsPinCmd("unpin", "Stop keeping items at the top", ui.Unpinned, false),
		itemsMonitorCmd("exclude", "Leave logins out of Pass Monitor's checks", excludeLong,
			ui.Excluded, "from Pass Monitor", true),
		itemsMonitorCmd("include", "Bring logins back into Pass Monitor's checks", "",
			ui.Included, "in Pass Monitor", false),
		itemsTrashCmd(), itemsDeleteCmd())
	return c
}

func itemsMoveCmd() *cobra.Command {
	var f filters
	var into string
	c := &cobra.Command{
		Use:   "move [REF...]",
		Short: "Put items in another vault or folder",
		Long: "Put items in another vault or folder.\n\n" +
			"--into is a vault, or a folder by its path from its vault: Personal/Banking.\n" +
			"A vault alone is its top, outside every folder. Putting items in a folder\n" +
			"needs a paid Pass plan.\n\n" +
			"Items keep their history and everything they hold. One moved to another\n" +
			"vault gets a new ID. Each moved item's ID is printed on stdout.",
		RunE: kit.Run([]kit.Step{f.check, kit.StepSelection(f.set, itemFilterHint, itemScope), kit.StepExpand},
			func(c *kit.Invocation) error {
				to, err := resolvePlace(c, into)
				if err != nil {
					return err
				}
				if to.FolderID != "" {
					if err := c.App.Pass.CheckFiling(c.Ctx); err != nil {
						return err
					}
				}
				sel, err := selectItems(c, &f)
				if err != nil {
					return err
				}
				var rows []passsvc.Item
				var ids []string
				for _, it := range sel.Rows {
					if it.ShareID == to.ShareID && it.FolderID == to.FolderID {
						continue
					}
					rows = append(rows, it)
					ids = append(ids, it.ID)
				}
				return kit.Relocate(c, ui.ResultSpec{
					Action: ui.Moved, Kind: "items", Count: len(rows), IDs: ids,
					Name:    kit.Sole(rows, func(it passsvc.Item) string { return it.Name }),
					Detail:  "into " + to.Label,
					Preview: kit.Preview("items", itemColumns(), rows),
				}, func() ([]string, []passsvc.MoveRefusal, error) {
					return c.App.Pass.ItemsMove(c.Ctx, rows, to)
				})
			}),
	}
	c.Flags().StringVar(&into, "into", "", "Where to put them: a vault, or a folder by path or ID")
	_ = c.MarkFlagRequired("into")
	kit.Completes(c, "into", nil, "pass vaults", "pass folders")
	f.register(c)
	return c
}

func itemColumns() []ui.Column[passsvc.Item] {
	return []ui.Column[passsvc.Item]{
		{Header: "ID", ID: true, Cell: func(it passsvc.Item) string { return it.ID }},
		{Header: "TYPE", Cell: func(it passsvc.Item) string { return it.Type }},
		{Header: "NAME", Flex: true, Handle: true, Cell: func(it passsvc.Item) string { return it.Name }},
		{Header: "USERNAME", Flex: true, Cell: func(it passsvc.Item) string {
			if it.Username != "" {
				return it.Username
			}
			return it.Email
		}},
		{Header: "MODIFIED", Cell: func(it passsvc.Item) string { return units.Time(it.ModifyTime) }},
		{Header: "FOLDER", Sparse: true, Cell: func(it passsvc.Item) string { return it.Folder }},
	}
}

func riskColumn() ui.Column[passsvc.Item] {
	return ui.Column[passsvc.Item]{Header: "RISK", Cell: func(it passsvc.Item) string {
		if it.ReuseGroup > 0 {
			return fmt.Sprintf("%s #%d", it.Risk, it.ReuseGroup)
		}
		return string(it.Risk)
	}}
}

func itemOrder() kit.Comparators[passsvc.Item] {
	return kit.Comparators[passsvc.Item]{
		"name":     func(a, b passsvc.Item) int { return kit.Fold(a.Name, b.Name) },
		"type":     func(a, b passsvc.Item) int { return kit.Fold(a.Type, b.Type) },
		"modified": func(a, b passsvc.Item) int { return kit.Ints(a.ModifyTime, b.ModifyTime) },
		"created":  func(a, b passsvc.Item) int { return kit.Ints(a.CreateTime, b.CreateTime) },
		"used":     func(a, b passsvc.Item) int { return kit.Ints(a.LastUseTime, b.LastUseTime) },
	}
}

const screenful = 50

func itemsListCmd() *cobra.Command {
	var f filters
	var page kit.Page
	var order kit.Order
	var excluded bool
	risk := &kit.Enum{
		Name: "risk", Usage: "Keep only the logins failing this password check",
		Values: passsvc.Risks(),
	}
	c := &cobra.Command{
		Use:   "list",
		Short: "List items across your vaults",
		Long: "List items across your vaults.\n\n" +
			"Takes the same filters as trash and delete, so you can preview a selection\n" +
			"here before acting on it. A hidden vault is left out unless --vault names it.\n\n" +
			"--sort used orders by when a Pass app last filled an item in. Reading one\n" +
			"with this program does not count as using it.\n\n" +
			"--risk is Pass Monitor's password health, and keeps only the logins that\n" +
			"fail one check. A RISK column says what was found, numbering the logins that\n" +
			"share one password so two pairs do not read as one group of four. A login\n" +
			"excluded with `items exclude` is left out of all of them.\n\n" +
			"--risk weak is this program's own reading: a password shorter than twelve\n" +
			"characters, or shorter than sixteen and drawn from fewer than three of\n" +
			"lowercase, uppercase, digits and symbols. Pass judges strength its own way,\n" +
			"so the two can disagree.\n\n" +
			"--risk missing-2fa names the logins for sites that offer a time-based code\n" +
			"and have neither a code nor a passkey stored against them.\n\n" +
			"--risk compromised asks a public corpus of leaked passwords whether yours\n" +
			"are in it, one request per password you have stored. It is the only check\n" +
			"that reaches the network, and it sends the first six hexadecimal characters\n" +
			"of each password's SHA-1 - one bucket in sixteen million - to\n" +
			credcheck.Host + ", never the password and never the whole hash.\n\n" +
			"--excluded keeps only the logins excluded from Pass Monitor, which no check\n" +
			"looks at. `items include` brings one back.\n\n" +
			"No check prints a password; `items get` is still the only command that does.",
		RunE: kit.Run([]kit.Step{f.check}, func(c *kit.Invocation) error {
			items, err := matchMonitorItems(c, &f, risk, excluded)
			if err != nil {
				return err
			}
			if err := kit.Sort(order, items, itemOrder()); err != nil {
				return err
			}
			columns := itemColumns()
			if risk.Set() {
				columns = append(columns, riskColumn())
			}
			rows, total := kit.Slice(page, items)
			return kit.List(c, ui.TableSpec[passsvc.Item]{
				Noun: "items", Columns: columns,
				Total: total, Page: page.Number, PageSize: page.Size,
				Filtered: f.narrowed() || risk.Set() || excluded,
			}, rows)
		}),
	}
	f.registerNarrowing(c)
	risk.Register(c)
	c.Flags().BoolVar(&excluded, "excluded", false, "Keep only the logins excluded from Pass Monitor")
	kit.Exclusive(c, "excluded", "risk")
	order.Register(c, "name", "type", "modified", "created", "used")
	page.Default = screenful
	page.Register(c, "items")
	return c
}

func matchMonitorItems(c *kit.Invocation, f *filters, risk *kit.Enum, excluded bool) ([]passsvc.Item, error) {
	chosen, err := risk.Value()
	if err != nil {
		return nil, err
	}
	if chosen == "" && !excluded {
		return matchItems(c.Ctx, c, f)
	}
	asked := "--risk"
	if excluded {
		asked = "--excluded"
	}
	if kind, _ := f.itemType.Value(); kind != "" && kind != "login" {
		return nil, kit.Fail("%s looks at logins, so --type %s selects nothing.", asked, kind)
	}
	if excluded {
		items, err := matchItems(c.Ctx, c, f)
		if err != nil {
			return nil, err
		}
		out := items[:0]
		for _, it := range items {
			if it.Type == "login" && it.Excluded {
				out = append(out, it)
			}
		}
		return out, nil
	}
	vaultRef, folders, err := f.place(c)
	if err != nil {
		return nil, err
	}
	items, err := c.App.Pass.AtRisk(c.Ctx, vaultRef, passsvc.Risk(chosen),
		&http.Client{Timeout: corpusTimeout})
	if err != nil {
		return nil, err
	}
	return inPlace(items, folders), nil
}

const corpusTimeout = 30 * time.Second

func itemsGetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get REF",
		Short: "Show one item, decrypted",
		Long: "Show one item, decrypted.\n\n" +
			"Passwords, TOTP secrets and private keys are printed in full. This is the\n" +
			"only command that prints them; the listings do not.\n\n" +
			"Last Used is when a Pass app last filled the item in, and shows for logins,\n" +
			"cards and identities. Reading an item with this program does not count.",
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			shareID, itemID, err := resolveItem(c, c.Args[0])
			if err != nil {
				return err
			}
			it, err := c.App.Pass.ItemGet(c.Ctx, shareID, itemID)
			if err != nil {
				return err
			}
			fields := append(itemFields(it), historyFields(it.Item)...)
			return kit.Show(c, ui.RecordSpec{Object: it, Fields: append(fields, itemIDField(it.Item))})
		}),
	}
}

var autofilled = map[string]bool{"credit-card": true, "identity": true, "login": true}

func historyFields(it passsvc.Item) []ui.Field {
	used := ""
	switch {
	case !autofilled[it.Type]:
	case it.LastUseTime == 0:
		used = "never"
	default:
		used = units.Time(it.LastUseTime)
	}
	monitor := ""
	if it.Excluded {
		monitor = "excluded"
	}
	return []ui.Field{
		{Label: "Created", Value: units.Time(it.CreateTime)},
		{Label: "Modified", Value: units.Time(it.ModifyTime)},
		{Label: "Last Used", Value: used},
		{Label: "Monitor", Value: monitor},
	}
}

func itemIDField(it passsvc.Item) ui.Field {
	return ui.Field{Label: "ID", Value: it.ID, ID: true}
}

func itemFields(it *passsvc.FullItem) []ui.Field {
	fields := []ui.Field{
		{Label: "Type", Value: it.Type},
		{Label: "Name", Value: it.Name, Handle: true},
		{Label: "Folder", Value: it.Folder},
		{Label: "Username", Value: it.Username},
		{Label: "Email", Value: it.Email},
		{Label: "Alias", Value: it.Alias, Handle: true},
		{Label: "Status", Value: it.AliasStatus},
	}
	for _, m := range it.AliasMailboxes {
		fields = append(fields, ui.Field{Label: "Forwards To", Value: m})
	}
	fields = append(fields,
		ui.Field{Label: "Display Name", Value: it.AliasDisplayName},
		ui.Field{Label: "SimpleLogin Note", Value: it.AliasNote},
		ui.Field{Label: "Activity", Value: activity(it.AliasActivity)},
		ui.Field{Label: "Password", Value: it.Password},
		ui.Field{Label: "TOTP", Value: it.TOTP},
	)
	for _, u := range it.URLs {
		fields = append(fields, ui.Field{Label: "URL", Value: u})
	}
	fields = append(fields, passkeyFields(it.Passkeys)...)
	fields = append(fields,
		ui.Field{Label: "Cardholder", Value: it.Holder},
		ui.Field{Label: "Number", Value: it.Number},
		ui.Field{Label: "Expiry", Value: it.Expiry},
		ui.Field{Label: "CVV", Value: it.CVV},
		ui.Field{Label: "PIN", Value: it.PIN},
		ui.Field{Label: "SSID", Value: it.SSID},
		ui.Field{Label: "Public Key", Value: it.PublicKey},
		ui.Field{Label: "Private Key", Value: it.PrivateKey},
	)
	for _, f := range passsvc.IdentityFields {
		fields = append(fields, ui.Field{Label: f.Label, Value: it.Identity[f.Flag]})
	}
	fields = append(fields, ui.Field{Label: "Note", Value: it.Note})
	for _, f := range it.Fields {
		fields = append(fields, ui.Field{Label: f.Ref(), Value: f.Value})
	}
	return append(fields, attachmentFields(it.Attachments)...)
}

// activity is what an alias has carried lately, over the fourteen days Proton
// counts. An alias nobody has written to yet reports zeros, which is an answer;
// anything that is not an alias reports nothing.
func activity(a *passsvc.AliasActivity) string {
	if a == nil {
		return ""
	}
	return fmt.Sprintf("%d forwarded, %d replied, %d blocked (last 14 days)",
		a.Forwarded, a.Replied, a.Blocked)
}

var sharedWithEveryItem = map[string]bool{"email": true}

func (d *fields) checkFields(itemType string) error {
	rules, err := urlRules(d.urls)
	if err != nil {
		return err
	}
	d.nc.URLs = rules
	if d.nc.TOTP != "" {
		if _, err := otp.Parse(d.nc.TOTP); err != nil {
			return kit.Fail("--secret-file totp-uri: %v.", err).
				Hint("an otpauth:// URI, or the secret on its own")
		}
	}
	if err := passsvc.CheckFields(d.nc.ExtraFields); err != nil {
		return kit.Fail("%s.", capitalise(err.Error())).
			Hint("--field NAME=VALUE", "--field SECTION/NAME=VALUE")
	}
	if itemType == "" {
		return nil
	}
	if err := passsvc.CheckSections(itemType, d.nc.ExtraFields); err != nil {
		return kit.Fail("%s.", capitalise(err.Error())).
			Hint("drop the section, or --type custom")
	}
	return nil
}

func urlRules(values []string) ([]passfile.URLRule, error) {
	if values == nil {
		return nil, nil
	}
	rules := make([]passfile.URLRule, 0, len(values))
	seen := map[string]bool{}
	for _, v := range values {
		rule := passfile.ParseURLRule(v)
		switch {
		case strings.TrimSpace(rule.Value) == "":
			return nil, kit.Fail("--url %s has nothing after the rule.", v).Hint(urlRuleHint)
		case rule.Mode == pb.AutofillUrl_RegularExpression:
			return nil, kit.Fail("A regular expression rule is checked by the Pass apps in ways this program cannot repeat; set it in the app.")
		case rule.Mode != pb.AutofillUrl_Default && rule.Address() && !isAddress(rule.Value):
			return nil, kit.Fail("--url %s: %s is not an address.", v, rule.Value).Hint(urlRuleHint)
		case seen[rule.String()]:
			return nil, kit.Fail("--url %s is given twice.", v)
		}
		seen[rule.String()] = true
		rules = append(rules, rule)
	}
	return rules, nil
}

const urlRuleHint = "--url never:https://gist.github.com"

func isAddress(s string) bool {
	if strings.ContainsAny(s, " \t") {
		return false
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	return err == nil && u.Hostname() != ""
}

func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (d *fields) identityValues() map[string]string {
	out := make(map[string]string, len(d.identity)+len(sharedWithEveryItem))
	for flag, v := range d.identity {
		if *v != "" {
			out[flag] = *v
		}
	}
	if d.nc.Email != "" {
		out["email"] = d.nc.Email
	}
	return out
}

type fields struct {
	nc          passsvc.NewItem
	identity    map[string]*string
	secrets     kit.Secrets
	generate    bool
	gen         generator
	attach      []string
	detach      []string
	clears      map[string]*bool
	clearFields []string
	urls        []string
}

// readAttachments turns what --attach named into files ready to send, and
// refuses one there is nothing to read, before anything reaches Proton.
func (d *fields) readAttachments() ([]passsvc.Upload, error) { return uploads(d.attach) }

func (d *fields) allowed(c *kit.Invocation, ups []passsvc.Upload) error {
	if len(ups) == 0 {
		return nil
	}
	limits, err := c.App.Pass.StorageLimits(c.Ctx)
	if err != nil {
		return err
	}
	return limits.CheckUpload(ups)
}

var secretFields = map[string]func(nc *passsvc.NewItem, v string){
	"cvv":         func(nc *passsvc.NewItem, v string) { nc.CVV = v },
	"email":       func(nc *passsvc.NewItem, v string) { nc.Email = v },
	"note":        func(nc *passsvc.NewItem, v string) { nc.Note = v },
	"number":      func(nc *passsvc.NewItem, v string) { nc.Number = v },
	"password":    func(nc *passsvc.NewItem, v string) { nc.Password = v },
	"pin":         func(nc *passsvc.NewItem, v string) { nc.PIN = v },
	"private-key": func(nc *passsvc.NewItem, v string) { nc.PrivateKey = v },
	"totp-uri":    func(nc *passsvc.NewItem, v string) { nc.TOTP = v },
	"username":    func(nc *passsvc.NewItem, v string) { nc.Username = v },
}

func secretFieldNames() []string {
	names := make([]string, 0, len(secretFields))
	for name := range secretFields {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (d *fields) readSecrets(c *kit.Invocation) error {
	values, err := d.secrets.Values()
	if err != nil {
		return err
	}
	if d.generate {
		password, err := d.gen.make()
		if err != nil {
			return err
		}
		values["password"] = password
		c.Note("Password  %s", password)
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		value := values[name]
		if set, ok := secretFields[name]; ok {
			set(&d.nc, value)
			continue
		}
		field := name + "=" + value
		if _, err := otp.Parse(value); err == nil && strings.HasPrefix(value, "otpauth://") {
			d.nc.ExtraFields.TOTP = append(d.nc.ExtraFields.TOTP, field)
			continue
		}
		d.nc.ExtraFields.Hidden = append(d.nc.ExtraFields.Hidden, field)
	}
	return nil
}

func (d *fields) checkSources(c *kit.Invocation) error {
	for _, name := range d.secrets.Names() {
		switch {
		case name == "password" && d.generate:
			return kit.Fail("--generate-password and --secret-file password both set the password.").
				Hint("drop one of them")
		case c.Changed(name) && secretFields[name] != nil:
			return kit.Fail("--%s and --secret-file %s both set the %s.", name, name, passsvc.FieldLabel(name)).
				Hint("drop one of them")
		case d.clears[name] != nil && *d.clears[name]:
			return kit.Fail("--clear-%s and --secret-file %s contradict each other.", name, name)
		}
	}
	set := d.customFieldsSet()
	for _, removed := range d.clearFields {
		if flag, ok := set[removed]; ok {
			return kit.Fail("--clear-field %s and %s %s contradict each other.", removed, flag, removed)
		}
	}
	return nil
}

func (d *fields) customFieldsSet() map[string]string {
	out := map[string]string{}
	for _, field := range d.nc.ExtraFields.Text {
		name, _, _ := strings.Cut(field, "=")
		out[strings.TrimSpace(name)] = "--field"
	}
	for _, name := range d.secrets.Names() {
		if secretFields[name] == nil {
			out[name] = "--secret-file"
		}
	}
	return out
}

func (d *fields) texts() map[string]*string {
	out := map[string]*string{
		"email": &d.nc.Email, "expiry": &d.nc.Expiry, "holder": &d.nc.Holder, "name": &d.nc.Name,
		"note": &d.nc.Note, "public-key": &d.nc.PublicKey, "ssid": &d.nc.SSID, "username": &d.nc.Username,
	}
	for flag, v := range d.identity {
		out[flag] = v
	}
	return out
}

func (d *fields) refuseBlank(c *kit.Invocation) error {
	texts := d.texts()
	flags := make([]string, 0, len(texts))
	for flag := range texts {
		flags = append(flags, flag)
	}
	sort.Strings(flags)
	for _, flag := range flags {
		if !c.Changed(flag) || strings.TrimSpace(*texts[flag]) != "" {
			continue
		}
		refusal := kit.Fail("--%s needs some text.", flag)
		if d.clears[flag] != nil {
			refusal = refusal.Hint(fmt.Sprintf("--clear-%s takes it off", flag))
		}
		return refusal
	}
	return nil
}

func (d *fields) given(c *kit.Invocation) []string {
	var out []string
	c.Cmd.Flags().Visit(func(f *pflag.Flag) {
		switch name := f.Name; {
		case name == "generate-password":
			out = append(out, "password")
		case strings.HasPrefix(name, "clear-"):
			out = append(out, strings.TrimPrefix(name, "clear-"))
		default:
			out = append(out, name)
		}
	})
	for _, name := range d.secrets.Names() {
		if secretFields[name] != nil {
			out = append(out, name)
		}
	}
	return out
}

func either(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

func anItem(kind string) string {
	if strings.ContainsRune("aeiou", rune(kind[0])) {
		return "an " + kind + " item"
	}
	return "a " + kind + " item"
}

func (d *fields) checkKind(c *kit.Invocation, kind string) error {
	given := d.given(c)
	lacking := passsvc.Lacking(kind, given)
	if len(lacking) == 0 {
		return d.checkFields(kind)
	}
	refusal := kit.Fail("%s has no %s.", capitalise(anItem(kind)), either(lacking))
	if len(lacking) == 1 {
		for _, field := range given {
			if passsvc.FieldLabel(field) != lacking[0] {
				continue
			}
			var types []string
			for _, holder := range passsvc.Holders(field) {
				types = append(types, "--type "+holder)
			}
			verb := " has one"
			if len(types) > 1 {
				verb = " have one"
			}
			refusal = refusal.Hint(ui.Listing(types) + verb)
			break
		}
	}
	return refusal
}

func (d *fields) checkItem(c *kit.Invocation, it *passsvc.FullItem) error {
	if lacking := passsvc.Lacking(it.Type, d.given(c)); len(lacking) > 0 {
		return errs.Naming(it.Name, kit.Fail("%s is %s, which has no %s.", it.Name, anItem(it.Type), either(lacking)))
	}
	if err := d.checkFields(it.Type); err != nil {
		return err
	}
	for _, removed := range d.clearFields {
		held := false
		for _, f := range it.Fields {
			held = held || f.Ref() == removed
		}
		if !held {
			return errs.Naming(it.Name, kit.Fail("%s has no field %q.", it.Name, removed))
		}
	}
	return nil
}

func clearable() []string {
	out := []string{
		"cvv", "email", "expiry", "holder", "note", "number", "password", "pin",
		"private-key", "public-key", "ssid", "totp-uri", "url", "username",
	}
	for _, id := range passsvc.IdentityFields {
		if !sharedWithEveryItem[id.Flag] {
			out = append(out, id.Flag)
		}
	}
	return out
}

func (d *fields) registerClears(c *cobra.Command) {
	f := c.Flags()
	d.clears = map[string]*bool{}
	for _, field := range clearable() {
		on := new(bool)
		d.clears[field] = on
		usage := "Remove the " + passsvc.FieldLabel(field)
		if types := passsvc.Holders(field); types != nil {
			usage += " (" + strings.Join(types, ", ") + ")"
		}
		f.BoolVar(on, "clear-"+field, false, usage)
		if f.Lookup(field) != nil {
			kit.Exclusive(c, field, "clear-"+field)
		}
	}
	kit.Exclusive(c, "generate-password", "clear-password")
	f.StringArrayVar(&d.clearFields, "clear-field", nil, "Remove a custom field, as NAME or SECTION/NAME (repeatable)")
}

func (d *fields) cleared() []string {
	var out []string
	for _, field := range clearable() {
		if *d.clears[field] {
			out = append(out, field)
		}
	}
	return out
}

func (d *fields) register(c *cobra.Command, verb string) {
	f := c.Flags()
	f.StringArrayVar(&d.attach, "attach", nil, "Attach a local file (repeatable)")
	f.StringVar(&d.nc.Name, "name", "", verb+" the item's name")
	f.StringVar(&d.nc.Username, "username", "", verb+" the username (login)")
	f.StringVar(&d.nc.Email, "email", "", verb+" the email address (login, identity)")
	f.StringArrayVar(&d.urls, "url", nil, verb+" a URL, with a rule in front to fill it more narrowly (login, repeatable)")
	f.StringVar(&d.nc.Note, "note", "", verb+" the note")
	f.StringArrayVar(&d.nc.ExtraFields.Text, "field", nil,
		verb+" a custom field, as NAME=VALUE or SECTION/NAME=VALUE (repeatable)")
	f.StringVar(&d.nc.Holder, "holder", "", verb+" the cardholder's name (credit-card)")
	f.StringVar(&d.nc.Expiry, "expiry", "", verb+" the card expiry, YYYY-MM (credit-card)")
	f.StringVar(&d.nc.SSID, "ssid", "", verb+" the network name (wifi)")
	f.StringVar(&d.nc.PublicKey, "public-key", "", verb+" the public key (ssh-key)")
	d.secrets.Declare(c, secretFieldNames())
	f.BoolVar(&d.generate, "generate-password", false, "Make the password rather than being given one")
	d.gen.register(c)
	d.identity = make(map[string]*string, len(passsvc.IdentityFields))
	for _, id := range passsvc.IdentityFields {
		if sharedWithEveryItem[id.Flag] {
			continue
		}
		v := new(string)
		d.identity[id.Flag] = v
		f.StringVar(v, id.Flag, "", verb+" the "+strings.ToLower(id.Label)+" (identity)")
	}
}

// aliasFields are what an alias carries beside the item's own, which only an
// edit takes: an alias is born from `aliases create`, since Proton and not this
// CLI decides what its address is.
type aliasFields struct {
	mailboxes                              []string
	displayName, simpleLoginNote           string
	clearDisplayName, clearSimpleLoginNote bool
}

func (a *aliasFields) register(c *cobra.Command) {
	f := c.Flags()
	f.StringArrayVar(&a.mailboxes, "mailbox", nil,
		"Replace where mail to it arrives (alias, repeatable)")
	f.StringVar(&a.displayName, "display-name", "",
		"Replace the name recipients see on mail from it (alias)")
	f.BoolVar(&a.clearDisplayName, "clear-display-name", false, "Remove the display name (alias)")
	f.StringVar(&a.simpleLoginNote, "simplelogin-note", "",
		"Replace the note SimpleLogin keeps beside the address (alias)")
	f.BoolVar(&a.clearSimpleLoginNote, "clear-simplelogin-note", false, "Remove the SimpleLogin note (alias)")
	kit.Exclusive(c, "display-name", "clear-display-name")
	kit.Exclusive(c, "simplelogin-note", "clear-simplelogin-note")
}

func (a *aliasFields) check(c *kit.Invocation) error {
	if c.Changed("display-name") && strings.TrimSpace(a.displayName) == "" {
		return kit.Fail("--display-name needs a name.").Hint("--clear-display-name takes it off")
	}
	if c.Changed("simplelogin-note") && strings.TrimSpace(a.simpleLoginNote) == "" {
		return kit.Fail("--simplelogin-note needs some text.").Hint("--clear-simplelogin-note takes it off")
	}
	return nil
}

func (a *aliasFields) patch() passsvc.AliasPatch {
	p := passsvc.AliasPatch{Mailboxes: a.mailboxes}
	switch {
	case a.displayName != "":
		p.DisplayName = &a.displayName
	case a.clearDisplayName:
		p.DisplayName = new(string)
	}
	switch {
	case a.simpleLoginNote != "":
		p.SimpleLoginNote = &a.simpleLoginNote
	case a.clearSimpleLoginNote:
		p.SimpleLoginNote = new(string)
	}
	return p
}

func itemsCreateCmd() *cobra.Command {
	var d fields
	var vault, folder string
	itemType := &kit.Enum{
		Name: "type", Usage: "What kind of item", Default: "login", Values: itemTypes,
	}
	security := &kit.Enum{
		Name: "security", Usage: "Wi-Fi security (wifi)",
		Values: []string{"WPA", "WPA2", "WPA3", "WEP"},
	}
	c := &cobra.Command{
		Use:   "create",
		Short: "Create an item",
		Long: "Create an item.\n\n" +
			"A secret is read from a file, never from a flag value: --secret-file NAME=FILE,\n" +
			"and - as the file reads standard input. One trailing line break is dropped.\n" +
			"NAME is one of these fields, or any other name for a hidden custom field:\n" +
			strings.Join(secretFieldNames(), ", ") + ".\n\n" +
			"--generate-password makes one instead, so a new login needs no file: it is\n" +
			"shaped by the same flags `pass generate` takes.\n\n" +
			"--url takes an address, which fills on it, its parent domain and their\n" +
			"subdomains. A rule in front fills it more narrowly: exact-host:, exact-url:,\n" +
			"starts-with:, pattern: or never:. A regex: rule can only be set in the app.\n\n" +
			"--folder names a folder by its path from its vault, Personal/Banking, and\n" +
			"needs a paid Pass plan.\n\n" +
			"--attach puts a local file on the item, and needs a paid Pass plan.",
		RunE: kit.Run([]kit.Step{d.secrets.Supply, func(c *kit.Invocation) error {
			kind, err := itemType.Value()
			if err != nil {
				return err
			}
			if err := d.checkSources(c); err != nil {
				return err
			}
			if _, err := d.readAttachments(); err != nil {
				return err
			}
			return d.checkKind(c, kind)
		}}, func(c *kit.Invocation) error {
			kind, err := itemType.Value()
			if err != nil {
				return err
			}
			wifi, err := security.Value()
			if err != nil {
				return err
			}
			if d.nc.Name == "" {
				return kit.Fail("An item needs a name.").Hint("--name GitHub")
			}
			if err := d.readSecrets(c); err != nil {
				return err
			}
			if err := d.checkFields(kind); err != nil {
				return err
			}
			d.nc.Type, d.nc.WifiSecurity = kind, wifi
			d.nc.Identity = d.identityValues()
			files, err := d.readAttachments()
			if err != nil {
				return err
			}
			if err := d.allowed(c, files); err != nil {
				return err
			}
			d.nc.Attach = reporting(c, files)
			shareID, err := placeNew(c, &d.nc, vault, folder)
			if err != nil {
				return err
			}
			return kit.Create(c, ui.ResultSpec{
				Action: ui.Created, Kind: "items", Name: d.nc.Name,
				Detail: carrying(len(files), 0),
				Extra:  map[string]any{"type": kind},
			}, func() (string, error) {
				itemID, err := c.App.Pass.ItemCreate(c.Ctx, shareID, d.nc)
				if err != nil {
					return "", err
				}
				return kit.JoinPair(shareID, itemID), nil
			})
		}),
	}
	d.register(c, "Set")
	itemType.Register(c)
	security.Register(c)
	c.Flags().StringVar(&vault, "vault", "", "Which vault, by name or ID (default: your first)")
	c.Flags().StringVar(&folder, "folder", "", "Put it in this folder, by path or ID")
	kit.Completes(c, "folder", nil, "pass folders")
	kit.Exclusive(c, "vault", "folder")
	return c
}

func placeNew(c *kit.Invocation, nc *passsvc.NewItem, vault, folder string) (string, error) {
	if folder == "" {
		return resolveVault(c, vault)
	}
	in, err := resolveFolder(c, folder)
	if err != nil {
		return "", err
	}
	if err := c.App.Pass.CheckFiling(c.Ctx); err != nil {
		return "", err
	}
	nc.Folder = in.FolderID
	return in.ShareID, nil
}

func itemsUpdateCmd() *cobra.Command {
	var d fields
	var a aliasFields
	security := &kit.Enum{
		Name: "security", Usage: "Wi-Fi security (wifi)",
		Values: []string{"WPA", "WPA2", "WPA3", "WEP"},
	}
	c := &cobra.Command{
		Use:   "update REF",
		Short: "Change an item's fields",
		Long: "Change an item's fields.\n\n" +
			"A secret is read from a file, never from a flag value: --secret-file NAME=FILE,\n" +
			"and - as the file reads standard input. One trailing line break is dropped.\n" +
			"NAME is one of these fields, or any other name for a hidden custom field:\n" +
			strings.Join(secretFieldNames(), ", ") + ".\n\n" +
			"--generate-password replaces the password with one it makes.\n\n" +
			"--url replaces every URL the login has, and takes the rules `items create`\n" +
			"lists: exact-host:, exact-url:, starts-with:, pattern: and never:.\n\n" +
			"--clear-note removes the note, --clear-field NAME a custom field, and so on\n" +
			"for each field.\n\n" +
			"--attach puts a local file on the item, and needs a paid Pass plan.\n" +
			"--detach takes one off by name or ID; it stays in the item's history.\n\n" +
			"--simplelogin-note replaces the note an alias brought from SimpleLogin, and\n" +
			"--clear-simplelogin-note removes it. That note is not end-to-end encrypted,\n" +
			"and an alias without one is refused: --note is the encrypted one.",
		RunE: kit.Run([]kit.Step{kit.StepExpand, d.secrets.Supply, func(c *kit.Invocation) error {
			if err := a.check(c); err != nil {
				return err
			}
			if err := d.refuseBlank(c); err != nil {
				return err
			}
			if err := d.checkSources(c); err != nil {
				return err
			}
			if _, err := d.readAttachments(); err != nil {
				return err
			}
			return d.checkFields("")
		}}, func(c *kit.Invocation) error {
			wifi, err := security.Value()
			if err != nil {
				return err
			}
			if err := d.readSecrets(c); err != nil {
				return err
			}
			files, err := d.readAttachments()
			if err != nil {
				return err
			}
			if err := d.allowed(c, files); err != nil {
				return err
			}
			shareID, itemID, err := resolveItem(c, c.Args[0])
			if err != nil {
				return err
			}
			it, err := c.App.Pass.ItemGet(c.Ctx, shareID, itemID)
			if err != nil {
				return err
			}
			if err := d.checkItem(c, it); err != nil {
				return err
			}
			detaching, err := detached(c, shareID, itemID, d.detach)
			if err != nil {
				return err
			}
			route := a.patch()
			if route.SimpleLoginNote != nil && it.AliasNote == "" {
				return errs.Naming(it.Name, kit.Fail("%s has no SimpleLogin note to change.", it.Name).
					Hint("--note, which Pass encrypts end to end"))
			}
			patch := passsvc.Patch{
				Scalars: passsvc.Scalars{
					Name: d.nc.Name, Username: d.nc.Username, Password: d.nc.Password,
					Email: d.nc.Email, TOTP: d.nc.TOTP, Note: d.nc.Note,
					Holder: d.nc.Holder, Number: d.nc.Number, Expiry: d.nc.Expiry,
					CVV: d.nc.CVV, PIN: d.nc.PIN, SSID: d.nc.SSID, WifiSecurity: wifi,
					PrivateKey: d.nc.PrivateKey, PublicKey: d.nc.PublicKey,
				},
				Identity:     d.identityValues(),
				ExtraFields:  d.nc.ExtraFields,
				Attach:       reporting(c, files),
				Detach:       detaching,
				URLs:         d.nc.URLs,
				Clear:        d.cleared(),
				RemoveFields: d.clearFields,
			}
			return kit.Mutate(c, ui.ResultSpec{
				Action: ui.Updated, Kind: "items", Count: 1, Name: d.nc.Name,
				Detail: carrying(len(files), len(detaching)),
				IDs:    []string{kit.JoinPair(shareID, itemID)},
			}, func() error {
				if err := c.App.Pass.AliasEdit(c.Ctx, shareID, itemID, route); err != nil {
					return err
				}
				return c.App.Pass.ItemEdit(c.Ctx, shareID, itemID, patch)
			})
		}),
	}
	d.register(c, "Replace")
	d.registerClears(c)
	c.Flags().StringArrayVar(&d.detach, "detach", nil,
		"Remove an attachment, by name or ID (repeatable)")
	a.register(c)
	security.Register(c)
	return c
}

func detached(c *kit.Invocation, shareID, itemID string, refs []string) ([]string, error) {
	out := make([]string, 0, len(refs))
	for _, reference := range refs {
		expanded, err := kit.Expand(c.App, reference)
		if err != nil {
			return nil, err
		}
		file, err := c.App.Pass.ResolveAttachment(c.Ctx, shareID, itemID, expanded)
		if err != nil {
			return nil, err
		}
		out = append(out, file.ID)
	}
	return out, nil
}

func carrying(added, removed int) string {
	switch {
	case added == 0 && removed == 0:
		return ""
	case removed == 0:
		return "with " + ui.Quantity(added, "attachments")
	case added == 0:
		return "with " + ui.Quantity(removed, "attachments") + " removed"
	}
	return fmt.Sprintf("with %s added and %d removed", ui.Quantity(added, "attachments"), removed)
}

func itemsTrashCmd() *cobra.Command {
	return bulkItemCmd("trash", "Move items to the trash", ui.Trashed, "to trash",
		func(c *kit.Invocation, share, item string) error {
			return c.App.Pass.ItemTrash(c.Ctx, share, item)
		})
}

func itemsDeleteCmd() *cobra.Command {
	return bulkItemCmd("delete", "Delete items permanently", ui.Deleted, "",
		func(c *kit.Invocation, share, item string) error {
			return c.App.Pass.ItemDelete(c.Ctx, share, item)
		})
}

func bulkItemCmd(use, short string, action ui.Action, detail string,
	apply func(*kit.Invocation, string, string) error) *cobra.Command {
	var f filters
	c := &cobra.Command{
		Use:   use + " [REF...]",
		Short: short,
		RunE: kit.Run([]kit.Step{
			f.check, kit.StepSelection(f.set, itemFilterHint, itemScope), kit.StepExpand,
		}, func(c *kit.Invocation) error {
			sel, err := selectItems(c, &f)
			if err != nil {
				return err
			}
			return kit.Mutate(c, ui.ResultSpec{
				Action: action, Kind: "items", Count: sel.Len(), IDs: sel.IDs,
				Detail: detail, Preview: sel.Preview(),
			}, func() error {
				for _, it := range sel.Rows {
					if err := apply(c, it.ShareID, it.ItemID); err != nil {
						return err
					}
				}
				return nil
			})
		}),
	}
	f.register(c)
	return c
}

type filters struct {
	vault     string
	folder    string
	recursive bool
	itemType  *kit.Enum
	age       kit.Range
	all       bool
	page      kit.Page
}

func (f *filters) registerNarrowing(c *cobra.Command) {
	f.itemType = &kit.Enum{Name: "type", Usage: "Match only this kind of item", Values: itemTypes}
	f.itemType.Register(c)
	fl := c.Flags()
	fl.StringVar(&f.vault, "vault", "", "Match only this vault, by name or ID")
	fl.StringVar(&f.folder, "folder", "", "Match only this folder, by path or ID")
	fl.BoolVar(&f.recursive, "recursive", false, "Match the folders inside --folder too")
	kit.Completes(c, "folder", nil, "pass folders")
	kit.Exclusive(c, "vault", "folder")
	f.age.Register(fl, "items")
}

func (f *filters) check(*kit.Invocation) error {
	if f.recursive && f.folder == "" {
		return kit.Fail("--recursive takes in the folders inside --folder, and no folder was named.").
			Hint("--folder Personal/Banking --recursive")
	}
	return nil
}

func (f *filters) place(c *kit.Invocation) (vault string, folders map[string]bool, err error) {
	if f.folder == "" {
		vault, err = kit.Expand(c.App, f.vault)
		return vault, nil, err
	}
	folder, err := resolveFolder(c, f.folder)
	if err != nil {
		return "", nil, err
	}
	if !f.recursive {
		return folder.ShareID, map[string]bool{folder.FolderID: true}, nil
	}
	below, err := c.App.Pass.Below(c.Ctx, folder)
	return folder.ShareID, below, err
}

func inPlace(items []passsvc.Item, folders map[string]bool) []passsvc.Item {
	if folders == nil {
		return items
	}
	out := items[:0]
	for _, it := range items {
		if folders[it.FolderID] {
			out = append(out, it)
		}
	}
	return out
}

func (f *filters) register(c *cobra.Command) {
	f.registerNarrowing(c)
	kit.All(c.Flags(), &f.all)
	f.page.Default = defaultLimit
	f.page.RegisterCap(c, "items")
}

func (f *filters) narrowed() bool {
	return f.vault != "" || f.folder != "" || f.itemType.Set() || f.age.Set()
}

func (f *filters) set() bool { return f.narrowed() || f.all }

const (
	itemFilterHint = "--vault, --folder, --type or --older-than"
	itemScope      = "a whole vault"
)

const defaultLimit = 150

func selectItems(c *kit.Invocation, f *filters) (kit.Selection[passsvc.Item], error) {
	if f.all && !f.narrowed() {
		c.Warn("--all with no other filter covers every vault. Add --vault to narrow it.")
	}
	sel := kit.Selector[passsvc.Item]{
		Noun:       "items",
		Columns:    itemColumns(),
		IDOf:       func(it passsvc.Item) string { return it.ID },
		FilterHint: itemFilterHint,
		Scope:      itemScope,
		Limit:      f.page.Size,
		ByRef: func(ctx stdctx.Context, ref string) (passsvc.Item, error) {
			shareID, itemID, err := resolveItem(c, ref)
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
	if f.set() {
		sel.ByFilter = func(ctx stdctx.Context) ([]passsvc.Item, error) {
			return matchItems(ctx, c, f)
		}
	}
	return kit.Select(c, sel)
}

func matchItems(ctx stdctx.Context, c *kit.Invocation, f *filters) ([]passsvc.Item, error) {
	kind, err := f.itemType.Value()
	if err != nil {
		return nil, err
	}
	var olderThan, newerThan int64
	if f.age.OlderThan != "" {
		d, err := units.ParseDuration(f.age.OlderThan)
		if err != nil {
			return nil, kit.Fail("--older-than: %v", err)
		}
		olderThan = time.Now().Add(-d).Unix()
	}
	if f.age.NewerThan != "" {
		d, err := units.ParseDuration(f.age.NewerThan)
		if err != nil {
			return nil, kit.Fail("--newer-than: %v", err)
		}
		newerThan = time.Now().Add(-d).Unix()
	}
	vaultRef, folders, err := f.place(c)
	if err != nil {
		return nil, err
	}
	items, err := c.App.Pass.ItemsList(ctx, vaultRef)
	if err != nil {
		return nil, err
	}
	out := make([]passsvc.Item, 0, len(items))
	for _, it := range inPlace(items, folders) {
		if kind != "" && it.Type != kind {
			continue
		}
		if olderThan != 0 && it.ModifyTime > olderThan {
			continue
		}
		if newerThan != 0 && it.ModifyTime < newerThan {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}

func keepType(items []passsvc.Item, kind string) []passsvc.Item {
	out := items[:0]
	for _, it := range items {
		if it.Type == kind {
			out = append(out, it)
		}
	}
	return out
}

func itemsPinCmd(use, short string, action ui.Action, pinned bool) *cobra.Command {
	return &cobra.Command{
		Use:   use + " REF...",
		Short: short,
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			type target struct{ share, item, name string }
			targets := make([]target, 0, len(c.Args))
			for _, ref := range c.Args {
				shareID, itemID, err := resolveItem(c, ref)
				if err != nil {
					return err
				}
				it, err := c.App.Pass.ItemGet(c.Ctx, shareID, itemID)
				if err != nil {
					return err
				}
				targets = append(targets, target{shareID, itemID, it.Name})
			}
			ids := make([]string, 0, len(targets))
			for _, t := range targets {
				ids = append(ids, kit.JoinPair(t.share, t.item))
			}
			return kit.Mutate(c, ui.ResultSpec{
				Action: action, Kind: "items", Count: len(targets), IDs: ids,
				Name: kit.Sole(targets, func(t target) string { return t.name }),
			}, func() error {
				for _, t := range targets {
					if err := c.App.Pass.ItemPin(c.Ctx, t.share, t.item, pinned); err != nil {
						return err
					}
				}
				return nil
			})
		}),
	}
}

const excludeLong = "Leave logins out of Pass Monitor's checks.\n\n" +
	"An excluded login is left out of every `items list --risk` check, and\n" +
	"`items list --excluded` lists them. Only logins can be excluded: an alias's\n" +
	"address is watched or not with `breaches enable` and `breaches disable`."

func itemsMonitorCmd(use, short, long string, action ui.Action, detail string, excluded bool) *cobra.Command {
	return &cobra.Command{
		Use:   use + " REF...",
		Short: short,
		Long:  long,
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			type target struct{ share, item, name string }
			targets := make([]target, 0, len(c.Args))
			for _, ref := range c.Args {
				shareID, itemID, err := resolveItem(c, ref)
				if err != nil {
					return err
				}
				it, err := c.App.Pass.ItemGet(c.Ctx, shareID, itemID)
				if err != nil {
					return err
				}
				if err := monitorable(c, it, excluded); err != nil {
					return err
				}
				targets = append(targets, target{shareID, itemID, it.Name})
			}
			ids := make([]string, 0, len(targets))
			for _, t := range targets {
				ids = append(ids, kit.JoinPair(t.share, t.item))
			}
			return kit.Mutate(c, ui.ResultSpec{
				Action: action, Kind: "items", Count: len(targets), IDs: ids, Detail: detail,
				Name: kit.Sole(targets, func(t target) string { return t.name }),
			}, func() error {
				for _, t := range targets {
					if err := c.App.Pass.SetHealthChecked(c.Ctx, t.share, t.item, !excluded); err != nil {
						return err
					}
				}
				return nil
			})
		}),
	}
}

func monitorable(c *kit.Invocation, it *passsvc.FullItem, excluding bool) error {
	switch it.Type {
	case "login":
	case "alias":
		verb, does := "disable", "stops watching its address"
		if !excluding {
			verb, does = "enable", "watches its address again"
		}
		return errs.Naming(it.Name, kit.Fail("%s is an alias, and Pass Monitor checks logins.", it.Name).
			Hint(kit.Program+" pass breaches "+verb+" "+it.Alias+" "+does))
	default:
		return errs.Naming(it.Name, kit.Fail("%s is a %s, and Pass Monitor checks logins.", it.Name, it.Type))
	}
	access, err := c.App.Pass.ShareAccess(c.Ctx, it.ShareID)
	if err != nil {
		return err
	}
	if access == "viewer" {
		return errs.Naming(it.Name, kit.Fail("You may only view %s.", it.Name))
	}
	return nil
}

func itemsRevisionsCmd() *cobra.Command {
	c := &cobra.Command{Use: "revisions", Short: "Earlier versions of an item"}
	c.AddCommand(itemsRevisionsGetCmd(), itemsRevisionsListCmd(), itemsRevisionsRestoreCmd())
	return c
}

func revisionNumber(c *kit.Invocation, arg string) (int, error) {
	revision, err := strconv.Atoi(arg)
	if err != nil || revision < 1 {
		return 0, kit.Fail("%q is not a revision number.", arg).
			Hint("the number in the first column of `" + kit.Program + " pass items revisions list`")
	}
	return revision, nil
}

func itemsRevisionsRestoreCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "restore REF REVISION_REF",
		Short: "Put an item back to an earlier version",
		Long: "Put an item back to an earlier version.\n\n" +
			"The version is added to the history as the newest one, so nothing is lost.\n\n" +
			"The item's attachments are left as they are. To bring one back, use\n" +
			"`attachments restore`.\n\n" +
			"REVISION_REF is the number `revisions list` shows.",
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			revision, err := revisionNumber(c, c.Args[1])
			if err != nil {
				return err
			}
			shareID, itemID, err := resolveItem(c, c.Args[0])
			if err != nil {
				return err
			}
			was, err := c.App.Pass.RevisionGet(c.Ctx, shareID, itemID, revision)
			if err != nil {
				return err
			}
			return kit.Mutate(c, ui.ResultSpec{
				Action: ui.Restored, Kind: "items", Count: 1, Name: was.Name,
				Detail: "to the version from " + units.Time(was.ModifyTime),
				IDs:    []string{kit.JoinPair(shareID, itemID)},
			}, func() error {
				return c.App.Pass.RevisionRestore(c.Ctx, shareID, itemID, revision)
			})
		}),
	}
}

func itemsRevisionsGetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get REF REVISION_REF",
		Short: "Show one earlier version, decrypted",
		Long: "Show one earlier version, decrypted.\n\n" +
			"The password, TOTP secret and private key that revision held are printed in\n" +
			"full, as `items get` prints the current ones.\n\n" +
			"Attachments are not part of a version: `attachments list` shows the ones on\n" +
			"the item, and `attachments list --removed` the ones taken off it.\n\n" +
			"REVISION_REF is the number `revisions list` shows.",
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			revision, err := revisionNumber(c, c.Args[1])
			if err != nil {
				return err
			}
			shareID, itemID, err := resolveItem(c, c.Args[0])
			if err != nil {
				return err
			}
			it, err := c.App.Pass.RevisionGet(c.Ctx, shareID, itemID, revision)
			if err != nil {
				return err
			}
			return kit.Show(c, ui.RecordSpec{Object: it, Fields: append(itemFields(it), itemIDField(it.Item))})
		}),
	}
}

func itemsRevisionsListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list REF",
		Short: "Show what an item used to be",
		Long: "Show what an item used to be.\n\n" +
			"Pass keeps every edit, so a password changed by mistake can be recovered.\n" +
			"Newest first.\n\n" +
			"This says what changed and when. To read one revision back in full, use\n" +
			"`revisions get`.",
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			shareID, itemID, err := resolveItem(c, c.Args[0])
			if err != nil {
				return err
			}
			revs, err := c.App.Pass.ItemHistory(c.Ctx, shareID, itemID)
			if err != nil {
				return err
			}
			return kit.List(c, ui.TableSpec[passsvc.Revision]{
				Noun:  "revisions",
				Total: ui.Unknown, Page: ui.Unpaged,
				Columns: []ui.Column[passsvc.Revision]{
					{Header: "REVISION", Right: true, Cell: func(r passsvc.Revision) string {
						return strconv.Itoa(r.Revision)
					}},
					{Header: "CHANGED", Cell: func(r passsvc.Revision) string {
						return units.Time(r.ModifyTime)
					}},
					{Header: "NAME", Flex: true, Cell: func(r passsvc.Revision) string {
						if r.Item == nil {
							return "(cannot be read)"
						}
						return r.Item.Name
					}},
					{Header: "USERNAME", Flex: true, Cell: func(r passsvc.Revision) string {
						if r.Item == nil {
							return ""
						}
						if r.Item.Username != "" {
							return r.Item.Username
						}
						return r.Item.Email
					}},
				},
			}, revs)
		}),
	}
}

func itemsTOTPCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "totp REF",
		Short: "Print the current two-factor code for an item",
		Long: "Print the current two-factor code for an item.\n\n" +
			"How long the code has left is reported beside it, so you can tell whether\n" +
			"to wait for the next one.\n\n" +
			"For a script: --output json, then read .code.",
		RunE: kit.Run([]kit.Step{kit.StepExpand}, func(c *kit.Invocation) error {
			shareID, itemID, err := resolveItem(c, c.Args[0])
			if err != nil {
				return err
			}
			it, err := c.App.Pass.ItemGet(c.Ctx, shareID, itemID)
			if err != nil {
				return err
			}
			secret := it.TOTP
			if secret == "" {
				for _, f := range it.Fields {
					if f.Type == "totp" && f.Value != "" {
						secret = f.Value
						break
					}
				}
			}
			if secret == "" {
				return errs.Naming(it.Name, kit.Fail("%s carries no two-factor secret.", it.Name).
					Hint("`pass items update "+c.Args[0]+" --secret-file totp-uri=FILE` stores one."))
			}
			s, err := otp.Parse(secret)
			if err != nil {
				return kit.Fail("%v", err)
			}
			code, err := s.Now()
			if err != nil {
				return kit.Fail("%v", err)
			}
			return kit.Show(c, ui.RecordSpec{
				Object: code,
				Fields: []ui.Field{
					{Label: "Code", Value: code.Code},
					{Label: "Expires In", Value: ui.Quantity(code.Expires, "seconds")},
				},
			})
		}),
	}
}
