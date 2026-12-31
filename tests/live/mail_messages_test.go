package live

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/roman-16/proton-cli/tests/account"
	"github.com/roman-16/proton-cli/tests/fixture"
)

func TestMailMessagesList(t *testing.T) {
	lane(t)
	stdout := runOK(t, "mail", "messages", "list")
	assertContains(t, stdout, "ID")
	assertContains(t, stdout, "FROM")
	assertContains(t, stdout, "SUBJECT")
}

func TestMailMessagesListSent(t *testing.T) {
	lane(t)
	runOK(t, "mail", "messages", "list", "--folder", "sent")
}

func TestMailMessagesListJSONFieldNames(t *testing.T) {
	lane(t)
	data := runJSON(t, "mail", "messages", "list", "--limit", "1")
	msgs, ok := data["messages"].([]interface{})
	if !ok {
		t.Fatal("expected messages array")
	}
	if len(msgs) > 0 {
		m := msgs[0].(map[string]interface{})
		for _, field := range []string{"id", "subject", "from_address", "num_attachments", "time"} {
			if _, has := m[field]; !has {
				t.Errorf("expected json field %q (snake_case), got keys: %v", field, keysOf(m))
			}
		}
	}
}

func TestMailMessagesListPageSize(t *testing.T) {
	lane(t)
	data := runJSON(t, "mail", "messages", "list", "--limit", "3")
	msgs := data["messages"].([]interface{})
	if len(msgs) > 3 {
		t.Errorf("expected at most 3 messages, got %d", len(msgs))
	}
}

func TestMailMessagesListUnreadFlag(t *testing.T) {
	lane(t)
	runOK(t, "mail", "messages", "list", "--unread")
}

func TestMailMessagesListWholeCollection(t *testing.T) {
	lane(t)
	data := runJSON(t, "mail", "messages", "list", "--folder", "all", "--limit", "0")
	msgs := data["messages"].([]interface{})
	if total, ok := data["total"].(float64); !ok || int(total) != len(msgs) {
		t.Errorf("total = %v with %d messages shown; the whole collection was asked for",
			data["total"], len(msgs))
	}
	for _, key := range []string{"page", "page_size", "has_more"} {
		if _, has := data[key]; has {
			t.Errorf("an unpaged listing reports %q", key)
		}
	}
	assertEachOnce(t, msgs)
}

func assertEachOnce(t *testing.T, rows []interface{}) {
	t.Helper()
	seen := map[string]bool{}
	for _, id := range rowIDs(rows) {
		if seen[id] {
			t.Errorf("%s is listed twice", id)
		}
		seen[id] = true
	}
}

func TestMailMessagesListWholeCollectionBySize(t *testing.T) {
	lane(t)
	data := runJSON(t, "mail", "messages", "list", "--folder", "all", "--limit", "0", "--sort", "size")
	msgs := data["messages"].([]interface{})
	if total, ok := data["total"].(float64); !ok || int(total) != len(msgs) {
		t.Errorf("total = %v with %d messages shown", data["total"], len(msgs))
	}
	assertEachOnce(t, msgs)
}

func TestMailMessagesListWiderThanAPage(t *testing.T) {
	lane(t)
	const want = 160
	data := runJSON(t, "mail", "messages", "list", "--folder", "all", "--limit", "160")
	msgs := data["messages"].([]interface{})
	total, ok := data["total"].(float64)
	if !ok {
		t.Fatalf("no total in the answer: %v", keysOf(data))
	}
	if expected := min(want, int(total)); len(msgs) != expected {
		t.Errorf("got %d messages of %d in the folder, want %d", len(msgs), int(total), expected)
	}
	if int(total) <= 150 {
		t.Logf("the folder holds %d messages, so no page boundary was crossed", int(total))
	}
}

func TestMailMessagesListFooterSinglePage(t *testing.T) {
	lane(t)
	const stillArriving = 32
	data := runJSON(t, "mail", "messages", "list", "--limit", "1")
	total, ok := data["total"].(float64)
	if !ok {
		t.Fatalf("no total in the answer: %v", keysOf(data))
	}
	_, stderr := runOKStderr(t, "mail", "messages", "list", "--limit", strconv.Itoa(int(total)+stillArriving))
	last := footerOf(stderr)
	if !strings.HasSuffix(last, "messages.") && !strings.HasSuffix(last, "message.") {
		t.Errorf("expected a plain count footer, got: %q", last)
	}
	if strings.Contains(last, "--page") || strings.Contains(last, " of ") {
		t.Errorf("a single page should not offer another: %q", last)
	}
}

