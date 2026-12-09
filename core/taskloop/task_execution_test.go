package taskloop_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func taskUnexpected(q codex.Request) (codex.Response, error) {
	return codex.Response{}, &testdir.HTTPError{Status: 400, Body: fmt.Sprintf("unexpected request to %s", q.Model)}
}

// Behavior 28: an implementer completes the file with the earlier correction after its context fills.
func TestTaskImplementerKeepsCorrection(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	const correction = "Use saffron for the cover."
	f.coord = turns(respond(
		call("spawn", "description", "Finish the cover"), call("wait"),
		call("answer", "piece", "p1", "text", correction), call("wait"),
		call("propose_done", "reason", "cover finished"),
	))
	f.impl = func(_ *http.Request, q codex.Request) (codex.Response, error) {
		last := testdir.LastItem(q)
		switch {
		case strings.Contains(last.Text, "작업 메모를 JSON"):
			memo := `{"plan":"finish the cover","remaining":[],"findings":[],"blockers":[],"discarded":[],"decisions":[],"title":"cover","decision":"","history":"","instructions":[]}`
			return respond(codex.Item{Kind: "message", Role: "assistant", Text: memo}), nil
		case testdir.ContainsText(q, "# 작업 메모"):
			if !testdir.ContainsText(q, correction) {
				return taskUnexpected(q)
			}
			return respond(call("edit", "path", "cover.txt", "old", "blue", "new", "saffron"), done()), nil
		case testdir.ContainsText(q, correction):
			res := respond(call("read", "path", "base.txt"))
			res.Usage.Input = 990
			return res, nil
		default:
			return respond(write("cover.txt", "First edition\nCover: blue"), call("ask", "question", "Which color should replace blue?")), nil
		}
	}
	f.finish()
	if got := f.file("cover.txt"); got != "First edition\nCover: saffron" {
		t.Fatalf("cover: %q", got)
	}
}

// Behavior 29: a replacement coordinator finishes the work in progress according to the original request.
func TestTaskCoordinatorHandoff(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.task.Outcome = "Publish the indigo edition."
	f.coord = func(_ *http.Request, q codex.Request) (codex.Response, error) {
		switch {
		case slices.ContainsFunc(q.Items, func(i codex.Item) bool { return i.Kind == "function_call" && i.Name == "wait" }):
			return codex.Response{}, &testdir.HTTPError{Status: 400, Body: `{"error":{"code":"context_length_exceeded","message":"context window full"}}`}
		case testdir.ContainsText(q, "Which edition") && testdir.ContainsText(q, f.task.Outcome):
			return respond(call("answer", "piece", "p1", "text", "Finish in indigo."), call("wait"), call("propose_done", "reason", "edition ready")), nil
		case !testdir.ContainsText(q, "Which edition"):
			return respond(call("spawn", "description", "Write the edition label"), call("wait")), nil
		}
		return taskUnexpected(q)
	}
	f.impl = func(_ *http.Request, q codex.Request) (codex.Response, error) {
		if testdir.ContainsText(q, "Finish in indigo.") {
			return respond(write("edition.txt", "indigo"), done()), nil
		}
		return respond(call("ask", "question", "Which edition should I write?")), nil
	}
	f.finish()
	if got := f.file("edition.txt"); got != "indigo" {
		t.Fatalf("edition: %q", got)
	}
}

