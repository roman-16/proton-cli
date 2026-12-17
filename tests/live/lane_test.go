package live

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/roman-16/proton-cli/internal/cli/kit"
	"github.com/roman-16/proton-cli/tests/argv"
)

// Proton meters requests per account and refuses bursts it considers too many,
// at limits it does not publish. Four tests at once is the overlap a full run
// has been measured at; raise it only after a run at the higher number passes
// without a 429.
const lanesAtOnce = 4

const (
	calendarLane        = "calendar"
	contactsAddressLane = "contacts for the secondary address"
	mailLabelsLane      = "mail labels"
	passVaultsLane      = "pass vaults"
)

var mergedLanes = map[string]string{
	"calendar_booking_pages": calendarLane,
	"calendar_busy_times":    calendarLane,
	"calendar_events":        calendarLane,
	"calendar_holidays":      calendarLane,
	"calendar_invitations":   calendarLane,
	"calendar_links":         calendarLane,
	"calendar_reminders":     calendarLane,
	"calendar_settings":      calendarLane,
	"contacts_emails":        contactsAddressLane,
	"contacts_keys":          contactsAddressLane,
	"mail_labels":            mailLabelsLane,
	"pass_access_tokens":     passVaultsLane,
	"pass_sharing":           passVaultsLane,
	"pass_trash":             passVaultsLane,
	"pass_vaults":            passVaultsLane,
}

type sharedWrite struct {
	command []string
	lane    string
	shares  string
}

var sharedWrites = []sharedWrite{
	{[]string{"calendar", "events", "create"}, calendarLane, "the Default calendar"},
	{[]string{"calendar", "events", "delete"}, calendarLane, "the Default calendar"},
	{[]string{"calendar", "events", "import"}, calendarLane, "the Default calendar"},
	{[]string{"calendar", "events", "respond"}, calendarLane, "the Default calendar"},
	{[]string{"calendar", "events", "update"}, calendarLane, "the Default calendar"},
	{[]string{"contacts", "keys", "trust"}, contactsAddressLane, "the key a send to an address is held to"},
	{[]string{"mail", "settings", "folders", "create"}, mailLabelsLane, "the order of the labels and folders"},
	{[]string{"mail", "settings", "labels", "create"}, mailLabelsLane, "the order of the labels and folders"},
	{[]string{"pass", "vaults", "create"}, passVaultsLane, "the one vault a free account has to spare"},
}

var accountWide = [][]string{
	{"account", "keys", "create"},
	{"account", "keys", "delete"},
	{"account", "keys", "import"},
	{"account", "keys", "reactivate"},
	{"account", "keys", "update"},
	{"account", "settings", "password", "set"},
	{"account", "settings", "recovery-phrase", "disable"},
	{"account", "settings", "recovery-phrase", "set"},
	{"account", "settings", "second-password", "disable"},
	{"account", "settings", "second-password", "enable"},
	{"account", "settings", "second-password", "set"},
	{"account", "settings", "two-factor", "disable"},
	{"account", "settings", "two-factor", "enable"},
	{"drive", "trash", "empty"},
	{"index", "create"},
	{"index", "update"},
	{"index", "watch"},
	{"mail", "messages", "empty"},
	{"mail", "settings", "categories", "disable"},
	{"mail", "settings", "categories", "enable"},
	{"mail", "settings", "categories", "update"},
	{"mail", "settings", "set"},
	{"pass", "settings", "extra-password", "disable"},
	{"pass", "settings", "extra-password", "enable"},
}

var wholeAccountReads = [][]string{
	{"account", "export"},
}

type placement struct {
	lane  string
	alone bool
}

var (
	placedMu sync.Mutex
	placed   = map[string]placement{}
	timedMu  sync.Mutex
	timed    = map[string]time.Duration{}
	stopped  atomic.Bool
)

func lane(t *testing.T) {
	t.Helper()
	_, file, _, _ := runtime.Caller(1)
	collection := strings.TrimSuffix(filepath.Base(file), "_test.go")
	if merged, ok := mergedLanes[collection]; ok {
		collection = merged
	}
	join(t, collection)
}

func inLane(t *testing.T, name string) {
	t.Helper()
	join(t, name)
}

