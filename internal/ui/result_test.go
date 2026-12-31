package ui

import (
	"strings"
	"testing"
)

func TestConfirmShowsWhatWouldGo(t *testing.T) {
	u, out, errb := fixture(t, Options{In: strings.NewReader("y\n")})
	spec := ResultSpec{
		Action: Deleted, Kind: "messages", Count: 3,
		Preview: func(p *UI) error {
			return Table(p, TableSpec[message]{
				Noun: "messages", Columns: messageColumns()[:4],
				Total: Unknown, Page: Unpaged,
			}, messages())
		},
	}
	ok, err := Confirm(u, spec)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Error("a plain yes should be taken as one")
	}
	if out.Len() != 0 {
		t.Errorf("a question is not an answer, got %q on stdout", out.String())
	}
	check(t, "confirm_forever_preview", out, errb)
}

func TestConfirmWithoutAPreviewIsOneLine(t *testing.T) {
	for _, tc := range []struct {
		name string
		spec ResultSpec
		want string
	}{{
		"forever says so",
		ResultSpec{Action: Deleted, Kind: "labels", Count: 1, Name: "Work"},
		`Would delete label "Work". This cannot be undone. Continue? [y/N] `,
	}, {
		"emptying a trash counts what it would take",
		ResultSpec{Action: Emptied, Kind: "items", Count: 12, Detail: "from the trash"},
		"Would empty 12 items from the trash. This cannot be undone. Continue? [y/N] ",
	}, {
		"uninstalling names the binary",
		ResultSpec{Action: Uninstalled, Count: 1, Name: "/usr/local/bin/proton"},
		"Would uninstall /usr/local/bin/proton. This cannot be undone. Continue? [y/N] ",
	}, {
		"a clause that opens with a comma stands against the name",
		ResultSpec{Action: Deleted, Kind: "events", Count: 1, Name: "Design review", Detail: ", telling jane@example.com"},
		`Would delete event "Design review", telling jane@example.com. This cannot be undone. Continue? [y/N] `,
	}, {
		"a reversible removal does not claim otherwise",
		ResultSpec{Action: Trashed, Kind: "messages", Count: 3, Detail: "to trash"},
		"Would move 3 messages to trash. Continue? [y/N] ",
	}} {
		t.Run(tc.name, func(t *testing.T) {
			u, _, errb := fixture(t, Options{In: strings.NewReader("y\n")})
			if _, err := Confirm(u, tc.spec); err != nil {
				t.Fatal(err)
			}
			if errb.String() != tc.want {
				t.Errorf("got  %q\nwant %q", errb.String(), tc.want)
			}
		})
	}
}

func TestConfirmInAMachineFormatSkipsTheTable(t *testing.T) {
	u, out, errb := fixture(t, Options{Format: FormatJSON, In: strings.NewReader("y\n")})
	spec := ResultSpec{
		Action: Deleted, Kind: "messages", Count: 3,
		Preview: func(*UI) error {
			t.Error("a machine format should not render the preview")
			return nil
		},
	}
	ok, err := Confirm(u, spec)
	if err != nil || !ok {
		t.Fatalf("Confirm = (%v, %v)", ok, err)
	}
	want := "Would delete 3 messages. This cannot be undone. Continue? [y/N] "
	if errb.String() != want {
		t.Errorf("got  %q\nwant %q", errb.String(), want)
	}
	if out.Len() != 0 {
		t.Errorf("stdout is the document's alone, got %q", out.String())
	}
}

func TestConfirmDefaultsToNo(t *testing.T) {
	spec := ResultSpec{Action: Deleted, Kind: "messages", Count: 3}
	for _, answer := range []string{"\n", "n\n", "no\n", "Y E S\n", "yeah\n", ""} {
		u, _, _ := fixture(t, Options{In: strings.NewReader(answer)})
		ok, err := Confirm(u, spec)
		if err != nil {
			t.Fatalf("%q: %v", answer, err)
		}
		if ok {
			t.Errorf("%q should not have been taken as consent", answer)
		}
	}
	for _, answer := range []string{"y\n", "Y\n", "yes\n", " YES \n"} {
		u, _, _ := fixture(t, Options{In: strings.NewReader(answer)})
		ok, err := Confirm(u, spec)
		if err != nil {
			t.Fatalf("%q: %v", answer, err)
		}
		if !ok {
			t.Errorf("%q is a yes", answer)
		}
	}
}