func TestMailMessagesListFooterMidPagination(t *testing.T) {
	lane(t)
	_, stderr := runOKStderr(t, "mail", "messages", "list", "--limit", "1")
	last := footerOf(stderr)
	if !strings.Contains(last, "--page 1") && !strings.Contains(last, "single page") && !strings.Contains(last, "last page") {
		t.Errorf("expected pagination footer, got: %q", last)
	}
}

func TestMailMessagesListJSONPaginationFields(t *testing.T) {
	lane(t)
	data := runJSON(t, "mail", "messages", "list", "--limit", "1")
	for _, key := range []string{"total", "page", "page_size", "has_more", "messages"} {
		if _, ok := data[key]; !ok {
			t.Errorf("expected JSON field %q, got keys: %v", key, keysOf(data))
		}
	}
}

func TestMailMessagesListFilteredFooterPages(t *testing.T) {
	lane(t)
	_, stderr := runOKStderr(t, "mail", "messages", "list",
		"--folder", "all", "--keyword", "proton", "--limit", "5")
	last := footerOf(stderr)
	if strings.Contains(last, "page 0") {
		t.Errorf("a footer should never name the page it is on: %q", last)
	}
	if !strings.HasSuffix(last, "messages.") && !strings.Contains(last, "Next page:") {
		t.Errorf("expected a listing footer, got: %q", last)
	}
}

func TestMailMessagesListEmptyFilterFooter(t *testing.T) {
	lane(t)
	_, stderr := runOKStderr(t, "mail", "messages", "list", "--folder", "all",
		"--keyword", "xyz-no-match-"+testID())
	if !strings.Contains(stderr, "No messages match.") {
		t.Errorf("expected 'No messages match.' on an empty search, got: %q", stderr)
	}
}

func TestMailMessagesListKeyword(t *testing.T) {
	lane(t)
	runOK(t, "mail", "messages", "list", "--folder", "all", "--keyword", "proton")
}

func TestMailMessagesListFrom(t *testing.T) {
	lane(t)
	runOK(t, "mail", "messages", "list", "--folder", "all", "--from", selfEmail())
}

func TestMailMessagesListDateRange(t *testing.T) {
	lane(t)
	runOK(t, "mail", "messages", "list", "--folder", "all", "--after", "2020-01-01", "--before", "2099-12-31")
}

func TestMailMessagesListEmptyFilter(t *testing.T) {
	lane(t)
	_, _, code := run(t, "mail", "messages", "list", "--folder", "all", "--keyword", "xyz-nothing-xxxyyy-"+testID())
	if code != 0 {
		t.Fatalf("search with no results should exit 0, got %d", code)
	}
}

func TestMailListFromZeroResultsHint(t *testing.T) {
	lane(t)
	needle := "no-such-sender-" + testID()
	_, stderr := runOKStderr(t, "mail", "messages", "list", "--folder", "all", "--from", needle)
	if !strings.Contains(stderr, "--from matches the address only") {
		t.Errorf("expected the --from hint, got: %s", stderr)
	}
	if !strings.Contains(stderr, "--keyword "+needle) {
		t.Errorf("expected stderr to contain '--keyword %s', got: %s", needle, stderr)
	}
}

func TestMailListToZeroResultsHint(t *testing.T) {
	lane(t)
	needle := "no-such-rcpt-" + testID()
	_, stderr := runOKStderr(t, "mail", "messages", "list", "--folder", "all", "--to", needle)
	if !strings.Contains(stderr, "--to matches the address only") {
		t.Errorf("expected the --to hint, got: %s", stderr)
	}
	if !strings.Contains(stderr, "--keyword "+needle) {
		t.Errorf("expected stderr to contain '--keyword %s', got: %s", needle, stderr)
	}
}

func TestMailListFromKeywordSuppressesHint(t *testing.T) {
	lane(t)
	needle := "impossible-" + testID()
	_, stderr := runOKStderr(t, "mail", "messages", "list", "--folder", "all",
		"--from", needle, "--keyword", "alsoimpossible-"+testID())
	if strings.Contains(stderr, "matches the address only") {
		t.Errorf("hint should be suppressed when --keyword is set; got: %s", stderr)
	}
}

func TestMailListFromHitsNoHint(t *testing.T) {
	lane(t)
	plainMail(t)
	var stderr string
	for attempt := 0; attempt < 8; attempt++ {
		_, s := runOKStderr(t, "mail", "messages", "list", "--folder", "all",
			"--from", selfEmail(), "--limit", "5")
		stderr = s
		if !strings.Contains(s, "matches the address only") {
			return
		}
		time.Sleep(2 * time.Second)
	}
	t.Errorf("hint fired on a successful --from query; stderr: %s", stderr)
}

func TestMailListFromQuietSuppressesHint(t *testing.T) {
	lane(t)
	_, stderr := runOKStderr(t, "--quiet", "mail", "messages", "list", "--folder", "all",
		"--from", "no-such-sender-"+testID())
	if strings.Contains(stderr, "matches the address only") {
		t.Errorf("--quiet should suppress the hint; got: %s", stderr)
	}
}

