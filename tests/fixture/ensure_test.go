package fixture

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// recorder stands in for the CLI, answering with rows a test states and
// remembering what it was asked to run.
type recorder struct {
	rows []map[string]any
	ran  [][]string
	fail error
}

func (r *recorder) run(profile string, args ...string) (string, error) {
	if r.fail != nil {
		return "", r.fail
	}
	r.ran = append(r.ran, args)
	if !slices.Contains(args, "list") {
		return "", nil
	}
	var parts []string
	for _, row := range r.rows {
		var fields []string
		for k, v := range row {
			fields = append(fields, fmt.Sprintf("%q:%q", k, Str(v)))
		}
		slices.Sort(fields)
		parts = append(parts, "{"+strings.Join(fields, ",")+"}")
	}
	return `{"items":[` + strings.Join(parts, ",") + `],"count":0}`, nil
}

func vaults() Collection {
	return Collection{
		What: "vault", List: []string{"pass", "vaults", "list"}, Key: "name",
		IDKeys: []string{"id"}, Remove: []string{"pass", "vaults", "delete"},
		Pins: []Pin{{
			ID:     "Personal",
			Create: []string{"pass", "vaults", "create", "--name", "Personal"},
		}},
	}
}

func TestEnsureLeavesAMatchingRowAlone(t *testing.T) {
	r := &recorder{rows: []map[string]any{{"name": "Personal", "id": "abc"}}}
	row, err := Ensure(r.run, "primary", vaults(), vaults().Pins[0], r.rows)
	if err != nil {
		t.Fatal(err)
	}
	if Str(row["id"]) != "abc" {
		t.Errorf("row = %v", row)
	}
	for _, args := range r.ran {
		if slices.Contains(args, "create") || slices.Contains(args, "delete") {
			t.Errorf("a matching row was touched: %v", args)
		}
	}
}

func TestEnsureMakesAMissingRow(t *testing.T) {
	r := &recorder{}
	// The listing is empty until the create, then holds the new row.
	made := false
	run := func(profile string, args ...string) (string, error) {
		if slices.Contains(args, "create") {
			made = true
			r.rows = []map[string]any{{"name": "Personal", "id": "abc"}}
		}
		return r.run(profile, args...)
	}
	if _, err := Ensure(run, "primary", vaults(), vaults().Pins[0], r.rows); err != nil {
		t.Fatal(err)
	}
	if !made {
		t.Error("a missing row was not made")
	}
}

// A wrong row is worse than a missing one: it passes a presence check and fails
// an assertion somewhere far away. So it is removed and made again.
func TestEnsureReplacesARowThatDisagrees(t *testing.T) {
	c := vaults()
	c.Pins[0].Fields = map[string]string{"colour": "green"}
	r := &recorder{rows: []map[string]any{{"name": "Personal", "id": "abc", "colour": "red"}}}
	run := func(profile string, args ...string) (string, error) {
		if slices.Contains(args, "create") {
			r.rows = []map[string]any{{"name": "Personal", "id": "abc", "colour": "green"}}
		}
		return r.run(profile, args...)
	}
	if _, err := Ensure(run, "primary", c, c.Pins[0], r.rows); err != nil {
		t.Fatal(err)
	}
	var removed, created bool
	for _, args := range r.ran {
		removed = removed || slices.Contains(args, "delete")
		created = created || slices.Contains(args, "create")
	}
	if !removed || !created {
		t.Errorf("a mismatching row should be removed and made again; ran %v", r.ran)
	}
}

// A row that is there but is the wrong thing is reported rather than replaced,
// when the collection says it cannot be removed. The paid account's alias is
// that case: its address cannot be re-minted, so deleting it to make a better
// one is not a trade to make quietly.
func TestEnsureWillNotDeleteWhatItCannotRemake(t *testing.T) {
	c := Paid("owner@example.com")[0]
	r := &recorder{rows: []map[string]any{{"name": PaidAlias, "type": "login"}}}
	_, err := Ensure(r.run, "paid", c, c.Pins[0], r.rows)
	if err == nil {
		t.Fatal("a row of the wrong type was accepted")
	}
	for _, want := range []string{"paid", PaidAlias, "deleting it"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not mention %q: %v", want, err)
		}
	}
	for _, args := range r.ran {
		if slices.Contains(args, "delete") || slices.Contains(args, "create") {
			t.Errorf("the paid account's own data was touched: %v", args)
		}
	}
}

// A fixture a person mints once is found, never made. An alias address cannot be
// un-minted, and a listing that comes back short for any reason at all looks
// exactly like an account that has not got one - so the miss is reported with
// the command to run rather than answered by spending an address.
func TestEnsureNeverMintsWhatAPersonMintsOnce(t *testing.T) {
	c := Paid("owner@example.com")[0]
	r := &recorder{}
	_, err := Ensure(r.run, "paid", c, c.Pins[0], nil)
	if err == nil {
		t.Fatal("a missing alias was minted rather than reported")
	}
	for _, want := range []string{"paid", PaidAlias, "never makes one", PaidAliasPrefix} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the report does not mention %q: %v", want, err)
		}
	}
	if len(r.ran) != 0 {
		t.Errorf("the paid account was written to: %v", r.ran)
	}
}