func TestRefusalStatesTheChange(t *testing.T) {
	for _, tc := range []struct {
		spec ResultSpec
		want string
	}{
		{
			ResultSpec{Action: Deleted, Kind: "messages", Count: 112},
			"Would delete 112 messages. This cannot be undone.",
		},
		{
			ResultSpec{Action: Trashed, Kind: "messages", Count: 3, Detail: "to trash"},
			"Would move 3 messages to trash.",
		},
		{
			ResultSpec{Action: Deleted, Kind: "messages", Count: 3, Preview: func(*UI) error { return nil }},
			"Would delete 3 messages. This cannot be undone.",
		},
	} {
		if got := tc.spec.Refusal(); got != tc.want {
			t.Errorf("got  %q\nwant %q", got, tc.want)
		}
	}
}

func TestResultMessageShapes(t *testing.T) {
	for _, tc := range []struct {
		name string
		spec ResultSpec
		want string
	}{{
		"named single with a kind worth saying",
		ResultSpec{Action: Created, Kind: "labels", Count: 1, Name: "Work"},
		`✓ Created label "Work".`,
	}, {
		"named single where the kind adds nothing",
		ResultSpec{Action: Uploaded, Count: 1, Name: "trail-map.txt", Detail: "to /Documents"},
		"✓ Uploaded trail-map.txt to /Documents.",
	}, {
		"a clause that opens with a comma stands against the name",
		ResultSpec{Action: Updated, Kind: "events", Count: 1, Name: "Design review", Detail: ", telling jane@example.com"},
		`✓ Updated event "Design review", telling jane@example.com.`,
	}, {
		"a count, plural",
		ResultSpec{Action: Trashed, Kind: "messages", Count: 3, Detail: "to trash"},
		"✓ Moved 3 messages to trash.",
	}, {
		"a count of exactly one agrees in number",
		ResultSpec{Action: Trashed, Kind: "messages", Count: 1, Detail: "to trash"},
		"✓ Moved 1 message to trash.",
	}, {
		"an irregular plural",
		ResultSpec{Action: Updated, Kind: "addresses", Count: 1},
		"✓ Updated 1 address.",
	}, {
		"nothing matched",
		ResultSpec{Action: Trashed, Kind: "messages", Count: 0},
		"✓ Nothing to move.",
	}, {
		"nothing to do, and why",
		ResultSpec{Action: Uploaded, Count: 0, Name: "note.txt", Detail: "- /Documents already has note.txt"},
		"✓ Nothing to upload - /Documents already has note.txt.",
	}, {
		"a preview of nothing to do says so rather than counting zero",
		ResultSpec{Action: Uploaded, Count: 0, Name: "note.txt", Detail: "- /Documents already has note.txt", DryRun: true},
		"Dry run - nothing to upload - /Documents already has note.txt.",
	}} {
		t.Run(tc.name, func(t *testing.T) {
			u, out, errb := fixture(t, Options{})
			if err := Result(u, tc.spec); err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimRight(errb.String(), "\n"); got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
			if out.Len() != 0 {
				t.Errorf("a confirmation belongs on stderr, got %q on stdout", out.String())
			}
		})
	}
}

func TestResultSplitsIDFromConfirmation(t *testing.T) {
	u, out, errb := fixture(t, Options{})
	spec := ResultSpec{
		Action: Created, Kind: "labels", Count: 1, Name: "Work",
		IDs: []string{"kQ81mDx4T9wLpN4vRs8kZc=="}, EmitIDs: true,
	}
	if err := Result(u, spec); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "kQ81mDx4T9wLpN4vRs8kZc==\n" {
		t.Errorf("stdout should be the bare ID, got %q", got)
	}
	check(t, "result_created", out, errb)
}

func TestResultEmitsEveryID(t *testing.T) {
	u, out, errb := fixture(t, Options{})
	spec := ResultSpec{
		Action: Moved, Kind: "items", Count: 2, Detail: "into Personal/Banking",
		IDs: []string{"kQ81mDx4/5bH2mQxK", "kQ81mDx4/9xL4pQrT"}, EmitIDs: true,
	}
	if err := Result(u, spec); err != nil {
		t.Fatal(err)
	}
	check(t, "result_emits_every_id", out, errb)
}

func TestResultIDIsNeverShortened(t *testing.T) {
	t.Setenv("PROTON_CLI_FORCE_TTY", "1")
	u, out, _ := fixture(t, Options{})
	full := "kQ81mDx4T9wLpN4vRs8kZc=="
	if err := Result(u, ResultSpec{Action: Created, Kind: "labels", Count: 1, IDs: []string{full}, EmitIDs: true}); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != full {
		t.Errorf("emitted ID was altered: %q", got)
	}
}