func TestMailMessagesSendAndReadText(t *testing.T) {
	lane(t)
	msgID, _, subject := plainMail(t)

	stdout := runOK(t, "mail", "messages", "get", "--", msgID)
	assertContains(t, stdout, subject)
	assertContains(t, stdout, selfEmail())
	assertField(t, stdout, "Subject:", subject)
	assertField(t, stdout, "Signature:", "verified")
}

func TestMailMessagesReadByRef(t *testing.T) {
	lane(t)
	_, _, subject := plainMail(t)

	// Proton's search index is populated asynchronously, so the message may
	// show up in list a few seconds before it shows up in the keyword-search
	// endpoint that REF resolution uses.
	var stdout, lastStderr string
	var lastCode int
	for attempt := 0; attempt < 8; attempt++ {
		out, stderr, code := run(t, "mail", "messages", "get", subject)
		if code == 0 {
			stdout = out
			break
		}
		lastStderr = stderr
		lastCode = code
		time.Sleep(3 * time.Second)
	}
	if stdout == "" {
		t.Fatalf("REF resolution did not index within timeout (exit %d): %s", lastCode, lastStderr)
	}
	assertContains(t, stdout, subject)
}

func TestMailMessagesReadNotFound(t *testing.T) {
	lane(t)
	_, _, code := run(t, "mail", "messages", "get", "no-such-msg-"+testID())
	if code != 3 {
		t.Errorf("expected exit 3 (not-found), got %d", code)
	}
}

func TestMailMessagesMarkReadUnread(t *testing.T) {
	lane(t)
	msgID := mutableMail(t)

	runOK(t, "mail", "messages", "mark", "unread", "--", msgID)
	found := false
	for _, m := range listAll(t, "mail", "messages", "list", "--unread") {
		if m.(map[string]interface{})["id"].(string) == msgID {
			found = true
			break
		}
	}
	if !found {
		t.Error("message should be in --unread list after mark unread")
	}

	runOK(t, "mail", "messages", "mark", "read", "--", msgID)
	for _, m := range listAll(t, "mail", "messages", "list", "--unread") {
		if m.(map[string]interface{})["id"].(string) == msgID {
			t.Error("message should NOT be in --unread list after mark read")
		}
	}
}

func TestMailMessagesMarkLegitimate(t *testing.T) {
	lane(t)
	msgID := mutableMail(t)

	runOK(t, "mail", "messages", "mark", "legitimate", "--", msgID)

	msg := runJSON(t, "mail", "messages", "get", "--output", "json", "--", msgID)
	if legitimate, _ := msg["marked_legitimate"].(bool); !legitimate {
		t.Errorf("marked_legitimate = %v, want true after mark legitimate", msg["marked_legitimate"])
	}
}

func TestMailMessagesListStarredFilter(t *testing.T) {
	lane(t)
	msgID := mutableMail(t)
	runOK(t, "mail", "messages", "star", "--", msgID)
	cleanupRun(t, "Unstar: proton mail messages unstar "+msgID,
		"mail", "messages", "unstar", "--", msgID)

	data := runJSON(t, "mail", "messages", "list", "--starred", "--folder", "all", "--limit", "50")
	msgs, _ := data["messages"].([]interface{})
	found := false
	for _, row := range msgs {
		m := row.(map[string]interface{})
		if m["id"] == msgID {
			found = true
		}
		if !starred(m) {
			t.Errorf("--starred answered with %v, which carries no star", m["id"])
		}
	}
	if !found {
		t.Error("--starred did not answer with the message that was just starred")
	}
}

func starred(m map[string]interface{}) bool {
	labels, _ := m["labels"].([]interface{})
	for _, label := range labels {
		if label == "10" {
			return true
		}
	}
	return false
}

func TestMailMessagesListACustomFolderByName(t *testing.T) {
	lane(t)
	name, _ := pinned(t, account.Primary, "folder", "Projects")["name"].(string)
	if name == "" {
		t.Fatal("the folder fixture has no name")
	}
	msgID := mutableMail(t)
	runOK(t, "mail", "messages", "move", "--into", name, "--", msgID)
	cleanupRun(t, "Put the message back: proton mail messages move --into inbox "+msgID,
		"mail", "messages", "move", "--into", "inbox", "--", msgID)

	data := runJSON(t, "mail", "messages", "list", "--folder", name, "--limit", "50")
	msgs, _ := data["messages"].([]interface{})
	for _, row := range msgs {
		if row.(map[string]interface{})["id"] == msgID {
			return
		}
	}
	t.Errorf("--folder %q did not answer with the message moved into it", name)
}

