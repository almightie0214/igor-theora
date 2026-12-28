package taskloop_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Behavior 41: changed files receive the checks for the publishable candidate, and a new preparation failure stops later checks.
func TestGateCandidateChecks(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	const prepare = "git show HEAD:prepare.txt && git grep -q enabled HEAD -- prepare.txt && echo prepared > receipt"
	const docs = "git hash-object receipt && git show HEAD:docs/guide.txt"
	const other = "git show HEAD:other.txt"
	gateBase(f, gate.Definition{Prepare: []string{prepare}, Checks: []gate.Check{
		{Run: docs, Paths: []string{"docs"}},
		{Run: other, Paths: []string{"other.txt"}},
	}}, map[string]string{
		"prepare.txt": "enabled", "docs/guide.txt": "old guide", "other.txt": "unchanged",
	})
	proposal := call("propose_done", "reason", "document ready", "check_conflict", "claimed conflict despite failed preparation")
	retry := call("propose_done", "reason", "retry preparation")
	f.coord = turns(gatePropose(proposal), respond(retry), gateRepair("p1", 1))
	f.impl = turns(
		respond(write("docs/guide.txt", "published guide"), write("prepare.txt", "disabled"), done()),
		respond(write("prepare.txt", "enabled"), gateFixed("restored the preparation setting", 1)),
	)
	coordinator, reviewer := gateRecord(&f.coord), gateRecord(&f.review)
	f.finish()
	v := gateRejected(t, coordinator(), proposal.CallID)
	if !slices.Equal(v.FailureKeys, []string{"cmd:" + prepare}) || !strings.HasPrefix(v.Reason, "prepare failed: "+prepare+" (") {
		t.Fatalf("preparation verdict: %s, failure keys %v", v.Reason, v.FailureKeys)
	}
	if again := gateRejected(t, coordinator(), retry.CallID); again.PreviousCheckRound != 0 {
		t.Fatalf("reused a preparation failure: %+v", again)
	}
	e := gateEvidenceFor(t, reviewer())
	check := gateCheck(t, e.Checks, docs)
	landed := f.git("show", "main:docs/guide.txt")
	exceptions := []string{"실행된 검사 없음", "실패한 검사를 예외로 인정함", "기준과 다른 검사 정의로 판정함"}
	if status := f.command(true, "status"); slices.ContainsFunc(exceptions, func(label string) bool { return strings.Contains(status, label) }) {
		t.Fatal(status)
	}
	if landed != "published guide" || check.Exit != 0 || !strings.Contains(check.Tail, landed) || !slices.Contains(e.Skipped, other) ||
		slices.ContainsFunc(e.Checks, func(c gate.CheckResult) bool { return c.Command == other }) {
		t.Fatalf("candidate checks: %v, skipped %v", e.Checks, e.Skipped)
	}
	if f.git("ls-tree", "--name-only", "main", "--", "receipt") != "" {
		t.Fatal("workspace preparation leaked into the published result")
	}

	// The same definition passed earlier, but a new Task still needs a working environment.
	f.task.ID = ""
	testdir.Write(t, filepath.Join(f.task.Repo, "prepare.txt"), "disabled")
	f.git("commit", "-am", "Break workspace preparation")
	before := len(coordinator())
	if err := f.run(); err == nil || !strings.Contains(err.Error(), "작업 환경 준비 실패: "+prepare) ||
		!strings.Contains(err.Error(), "disabled") || len(coordinator()) != before {
		t.Fatalf("expected the preparation error before planning, got %v", err)
	}
	checkFailedDefinition(t, f)
}

func checkFailedDefinition(t *testing.T, f *taskFixture) {
	t.Helper()
	// Mentioning a failed definition's digest in the specification must never authorize skipping it.
	f.task.ID = ""
	const failing = "git show HEAD:missing.txt"
	gateBase(f, gate.Definition{Prepare: []string{}, Checks: []gate.Check{{Run: failing, Paths: []string{"prepare.txt"}}}}, nil)
	for attempt := range 2 {
		if attempt == 1 {
			f.task.Constraints = []string{fmt.Sprintf("Preserve theora.gate.json (%x)", sha256.Sum256([]byte(f.file("theora.gate.json"))))}
			path := filepath.Join(f.root, "task.json")
			testdir.WriteJSON(t, path, f.task)
			f.command(true, "task", "add", path, f.task.ID)
		}
		if err := f.run(); err == nil || !strings.Contains(err.Error(), "검사 정의 확인 실패: "+failing) {
			t.Fatalf("expected definition failure before planning, got %v", err)
		}
	}
}