func TestResultBulk(t *testing.T) {
	u, out, errb := fixture(t, Options{})
	spec := ResultSpec{
		Action: Trashed, Kind: "messages", Count: 3, Detail: "to trash",
		IDs: []string{"hR8sT2vW", "kM4nP9qL", "zC7bX1yE"},
	}
	if err := Result(u, spec); err != nil {
		t.Fatal(err)
	}
	check(t, "result_bulk", out, errb)
}

func TestResultDryRunShowsTheSelection(t *testing.T) {
	u, out, errb := fixture(t, Options{})
	preview := func(p *UI) error {
		return Table(p, TableSpec[message]{
			Noun: "messages", Columns: messageColumns()[:4],
			Total: Unknown, Page: Unpaged,
		}, messages())
	}
	spec := ResultSpec{
		Action: Trashed, Kind: "messages", Count: 3, Detail: "to trash",
		DryRun: true, Preview: preview,
	}
	if err := Result(u, spec); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errb.String(), "Dry run - would move 3 messages to trash:") {
		t.Errorf("missing the dry-run line: %q", errb.String())
	}
	if out.Len() != 0 {
		t.Errorf("the preview belongs on stderr, got %q on stdout", out.String())
	}
	check(t, "result_dry_run", out, errb)
}

func shortReading() IncompleteSpec {
	return IncompleteSpec{
		Count: 1, Kind: "folder", Hides: true,
		Remedy: "This is a bug or damaged data - `proton report` has the details.",
	}
}

func TestResultSaysWhenItStoppedAtTheLimit(t *testing.T) {
	u, out, errb := fixture(t, Options{})
	spec := ResultSpec{Action: Moved, Kind: "messages", Count: 150, Detail: "to archive", Limited: true}
	if err := Result(u, spec); err != nil {
		t.Fatal(err)
	}
	check(t, "result_limited", out, errb)
	if obj := spec.object(); obj["limited"] != true {
		t.Errorf("the JSON result = %v, want limited", obj)
	}
	if obj := (ResultSpec{Action: Moved, Kind: "messages", Count: 3}).object(); obj["limited"] != nil {
		t.Errorf("a result inside its limit = %v, want no limited key", obj)
	}
}

func TestResultSaysWhatTheRunCouldNotRead(t *testing.T) {
	u, out, errb := fixture(t, Options{})
	spec := ResultSpec{
		Action: Trashed, Kind: "items", Count: 12, Detail: "to trash",
		Skipped: shortReading(),
	}
	if err := Result(u, spec); err != nil {
		t.Fatal(err)
	}
	check(t, "result_unread", out, errb)
}

func TestResultDryRunSaysWhatTheRunCouldNotRead(t *testing.T) {
	u, out, errb := fixture(t, Options{})
	spec := ResultSpec{
		Action: Trashed, Kind: "messages", Count: 3, Detail: "to trash",
		DryRun: true, Skipped: shortReading(),
		Preview: func(p *UI) error {
			return Table(p, TableSpec[message]{
				Noun: "messages", Columns: messageColumns()[:4],
				Total: Unknown, Page: Unpaged,
			}, messages())
		},
	}
	if err := Result(u, spec); err != nil {
		t.Fatal(err)
	}
	check(t, "result_dry_run_unread", out, errb)
}

func TestConfirmSaysWhatTheRunCouldNotReadBeforeAsking(t *testing.T) {
	u, out, errb := fixture(t, Options{In: strings.NewReader("y\n")})
	spec := ResultSpec{
		Action: Deleted, Kind: "messages", Count: 3, Skipped: shortReading(),
		Preview: func(p *UI) error {
			return Table(p, TableSpec[message]{
				Noun: "messages", Columns: messageColumns()[:4],
				Total: Unknown, Page: Unpaged,
			}, messages())
		},
	}
	if _, err := Confirm(u, spec); err != nil {
		t.Fatal(err)
	}
	check(t, "confirm_unread", out, errb)
}

func TestResultObjectSaysHowManyItCouldNotRead(t *testing.T) {
	u, out, errb := fixture(t, Options{Format: FormatJSON})
	spec := ResultSpec{Action: Trashed, Kind: "items", Count: 12, Skipped: shortReading()}
	if err := Result(u, spec); err != nil {
		t.Fatal(err)
	}
	if errb.Len() != 0 {
		t.Errorf("machine mode should write nothing to stderr, got %q", errb.String())
	}
	if !strings.Contains(out.String(), `"skipped": 1`) {
		t.Errorf("the object does not carry the count: %s", out.String())
	}
	u, out, _ = fixture(t, Options{Format: FormatJSON})
	if err := Result(u, ResultSpec{Action: Trashed, Kind: "items", Count: 12}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "skipped") {
		t.Errorf("a whole reading reports a skip: %s", out.String())
	}
}

