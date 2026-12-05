package passfile

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/roman-16/proton-cli/internal/errs"
	pb "github.com/roman-16/proton-cli/internal/service/pass/proto"
	"github.com/roman-16/proton-cli/internal/units"
)

type Document struct {
	UserID       string
	Vaults       []Vault
	Skipped      []Skip
	Warnings     []string
	SkippedFiles []SkippedFile

	closers []io.Closer
}

type Vault struct {
	Name  string
	Items []Entry
}

type Entry struct {
	Item       *pb.Item
	Kind       string
	Name       string
	Trashed    bool
	CreateTime int64
	ModifyTime int64
	AliasEmail string
	Files      []File
	Folder     []string
	LostTOTP   []string
}

type File struct {
	Name string
	Size int64
	Open func() (io.ReadCloser, error)
}

type Skip struct {
	Name   string `json:"name,omitempty"`
	Vault  string `json:"vault,omitempty"`
	Reason string `json:"reason"`
}

func (s Skip) String() string {
	if s.Name == "" {
		return fmt.Sprintf("Skipped an item: %s.", s.Reason)
	}
	return fmt.Sprintf("Skipped %q: %s.", s.Name, s.Reason)
}

type SkippedFile struct {
	Name   string `json:"name"`
	Item   string `json:"item"`
	Reason string `json:"reason"`
}

func (s SkippedFile) String() string {
	return fmt.Sprintf("Skipped attachment %q of %q: %s.", s.Name, s.Item, s.Reason)
}

func (d *Document) Count() int {
	var n int
	for _, v := range d.Vaults {
		n += len(v.Items)
	}
	return n
}

func (d *Document) Close() error {
	var err error
	for _, c := range d.closers {
		if cerr := c.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}
	return err
}

func (d *Document) skip(vault, name, reason string) {
	d.Skipped = append(d.Skipped, Skip{Name: name, Vault: vault, Reason: reason})
}

func (d *Document) vault(name string, items []Entry) {
	if len(items) == 0 {
		return
	}
	d.Vaults = append(d.Vaults, Vault{Name: name, Items: items})
}

type source struct {
	path       string
	passphrase func() (string, error)
}

type reader func(source) (*Document, error)

const Proton = "proton-pass"

var titles = map[string]string{
	"1password":       "1Password",
	"apple-passwords": "Apple Passwords",
	"bitwarden":       "Bitwarden",
	"brave":           "Brave",
	"chrome":          "Chrome",
	"dashlane":        "Dashlane",
	"edge":            "Edge",
	"enpass":          "Enpass",
	"firefox":         "Firefox",
	"kaspersky":       "Kaspersky",
	"keepass":         "KeePass",
	"keeper":          "Keeper",
	"lastpass":        "LastPass",
	"nordpass":        "NordPass",
	Proton:            "Proton Pass",
	"roboform":        "RoboForm",
	"safari":          "Safari",
}

func readers() map[string]reader {
	return map[string]reader{
		"1password":       readOnePassword,
		"apple-passwords": readSafari,
		"bitwarden":       readBitwarden,
		"brave":           readChromium,
		"chrome":          readChromium,
		"dashlane":        readDashlane,
		"edge":            readChromium,
		"enpass":          readEnpass,
		"firefox":         readFirefox,
		"kaspersky":       readKaspersky,
		"keepass":         readKeePass,
		"keeper":          readKeeper,
		"lastpass":        readLastPass,
		"nordpass":        readNordPass,
		Proton:            readProton,
		"roboform":        readRoboForm,
		"safari":          readSafari,
	}
}

func Formats() []string {
	out := make([]string, 0, len(titles))
	for name := range titles {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func Title(name string) string { return titles[name] }

func Open(path, name string, askPassphrase func() (string, error)) (*Document, error) {
	read, ok := readers()[name]
	if !ok {
		return nil, errs.Problemf("%s is not a password manager this can read.", name)
	}
	doc, err := read(source{path: path, passphrase: askPassphrase})
	if err != nil {
		return nil, err
	}
	if doc.Count() == 0 && len(doc.Skipped) == 0 {
		_ = doc.Close()
		return nil, errs.Problemf("%s holds no items.", path)
	}
	for _, vault := range doc.Vaults {
		for _, entry := range vault.Items {
			for _, reason := range entry.LostTOTP {
				doc.Warnings = append(doc.Warnings,
					fmt.Sprintf("Left the TOTP secret off %q: it is %s.", entry.Name, reason))
			}
		}
	}
	return doc, nil
}

func notThisFormat(in source, name string) error {
	p := errs.Problemf("%s is not a %s export.", in.path, titles[name])
	if name == Proton {
		return p.Hint("--manager names the password manager that wrote the file.")
	}
	return p
}

func tooLarge(in source) error {
	return errs.Problemf("%s holds a file over %s, which is more than this reads.",
		in.path, units.Size(maxEntry))
}

func notInProtonColumns(in source, t *table) error {
	missing := make([]string, 0, len(protonCSVColumns))
	for _, column := range protonCSVColumns {
		if !t.has(column) {
			missing = append(missing, column)
		}
	}
	return errs.Problemf("%s is not in Proton Pass's columns.", in.path).
		Hint("a Proton Pass CSV also has the columns " + strings.Join(missing, ", ") + ".").
		Hint("--manager names the password manager that wrote the file.")
}

func notWithThatPassphrase() error {
	return errs.Problemf("Could not open the export with that passphrase.")
}