func gateBase(f *taskFixture, definition gate.Definition, files map[string]string) {
	f.t.Helper()
	testdir.WriteJSON(f.t, filepath.Join(f.task.Repo, "theora.gate.json"), definition)
	for name, content := range files {
		testdir.Write(f.t, filepath.Join(f.task.Repo, name), content)
	}
	f.git("add", ".")
	f.git("commit", "-m", "prepare sample project")
}

func gateRecord(role *testdir.Answer) func() []codex.Request {
	serve := *role
	var mu sync.Mutex
	var received []codex.Request
	*role = func(r *http.Request, q codex.Request) (codex.Response, error) {
		mu.Lock()
		received = append(received, q)
		mu.Unlock()
		return serve(r, q)
	}
	return func() []codex.Request {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(received)
	}
}

func gatePropose(proposal codex.Item) codex.Response {
	return respond(call("spawn", "description", "publish the document", "wait", true), proposal)
}

func gateRepair(piece string, numbers ...int) codex.Response {
	return respond(call("fix", "piece", piece, "findings", numbers, "wait", true), call("propose_done", "reason", "findings addressed"))
}

func gateFixed(cause string, numbers ...int) codex.Item {
	var fixes []session.Disposition
	for _, n := range numbers {
		fixes = append(fixes, session.Disposition{Number: n, Action: "fixed", Cause: cause, Reason: "updated the affected file"})
	}
	return call("report", "status", "done", "summary", cause, "dispositions", fixes)
}

func gateClosed(closed bool, numbers ...int) codex.Response {
	var checks []session.CauseCheck
	for _, n := range numbers {
		checks = append(checks, session.CauseCheck{Number: n, Closed: closed, Reason: "compared the change with the requirement"})
	}
	return respond(call("report", "checks", checks))
}

type gateCandidateVerdict struct {
	PreviousCheckRound int `json:"previous_check_round"`
	Signals            []string
	Count              int `json:"repeat_count"`
	Reviewed           bool
	Failed             []gate.CheckResult `json:"failed_checks"`
	Attempts           []struct {
		Round  int
		Pieces []string
	}
	FailureKeys []string `json:"failure_keys"`
	Pass        *bool
	Reason      string
	Findings    []session.Finding
}

func gateRejected(t *testing.T, requests []codex.Request, callID string) gateCandidateVerdict {
	t.Helper()
	for _, q := range requests {
		var v gateCandidateVerdict
		if json.NewDecoder(strings.NewReader(testdir.ToolOutput(q, callID))).Decode(&v) == nil && v.Pass != nil && !*v.Pass && v.Reason != "" {
			numbers := map[int]bool{}
			for _, item := range v.Findings {
				if numbers[item.Number] {
					t.Fatalf("duplicate finding number in %+v", v.Findings)
				}
				numbers[item.Number] = true
			}
			return v
		}
	}
	t.Fatal("coordinator did not receive the rejected candidate verdict")
	return gateCandidateVerdict{}
}

type gateReviewEvidence struct {
	CheckConflict    string            `json:"check_conflict"`
	PreviousFindings []session.Finding `json:"previous_findings"`
	PieceReports     json.RawMessage   `json:"piece_reports"`
	Checks           []gate.CheckResult
	Skipped          []string `json:"skipped_checks"`
	Times            struct {
		Current  gate.CheckTimes `json:"current_check_times"`
		Previous json.RawMessage `json:"previous_pass_check_times"`
	} `json:"check_times"`
}

func gateEvidenceFor(t *testing.T, requests []codex.Request) gateReviewEvidence {
	t.Helper()
	for _, q := range slices.Backward(requests) {
		for _, item := range slices.Backward(q.Items) {
			for line := range strings.Lines(item.Text) {
				var e gateReviewEvidence
				if strings.HasPrefix(line, "{") && json.Unmarshal([]byte(line), &e) == nil && e.Checks != nil {
					return e
				}
			}
		}
	}
	t.Fatal("final reviewer did not receive candidate checks")
	return gateReviewEvidence{}
}

func gateCheck(t *testing.T, checks []gate.CheckResult, command string) gate.CheckResult {
	t.Helper()
	for _, c := range checks {
		if c.Command == command {
			return c
		}
	}
	t.Fatalf("missing check %q among %v", command, checks)
	return gate.CheckResult{}
}