func TestMailMessagesStarUnstar(t *testing.T) {
	lane(t)
	msgID := mutableMail(t)

	runOK(t, "mail", "messages", "star", "--", msgID)
	data := runJSON(t, "mail", "messages", "list", "--folder", "starred", "--limit", "50")
	msgs := data["messages"].([]interface{})
	found := false
	for _, m := range msgs {
		if m.(map[string]interface{})["id"].(string) == msgID {
			found = true
			break
		}
	}
	if !found {
		t.Error("message should appear in starred folder after star")
	}

	runOK(t, "mail", "messages", "unstar", "--", msgID)
}

func TestMailMessagesStarNamesWhatWasRefused(t *testing.T) {
	lane(t)
	msgID := mutableMail(t)
	nothing := strings.TrimSpace(runOK(t, "mail", "drafts", "create",
		"--to", selfEmail(), "--subject", testID()+"-gone", "--body", "deleted before it is starred"))
	runOK(t, "mail", "drafts", "delete", "--", nothing)

	stdout, stderr, code := run(t, "--output", "json", "mail", "messages", "star", "--", msgID, nothing)
	cleanupRun(t, "Unstar: proton mail messages unstar "+msgID, "mail", "messages", "unstar", "--", msgID)
	if code != 0 {
		t.Fatalf("star exited %d:\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}

	result := parseJSONObject(t, stdout)
	ids, _ := result["ids"].([]interface{})
	if result["count"] != float64(1) || len(ids) != 1 || ids[0] != msgID {
		t.Errorf("result = %v, want the one real message alone", result)
	}
	assertContains(t, stderr, "Refused "+nothing)
}

func TestMailMessagesMoveDest(t *testing.T) {
	lane(t)
	msgID := mutableMail(t)

	runOK(t, "mail", "messages", "move", "--into", "archive", "--", msgID)
	data := runJSON(t, "mail", "messages", "list", "--folder", "archive", "--limit", "50")
	msgs := data["messages"].([]interface{})
	found := false
	for _, m := range msgs {
		if m.(map[string]interface{})["id"].(string) == msgID {
			found = true
			break
		}
	}
	if !found {
		t.Error("message should appear in archive after --dest archive")
	}

	runOK(t, "mail", "messages", "move", "--into", "inbox", "--", msgID)
}

func TestMailMessagesMoveIntoPrimary(t *testing.T) {
	lane(t)
	requireCategories(t)
	msgID := mutableMail(t)

	runOK(t, "mail", "messages", "move", "--into", "primary", "--", msgID)
	found := false
	for _, m := range runJSON(t, "mail", "messages", "list", "--folder", "primary", "--limit", "50")["messages"].([]interface{}) {
		if m.(map[string]interface{})["id"].(string) == msgID {
			found = true
			break
		}
	}
	if !found {
		t.Error("message should appear under primary after moving it there")
	}

	runOK(t, "mail", "messages", "move", "--into", "inbox", "--", msgID)
}

func TestMailMessagesTrash(t *testing.T) {
	lane(t)
	msgID := mutableMail(t)

	runOK(t, "mail", "messages", "trash", "--", msgID)
	data := runJSON(t, "mail", "messages", "list", "--limit", "50")
	msgs := data["messages"].([]interface{})
	for _, m := range msgs {
		if m.(map[string]interface{})["id"].(string) == msgID {
			t.Error("trashed message should not appear in inbox")
		}
	}
	runOK(t, "mail", "messages", "move", "--into", "inbox", "--", msgID)
}

func TestMailBatchTrashDryRunUnread(t *testing.T) {
	lane(t)
	_, stderr := runOKStderr(t, "--dry-run", "mail", "messages", "trash", "--unread", "--limit", "5")
	assertContains(t, stderr, "Dry run")
}

func TestMailBatchTrashDryRunOlderThan(t *testing.T) {
	lane(t)
	_, stderr := runOKStderr(t, "--dry-run", "mail", "messages", "trash", "--older-than", "365d", "--from", "noreply", "--limit", "5")
	assertContains(t, stderr, "Dry run")
}

func TestMailMessagesTrashLimitZeroWalks(t *testing.T) {
	lane(t)
	capped := runJSON(t, "--dry-run", "mail", "messages", "trash",
		"--folder", "all", "--limit", "2", "--output", "json")
	uncapped := runJSON(t, "--dry-run", "mail", "messages", "trash",
		"--folder", "all", "--limit", "0", "--output", "json")

	few, all := countOf(t, capped), countOf(t, uncapped)
	if few > 2 {
		t.Errorf("--limit 2 selected %d messages", few)
	}
	if all < few {
		t.Errorf("--limit 0 selected %d messages, fewer than the %d a cap of 2 found", all, few)
	}
	if all <= 2 {
		t.Logf("the account holds %d messages, so no cap was reached", all)
	}
}

func TestMailMessagesAgeFiltersCutAtTheMomentTheyName(t *testing.T) {
	lane(t)
	subject := testID() + "-age"
	id := strings.TrimSpace(runOK(t, "mail", "drafts", "create",
		"--to", selfEmail(), "--subject", subject, "--body", "age filters"))
	cleanupRun(t, "Delete draft: proton mail messages delete "+id,
		"mail", "messages", "delete", "--", id)

	listed := func(age string) int {
		data := runJSON(t, "mail", "messages", "list", "--folder", "drafts", "--subject", subject, age, "1h")
		return countOf(t, data)
	}
	if !waitFor(30*time.Second, 2*time.Second, func() bool { return listed("--newer-than") == 1 }) {
		t.Fatal("--newer-than 1h did not find a draft made a moment ago")
	}
	if n := listed("--older-than"); n != 0 {
		t.Errorf("--older-than 1h found %d drafts made a moment ago", n)
	}
}

func TestMailMessagesUnscheduleRefusesAMessageThatIsNotScheduled(t *testing.T) {
	lane(t)
	msgID, _, _ := plainMail(t)
	_, stderr, code := run(t, "--dry-run", "mail", "messages", "unschedule", "--", msgID)
	if code != 3 {
		t.Errorf("expected exit 3 for a message that is not scheduled, got %d\nstderr: %s",
			code, truncateOutput(stderr))
	}
	assertContains(t, stderr, "No scheduled message matching")
}

func countOf(t *testing.T, data map[string]interface{}) int {
	t.Helper()
	count, ok := data["count"].(float64)
	if !ok {
		t.Fatalf("no count in the answer: %v", keysOf(data))
	}
	return int(count)
}

func TestMailMessagesReadConvIDRedirects(t *testing.T) {
	lane(t)
	_, convID, _ := plainMail(t)

	_, stderr, code := run(t, "mail", "messages", "get", "--", convID)
	if code != 3 {
		t.Errorf("expected exit 3, got %d (stderr: %s)", code, stderr)
	}
	assertContains(t, stderr, "is a conversation, not a message")
	assertContains(t, stderr, "proton mail conversations get")
	assertContains(t, stderr, convID)
}

func TestMailMessagesReadStripQuotesPlaintext(t *testing.T) {
	lane(t)
	msgID, _ := quotedMail(t)

	default1 := runOK(t, "mail", "messages", "get", msgID)
	if !strings.Contains(default1, "ancient quoted text") {
		t.Errorf("default mode should preserve the quote; stdout:\n%s", truncateOutput(default1))
	}

	stripped := runOK(t, "mail", "messages", "get", "--strip-quotes", msgID)
	if strings.Contains(stripped, "ancient quoted text") {
		t.Errorf("--strip-quotes should remove the quote; stdout:\n%s", truncateOutput(stripped))
	}
	if !strings.Contains(stripped, "My new note") {
		t.Errorf("--strip-quotes should preserve new content; stdout:\n%s", truncateOutput(stripped))
	}
}

func TestMailMessagesReadStripQuotesNoFalsePositive(t *testing.T) {
	lane(t)
	msgID, _, _ := plainMail(t)

	default1 := runOK(t, "mail", "messages", "get", msgID)
	stripped := runOK(t, "mail", "messages", "get", "--strip-quotes", msgID)
	if default1 != stripped {
		t.Errorf("--strip-quotes should be a no-op on bodies without quote markers")
	}
}

func TestMailMessagesReadBodyOnly(t *testing.T) {
	lane(t)
	msgID, _, subject := plainMail(t)
	stdout := runOK(t, "mail", "messages", "get", "--body-only", msgID)
	for _, marker := range []string{"Subject:", "From:", "To:", "ID:", "---", "Attachments ("} {
		if strings.Contains(stdout, marker) {
			t.Errorf("--body-only output should not contain %q; got:\n%s", marker, truncateOutput(stdout))
		}
	}
	if !strings.Contains(stdout, subject) {
		t.Errorf("--body-only stripped the body too aggressively; subject %q missing", subject)
	}
}

func TestMailMessagesReadFormatHTMLNoHeader(t *testing.T) {
	lane(t)
	msgID, _, _ := plainMail(t)
	stdout := runOK(t, "mail", "messages", "get", "--render", "html", msgID)
	if strings.HasPrefix(strings.TrimSpace(stdout), "Subject:") {
		t.Errorf("--render html must not start with 'Subject:' header; got:\n%s", truncateOutput(stdout))
	}
	for _, marker := range []string{"\nSubject: ", "\nFrom:    ", "\nTo:      ", "\nID:      "} {
		if strings.Contains(stdout, marker) {
			t.Errorf("--render html output should not contain header marker %q", marker)
		}
	}
}

func TestMailMessagesReadFormatRawNoHeader(t *testing.T) {
	lane(t)
	msgID, _, _ := plainMail(t)
	stdout := runOK(t, "mail", "messages", "get", "--render", "raw", msgID)
	if strings.HasPrefix(strings.TrimSpace(stdout), "Subject:") {
		t.Errorf("--render raw must not start with 'Subject:' header; got:\n%s", truncateOutput(stdout))
	}
}

func TestMailMessagesReadDefaultStillHasHeader(t *testing.T) {
	lane(t)
	msgID, _, _ := plainMail(t)
	stdout := runOK(t, "mail", "messages", "get", msgID)
	assertContains(t, stdout, "Subject:")
	assertContains(t, stdout, "From:")
}

func TestMailMessagesReadShowsAttachments(t *testing.T) {
	lane(t)
	msgID, _, _, _ := attachedMail(t)
	stdout := runOK(t, "mail", "messages", "get", msgID)
	assertContains(t, stdout, "Attachments")
	assertContains(t, stdout, "NAME")
	assertContains(t, stdout, "SIZE")
}

func TestMailMessagesReadNoAttachmentsNoFooter(t *testing.T) {
	lane(t)
	msgID, _, _ := plainMail(t)
	stdout := runOK(t, "mail", "messages", "get", msgID)
	if strings.Contains(stdout, "---") {
		t.Errorf("unexpected '---' separator on no-attachments message:\n%s", truncateOutput(stdout))
	}
	if strings.Contains(stdout, "Attachments (") {
		t.Errorf("unexpected attachments footer on no-attachments message:\n%s", truncateOutput(stdout))
	}
}

func TestMailMessagesReadFormatHTMLNoFooter(t *testing.T) {
	lane(t)
	msgID, _, _, _ := attachedMail(t)
	stdout := runOK(t, "mail", "messages", "get", "--render", "html", msgID)
	if strings.Contains(stdout, "Attachments (") {
		t.Errorf("--render html must not append the footer:\n%s", truncateOutput(stdout))
	}
}

func TestMailMessagesReadFormatRawNoFooter(t *testing.T) {
	lane(t)
	msgID, _, _, _ := attachedMail(t)
	stdout := runOK(t, "mail", "messages", "get", "--render", "raw", msgID)
	if strings.Contains(stdout, "Attachments (") {
		t.Errorf("--render raw must not append the footer:\n%s", truncateOutput(stdout))
	}
}

func TestMailMessagesReadIncludeInlineTags(t *testing.T) {
	lane(t)
	msgID, _, _, _ := attachedMail(t)

	default1 := runOK(t, "mail", "messages", "get", msgID)
	if strings.Contains(default1, "DISPOSITION") {
		t.Errorf("default footer should not show the DISPOSITION column:\n%s", truncateOutput(default1))
	}

	incl := runOK(t, "mail", "messages", "get", "--include-inline", msgID)
	if !strings.Contains(incl, "DISPOSITION") || !strings.Contains(incl, "inline") {
		t.Errorf("--include-inline footer should show an inline attachment:\n%s", truncateOutput(incl))
	}
}

func TestMailMessagesReadReceipt(t *testing.T) {
	lane(t)
	subject := testID() + "-receipt"
	body := "read receipt requested for " + subject
	runOK(t, "mail", "messages", "send", "--to", secondaryEmail(),
		"--subject", subject, "--body", body, "--request-receipt")
	cleanupRun(t, "Delete the read receipt: proton mail messages delete --folder inbox --keyword "+
		subject+" --all --yes",
		"mail", "messages", "delete", "--folder", "inbox", "--keyword", subject, "--all")

	sentID := findMessage(t, "sent", subject)
	if sentID == "" {
		t.Fatal("the message that asked for a receipt never reached the sent folder")
	}
	cleanupRun(t, "Delete sent mail: proton mail messages delete "+sentID,
		"mail", "messages", "delete", "--", sentID)

	sent := runJSON(t, "mail", "messages", "get", "--output", "json", "--", sentID)
	if requested, _ := sent["receipt_requested"].(bool); !requested {
		t.Errorf("receipt_requested = %v on the message you sent, want true", sent["receipt_requested"])
	}
	if due, _ := sent["receipt_due"].(bool); due {
		t.Error("receipt_due is true on a message you sent, which has nobody to answer")
	}
	if _, _, code := run(t, "mail", "messages", "receipt", sentID); code != 3 {
		t.Errorf("answering your own message exited %d, want 3", code)
	}

	var recvID string
	waitFor(45*time.Second, 3*time.Second, func() bool {
		recvID = secondaryMailContaining(t, selfEmail(), body)
		return recvID != ""
	})
	if recvID == "" {
		t.Fatal("the second account did not receive the message that asked for a receipt")
	}
	cleanupRunSecondary(t, "Delete received mail (secondary): proton --profile secondary mail messages delete "+recvID,
		"mail", "messages", "delete", "--", recvID)

	read := runOKSecondary(t, "mail", "messages", "get", "--", recvID)
	assertField(t, read, "Receipt:", "requested")
	received := runJSONSecondary(t, "mail", "messages", "get", "--output", "json", "--", recvID)
	if due, _ := received["receipt_due"].(bool); !due {
		t.Errorf("receipt_due = %v on a message that asked, want true", received["receipt_due"])
	}

	runOKSecondary(t, "mail", "messages", "receipt", "--", recvID)

	answered := runJSONSecondary(t, "mail", "messages", "get", "--output", "json", "--", recvID)
	if sent, _ := answered["receipt_sent"].(bool); !sent {
		t.Errorf("receipt_sent = %v after sending one, want true", answered["receipt_sent"])
	}
	if _, _, code := runSecondary(t, "mail", "messages", "receipt", recvID); code != 3 {
		t.Errorf("a second receipt for the same message exited %d, want 3", code)
	}
}

func TestMailMessagesReceiptRefusesAMessageThatDidNotAsk(t *testing.T) {
	lane(t)
	msgID, _, _ := plainMail(t)
	_, stderr, code := run(t, "mail", "messages", "receipt", "--", msgID)
	if code != 3 {
		t.Errorf("exit %d, want 3 for a message that asked for no receipt: %s", code, stderr)
	}
	assertContains(t, stderr, "did not ask for a read receipt")
}

func TestMailMessagesEmptyClearsAFolder(t *testing.T) {
	alone(t)
	subject := testID() + "-empty"
	msgID := sendTestMail(t, subject)
	if !waitFor(60*time.Second, 3*time.Second, func() bool {
		return messageIDInFolder("inbox", subject) != ""
	}) {
		t.Fatalf("the message %q never arrived, so there was nothing to empty", subject)
	}
	inbox := messageIDInFolder("inbox", subject)
	runOK(t, "mail", "messages", "trash", "--", inbox)
	_ = msgID

	if !waitFor(30*time.Second, 2*time.Second, func() bool {
		return messageIDInFolder("trash", subject) != ""
	}) {
		t.Fatalf("the message %q never reached the trash", subject)
	}

	runOK(t, "mail", "messages", "empty", "--folder", "trash", "--yes")

	if !waitFor(60*time.Second, 3*time.Second, func() bool {
		return messageIDInFolder("trash", subject) == ""
	}) {
		t.Error("after emptying, the trash should not hold the message")
	}
}

func TestMailMessagesListHasAttachments(t *testing.T) {
	lane(t)
	attached, _, _, _ := attachedMail(t)
	plainMail(t)

	found := listAll(t, "mail", "messages", "list", "--folder", "all", "--has-attachments",
		"--subject", fixture.Attachments.Subject)
	if !slices.Contains(rowIDs(found), attached) {
		t.Errorf("--has-attachments did not find the message that has them (%s) among %v", attached, rowIDs(found))
	}
	none := listAll(t, "mail", "messages", "list", "--folder", "all", "--has-attachments",
		"--subject", fixture.Plain.Subject)
	if len(none) != 0 {
		t.Errorf("--has-attachments matched %v, which carry none", rowIDs(none))
	}
}

func TestMailMessagesListVia(t *testing.T) {
	lane(t)
	plain, _, _ := plainMail(t)
	found := listAll(t, "mail", "messages", "list", "--folder", "all", "--via", selfEmail(),
		"--subject", fixture.Plain.Subject)
	if !slices.Contains(rowIDs(found), plain) {
		t.Errorf("--via %s did not find the mail it sent itself (%s) among %v", selfEmail(), plain, rowIDs(found))
	}

	forwarder := paidForwarder(t)
	everything, _ := runJSONPaid(t, "mail", "messages", "list", "--folder", "all", "--limit", "1")["total"].(float64)
	onForwarder, _ := runJSONPaid(t, "mail", "messages", "list", "--folder", "all", "--via", forwarder,
		"--limit", "1")["total"].(float64)
	if onForwarder >= everything {
		t.Errorf("--via %s counted %v of the paid account's %v messages, want only the mail on that address",
			forwarder, onForwarder, everything)
	}

	_, stderr, code := run(t, "mail", "messages", "list", "--folder", "all", "--via", secondaryEmail())
	if code != 3 {
		t.Errorf("--via someone else's address exited %d, want 3: %s", code, truncateOutput(stderr))
	}
	for _, want := range []string{"No address of yours matching", "--to " + secondaryEmail()} {
		if !strings.Contains(stderr, want) {
			t.Errorf("the refusal does not say %q: %s", want, truncateOutput(stderr))
		}
	}
}

func TestMailMessagesListRead(t *testing.T) {
	lane(t)
	for _, row := range runJSONArray(t, "mail", "messages", "list", "--folder", "all", "--read", "--limit", "20") {
		m, _ := row.(map[string]interface{})
		if unread, _ := m["unread"].(float64); unread != 0 {
			t.Errorf("--read listed %v, which is unread", m["id"])
		}
	}
}

func rowIDs(rows []interface{}) []string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		m, _ := row.(map[string]interface{})
		id, _ := m["id"].(string)
		out = append(out, id)
	}
	return out
}

