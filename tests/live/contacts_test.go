package live

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Contacts: the fields one carries, the references that find it, and the round
// trip through a vCard file.

func TestContactsList(t *testing.T) {
	lane(t)
	stdout := runOK(t, "contacts", "list")
	assertContains(t, stdout, "NAME")
}

func TestContactsCRUD(t *testing.T) {
	lane(t)
	name := testID() + "-contact"
	email := "test+" + name + "@example.invalid"

	stdout := runOK(t, "contacts", "create",
		"--name", name,
		"--email", email,
		"--phone", "+1234567890")
	id := assertBareID(t, stdout, "contacts create")
	cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete -- %s", id),
		"contacts", "delete", "--", id)

	// Get by explicit ID
	got := runOK(t, "contacts", "get", "--", id)
	assertField(t, got, "Name:", name)
	assertField(t, got, "Email:", email)
	// Signature: a contact we just created is signed with our own user key.
	assertField(t, got, "Signature:", "verified")
	assertField(t, got, "Phone:", "+1234567890")

	// Update phone
	runOK(t, "contacts", "update", "--phone", "+9999999999", "--", id)
	got2 := runOK(t, "contacts", "get", "--", id)
	assertField(t, got2, "Phone:", "+9999999999")
	// name/email unchanged
	assertField(t, got2, "Name:", name)
}

func TestContactsGetByNameRef(t *testing.T) {
	lane(t)
	name := testID() + "-refname"
	stdout := runOK(t, "contacts", "create", "--name", name, "--email", "t@x.invalid")
	id := strings.TrimSpace(stdout)
	cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete -- %s", id),
		"contacts", "delete", "--", id)

	got := runOK(t, "contacts", "get", name)
	assertField(t, got, "Name:", name)
}

func TestContactsGetByEmailRef(t *testing.T) {
	lane(t)
	name := testID() + "-refmail"
	email := "t+" + name + "@x.invalid"
	stdout := runOK(t, "contacts", "create", "--name", name, "--email", email)
	id := strings.TrimSpace(stdout)
	cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete -- %s", id),
		"contacts", "delete", "--", id)

	got := runOK(t, "contacts", "get", email)
	assertField(t, got, "Email:", email)
}

func TestContactsDeleteByRef(t *testing.T) {
	lane(t)
	name := testID() + "-refdel"
	runOK(t, "contacts", "create", "--name", name, "--email", "t@x.invalid")

	runOK(t, "contacts", "delete", name)
	_, _, code := run(t, "contacts", "get", name)
	if code != 3 {
		t.Errorf("expected exit 3 after delete, got %d", code)
	}
}

func TestContactsNotFound(t *testing.T) {
	lane(t)
	_, _, code := run(t, "contacts", "get", "no-such-contact-"+testID())
	if code != 3 {
		t.Errorf("expected exit 3 for unknown contact, got %d", code)
	}
}

func TestContactsAmbiguous(t *testing.T) {
	lane(t)
	prefix := testID() + "-ambig"
	for i := 0; i < 2; i++ {
		stdout := runOK(t, "contacts", "create",
			"--name", fmt.Sprintf("%s-%d", prefix, i),
			"--email", fmt.Sprintf("a%d@x.invalid", i))
		id := strings.TrimSpace(stdout)
		cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete -- %s", id),
			"contacts", "delete", "--", id)
	}
	_, _, code := run(t, "contacts", "get", prefix)
	if code != 4 {
		t.Errorf("expected exit 4 for ambiguous match, got %d", code)
	}
}

func TestContactsMultiValue(t *testing.T) {
	lane(t)
	name := testID() + "-mv"
	e1 := testID() + "-1@example.com"
	e2 := testID() + "-2@example.com"
	cid := strings.TrimSpace(runOK(t, "contacts", "create", "--name", name,
		"--email", e1, "--email", e2, "--phone", "+1234567890",
		"--job-title", "CTO", "--birthday", "1990-01-31", "--address", "Vienna", "--website", "https://x.example"))
	cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete %s", cid),
		"contacts", "delete", "--", cid)

	got := runOK(t, "contacts", "get", "--", cid)
	assertContains(t, got, e1)
	assertContains(t, got, e2)
	assertContains(t, got, "CTO")
	assertContains(t, got, "Vienna")
}

