package taskloop_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestTaskUpdatesOldExpectation(t *testing.T) {
	t.Parallel()
	f := newTask(t)
	f.task.Criteria[0].Verify = "auto"
	f.task.Criteria[0].Text = "Publish ready instead of draft"
	const restriction = "Do not modify the existing checks in project.cjs"
	f.task.Constraints = []string{restriction}
	count := filepath.Join(f.root, "runs.txt")
	name, err := json.Marshal(count)
	if err != nil {
		t.Fatal(err)
	}
	const check = "node project.cjs"
	gateBase(f, gate.Definition{Prepare: []string{}, Checks: []gate.Check{{Run: check, Paths: []string{"document.txt", "expected.txt"}}}}, map[string]string{
		"document.txt": "draft", "expected.txt": "draft",
		"project.cjs": "const fs = require('fs'); fs.appendFileSync(" + string(name) + ", fs.readFileSync('expected.txt','utf8')+'\\n'); require('assert').strictEqual(fs.readFileSync('document.txt','utf8'),fs.readFileSync('expected.txt','utf8'))",
	})
	again := call("propose_done", "reason", "same files")
	const evidence = "confirmed the test service recovered"
	spawn := call("spawn", "description", "publish and test the document", "reason", restriction, "wait", true)
	fix := call("fix", "piece", "p1", "findings", []int{1}, "wait", true)
	f.coord = turns(respond(spawn),
		respond(call("propose_done", "reason", "published")),
		respond(again),
		respond(call("propose_done", "reason", "verify again", "retry_reason", evidence)),
		respond(fix), respond(call("propose_done", "reason", "updated expectation")))
	f.impl = turns(respond(write("document.txt", "ready"), write("regression.cjs", regression),
		call("shell", "command", "echo diagnostic"), call("shell", "command", "git show HEAD:missing.txt"),
		call("shell", "command", targeted, "verify", true), call("shell", "command", targeted, "verify", true), done()),
		respond(write("expected.txt", "ready"), gateFixed("updated only the old publication expectation", 1)))
	coord, author, review := gateRecord(&f.coord), gateRecord(&f.impl), gateRecord(&f.review)
	f.finish()
	if len(coord()) != 6 {
		t.Fatalf("expected staged assignment and repair reports, got %d requests", len(coord()))
	}
	checkPieceCompletion(t, coord()[1], spawn, "p1", "document ready")
	checkAssignment(t, coord()[1], spawn, f.log.String(), restriction)
	checkPieceCompletion(t, coord()[5], fix, "p1", "updated only the old publication expectation")
	if !gateMessageContains(author()[:1], check, "expected.txt") {
		t.Fatal("implementer did not receive the project checks and paths")
	}
	rejected := gateRejected(t, coord(), again.CallID)
	if !strings.Contains(rejected.Reason, "다시 실행하지 않았습니다") || len(rejected.Findings) != 1 || rejected.Findings[0].Location != check {
		t.Fatalf("lost the actionable failure on unchanged submission: %+v", rejected)
	}
	checkExpectationGuidance(t, restriction, rejected.Findings[0].Expected, coord(), author(), review())
	runs, err := os.ReadFile(count)
	if err != nil || strings.Join(strings.Fields(string(runs)), ",") != "draft,draft,draft,ready" || !strings.Contains(f.log.String(), evidence) {
		t.Fatalf("expected base, failed candidate, explicit retry and corrected candidate. Got %q (%v)\n%s", runs, err, f.log.String())
	}
	e := gateEvidenceFor(t, review())
	if gateCheck(t, e.Checks, check).Exit != 0 || f.file("expected.txt") != "ready" {
		t.Fatalf("failed to publish the updated expectation: %+v", e)
	}
}

const (
	conflictSetup = "git show HEAD:base.txt"
	conflictCheck = "node project.cjs"
	regression    = "require('assert').strictEqual(require('fs').readFileSync('document.txt','utf8'),'ready');console.log('verified ready')"
	targeted      = "node regression.cjs"
	conflictClaim = "Task forbids changing project.cjs, which expects draft instead of the required ready"
)

