package pass

import pb "github.com/roman-16/proton-cli/internal/service/pass/proto"

type IdentityField struct {
	Flag  string
	Label string
	Group string
	At    func(*pb.ItemIdentity) *string
}

func (f IdentityField) Get(i *pb.ItemIdentity) string    { return *f.At(i) }
func (f IdentityField) Set(i *pb.ItemIdentity, v string) { *f.At(i) = v }

var IdentityFields = []IdentityField{
	{"full-name", "Full Name", "personal", func(i *pb.ItemIdentity) *string { return &i.FullName }},
	{"first-name", "First Name", "personal", func(i *pb.ItemIdentity) *string { return &i.FirstName }},
	{"middle-name", "Middle Name", "personal", func(i *pb.ItemIdentity) *string { return &i.MiddleName }},
	{"last-name", "Last Name", "personal", func(i *pb.ItemIdentity) *string { return &i.LastName }},
	{"birthdate", "Birthdate", "personal", func(i *pb.ItemIdentity) *string { return &i.Birthdate }},
	{"gender", "Gender", "personal", func(i *pb.ItemIdentity) *string { return &i.Gender }},

	{"email", "Email", "personal", func(i *pb.ItemIdentity) *string { return &i.Email }},
	{"phone", "Phone", "personal", func(i *pb.ItemIdentity) *string { return &i.PhoneNumber }},
	{"second-phone", "Second Phone", "contact", func(i *pb.ItemIdentity) *string { return &i.SecondPhoneNumber }},

	{"organization", "Organization", "address", func(i *pb.ItemIdentity) *string { return &i.Organization }},
	{"address", "Address", "address", func(i *pb.ItemIdentity) *string { return &i.StreetAddress }},
	{"floor", "Floor", "address", func(i *pb.ItemIdentity) *string { return &i.Floor }},
	{"city", "City", "address", func(i *pb.ItemIdentity) *string { return &i.City }},
	{"county", "County", "address", func(i *pb.ItemIdentity) *string { return &i.County }},
	{"state", "State", "address", func(i *pb.ItemIdentity) *string { return &i.StateOrProvince }},
	{"postal-code", "Postal Code", "address", func(i *pb.ItemIdentity) *string { return &i.ZipOrPostalCode }},
	{"country", "Country", "address", func(i *pb.ItemIdentity) *string { return &i.CountryOrRegion }},

	{"social-security-number", "Social Security Number", "contact", func(i *pb.ItemIdentity) *string { return &i.SocialSecurityNumber }},
	{"passport-number", "Passport Number", "contact", func(i *pb.ItemIdentity) *string { return &i.PassportNumber }},
	{"license-number", "License Number", "contact", func(i *pb.ItemIdentity) *string { return &i.LicenseNumber }},

	{"website", "Website", "contact", func(i *pb.ItemIdentity) *string { return &i.Website }},
	{"x-handle", "X Handle", "contact", func(i *pb.ItemIdentity) *string { return &i.XHandle }},
	{"linkedin", "LinkedIn", "contact", func(i *pb.ItemIdentity) *string { return &i.Linkedin }},
	{"reddit", "Reddit", "contact", func(i *pb.ItemIdentity) *string { return &i.Reddit }},
	{"facebook", "Facebook", "contact", func(i *pb.ItemIdentity) *string { return &i.Facebook }},
	{"instagram", "Instagram", "contact", func(i *pb.ItemIdentity) *string { return &i.Instagram }},
	{"yahoo", "Yahoo", "contact", func(i *pb.ItemIdentity) *string { return &i.Yahoo }},

	{"company", "Company", "work", func(i *pb.ItemIdentity) *string { return &i.Company }},
	{"job-title", "Job Title", "work", func(i *pb.ItemIdentity) *string { return &i.JobTitle }},
	{"work-email", "Work Email", "work", func(i *pb.ItemIdentity) *string { return &i.WorkEmail }},
	{"work-phone", "Work Phone", "work", func(i *pb.ItemIdentity) *string { return &i.WorkPhoneNumber }},
	{"personal-website", "Personal Website", "work", func(i *pb.ItemIdentity) *string { return &i.PersonalWebsite }},
}

func buildIdentity(values map[string]string) *pb.ItemIdentity {
	idn := &pb.ItemIdentity{}
	for _, f := range IdentityFields {
		if v := values[f.Flag]; v != "" {
			f.Set(idn, v)
		}
	}
	return idn
}

func readIdentity(idn *pb.ItemIdentity) map[string]string {
	out := make(map[string]string, len(IdentityFields))
	for _, f := range IdentityFields {
		if v := f.Get(idn); v != "" {
			out[f.Flag] = v
		}
	}
	return out
}
