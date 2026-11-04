package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing/synctest"
)

func seedChecksReview(t *testing.T, mode string) *fixture {
	f := newFixture(t, oneTask(), nil)
	_, a := seedTaskImplementRun(t, f, "t1")
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	f.provider.set("t1/reviewer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if mode == "requestless_fix" {
			return rejectReview(), nil
		}
		if n == 0 {
			return response(codex.Item{Kind: "message", Role: "assistant", Text: "OLD CHECK CONTEXT"}), nil
		}
		cancel()
		return codex.Response{}, ctx.Err()
	})
	a.entry = "capture"
	err := f.e.roundStages(ctx, a)
	if err == nil {
		t.Fatal("fixture review did not stop")
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	if mode == "requestless_fix" {
		a.round = 2
		if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func checkTaskChecksRestart(t *testing.T, mode string) {

	f := seedChecksReview(t, mode)
	check := gateArgs("content", "t1.txt", "implemented\n")
	if mode == "review_fail" {
		check = gateArgs("fail")
	}
	patch, _ := json.Marshal(map[string]any{"id": "g1", "update": []any{map[string]any{"id": "t1", "checks": [][]string{check}}}})
	if _, err := f.db.UpdateGoal(f.ctx, patch, "human"); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	if err := f.e.interruptOpenRuns(f.ctx, f.task("t1")); err != nil {
		t.Fatal(err)
	}
	a, err := f.e.resume(f.ctx, f.task("t1"))
	if err != nil || a == nil {
		t.Fatalf("restart: %v", err)
	}
	if _, err := f.e.resumeTree(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	reviewed := false
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		reviewed = true
		checkUpdatedCheckReview(t, f, req, check)
		return passPacketReview(req), nil
	})
	err = f.e.roundStages(f.ctx, a)
	if mode == "review_fail" {
		checkFailedUpdatedCheck(t, f, a, err, reviewed)
	} else if err != nil || !reviewed {
		t.Fatalf("updated check review: %v, reviewed=%v", err, reviewed)
	}
	// A restart repeats the round from capture, so the updated checks run once more in the review stage.
	runs := runsAt(f.runs("t1"), "review")
	if len(runs) != 2 || runs[0].CandidateCommit != runs[1].CandidateCommit {
		t.Fatal("updated candidate checks did not run on the same candidate", runs)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	if _, err := f.e.resume(f.ctx, f.task("t1")); err != nil {
		t.Fatalf("second restart after updated checks: %v", err)
	}
}

func checkEarlierCheckResults(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecheckEarlierCheckResults)
}

func bubblecheckEarlierCheckResults(t *testing.T) {

	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"pkg/cause.go": "bad\n"})
	f.moveMain(f.base)
	f.e.deps.Limits.MaxFixRounds = 3
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		check := gateArgs("content", "pkg/cause.go", "fixed\n")
		if n == 1 {
			check = append(check, "pkg/cause_test.go")
		}
		dispositions := []agent.Disposition{}
		if n > 0 {
			dispositions = append(dispositions, agent.Disposition{Finding: 1, Action: "rejected", Reason: "Candidate already meets the contract"})
		}
		return response(
			toolCall("write_file", map[string]any{"path": "pkg/cause.go", "content": "fixed\n"}),
			toolCall("write_file", map[string]any{"path": "pkg/cause_test.go", "content": "new regression\n"}),
			toolCall("submit", map[string]any{"summary": "Check current candidate", "tests_run": []string{}, "dispositions": dispositions,
				"adjacent": []agent.Adjacent{{File: "pkg/cause.go", Rule: "2a", Reason: "cause", Check: check}}})), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n < 2 {
			if n == 1 {
				return rejectReview(1), nil
			}
			return rejectReview(), nil
		}
		// Each round runs its candidate checks again with that round's check input, so this packet names this
		// round's own results and never an earlier round's.
		reviews := runsAt(f.runs("t1"), "review")
		if len(reviews) != 3 {
			t.Fatalf("candidate checks did not run once per round: %+v", reviews)
		}
		last := reviews[len(reviews)-1]
		text := requestText(req)
		id := currentChecksID(t, text)
		if id != fmt.Sprintf("gate-%d-1", last.ID) {
			t.Fatalf("packet names check output %q of another round; want round %d", id, last.ID)
		}
		requireText(t, text, "Candidate checks:\n", `[candidate] ["fixture" "content" "pkg/cause.go" "fixed\n"]: exit 0`,
			fmt.Sprintf(`read_output "gate-%d-2"`, last.ID),
			"Adjacent base checks:\n- pkg/cause.go: [\"fixture\",\"content\",\"pkg/cause.go\",\"fixed\\n\"]")
		if n == 2 {
			return response(toolCall("read_output", map[string]any{"call_id": fmt.Sprintf("gate-%d-1", last.ID)})), nil
		}
		requireText(t, req.Items[len(req.Items)-1].Output, fmt.Sprintf("gate-%d-1:", last.ID), "gate expected corrected content")
		return passReview(1), nil
	})
	f.done()
	if f.provider.count("t1/reviewer") != 4 || f.task("t1").Attempt != 1 {
		t.Fatal("A/B/A review did not complete in one attempt")
	}
}

// currentChecksID reads the check result reference the packet's Candidate checks section names.
func currentChecksID(t *testing.T, packet string) string {
	t.Helper()
	_, rest, ok := strings.Cut(packet, "Candidate checks:\n")
	if !ok {
		t.Fatalf("packet has no candidate checks section: %s", packet)
	}
	line, _, _ := strings.Cut(rest, "\n")
	_, id, found := strings.Cut(line, `read_output "`)
	if !found {
		t.Fatalf("candidate checks line has no output reference: %q", line)
	}
	id, _, _ = strings.Cut(id, `"`)
	return id
}