// Export and import are each other's inverse, which is the only thing that makes
// an export a backup.
func TestContactsExportAndImportRoundTrip(t *testing.T) {
	lane(t)
	name := testID() + "-vcf"
	email := testID() + "@example.com"
	id := strings.TrimSpace(runOK(t, "contacts", "create",
		"--name", name, "--email", email, "--phone", "+43 1 234567", "--note", "Likes tea"))
	cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete %s", id),
		"contacts", "delete", "--", id)

	// Out as one stream: a .vcf file is cards one after another.
	out := runOK(t, "contacts", "export", "--dest", "-", "--", id)
	for _, want := range []string{"BEGIN:VCARD", "END:VCARD", name, email} {
		if !strings.Contains(out, want) {
			t.Errorf("the export is missing %q", want)
		}
	}
	// Both cards merged into one: the address is signed, the phone and note are
	// encrypted, and a file has to carry all of them.
	if !strings.Contains(out, "+43 1 234567") || !strings.Contains(out, "Likes tea") {
		t.Error("the export should merge the signed and encrypted cards into one vCard")
	}
	if got := strings.Count(out, "BEGIN:VCARD"); got != 1 {
		t.Errorf("one contact exported as %d cards", got)
	}

	// And back in. A card carries the UID of the contact it is, so reading the
	// file back changes that contact rather than making a second one - which is
	// the difference between a backup and a way to fill an address book with
	// duplicates.
	edited := strings.Replace(out, "Likes tea", "Likes coffee", 1)
	file := filepath.Join(t.TempDir(), "one.vcf")
	if err := os.WriteFile(file, []byte(edited), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	runOK(t, "contacts", "import", file)

	var copies []string
	for _, row := range runJSONArray(t, "contacts", "list", "--keyword", name) {
		m, _ := row.(map[string]interface{})
		if cid, _ := m["id"].(string); cid != "" {
			copies = append(copies, cid)
		}
	}
	for _, cid := range copies {
		if cid != id {
			cleanupRun(t, fmt.Sprintf("Delete imported contact: proton contacts delete %s", cid),
				"contacts", "delete", "--", cid)
		}
	}
	if len(copies) != 1 {
		t.Fatalf("re-importing an export made %d contacts out of one", len(copies))
	}
	if got := runJSON(t, "contacts", "get", "--", id); !strings.Contains(fmt.Sprint(got["notes"]), "coffee") {
		t.Errorf("the edited note did not come back: %v", got["notes"])
	}
}

// A property this tool has no flag for still has to survive the trip, since the
// stored card goes out and in whole.
func TestContactsImportKeepsAPropertyTheCLICannotSet(t *testing.T) {
	lane(t)
	name := testID() + "-related"
	card := strings.Join([]string{
		"BEGIN:VCARD", "VERSION:4.0",
		"FN:" + name,
		"EMAIL:" + testID() + "@example.com",
		"RELATED;TYPE=friend;VALUE=text:Alex Roe",
		"END:VCARD",
	}, "\r\n")
	file := filepath.Join(t.TempDir(), "extra.vcf")
	if err := os.WriteFile(file, []byte(card), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	runOK(t, "contacts", "import", file)

	var id string
	for _, row := range runJSONArray(t, "contacts", "list", "--keyword", name) {
		m, _ := row.(map[string]interface{})
		id, _ = m["id"].(string)
	}
	if id == "" {
		t.Fatal("the imported contact is not in the address book")
	}
	cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete %s", id),
		"contacts", "delete", "--", id)

	if out := runOK(t, "contacts", "export", "--dest", "-", "--", id); !strings.Contains(out, "RELATED;TYPE=friend;VALUE=text:Alex Roe") {
		t.Errorf("a property the CLI has no flag for was dropped:\n%s", out)
	}
}

// A card with nothing to file it under is skipped and named, and the rest of the
// file still lands.
func TestContactsImportSkipsWhatItCannotFile(t *testing.T) {
	lane(t)
	name := testID() + "-partial"
	file := filepath.Join(t.TempDir(), "partial.vcf")
	content := strings.Join([]string{
		"BEGIN:VCARD", "VERSION:4.0", "NOTE:no name and no address", "END:VCARD",
		"BEGIN:VCARD", "VERSION:4.0", "FN:" + name, "EMAIL:" + testID() + "@example.com", "END:VCARD",
	}, "\r\n")
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	_, stderr := runOKStderr(t, "contacts", "import", file)
	if !strings.Contains(stderr, "Skipped") {
		t.Errorf("the unusable card should be reported, got: %s", stderr)
	}

	rows := runJSONArray(t, "contacts", "list", "--keyword", name)
	if len(rows) != 1 {
		t.Fatalf("the usable card should still have landed; found %d", len(rows))
	}
	m, _ := rows[0].(map[string]interface{})
	id, _ := m["id"].(string)
	cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete %s", id),
		"contacts", "delete", "--", id)
}

