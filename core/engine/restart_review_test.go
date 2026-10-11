package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestRestartReviewRefillsPacketAndPriorFindings(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	blocked := make(chan struct{})
	f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return rejectReview(), nil
		case 1:
			close(blocked)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		default:
			packet := req.Items[0].Text
			if len(req.Items) != 1 || !strings.Contains(packet, "Changed spec") || !strings.Contains(packet, "# Prior findings") || !strings.Contains(packet, "already correct") || !strings.Contains(packet, "Needs evidence") {
				t.Errorf("restarted reviewer packet: %+v", req.Items)
			}
			return passReview(1), nil
		}
	})
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "first\n"), nil
		}
		return response(toolCall("submit", map[string]any{"summary": "Reject finding", "tests_run": []string{"fixture"}, "dispositions": []agent.Disposition{{Finding: 1, Action: "rejected", Reason: "already correct"}}})), nil
	})
	stopped := make(chan error, 1)
	go func() { stopped <- f.e.Run(f.ctx) }()
	awaitSignal(t, blocked)
	f.cancel()
	checkStopped(t, stopped)
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	if _, err := f.db.UpdateGoal(f.ctx, []byte(`{"id":"g1","title":"Changed","spec":"Changed","tasks":[{"id":"t1","title":"Changed","spec":"Changed spec","deps":[],"touches":["t1.txt"]}]}`), "human"); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	a := f.e.continued[taskKey{"g1", "t1"}]
	if a == nil || a.entry != "review" || a.spentTokens != 0 || a.spentDuration != 0 {
		t.Fatalf("review state: %+v %s", a, f.log.String())
	}
	f.done()
	reviews := runsAt(f.runs("t1"), "review")
	if len(reviews) != 3 || reviews[2].Round != 2 || f.provider.count("t1/implementer") != 2 || f.task("t1").Attempt != 1 {
		t.Fatalf("review restarted wrong stages: %+v", reviews)
	}
}

func TestRestartReviewKeepsCompletedResultOnInterruption(t *testing.T) {
	t.Parallel()
	finding := agent.Finding{Severity: "blocking", File: "t1.txt", Summary: "Completed finding", Reason: "Needs a fix"}
	a := &attemptState{worktree: "tree", base: "base", candidate: "candidate"}
	run := store.Run{Stage: "review", Status: "interrupted", Worktree: a.worktree, BaseCommit: a.base, CandidateCommit: a.candidate}
	value := attemptRunResult{Verdict: "changes_requested", Findings: []agent.Finding{finding}}
	if err := applyAttemptResult(a, run, value); err != nil {
		t.Fatal(err)
	}
	if len(a.findings) != 1 || a.findings[0] != finding {
		t.Fatalf("completed review result lost: %+v", a.findings)
	}
	if err := applyAttemptResult(a, run, attemptRunResult{}); err != nil {
		t.Fatal(err)
	}
	if len(a.findings) != 1 {
		t.Fatal("unfinished review erased prior findings")
	}
}

func seedNestedMergeGate(t *testing.T, f *fixture) (*attemptState, string) {
	a := seedSubmittedAttempt(t, f)
	if err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "gate", func() error { return f.e.gate(f.ctx, a, a.worktree, a.base, false) }); err != nil {
		t.Fatal(err)
	}
	if err := f.e.stage(f.ctx, a, "review", func() error { return f.e.review(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	f.write("other.txt", "other branch change\n")
	f.gitCmd("add", "other.txt")
	f.gitCmd("commit", "-qm", "Advance main")
	f.gitCmd("update-ref", "refs/heads/goal/g1", "HEAD")
	head, err := f.git.Head(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	startStageRow(t, f, a, "merge")
	path, err := f.git.PrepareIntegration(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.git.Merge(f.ctx, path, head, a.candidate); err != nil {
		t.Fatal(err)
	}
	a.worktree = path
	startStageRow(t, f, a, "gate")
	return a, path
}

func TestRestartNestedMergeGateStartsIntegrationAgain(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	a, path := seedNestedMergeGate(t, f)
	f.e = New(f.deps)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	next := f.e.continued[taskKey{"g1", "t1"}]
	if next == nil || next.entry != "merge" || next.base != f.base {
		t.Fatalf("nested gate state: %+v %s", next, f.log.String())
	}
	f.done()
	task := f.task("t1")
	if task.Status != graph.Done || task.Attempt != 1 || task.MergedCommit == a.candidate {
		t.Fatalf("merge: %+v", task)
	}
	gates := runsAt(f.runs("t1"), "gate")
	if len(gates) != 3 || gates[1].Status != "interrupted" || gates[2].Worktree != path || gates[2].Status != "succeeded" {
		t.Fatalf("nested gates: %+v", gates)
	}
	if len(runsAt(f.runs("t1"), "prepare")) != 1 || f.provider.count("t1/reviewer") != 1 || f.provider.count("t1/implementer") != 0 {
		t.Fatal("merge restarted earlier stages")
	}
}
