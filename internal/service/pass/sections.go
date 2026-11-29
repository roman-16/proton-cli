package pass

import (
	"fmt"
	"slices"
	"strings"

	"github.com/roman-16/proton-cli/internal/errs"
	"github.com/roman-16/proton-cli/internal/otp"
	pb "github.com/roman-16/proton-cli/internal/service/pass/proto"
)

const sectionSeparator = "/"

type extraField struct {
	section string
	name    string
	value   string
	kind    fieldKind
}

type fieldKind int

const (
	fieldText fieldKind = iota
	fieldHidden
	fieldTOTP
)

func (k fieldKind) flag() string {
	switch k {
	case fieldHidden:
		return "hidden"
	case fieldTOTP:
		return "totp-field"
	}
	return "field"
}

func parseExtraField(raw string, kind fieldKind) (extraField, error) {
	flag := kind.flag()
	name, value, ok := strings.Cut(raw, "=")
	if !ok {
		return extraField{}, errs.Problemf("invalid --%s %q (expected NAME=VALUE, or SECTION%sNAME=VALUE)",
			flag, raw, sectionSeparator)
	}
	f := extraField{name: strings.TrimSpace(name), value: value, kind: kind}
	if section, rest, split := strings.Cut(f.name, sectionSeparator); split {
		f.section, f.name = strings.TrimSpace(section), strings.TrimSpace(rest)
		if f.section == "" {
			return extraField{}, errs.Problemf("invalid --%s %q (the section has no name)", flag, raw)
		}
	}
	if f.name == "" {
		return extraField{}, errs.Problemf("invalid --%s %q (the field has no name)", flag, raw)
	}
	if f.kind == fieldTOTP {
		if _, err := otp.Parse(f.value); err != nil {
			return extraField{}, errs.Problemf("invalid --%s %q: %v", flag, raw, err)
		}
	}
	return f, nil
}

func (f extraField) pb() *pb.ExtraField {
	out := &pb.ExtraField{FieldName: f.name}
	switch f.kind {
	case fieldHidden:
		out.Content = &pb.ExtraField_Hidden{Hidden: &pb.ExtraHiddenField{Content: f.value}}
	case fieldTOTP:
		out.Content = &pb.ExtraField_Totp{Totp: &pb.ExtraTotp{TotpUri: f.value}}
	default:
		out.Content = &pb.ExtraField_Text{Text: &pb.ExtraTextField{Content: f.value}}
	}
	return out
}

type ExtraFields struct {
	Text   []string
	Hidden []string
	TOTP   []string
}

func (e ExtraFields) Empty() bool {
	return len(e.Text) == 0 && len(e.Hidden) == 0 && len(e.TOTP) == 0
}

func CheckFields(in ExtraFields) error {
	_, err := parseExtraFields(in)
	return err
}

func CheckSections(itemType string, in ExtraFields) error {
	if SectionsAllowed(itemType) {
		return nil
	}
	fields, err := parseExtraFields(in)
	if err != nil {
		return err
	}
	for _, f := range fields {
		if f.section != "" {
			return fmt.Errorf("a %s item has no sections, so %q has nowhere to go",
				itemType, FieldRef(f.section, f.name))
		}
	}
	return nil
}

func parseExtraFields(in ExtraFields) ([]extraField, error) {
	out := make([]extraField, 0, len(in.Text)+len(in.Hidden)+len(in.TOTP))
	for _, group := range []struct {
		raw  []string
		kind fieldKind
	}{{in.Text, fieldText}, {in.Hidden, fieldHidden}, {in.TOTP, fieldTOTP}} {
		for _, raw := range group.raw {
			f, err := parseExtraField(raw, group.kind)
			if err != nil {
				return nil, err
			}
			out = append(out, f)
		}
	}
	return out, nil
}