// Every field the CLI can set comes back the way it was written, kinds included.
func TestContactsCarryEveryFieldTheyAreGiven(t *testing.T) {
	lane(t)
	name := testID() + "-fields"
	id := strings.TrimSpace(runOK(t, "contacts", "create",
		"--name", name,
		"--first-name", "Jane", "--last-name", "Roe", "--nickname", "Janey",
		"--email", "work:"+testID()+"@example.com",
		"--phone", "cell:+43 1 234567",
		"--address", "home:1 Example St",
		"--website", "work:https://example.com",
		"--organization", "Acme", "--job-title", "Engineer", "--role", "Team lead",
		"--birthday", "1990-01-31", "--anniversary", "2015-06-20",
		"--gender", "female", "--language", "de-AT", "--timezone", "Europe/Vienna",
		"--note", "Likes tea"))
	cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete %s", id),
		"contacts", "delete", "--", id)

	got := runJSON(t, "contacts", "get", "--", id)
	for field, want := range map[string]string{
		"first_name": "Jane", "last_name": "Roe",
		"birthday": "1990-01-31", "anniversary": "2015-06-20", "gender": "female",
	} {
		if v, _ := got[field].(string); v != want {
			t.Errorf("%s = %q, want %q", field, v, want)
		}
	}
	// A kind is stored and printed back the way --phone accepts it.
	for field, want := range map[string]string{
		"phones": "cell:+43 1 234567", "addresses": "home:1 Example St",
		"urls": "work:https://example.com", "nicknames": "Janey",
		"organizations": "Acme", "job_titles": "Engineer", "roles": "Team lead",
		"languages": "de-AT", "timezones": "Europe/Vienna", "notes": "Likes tea",
	} {
		list, _ := got[field].([]interface{})
		if len(list) != 1 {
			t.Errorf("%s = %v, want one value", field, list)
			continue
		}
		if v, _ := list[0].(string); v != want {
			t.Errorf("%s = %q, want %q", field, v, want)
		}
	}
}

// Editing one field must not drop the rest - including properties this tool has
// no flag for, which are read off the stored card and written back.
func TestContactsUpdateKeepsWhatItDoesNotMention(t *testing.T) {
	lane(t)
	name := testID() + "-keep"
	id := strings.TrimSpace(runOK(t, "contacts", "create",
		"--name", name, "--email", testID()+"@example.com",
		"--organization", "Acme", "--note", "Original", "--birthday", "1990-01-31"))
	cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete %s", id),
		"contacts", "delete", "--", id)

	runOK(t, "contacts", "update", "--note", "Changed", "--", id)

	got := runJSON(t, "contacts", "get", "--", id)
	if v := fmt.Sprint(got["notes"]); v != "[Changed]" {
		t.Errorf("notes = %s, want [Changed]", v)
	}
	if v := fmt.Sprint(got["organizations"]); v != "[Acme]" {
		t.Errorf("editing the note dropped the organization: got %s", v)
	}
	if v, _ := got["birthday"].(string); v != "1990-01-31" {
		t.Errorf("editing the note dropped the birthday: got %q", v)
	}
}

// A contact holds as many notes and organizations as it is given, and a clear
// takes one detail away without touching the rest.
func TestContactsHoldSeveralValuesAndClearOne(t *testing.T) {
	lane(t)
	name := testID() + "-several"
	id := strings.TrimSpace(runOK(t, "contacts", "create",
		"--name", name, "--email", testID()+"@example.com",
		"--note", "One", "--note", "Two", "--organization", "Acme", "--organization", "Initech"))
	cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete %s", id),
		"contacts", "delete", "--", id)

	got := runJSON(t, "contacts", "get", "--", id)
	if v := fmt.Sprint(got["notes"]); v != "[One Two]" {
		t.Errorf("notes = %s, want both", v)
	}

	runOK(t, "contacts", "update", "--clear-note", "--", id)

	got = runJSON(t, "contacts", "get", "--", id)
	if notes, _ := got["notes"].([]interface{}); len(notes) != 0 {
		t.Errorf("--clear-note left %v", notes)
	}
	if v := fmt.Sprint(got["organizations"]); v != "[Acme Initech]" {
		t.Errorf("clearing the notes changed the organizations to %s", v)
	}
}