func TestResultDryRunWithoutPreviewEndsInAPeriod(t *testing.T) {
	u, _, errb := fixture(t, Options{})
	spec := ResultSpec{Action: Emptied, Kind: "items", Count: 12, Detail: "from the trash", DryRun: true}
	if err := Result(u, spec); err != nil {
		t.Fatal(err)
	}
	want := "Dry run - would empty 12 items from the trash.\n"
	if errb.String() != want {
		t.Errorf("got  %q\nwant %q", errb.String(), want)
	}
}

func TestResultMachineIsAlwaysStructured(t *testing.T) {
	u, out, errb := fixture(t, Options{Format: FormatJSON})
	spec := ResultSpec{
		Action: Created, Kind: "labels", Count: 1, Name: "Work",
		IDs: []string{"kQ81mDx4"}, EmitIDs: true,
	}
	if err := Result(u, spec); err != nil {
		t.Fatal(err)
	}
	if errb.Len() != 0 {
		t.Errorf("machine mode should write nothing to stderr, got %q", errb.String())
	}
	got := out.String()
	if !strings.HasPrefix(strings.TrimSpace(got), "{") {
		t.Errorf("machine mode must emit an object, got %q", got)
	}
	if !strings.Contains(got, `"kind": "label"`) {
		t.Errorf(`want "kind": "label" in %s`, got)
	}
	check(t, "result_created_json", out, errb)
}

func TestResultMachineIsSilentWhenTheAnswerFollows(t *testing.T) {
	spec := ResultSpec{
		Action: Created, Kind: "links", Count: 1,
		Detail: "for /Documents", AnswerFollows: true,
	}

	u, out, errb := fixture(t, Options{Format: FormatJSON})
	if err := Result(u, spec); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 || errb.Len() != 0 {
		t.Errorf("want no output, got stdout %q stderr %q", out.String(), errb.String())
	}

	dry := spec
	dry.DryRun = true
	u, out, _ = fixture(t, Options{Format: FormatJSON})
	if err := Result(u, dry); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"dry_run": true`) {
		t.Errorf("a dry run must report itself, got %q", out.String())
	}

	u, out, errb = fixture(t, Options{})
	if err := Result(u, spec); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Errorf("stdout is the record's, got %q", out.String())
	}
	if !strings.Contains(errb.String(), "Created 1 link for /Documents.") {
		t.Errorf("want the confirmation on stderr, got %q", errb.String())
	}
}

func TestResultMachineDryRunIsFlagged(t *testing.T) {
	u, out, _ := fixture(t, Options{Format: FormatJSON})
	spec := ResultSpec{
		Action: Trashed, Kind: "messages", Count: 2, DryRun: true,
		IDs: []string{"a", "b"},
	}
	if err := Result(u, spec); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"dry_run": true`) {
		t.Errorf("a dry run must be visible in machine output: %s", out.String())
	}
}

func TestOnlyIrreversibleActionsAreForever(t *testing.T) {
	forever := map[string]bool{}
	for _, a := range Actions {
		if a.Cost == Forever {
			forever[a.Key] = true
		}
	}
	want := map[string]bool{
		"deleted": true, "emptied": true, "left": true, "uninstalled": true, "undone": true,
	}
	for key := range want {
		if !forever[key] {
			t.Errorf("%q cannot be undone and has to be Forever", key)
		}
	}
	for key := range forever {
		if !want[key] {
			t.Errorf("%q is marked Forever; if that is right, say so here too", key)
		}
	}
	if Trashed.Cost != OutOfSight {
		t.Error("trashing takes things out of sight without destroying them")
	}
}

func TestActionVocabularyIsComplete(t *testing.T) {
	seen := map[string]string{}
	for _, a := range Actions {
		if a.Past == "" || a.Verb == "" || a.Key == "" {
			t.Errorf("incomplete action: %+v", a)
		}
		if a.Past[0] < 'A' || a.Past[0] > 'Z' {
			t.Errorf("Past should open a sentence: %q", a.Past)
		}
		if strings.ToLower(a.Verb) != a.Verb {
			t.Errorf("Verb follows \"would\", so it stays lower case: %q", a.Verb)
		}
		if strings.ToLower(a.Key) != a.Key {
			t.Errorf("Key is a machine value, so it stays lower case: %q", a.Key)
		}
		if prev, dup := seen[a.Key]; dup {
			t.Errorf("duplicate action key %q (also %q)", a.Key, prev)
		}
		seen[a.Key] = a.Past
	}
}