func split(fields []extraField) (loose []*pb.ExtraField, sections []*pb.CustomSection) {
	at := map[string]*pb.CustomSection{}
	for _, f := range fields {
		if f.section == "" {
			loose = append(loose, f.pb())
			continue
		}
		s, ok := at[f.section]
		if !ok {
			s = &pb.CustomSection{SectionName: f.section}
			at[f.section] = s
			sections = append(sections, s)
		}
		s.SectionFields = append(s.SectionFields, f.pb())
	}
	return loose, sections
}

// SectionsAllowed reports whether an item of this type can group its fields.
//
// Proton stores sections on the types whose editor offers them, and nowhere
// else: a login's fields are a flat list. A section given to a type that has no
// place for one would be dropped on the way in, so it is refused instead.
func SectionsAllowed(itemType string) bool {
	switch itemType {
	case "custom", "ssh-key", "wifi", "identity":
		return true
	}
	return false
}

func sectionsOf(content *pb.Content) []*pb.CustomSection {
	switch c := content.GetContent().(type) {
	case *pb.Content_Custom:
		return c.Custom.GetSections()
	case *pb.Content_SshKey:
		return c.SshKey.GetSections()
	case *pb.Content_Wifi:
		return c.Wifi.GetSections()
	case *pb.Content_Identity:
		return c.Identity.GetExtraSections()
	}
	return nil
}

func setSections(content *pb.Content, sections []*pb.CustomSection) bool {
	switch c := content.GetContent().(type) {
	case *pb.Content_Custom:
		c.Custom.Sections = sections
	case *pb.Content_SshKey:
		c.SshKey.Sections = sections
	case *pb.Content_Wifi:
		c.Wifi.Sections = sections
	case *pb.Content_Identity:
		c.Identity.ExtraSections = sections
	default:
		return false
	}
	return true
}

func FieldRef(section, name string) string {
	if section == "" {
		return name
	}
	return section + sectionSeparator + name
}

func patchExtraFields(it *pb.Item, patch Patch) error {
	fields, err := parseExtraFields(patch.ExtraFields)
	if err != nil {
		return err
	}
	for _, f := range fields {
		if f.section == "" {
			it.ExtraFields = replaceOrAppend(it.ExtraFields, f)
			continue
		}
		if !putInSection(it.Content, f) {
			return fmt.Errorf("a %s item has no sections to put a field under", itemTypeName(it))
		}
	}
	for _, reference := range patch.RemoveFields {
		if !removeField(it, reference) {
			return fmt.Errorf("the item has no field %q", reference)
		}
	}
	return nil
}

func removeField(it *pb.Item, reference string) bool {
	section, name, inSection := strings.Cut(reference, sectionSeparator)
	if !inSection {
		kept, removed := withoutField(it.ExtraFields, strings.TrimSpace(reference))
		it.ExtraFields = kept
		return removed
	}
	sections := sectionsOf(it.Content)
	for _, s := range sections {
		if s.GetSectionName() != strings.TrimSpace(section) {
			continue
		}
		kept, removed := withoutField(s.GetSectionFields(), strings.TrimSpace(name))
		s.SectionFields = kept
		return removed && setSections(it.Content, sections)
	}
	return false
}

func withoutField(in []*pb.ExtraField, name string) ([]*pb.ExtraField, bool) {
	kept := slices.DeleteFunc(slices.Clone(in), func(f *pb.ExtraField) bool { return f.GetFieldName() == name })
	return kept, len(kept) < len(in)
}

func replaceOrAppend(in []*pb.ExtraField, f extraField) []*pb.ExtraField {
	for i, existing := range in {
		if existing.GetFieldName() == f.name {
			in[i] = f.pb()
			return in
		}
	}
	return append(in, f.pb())
}

func putInSection(content *pb.Content, f extraField) bool {
	sections := sectionsOf(content)
	for _, s := range sections {
		if s.GetSectionName() == f.section {
			s.SectionFields = replaceOrAppend(s.GetSectionFields(), f)
			return setSections(content, sections)
		}
	}
	sections = append(sections, &pb.CustomSection{
		SectionName: f.section, SectionFields: []*pb.ExtraField{f.pb()},
	})
	return setSections(content, sections)
}