func checkUpdatedCheckReview(t *testing.T, f *fixture, req codex.Request, check []string) {
	t.Helper()
	rows := runsAt(f.runs("t1"), "review")
	if len(rows) == 0 || strings.Contains(requestText(req), "OLD CHECK CONTEXT") {
		t.Fatalf("review reused an old candidate check or conversation: reviews=%d packet=%s", len(rows), requestText(req))
	}
	encoded, _ := json.Marshal(check)
	// The implementer's tests_run is restored with the submission, so it is in this restarted review's packet too.
	requireText(t, requestText(req), "Task checks:\n- "+string(encoded), "# Implementer tests_run\n\n- fixture gate\n", fmt.Sprintf(`read_output "gate-%d-1"`, rows[len(rows)-1].ID))
}

func checkFailedUpdatedCheck(t *testing.T, f *fixture, a *attemptState, err error, reviewed bool) {
	t.Helper()
	if failure(err) != graph.GateFailed || reviewed {
		t.Fatalf("failed updated check reached review: %v, reviewed=%v", err, reviewed)
	}
	ordinary, _, countErr := f.e.attemptRoundCounts(f.ctx, a)
	designOK(t, countErr)
	a.roundEnd = &attemptEnd{MaxFixRounds: f.e.settings().Limits.MaxFixRounds, OrdinaryRounds: ordinary}
	a.roundEnd.Consuming = ordinary >= a.roundEnd.MaxFixRounds
}

func checkReusedReviewRestart(t *testing.T, current string) {

	tasks := oneTask()
	tasks[0].Checks = [][]string{gateArgs("pass", "A")}
	f := newFixture(t, tasks, nil)
	_, a := seedTaskImplementRun(t, f, "t1")
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureForRound(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	review := func() error { return f.e.stage(f.ctx, a, "review", func() error { return f.e.reviewRound(f.ctx, a) }) }
	if err := review(); err != nil {
		t.Fatal(err)
	}
	setReviewTaskChecks(t, f, a, "B")
	if err := review(); err != nil {
		t.Fatal(err)
	}
	setReviewTaskChecks(t, f, a, "A")
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			requireText(t, requestText(req), `["fixture","pass","A"]`)
			return response(codex.Item{Kind: "message", Role: "assistant", Text: "REVIEW USED A"}), nil
		}
		cancel()
		return codex.Response{}, ctx.Err()
	})
	a.entry = "capture"
	err := f.e.roundStages(ctx, a)
	if err == nil {
		t.Fatal("reused review was not interrupted")
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	setReviewTaskChecks(t, f, a, current)
	f.e = New(f.e.deps)
	a, err = f.e.resume(f.ctx, f.task("t1"))
	if err != nil || a == nil {
		t.Fatalf("restart reused review: %v", err)
	}
	if _, err := f.e.resumeTree(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		// A restart reopens the round from capture, so the interrupted review is never carried.
		if strings.Contains(requestText(req), "REVIEW USED A") {
			t.Error("restart inherited an interrupted review")
		}
		encoded, _ := json.Marshal(gateArgs("pass", current))
		requireText(t, requestText(req), "Task checks:\n- "+string(encoded))
		return passReview(), nil
	})
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
}

func setReviewTaskChecks(t *testing.T, f *fixture, a *attemptState, name string) {
	patch, _ := json.Marshal(map[string]any{"id": "g1", "update": []any{map[string]any{"id": "t1", "checks": [][]string{gateArgs("pass", name)}}}})
	if _, err := f.db.UpdateGoal(f.ctx, patch, "human"); err != nil {
		t.Fatal(err)
	}
	a.task = f.task("t1")
	if err := f.e.taskPacket(f.ctx, a); err != nil {
		t.Fatal(err)
	}
}

func caseReadOutputGateResult(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"gate", "review"} {
		t.Run(stage, parallelFixtureBubble(func(t *testing.T) { checkReadOutputGateResult(t, stage) }))
	}
}

func checkReadOutputGateResult(t *testing.T, stage string) {
	tasks := oneTask()
	if stage == "review" {
		tasks[0].Checks = [][]string{gateArgs("large", "t1.txt")}
	}
	f := newFixture(t, tasks, nil)
	continueAttemptChoices(t, f)
	if stage == "gate" {
		f.setGate(gateArgs("large", "t1.txt"))
	}
	f.e.deps.Limits.MaxFixRounds = 1

	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return writeSubmit("t1.txt", "broken\n"), nil
		case 1:
			task := f.task("t1")
			if task.Attempt != 2 {
				t.Errorf("expected a new attempt, got %d", task.Attempt)
			}
			text := requestText(req)
			requireText(t, text, "# Previous attempt", "stdout 530000 bytes", "large gate requires corrected content")
			id := summaryOutputID(t, text)
			old := f.e.attemptOutputs(task, 1)
			if err := os.RemoveAll(old); err != nil {
				t.Fatal(err)
			}
			dir := f.e.attemptOutputs(task, task.Attempt)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, id+".txt"), []byte("not gate output"), 0600); err != nil {
				t.Fatal(err)
			}
			return response(toolCall("read_output", map[string]any{"call_id": id, "offset": 9, "limit": 2000})), nil
		default:
			out := req.Items[len(req.Items)-1].Output
			requireText(t, out, "showing 9-", "large gate stderr", "large gate requires corrected content")
			if strings.Contains(out, "not gate output") {
				t.Error("gate output file took precedence over stored events")
			}
			return writeSubmit("t1.txt", "fixed\n"), nil
		}
	})
	f.done()
	if task := f.task("t1"); task.Attempt != 2 || f.provider.count("t1/implementer") != 3 {
		t.Fatalf("gate repair did not finish in the new attempt: %+v", task)
	}
}