func TestEnsureCarriesTheRunnersFailureUp(t *testing.T) {
	boom := errors.New("exit 2: not signed in")
	if _, err := Ensure((&recorder{fail: boom}).run, "primary", vaults(), vaults().Pins[0], nil); !errors.Is(err, boom) {
		t.Errorf("err = %v, want the runner's own failure", err)
	}
}

// Only what the suite made is swept, and a recurring event listed once per
// occurrence is removed once.
func TestSweepRemovesOnlyWhatTheSuiteMade(t *testing.T) {
	c := Collection{
		What: "event", List: []string{"calendar", "events", "list"}, Key: "title",
		IDKeys: []string{"calendar_id", "event_id"}, Remove: []string{"calendar", "events", "delete"},
	}
	r := &recorder{}
	removed := Sweep(r.run, "primary", c, []map[string]any{
		{"title": "Dentist", "calendar_id": "cal", "event_id": "one"},
		{"title": TestPrefix + "123-left-behind", "calendar_id": "cal", "event_id": "two"},
		{"title": TestPrefix + "123-series", "calendar_id": "cal", "event_id": "three"},
		{"title": TestPrefix + "123-series", "calendar_id": "cal", "event_id": "three"},
	})
	if !slices.Equal(removed, []string{TestPrefix + "123-left-behind", TestPrefix + "123-series"}) {
		t.Errorf("swept %v", removed)
	}
	if len(r.ran) != 2 {
		t.Errorf("a series listed twice should be removed once; ran %v", r.ran)
	}
	if PaidAlias != "" && strings.HasPrefix(PaidAlias, TestPrefix) {
		t.Errorf("the paid alias is named %q, which a sweep would delete", PaidAlias)
	}
}

// A collection with nothing to remove with is read-only, and a sweep over it
// would be a request that could only fail.
func TestSweepDoesNothingWithoutARemoveCommand(t *testing.T) {
	r := &recorder{}
	got := Sweep(r.run, "paid", Paid("owner@example.com")[0], []map[string]any{{"name": TestPrefix + "1"}})
	if len(got) != 0 || len(r.ran) != 0 {
		t.Errorf("swept %v, ran %v", got, r.ran)
	}
}

// An event is removed as a whole series, which its own two IDs name and its row's
// id - one occurrence - does not, and Drive is removed by path.
func TestTargetIsTheReferenceTheCLITakes(t *testing.T) {
	event := Collection{IDKeys: []string{"calendar_id", "event_id"}}
	if got := event.Target(map[string]any{"calendar_id": "cal", "event_id": "evt", "id": "cal/evt@2026-04-16"}, "Dentist"); got != "cal/evt" {
		t.Errorf("event target = %q", got)
	}
	drive := Collection{IDKeys: []string{"id"}, Parent: "/Documents"}
	if got := drive.Target(map[string]any{"id": "abc"}, "packing-list.txt"); got != "/Documents/packing-list.txt" {
		t.Errorf("drive target = %q", got)
	}
}

func TestPinIsFoundByTheNameItGoesBy(t *testing.T) {
	if _, ok := vaults().Pin("Personal"); !ok {
		t.Error("Personal is declared and was not found")
	}
	if _, ok := vaults().Pin("Nothing"); ok {
		t.Error("an undeclared pin was found")
	}
}

func TestFindMatchesOnTheCollectionsKey(t *testing.T) {
	rows := []map[string]any{{"name": "a"}, {"name": "b"}}
	if row, ok := Find(rows, "name", "b"); !ok || Str(row["name"]) != "b" {
		t.Errorf("Find = %v %v", row, ok)
	}
	if _, ok := Find(rows, "name", "c"); ok {
		t.Error("Find matched a row that is not there")
	}
}