// Behavior 30: persistent model failures identify the affected piece and the reason it failed.
func TestTaskPieceModelFailure(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	const piece = "Write the migration notes"
	f.coord = turns(respond(call("spawn", "description", piece), call("wait"), call("propose_done", "reason", "inspect candidate")))
	f.impl = func(*http.Request, codex.Request) (codex.Response, error) {
		return codex.Response{}, &testdir.HTTPError{Status: 503, Header: http.Header{"Retry-After": {"0"}}}
	}
	runErr := f.run()
	details, err := f.opts.Store.ConsoleDetail(t.Context(), f.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range details.Pieces {
		var p struct {
			Description string
			Report      struct{ Detail string }
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		if p.Description == piece && strings.Contains(p.Report.Detail, "retry limit") {
			return
		}
	}
	t.Fatalf("no retry failure for %q in %s (run: %v)", piece, details.Pieces, runErr)
}

// Behavior 31: rollback restores the selected file version and is refused while another piece is active.
func TestTaskRollback(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.impl = turns(respond(write("chapter.txt", "keep this version"), done()), respond(write("chapter.txt", "failed attempt"), call("ask", "question", "Keep experimenting?")), respond(done()))
	const choose = "select the earlier draft"
	first := turns(respond(call("spawn", "description", "Draft the chapter"), call("wait"), call("spawn", "description", "Try another ending"), call("wait")))
	f.coord = func(r *http.Request, q codex.Request) (codex.Response, error) {
		var snapshot string
		for _, item := range q.Items {
			if item.Kind != "function_call_output" {
				continue
			}
			var p struct {
				Piece  string
				Report struct {
					End string `json:"end_snapshot"`
				}
			}
			if json.NewDecoder(strings.NewReader(item.Output)).Decode(&p) == nil && p.Piece == "p1" && p.Report.End != "" {
				snapshot = p.Report.End
			}
		}
		switch {
		case snapshot == "":
			return first(r, q)
		case slices.ContainsFunc(q.Items, func(i codex.Item) bool { return i.Name == "answer" && strings.Contains(i.Arguments, choose) }):
			return respond(call("rollback", "snapshot", snapshot), call("propose_done", "reason", "earlier draft restored")), nil
		case testdir.ContainsText(q, "active pieces"):
			return respond(call("answer", "piece", "p2", "text", choose), call("wait")), nil
		case testdir.ContainsText(q, "Keep experimenting?") && !slices.ContainsFunc(q.Items, func(i codex.Item) bool { return i.Name == "rollback" }):
			return respond(call("rollback", "snapshot", snapshot)), nil
		}
		return taskUnexpected(q)
	}
	f.finish()
	if got := f.file("chapter.txt"); got != "keep this version" {
		t.Fatalf("restored chapter: %q", got)
	}
}

// Behavior 33: a Task that repeatedly fails in the same way stops for lack of progress.
func TestTaskRepeatedFailureStops(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.coord = func(_ *http.Request, q codex.Request) (codex.Response, error) {
		if !testdir.ContainsText(q, "draft") {
			return respond(call("spawn", "description", "write draft"), call("wait"), call("propose_done", "reason", "draft ready")), nil
		}
		return respond(call("propose_done", "reason", "same draft")), nil
	}
	gateBase(f, gate.Definition{Prepare: []string{}, Checks: []gate.Check{{Run: "git show HEAD:bibliography.txt"}}}, nil)
	received := gateRecord(&f.coord)
	f.finish()
	if got := f.result(); got.Reason != "no_progress" {
		t.Fatalf("termination: %s %s", got.Reason, got.Detail)
	}
	if !slices.ContainsFunc(received(), func(q codex.Request) bool { return testdir.ContainsText(q, `"same_failure"`) }) {
		t.Fatal("coordinator did not receive the repeated check failure")
	}
	log := f.log.String()
	for _, stage := range []string{"feedback", "new_session", "split", "stop"} {
		var found bool
		_, log, found = strings.Cut(log, "harness: "+stage+" (")
		if !found {
			t.Fatalf("missing intervention %s in run output", stage)
		}
	}
	checkFinishedFiles(t, f.result().Dir)
	if err := f.run(); err == nil || !strings.Contains(err.Error(), "무진전으로 끝난") {
		t.Fatalf("run after giving up: %v", err)
	}
}

// Behavior 34: a failure to save work stops subsequent work and the run command reports the cause.
func TestTaskRecordingFailureStops(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	key, err := taskloop.ProjectKey(f.task.Repo)
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(f.opts.Home, "projects", key, "internal.git")
	const next = "Prepare the release notes"
	f.coord = turns(respond(call("spawn", "description", "Draft the chapter"), call("wait"),
		call("decide", "situation", "Chapter recorded", "choice", next, "reason", "Ready to publish")))
	f.impl = func(_ *http.Request, q codex.Request) (codex.Response, error) {
		ref, err := testdir.Git(archive, "for-each-ref", "--format=%(refname)", "refs/theora/"+f.task.ID+"/*/snapshots")
		if err != nil || !strings.HasPrefix(ref, "refs/theora/") || strings.ContainsAny(ref, "\r\n") {
			t.Errorf("snapshot to lock: %q (%v)", ref, err)
			return taskUnexpected(q)
		}
		if err := os.WriteFile(filepath.Join(archive, filepath.FromSlash(ref)+".lock"), nil, 0600); err != nil {
			t.Error(err)
			return taskUnexpected(q)
		}
		return respond(write("chapter.txt", "first edit"), write("followup.txt", "later edit"), done()), nil
	}
	err = f.run()
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "lock") {
		t.Fatalf("run termination: %v", err)
	}
	if strings.Contains(f.log.String(), next) {
		t.Fatal("the coordinator continued after the recording failure")
	}
}