func conflictTask(t *testing.T, changes ...codex.Item) *taskFixture {
	t.Helper()
	f := newTask(t)
	f.task.Criteria[0] = gate.Criterion{Text: "Publish ready instead of draft and preserve base.txt", Verify: "auto"}
	f.task.Constraints = []string{"Do not change the expectation in project.cjs"}
	gateBase(f, gate.Definition{Prepare: []string{conflictSetup}, Checks: []gate.Check{
		{Run: conflictCheck}, {Run: "git grep -q base HEAD -- base.txt"},
	}}, map[string]string{"document.txt": "draft", "project.cjs": strings.Replace(regression, "'ready'", "'draft'", 1)})
	f.impl = turns(respond(append(changes, write("regression.cjs", regression), call("shell", "command", targeted, "verify", true), done())...))
	return f
}

func TestGateReviewsCheckConflictAndLands(t *testing.T) {
	t.Parallel()
	for _, review := range []bool{false, true} {
		t.Run(map[bool]string{true: "review", false: "auto"}[review], func(t *testing.T) { checkConflictLanding(t, review) })
	}
}
func checkConflictLanding(t *testing.T, manual bool) {
	f := conflictTask(t, write("document.txt", "ready"))
	if manual {
		f.task.Controls = json.RawMessage(`{"on_check_conflict":"review"}`)
	}
	first := call("propose_done", "reason", "published")
	f.coord = turns(gatePropose(first), respond(call("propose_done", "reason", "published", "check_conflict", conflictClaim)))
	read := call("read", "path", "project.cjs")
	run := call("shell", "command", targeted)
	f.review = turns(respond(read, run), testdir.NoFindings())
	coord, review := gateRecord(&f.coord), gateRecord(&f.review)
	f.finish()
	v := gateRejected(t, coord(), first.CallID)
	if v.Reviewed || len(v.Failed) != 1 || v.Failed[0].Command != conflictCheck {
		t.Fatalf("first submission should stop before final review: %+v", v)
	}
	checkConflictEvidence(t, review(), read, run, f.task.Constraints[0])
	if manual {
		if f.result().Reason != "review_ready" || f.file("document.txt") != "draft" {
			t.Fatal(f.log.String())
		}
		number, _ := f.candidate()
		status := f.command(true, "status", f.task.ID)
		want := []string{conflictClaim, "conflict_accepted", "실패한 검사를 예외로 인정함"}
		if slices.ContainsFunc(want, func(s string) bool { return !strings.Contains(status, s) }) {
			t.Fatal(status)
		}
		f.command(true, "task", "apply", f.task.ID, number)
	}
	if status := f.command(true, "status"); !strings.Contains(status, "실패한 검사를 예외로 인정함") {
		t.Fatal(status)
	}
	log := f.log.String()
	if got := f.result(); got.Reason != "passed" || got.Round != 2 || f.git("show", "main:document.txt") != "ready" ||
		!strings.Contains(f.file("project.cjs"), "'draft'") || !strings.Contains(log, "harness: 최종 리뷰에서 변경 금지 충돌 확인 후 통과 ("+conflictClaim+" · 실패한 checks: "+conflictCheck) {
		t.Fatalf("expected reviewed changes to be applied with the original test: %+v\n%s", got, log)
	}
}

func checkConflictEvidence(t *testing.T, requests []codex.Request, read, run codex.Item, restriction string) {
	t.Helper()
	e := gateEvidenceFor(t, requests)
	if len(requests) != 2 || e.CheckConflict != conflictClaim || !testdir.ContainsText(requests[0], restriction) ||
		!strings.Contains(testdir.ToolOutput(requests[1], read.CallID), "'draft'") ||
		!strings.Contains(testdir.ToolOutput(requests[1], run.CallID), "verified ready") ||
		!testdir.ContainsText(requests[0], targeted) || gateCheck(t, e.Checks, conflictSetup).Exit != 0 ||
		gateCheck(t, e.Checks, conflictCheck).Exit == 0 {
		t.Fatalf("missing independent comparison: %+v", e)
	}
}