// A whole number arrives from JSON as a float and has to read as itself, or
// every Fields comparison against a number fails.
func TestStrRendersAJSONValueForComparison(t *testing.T) {
	for _, tc := range []struct {
		in   any
		want string
	}{
		{nil, ""},
		{"x", "x"},
		{float64(1), "1"},
		{float64(0), "0"},
		{float64(1.5), "1.5"},
		{true, "true"},
		{false, "false"},
	} {
		if got := Str(tc.in); got != tc.want {
			t.Errorf("Str(%#v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAgreesOnEveryFieldNamed(t *testing.T) {
	row := map[string]any{"type": "alias", "status": float64(1)}
	if !agrees(row, map[string]string{"type": "alias", "status": "1"}) {
		t.Error("a matching row disagreed")
	}
	if agrees(row, map[string]string{"type": "login"}) {
		t.Error("a mismatching row agreed")
	}
	if !agrees(row, nil) {
		t.Error("a pin naming no fields is judged on its name alone")
	}
}

// A fixture is addressed by its name, so two rows carrying it address neither.
// Nothing else in the harness notices - Sweep only removes what carries the test
// prefix - so the extras are removed here or the run is told.
func TestEnsureLeavesOneRowAnsweringToAName(t *testing.T) {
	c := vaults()
	c.Pins[0].Fields = map[string]string{"colour": "green"}
	r := &recorder{rows: []map[string]any{
		{"name": "Personal", "id": "wrong", "colour": "red"},
		{"name": "Personal", "id": "right", "colour": "green"},
	}}
	row, err := Ensure(r.run, "primary", c, c.Pins[0], r.rows)
	if err != nil {
		t.Fatal(err)
	}
	// The one that agrees is the one kept, so nothing is made again either.
	if Str(row["id"]) != "right" {
		t.Errorf("kept %v, want the row that agrees", row)
	}
	var removed, created []string
	for _, args := range r.ran {
		if slices.Contains(args, "delete") {
			removed = append(removed, args[len(args)-1])
		}
		if slices.Contains(args, "create") {
			created = append(created, args[len(args)-1])
		}
	}
	if len(removed) != 1 || removed[0] != "wrong" {
		t.Errorf("removed %v, want the one duplicate", removed)
	}
	if len(created) != 0 {
		t.Errorf("a row that was already there was made again: %v", created)
	}
}

// A collection with nothing to remove a row with says so, for the same reason it
// refuses to replace one that disagrees.
func TestEnsureReportsADuplicateItCannotRemove(t *testing.T) {
	c := Paid("owner@example.com")[0]
	r := &recorder{rows: []map[string]any{
		{"name": PaidAlias, "type": "alias", "id": "a/1"},
		{"name": PaidAlias, "type": "alias", "id": "a/2"},
	}}
	_, err := Ensure(r.run, "paid", c, c.Pins[0], r.rows)
	if err == nil {
		t.Fatal("two rows under one name were accepted")
	}
	for _, want := range []string{"paid", PaidAlias, "addresses none of them"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the report does not mention %q: %v", want, err)
		}
	}
	if len(r.ran) != 0 {
		t.Errorf("the paid account was written to: %v", r.ran)
	}
}

func events() Collection {
	return Collection{
		What: "event", List: []string{"calendar", "events", "list"}, Key: "title",
		IDKeys: []string{"calendar_id", "event_id"}, Remove: []string{"calendar", "events", "delete"},
		EndKey: "end",
		Pins: []Pin{{
			ID:     "Standup",
			Create: []string{"calendar", "events", "create", "--title", "Standup"},
		}},
	}
}

func occurrence(event string, end time.Time) map[string]any {
	return map[string]any{"title": "Standup", "calendar_id": "cal", "event_id": event, "end": end.Format(time.RFC3339)}
}

func TestEnsureRemakesAPinThatIsOver(t *testing.T) {
	past := time.Now().AddDate(0, 0, -30)
	r := &recorder{rows: []map[string]any{occurrence("old", past), occurrence("old", past.AddDate(0, 0, 7))}}
	listed := r.rows
	r.rows = []map[string]any{occurrence("new", time.Now().AddDate(0, 0, 3))}
	row, err := Ensure(r.run, "primary", events(), events().Pins[0], listed)
	if err != nil {
		t.Fatal(err)
	}
	if Str(row["event_id"]) != "new" {
		t.Errorf("row = %v, want the series made again", row)
	}
	var deleted, created int
	for _, args := range r.ran {
		if slices.Contains(args, "delete") {
			deleted++
			if !slices.Contains(args, "cal/old") {
				t.Errorf("deleted %v, want the series that is over", args)
			}
		}
		if slices.Contains(args, "create") {
			created++
		}
	}
	if deleted != 1 || created != 1 {
		t.Errorf("deleted %d and created %d, want the old series deleted once and one made", deleted, created)
	}
}

func TestEnsureKeepsASeriesWithAnOccurrenceToCome(t *testing.T) {
	r := &recorder{rows: []map[string]any{
		occurrence("weekly", time.Now().AddDate(0, 0, -7)),
		occurrence("weekly", time.Now().AddDate(0, 0, 7)),
		occurrence("weekly", time.Now().AddDate(0, 0, 14)),
	}}
	row, err := Ensure(r.run, "primary", events(), events().Pins[0], r.rows)
	if err != nil {
		t.Fatal(err)
	}
	if Str(row["event_id"]) != "weekly" {
		t.Errorf("row = %v", row)
	}
	if len(r.ran) != 0 {
		t.Errorf("ran %v, want nothing: the occurrences of one series are one fixture", r.ran)
	}
}