// A photo from a file is fitted and stored in the contact, a web address is
// stored as given, and either comes out again with the card.
func TestContactsPhoto(t *testing.T) {
	lane(t)
	img := image.NewRGBA(image.Rect(0, 0, 600, 400))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "jane.png")
	if err := os.WriteFile(file, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	name := testID() + "-photo"
	id := strings.TrimSpace(runOK(t, "contacts", "create",
		"--name", name, "--email", testID()+"@example.com", "--photo", file))
	cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete %s", id),
		"contacts", "delete", "--", id)

	assertField(t, runOK(t, "contacts", "get", "--", id), "Photo:", "JPEG, 270×180")
	if out := runOK(t, "contacts", "export", "--dest", "-", "--", id); !strings.Contains(out, "PHOTO:data:image/jpeg;base64,") {
		t.Errorf("the export does not carry the photo:\n%s", out)
	}

	runOK(t, "contacts", "update", "--photo", "https://example.com/jane.png", "--", id)
	if got := runJSON(t, "contacts", "get", "--", id); got["photo"] != "https://example.com/jane.png" {
		t.Errorf("photo = %v, want the web address", got["photo"])
	}

	runOK(t, "contacts", "update", "--clear-photo", "--", id)
	if got := runJSON(t, "contacts", "get", "--", id); got["photo"] != nil {
		t.Errorf("--clear-photo left %v", got["photo"])
	}
}

// An edit writes the whole contact out again, so anything stored twice
// compounds: one rename leaving a second copy of the address means the next
// leaves a third. The export is where a contact's stored cards are visible.
func TestContactsUpdateDoesNotDuplicateWhatItRewrites(t *testing.T) {
	lane(t)
	name := testID() + "-once"
	id := strings.TrimSpace(runOK(t, "contacts", "create",
		"--name", name, "--email", testID()+"@example.com", "--note", "Likes tea"))
	cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete %s", id),
		"contacts", "delete", "--", id)

	runOK(t, "contacts", "update", "--name", name+"-a", "--", id)
	runOK(t, "contacts", "update", "--name", name+"-b", "--", id)

	out := runOK(t, "contacts", "export", "--dest", "-", "--", id)
	for _, property := range []string{"EMAIL", "NOTE:", "FN:", "UID:"} {
		if got := strings.Count(out, property); got != 1 {
			t.Errorf("two renames left %d copies of %s:\n%s", got, property, out)
		}
	}
}

// A merge folds duplicates into the oldest, which keeps its identity so anything
// referring to it still does.
func TestContactsMergeFoldsDuplicatesIntoTheKeptOne(t *testing.T) {
	lane(t)
	shared := testID() + "@example.com"
	keepName := testID() + "-keep"
	first := strings.TrimSpace(runOK(t, "contacts", "create",
		"--name", keepName, "--email", shared, "--note", "Original note"))
	cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete %s", first),
		"contacts", "delete", "--", first)
	second := strings.TrimSpace(runOK(t, "contacts", "create",
		"--name", testID()+"-dupe", "--email", shared,
		"--note", "Different note", "--organization", "Acme"))
	cleanupRun(t, fmt.Sprintf("Delete contact: proton contacts delete %s", second),
		"contacts", "delete", "--", second)

	runOK(t, "contacts", "merge", "--yes")

	got := runJSON(t, "contacts", "get", "--", first)
	if v := fmt.Sprint(got["notes"]); v != "[Original note Different note]" {
		t.Errorf("notes = %s; both should be kept, the kept contact's first", v)
	}
	if v := fmt.Sprint(got["organizations"]); v != "[Acme]" {
		t.Errorf("organizations = %s; a field only the other had should be folded in", v)
	}
	// The folded-in contact is gone, so its cleanup would fail; that is expected
	// and the deletion above is what proves it.
	if _, _, code := run(t, "contacts", "get", "--", second); code == 0 {
		t.Error("the folded-in contact should have been removed")
	}
}