func TestGateRejectsCheckConflict(t *testing.T) {
	t.Parallel()
	f := conflictTask(t, write("document.txt", "ready"), write("base.txt", "lost"))
	first := call("propose_done", "reason", "published", "check_conflict", conflictClaim)
	again := call("propose_done", "reason", "unchanged", "check_conflict", conflictClaim)
	idle := testdir.Text("blocked")
	f.coord = turns(gatePropose(first), respond(again), idle, idle, idle, idle, idle, idle)
	finding := session.Finding{Number: 2, Location: "base.txt", Observation: "original text lost", Expected: "preserve base"}
	f.review = turns(respond(call("report", "findings", []session.Finding{finding})))
	coord, review := gateRecord(&f.coord), gateRecord(&f.review)
	f.finish()
	v := gateRejected(t, coord(), first.CallID)
	replay := gateRejected(t, coord(), again.CallID)
	if replay.PreviousCheckRound != 1 || !replay.Reviewed || !slices.Equal(replay.Findings, v.Findings) ||
		!slices.Contains(v.FailureKeys, "cmd:"+conflictCheck) || f.git("show", "main:document.txt") != "draft" {
		t.Fatalf("expected unchanged rejection without applying changes: %+v then %+v", v, replay)
	}
	if len(review()) != 1 || !strings.Contains(v.Reason, "최종 리뷰 지적") || !v.Reviewed || !slices.Contains(v.Findings, finding) ||
		len(v.Failed) != 2 || gateEvidenceFor(t, review()).CheckConflict != conflictClaim {
		t.Fatalf("missing review rejection for mixed failures: %+v", v)
	}
}

func checkExpectationGuidance(t *testing.T, restriction, expected string, coord, author, review []codex.Request) {
	t.Helper()
	const priority = "변경 금지는 일반 테스트 갱신 지침과 조율자 결정보다 항상 우선"
	for role, q := range map[string]codex.Request{"planner": coord[0], "implementer": author[0], "reviewer": review[0]} {
		if !testdir.ContainsText(q, restriction) || !strings.Contains(q.Instructions, priority) {
			t.Errorf("%s did not receive the restriction and its priority", role)
		}
	}
	if !gateMessageContains(review, "# 최종 리뷰", "기존 테스트 기대값", "조율자 승인과 관계없이", "직접 실행") {
		t.Error("missing conflict or test guidance for final review")
	}
	for _, word := range []string{priority, "기존 필수 검사", "충돌하는 조건", "재현 근거"} {
		if !strings.Contains(expected, word) {
			t.Errorf("check failure lacks %q: %s", word, expected)
		}
	}
}

func checkPieceCompletion(t *testing.T, q codex.Request, call codex.Item, piece, summary string) {
	t.Helper()
	var result struct {
		Piece, Status string
		Report        struct{ Summary string }
	}
	got := testdir.ToolOutput(q, call.CallID)
	if json.NewDecoder(strings.NewReader(got)).Decode(&result) != nil || result.Piece != piece || result.Status != "done" || result.Report.Summary != summary {
		t.Errorf("%s did not return the completed piece: %s", call.Name, got)
	}
}

func gateMessageContains(requests []codex.Request, words ...string) bool {
	for _, q := range requests {
		for _, item := range q.Items {
			if item.Role == "user" && !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(item.Text, word) }) {
				return true
			}
		}
	}
	return false
}

func checkAssignment(t *testing.T, q codex.Request, spawn codex.Item, log, restriction string) {
	t.Helper()
	out := testdir.ToolOutput(q, spawn.CallID)
	if !strings.Contains(out, "missing.txt") || strings.Contains(out, "diagnostic") || strings.Contains(out, "description") || strings.Count(out, targeted) != 1 || !strings.Contains(log, restriction) {
		t.Fatalf("assignment decision or compact command evidence missing: %s", out)
	}
}