func alone(t *testing.T) {
	t.Helper()
	place(t, placement{alone: true})
	if stopped.Load() {
		t.Skip("not started: Proton pushed back on this run")
	}
	started := time.Now()
	t.Cleanup(func() { clock(t, started) })
}

func join(t *testing.T, name string) {
	t.Helper()
	place(t, placement{lane: name})
	t.Parallel()
	if !lanes.enter(name) {
		t.Skip("not started: Proton pushed back on this run")
	}
	fmt.Printf("lane: %s %s\n", t.Name(), name)
	started := time.Now()
	t.Cleanup(func() {
		lanes.leave(name)
		clock(t, started)
	})
}

func place(t *testing.T, p placement) {
	placedMu.Lock()
	defer placedMu.Unlock()
	placed[t.Name()] = p
}

func placementOf(t *testing.T) (placement, bool) {
	top, _, _ := strings.Cut(t.Name(), "/")
	placedMu.Lock()
	defer placedMu.Unlock()
	p, ok := placed[top]
	return p, ok
}

func clock(t *testing.T, started time.Time) {
	timedMu.Lock()
	defer timedMu.Unlock()
	timed[t.Name()] = time.Since(started)
}

func stopStarting() {
	lanes.mu.Lock()
	stopped.Store(true)
	lanes.mu.Unlock()
	lanes.free.Broadcast()
}

func requireLane(t *testing.T, args []string) {
	t.Helper()
	if slices.Contains(args, "--dry-run") {
		return
	}
	p, ok := placementOf(t)
	if !ok || p.alone {
		return
	}
	for _, command := range accountWide {
		if argv.Has(args, command...) {
			t.Fatalf("%s %s changes the whole account, so the test that runs it starts with alone(t)",
				kit.Program, strings.Join(command, " "))
		}
	}
	for _, command := range wholeAccountReads {
		if argv.Has(args, command...) {
			t.Fatalf("%s %s reads the whole account, so the test that runs it starts with alone(t)",
				kit.Program, strings.Join(command, " "))
		}
	}
	for _, w := range sharedWrites {
		if argv.Has(args, w.command...) && p.lane != w.lane {
			t.Fatalf("%s %s changes %s, so the test that runs it is in the %s lane, not the %s one",
				kit.Program, strings.Join(w.command, " "), w.shares, w.lane, p.lane)
		}
	}
}

type scheduler struct {
	mu      sync.Mutex
	free    *sync.Cond
	running int
	busy    map[string]bool
	waiting map[string]int
}

var lanes = func() *scheduler {
	s := &scheduler{busy: map[string]bool{}, waiting: map[string]int{}}
	s.free = sync.NewCond(&s.mu)
	return s
}()

func (s *scheduler) enter(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waiting[name]++
	defer func() { s.waiting[name]-- }()
	for !stopped.Load() && !s.turnOf(name) {
		s.free.Wait()
	}
	if stopped.Load() {
		return false
	}
	s.busy[name] = true
	s.running++
	s.free.Broadcast()
	return true
}

func (s *scheduler) turnOf(name string) bool {
	if s.busy[name] || s.running >= lanesAtOnce {
		return false
	}
	mine := s.waiting[name]
	for other, n := range s.waiting {
		if other == name || n == 0 || s.busy[other] {
			continue
		}
		if n > mine || (n == mine && other < name) {
			return false
		}
	}
	return true
}

func (s *scheduler) leave(name string) {
	s.mu.Lock()
	s.busy[name] = false
	s.running--
	s.mu.Unlock()
	s.free.Broadcast()
}

func atOnce(jobs []func()) {
	slots := make(chan struct{}, lanesAtOnce)
	var wg sync.WaitGroup
	for _, job := range jobs {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			job()
		}()
	}
	wg.Wait()
}

func slowest(n int) string {
	timedMu.Lock()
	defer timedMu.Unlock()
	names := make([]string, 0, len(timed))
	for name := range timed {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool { return timed[names[i]] > timed[names[j]] })
	if len(names) > n {
		names = names[:n]
	}
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+" "+roughly(timed[name]))
	}
	return strings.Join(parts, " · ")
}

func roughly(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}
