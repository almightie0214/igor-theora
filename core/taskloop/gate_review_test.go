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
	again := call("propose_done", "reason", "same document")
	const evidence = "the release calendar is now available"
	f.coord = turns(gatePropose(call("propose_done", "reason", "document ready")),
		respond(again), respond(call("propose_done", "reason", "check calendar", "retry_reason", evidence)), gateRepair("p1", 8))
	f.impl = turns(respond(write("document.txt", "Release pending"), done()),
		respond(write("document.txt", "Release on 2 May"), gateFixed("included the release date", 8)))
	const observation = "the release date is missing"
	finding := session.Finding{Number: 8, Location: "document.txt", Observation: observation, Expected: "state the release date"}
	f.review = turns(respond(call("report", "findings", []session.Finding{finding})),
		respond(call("report", "findings", []session.Finding{finding})), testdir.NoFindings())
	coord, authors, reviewer := gateRecord(&f.coord), gateRecord(&f.impl), gateRecord(&f.review)
	f.finish()
	v := gateRejected(t, coord(), again.CallID)
	if v.PreviousCheckRound != 1 || !slices.Equal(v.Findings, []session.Finding{finding}) || !v.Reviewed || strings.Count(testdir.ToolOutput(coord()[2], again.CallID), observation) != 1 {
		t.Fatalf("unchanged review rejection: %+v", v)
	}
	if len(reviewer()) != 3 || !gateMessageContains(reviewer()[1:2], "# Task and gate evidence", evidence) {
		t.Fatalf("expected final review to rerun only after the recorded retry: %s", f.log.String())
	}
	if !gateMessageContains(authors(), "# 지적", "document.txt", observation) || f.git("show", "main:document.txt") != "Release on 2 May" {
		t.Fatal("release date finding did not return to the document author for correction")
	}
	requests := reviewer()
	e := gateEvidenceFor(t, requests)
	if !slices.Equal(e.PreviousFindings, []session.Finding{finding}) || strings.Contains(string(e.PieceReports), observation) ||
		!strings.Contains(string(e.PieceReports), "included the release date") {
		t.Fatalf("expected one finding with its disposition: %+v", e)
	}
	checkPreviousTimes(t, previous, e)
	// The reviewer's own tool call distinguishes conversation history from a summary of its finding.
	last := requests[len(requests)-1]
	if gateMessageContains([]codex.Request{last}, "+Release on 2 May") &&
		slices.ContainsFunc(last.Items, func(item codex.Item) bool {
			return item.Kind == "function_call" && item.Name == "report" && strings.Contains(item.Arguments, observation)
		}) {
		return
	}
	t.Fatal("review of the corrected diff lost the reviewer's earlier finding")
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
	f.coord = turns(gatePropose(call("propose_done", "reason", "ready")), respond(call("propose_done", "reason", "same candidate")))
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
	if err := testdir.RunTask(ctx, f.task.ID, f.server, f.opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected interruption during review: %v", err)
	}
	f.finish()
	if got := len(requests()); got != 3 {
		t.Fatalf("review requests: %d, expected the interrupted review, a retry and its read result", got)
	}
}

func checkPreviousTimes(t *testing.T, previous gate.CheckTimes, e gateReviewEvidence) {
	t.Helper()
	var prior gate.CheckTimes
	if err := json.Unmarshal(e.Times.Previous, &prior); err != nil || previous.Total <= 0 || prior.Total != previous.Total ||
		!slices.Equal(prior.Checks, previous.Checks) || e.Times.Current.Total <= 0 {
		t.Fatalf("previous pass %v, comparison %s, current %v", previous, e.Times.Previous, e.Times.Current)
	}
}