func countRows(t *testing.T, args ...string) map[string]map[string]interface{} {
	t.Helper()
	out := map[string]map[string]interface{}{}
	for _, row := range runJSONArray(t, args...) {
		m := row.(map[string]interface{})
		name, _ := m["name"].(string)
		out[name] = m
	}
	return out
}

func TestMailMessagesCount(t *testing.T) {
	lane(t)
	name, _ := pinned(t, account.Primary, "folder", "Projects")["name"].(string)
	rows := countRows(t, "mail", "messages", "count")
	for _, want := range []string{
		"inbox", "drafts", "scheduled", "snoozed", "sent", "starred",
		"archive", "spam", "trash", "all", name,
	} {
		if _, ok := rows[want]; !ok {
			t.Errorf("no row for %q among %v", want, keysOfRows(rows))
		}
	}
	for place, row := range rows {
		unread, _ := row["unread"].(float64)
		total, _ := row["total"].(float64)
		if unread < 0 || unread > total {
			t.Errorf("%s: %v unread of %v", place, unread, total)
		}
	}
}

func keysOfRows(rows map[string]map[string]interface{}) []string {
	out := make([]string, 0, len(rows))
	for k := range rows {
		out = append(out, k)
	}
	return out
}

func TestMailMessagesCountFollowsMailIntoAFolder(t *testing.T) {
	lane(t)
	name, _ := pinned(t, account.Primary, "folder", "Projects")["name"].(string)
	if name == "" {
		t.Fatal("the folder fixture has no name")
	}
	msgID := mutableMail(t)
	runOK(t, "mail", "messages", "move", "--into", name, "--", msgID)
	cleanupRun(t, "Put the message back: proton mail messages move --into inbox "+msgID,
		"mail", "messages", "move", "--into", "inbox", "--", msgID)

	row := countRows(t, "mail", "messages", "count", "--folder", name)[name]
	total, _ := row["total"].(float64)
	listed, _ := runJSON(t, "mail", "messages", "list", "--folder", name, "--limit", "1")["total"].(float64)
	if total < 1 || total != listed {
		t.Errorf("%s counts %v messages and lists %v, with one just moved in", name, total, listed)
	}
}

