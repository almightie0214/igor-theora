package taskloop_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 44: final review returns unmet criteria to the owning piece, continues the same review conversation, and compares check times with the project's last pass.
func TestGateContinuesFinalReview(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	firstReview := gateRecord(&f.review)
	f.finish()
	previous := gateEvidenceFor(t, firstReview()).Times.Current

	f.task.ID = ""
	f.task.Outcome = "Publish the release document"
	f.task.Criteria[0].Text = "The document announces the release date"
	f.coord = turns(gatePropose(false, call("propose_done", "reason", "document ready")), gateRepair("p1", 8))
	f.impl = turns(respond(write("document.txt", "Release pending"), done()),
		respond(write("document.txt", "Release on 2 May"), gateFixed("included the release date", "", 8)))
	const observation = "the release date is missing"
	finding := call("report", "findings", []session.Finding{{Number: 8, Location: "document.txt", Observation: observation, Expected: "state the release date"}})
	f.review = turns(respond(finding), gateClosed(true, 8), testdir.NoFindings())
	authors, reviewer := gateRecord(&f.impl), gateRecord(&f.review)
	f.finish()
	if !gateMessageContains(authors(), "# 지적", "document.txt", observation) || f.git("show", "main:document.txt") != "Release on 2 May" {
		t.Fatal("release date finding did not return to the document author for correction")
	}
	requests := reviewer()
	e := gateEvidenceFor(t, requests)
	var prior gate.CheckTimes
	if err := json.Unmarshal(e.Times.Previous, &prior); err != nil || previous.Total <= 0 || prior.Total != previous.Total ||
		!slices.Equal(prior.Checks, previous.Checks) || e.Times.Current.Total <= 0 {
		t.Fatalf("previous pass %v, comparison %s, current %v", previous, e.Times.Previous, e.Times.Current)
	}
	// The reviewer's own tool call distinguishes conversation history from a summary of its finding.
	for _, q := range requests {
		if gateMessageContains([]codex.Request{q}, "+Release on 2 May") &&
			slices.ContainsFunc(q.Items, func(item codex.Item) bool {
				return item.Kind == "function_call" && item.Name == "report" && strings.Contains(item.Arguments, observation)
			}) {
			return
		}
	}
	t.Fatal("review of the corrected diff lost the reviewer's earlier finding")
}

// A failed first read must reach the coordinator, even if the model also
// submitted a passing report. A subsequent review needs no worker for a report.
func TestGateReviewStartupFailure(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	exe := filepath.Join(f.root, filepath.Base(workerPath))
	data, err := os.ReadFile(workerPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := testdir.WriteProgram(exe, data); err != nil {
		t.Fatal(err)
	}
	f.opts.WorkerExe = exe
	proposal := call("propose_done", "reason", "document ready")
	f.coord = testdir.Steps(testdir.Fixed(gatePropose(false, proposal)),
		testdir.Check(respond(call("propose_done", "reason", "retry review")), func(q codex.Request) {
			got := testdir.ToolOutput(q, proposal.CallID)
			if !strings.Contains(got, "최종 검토 샌드박스 시작 실패") || !strings.Contains(got, filepath.Base(exe)) {
				t.Errorf("missing review startup error: %s", got)
			}
			if err := testdir.WriteProgram(exe, data); err != nil {
				t.Error(err)
			}
		}))
	removeWorker := func(codex.Request) {
		if err := os.Remove(exe); err != nil {
			t.Error(err)
		}
	}
	read, pass := call("read", "path", "document.txt"), call("report", "findings", []session.Finding{})
	f.review = testdir.Steps(
		testdir.Check(respond(read, pass), removeWorker),
		testdir.Check(testdir.NoFindings(), func(q codex.Request) {
			removeWorker(q)
			for _, id := range []string{read.CallID, pass.CallID} {
				got := testdir.ToolOutput(q, id)
				if !strings.Contains(got, "샌드박스 시작 실패") || !strings.Contains(got, filepath.Base(exe)) || strings.Contains(got, "다시 시작되어") {
					t.Errorf("review after startup failure: %s", got)
				}
			}
		}))
	f.finish()
}

// Stop during the first review read, after the provider has returned both
// the read and a passing report. Retrying the same proposal must ask again.
func TestSRTResumeInterruptedReview(t *testing.T) {
	testdir.SRT(t)
	f := newTask(t)
	f.opts.StartWorker = nil
	f.register()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	// Only the first review sees this private runtime. Its import signals
	// that the launcher has started but cannot have served the read yet.
	dir := testdir.New(t)
	bin := filepath.Join(dir, "dist")
	shim := filepath.Join(bin, "theora-srt")
	pkg := dir
	if runtime.GOOS == "windows" {
		shim += ".cmd"
		pkg = filepath.Join(bin, "node_modules", "@almightie0214", "sandbox-runtime")
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := os.Remove(shim); err != nil {
			t.Error(err)
		}
		stop()
		<-r.Context().Done()
	}))
	defer server.Close()
	testdir.Write(t, filepath.Join(pkg, "package.json"), `{"type":"module"}`)
	testdir.Write(t, filepath.Join(pkg, "dist", "index.js"), fmt.Sprintf("await fetch(%q)", server.URL))
	f.coord = turns(gatePropose(false, call("propose_done", "reason", "ready")), respond(call("propose_done", "reason", "same candidate")))
	read := call("read", "path", "document.txt")
	retry := call("read", "path", "document.txt")
	f.review = testdir.Steps(testdir.Check(respond(read, call("report", "findings", []session.Finding{})), func(codex.Request) {
		if err := testdir.WriteProgram(shim, nil); err != nil {
			t.Error(err)
		}
	}), testdir.Check(respond(retry), func(q codex.Request) {
		if got := testdir.ToolOutput(q, read.CallID); !strings.Contains(got, "결과를 알 수 없다") {
			t.Errorf("missing interrupted read: %s", got)
		}
	}), testdir.Check(testdir.NoFindings(), func(q codex.Request) {
		if got := testdir.ToolOutput(q, retry.CallID); !strings.Contains(got, "ready") {
			t.Errorf("review after restart: %s", got)
		}
	}))
	requests := gateRecord(&f.review)
	if err := taskloop.Run(ctx, f.task.ID, f.opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected interruption during review: %v", err)
	}
	f.finish()
	if got := len(requests()); got != 3 {
		t.Fatalf("review requests: %d, expected the interrupted review, a retry and its read result", got)
	}
}
