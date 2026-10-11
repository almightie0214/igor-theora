package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func syncDiffCall(id, from, path string) codex.Item {
	call := toolCall("diff", map[string]any{"from": from, "path": path})
	call.CallID = id
	return call
}

func syncDiffOutput(t *testing.T, req codex.Request, id string) string {
	for _, item := range req.Items {
		if item.Kind == "function_call_output" && item.CallID == id {
			return item.Output
		}
	}
	t.Errorf("missing diff tool result %s", id)
	return "missing result"
}

func TestSyncReviewPacketListsFilesWithoutDiff(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	head := f.task("t1").MergedCommit
	main := moveRemoteMain(f, "t1.txt")
	f.provider.set("sync-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "implemented\nexternal main change\n"}), toolCall("write_file", map[string]any{"path": "outside.txt", "content": "outside edit\n"}), toolCall("submit", map[string]any{"summary": "Resolve sync with outside edit", "tests_run": []string{}})), nil
	})
	f.provider.set("sync-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		text := req.Items[0].Text
		requireText(t, text, "# Main synchronization review", "Goal head: "+head, "main: "+main, "충돌 파일:\nt1.txt\n", "diff from="+head+" path=", "diff from="+main+" path=", "## Changes outside conflict files\noutside.txt\n")
		if strings.Contains(text, "@@") || strings.Contains(text, "+outside edit") || strings.Contains(text, "## Changes outside conflict files\nt1.txt") {
			t.Error("packet contains diff body or misclassifies conflict file")
		}
		if n == 0 {
			return response(syncDiffCall("outside", head, "outside.txt")), nil
		}
		requireText(t, syncDiffOutput(t, req, "outside"), "@@", "+outside edit")
		return passReview(), nil
	})
	enableRelease(f)
	landOnce(f)
	f.until(func() bool { return f.task("sync-1").Status == graph.Done })
	if f.provider.count("sync-1/reviewer") != 2 {
		t.Fatal("sync packet was not reviewed through the diff tool")
	}
}

// Read the full fixture diff without exceeding Local's bounded stdout capture.
// The Git invocation still uses the engine repository's local command lock.
func syncRawDiff(t *testing.T, f *fixture, revisions ...string) string {
	path := filepath.Join(t.TempDir(), "diff.txt")
	args := append([]string{"diff", "--no-renames", "--no-ext-diff", "--no-textconv", "--output=" + path}, revisions...)
	f.gitCmd(append(args, "--", "t1.txt")...)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

// Arrange a UTF-8 rune crossing the old inline packet's byte cutoff using the
// actual Git output, rather than relying on a platform-specific diff header.
func largeSyncMain(t *testing.T, f *fixture, head string) (string, string) {
	f.gitCmd("checkout", "-b", "external-large", "main")
	body := strings.Repeat("가", 200000) + "\n"
	cut := (512 << 10) - len(fmt.Sprintf("\n## Conflict file t1.txt: %s..%s\n", head, head))
	for {
		f.write("t1.txt", body)
		f.gitCmd("add", "t1.txt")
		raw := syncRawDiff(t, f, head)
		if len(raw) <= 512<<10 {
			t.Fatal("fixture diff did not exceed 512 KiB")
		}
		if !utf8.ValidString(raw[:cut]) && !utf8.ValidString(raw[:512<<10]) {
			break
		}
		body = "x" + body
		if strings.HasPrefix(body, "xxxx") {
			t.Fatal("could not place multibyte rune at both cutoffs")
		}
	}
	f.gitCmd("commit", "-qm", "external large main change")
	main := f.gitCmd("rev-parse", "HEAD")
	f.gitCmd("push", "fixture", "HEAD:main")
	f.gitCmd("checkout", "main")
	return body, main
}

func TestSyncReviewLargeConflictDiffStartsReview(t *testing.T) {
	// Sequential: The review consumes the preceding sync implementation and its multibyte diff cutoffs.
	// Run the large Git/JSON fixture before the parallel lifecycle tests.
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	head := f.task("t1").MergedCommit
	body, main := largeSyncMain(t, f, head)
	// Keep the capped tool result in the next request without compaction.
	f.e.deps.Roles.Reviewer.ContextTokens = 500000
	f.provider.set("sync-1/implementer", syncScript(t, f, body))
	f.provider.set("sync-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if !utf8.ValidString(req.Items[0].Text) || strings.Contains(req.Items[0].Text, "@@") {
			t.Error("review packet contains invalid UTF-8 or diff body")
		}
		if n == 0 {
			return response(syncDiffCall("large", head, "t1.txt"), syncDiffCall("selected", main, "t1.txt")), nil
		}
		out := syncDiffOutput(t, req, "large")
		if !utf8.ValidString(out) || len(out) > 512<<10 || !strings.Contains(out, "[truncated ") || !strings.Contains(out, "가") {
			t.Errorf("large diff result: bytes=%d, valid=%v, truncated=%v", len(out), utf8.ValidString(out), strings.Contains(out, "[truncated "))
		}
		if syncDiffOutput(t, req, "selected") != "" {
			t.Error("selected main side should have an empty diff")
		}
		return passReview(), nil
	})
	enableRelease(f)
	landOnce(f)
	f.until(func() bool { return f.task("sync-1").Status == graph.Done })
	rows := runsAt(f.runs("sync-1"), "review")
	if len(rows) != 1 || rows[0].Status != "succeeded" {
		t.Fatalf("large conflict review: %+v", rows)
	}
	// Check the actual candidate diff and the durable model_request events.
	raw := syncRawDiff(t, f, head, rows[0].CandidateCommit)
	cut := (512 << 10) - len(fmt.Sprintf("\n## Conflict file t1.txt: %s..%s\n", head, rows[0].CandidateCommit))
	if len(raw) <= 512<<10 || utf8.ValidString(raw[:cut]) || utf8.ValidString(raw[:512<<10]) {
		t.Fatal("actual candidate diff does not exercise multibyte cutoffs")
	}
	events, err := f.db.Events(f.ctx, rows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	var records []agent.EventRecord
	for _, event := range events {
		records = append(records, agent.EventRecord{Kind: event.Kind, Payload: event.Payload})
	}
	requests, err := agent.AssembleRequests(records)
	if err != nil || len(requests) != 2 || f.provider.count("sync-1/reviewer") != 2 {
		t.Fatalf("durable review model_request: count=%d err=%v", len(requests), err)
	}
}