func TestMailMessagesListACategoryLeavesFiledMailOut(t *testing.T) {
	lane(t)
	requireCategories(t)
	msgID := mutableMail(t)
	runOK(t, "mail", "messages", "move", "--into", "social", "--", msgID)
	cleanupRun(t, "Put the message back: proton mail messages move --into primary "+msgID,
		"mail", "messages", "move", "--into", "primary", "--", msgID)
	cleanupRun(t, "Put the message back: proton mail messages move --into inbox "+msgID,
		"mail", "messages", "move", "--into", "inbox", "--", msgID)
	if !slices.Contains(rowIDs(listAll(t, "mail", "messages", "list", "--folder", "social")), msgID) {
		t.Fatal("the message moved into social is not under --folder social")
	}

	runOK(t, "mail", "messages", "move", "--into", "archive", "--", msgID)
	if slices.Contains(rowIDs(listAll(t, "mail", "messages", "list", "--folder", "social")), msgID) {
		t.Error("an archived message is still listed under --folder social")
	}
}

func TestMailMessagesListAllFollowsAlmostAllMail(t *testing.T) {
	alone(t)
	original, _ := runJSON(t, "mail", "settings", "get")["almost_all_mail"].(string)
	if original != "on" {
		cleanupRun(t, "Restore: proton mail settings set almost-all-mail "+original,
			"mail", "settings", "set", "almost-all-mail", original)
		runOK(t, "mail", "settings", "set", "almost-all-mail", "on")
	}
	row := countRows(t, "mail", "messages", "count", "--folder", "all")["all"]
	if row["id"] != "15" {
		t.Errorf("all is %v with almost-all-mail on, want Proton's almost-all-mail label", row["id"])
	}
	total, _ := row["total"].(float64)
	listed, _ := runJSON(t, "mail", "messages", "list", "--folder", "all", "--limit", "1")["total"].(float64)
	if total != listed {
		t.Errorf("all counts %v messages and lists %v", total, listed)
	}
}
