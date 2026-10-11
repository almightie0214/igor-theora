package engine

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type landFlakeGate struct {
	mu    sync.Mutex
	lands int
}

func (g *landFlakeGate) Run(_ context.Context, dir string, _ [][]string, _ gate.Options) (gate.Report, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if filepath.Base(dir) == "land" {
		g.lands++
		if g.lands == 1 {
			return gate.Report{Commands: []gate.CommandResult{{Argv: []string{"go", "test"}, ExitCode: 1, Stderr: []byte("landing gate flake")}}}, nil
		}
	}
	return gate.Report{Passed: true, Commands: []gate.CommandResult{{Argv: []string{"go", "test"}, Stdout: []byte("unchanged fix gate passed")}}}, nil
}

func TestE2ELandFixUnchangedPassesAndRelands(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	head := f.task("t1").MergedCommit
	f.e.deps.Gate = &landFlakeGate{}
	f.provider.set("fix-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "landing gate flake")
		if strings.Contains(requestText(req), "\n# Findings\n") {
			t.Error("gate flake imposed findings")
		}
		return unchangedSubmit(), nil
	})
	f.provider.set("fix-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		checkUnchangedFixPacket(t, req, head)
		return passReview(), nil
	})
	enableRelease(f)
	first := landOnce(f)
	if value := releaseValue(t, first); value.Needs != "fix" || value.AddedTask != "fix-1" || value.Gate != "fail" {
		t.Fatalf("flake did not generate fix: %s", first.Result)
	}
	// Observe the completed Task and unchanged branch before landing removes
	// the Goal branch as part of its normal cleanup.
	f.e.deps.Hosting = nil
	f.until(func() bool { return f.task("fix-1").Status == graph.Done })
	f.waitJobs()
	checkUnchangedLandFix(t, f, head)
	enableRelease(f)
	waitUnchangedFixLanding(t, f, head)
}

func TestE2ELandReviewFixUnchangedNeedsRejected(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"fixed", "rejected"} {
		t.Run(action, func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			f.deps.Limits.MaxAttempts = 1
			f.e = New(f.deps)
			prepareRelease(f)
			head := f.task("t1").MergedCommit
			findings := []agent.Finding{
				{Severity: "blocking", File: "t1.txt", Summary: "Check behavior", Reason: "Needs evidence"},
				{Severity: "blocking", File: "t1.txt", Summary: "Check scope", Reason: "Needs evidence"},
			}
			f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
				return response(toolCall("submit_review", map[string]any{"verdict": "changes_requested", "findings": findings, "summary": "Needs evidence"})), nil
			})
			f.provider.set("fix-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				requireText(t, requestText(req), "# Findings", "Check behavior", "Check scope")
				return unchangedSubmit(agent.Disposition{Finding: 1, Action: "rejected", Reason: "Behavior already correct"}, agent.Disposition{Finding: 2, Action: action, Reason: "Scope already correct"}), nil
			})
			f.provider.set("fix-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				checkUnchangedFixPacket(t, req, head)
				requireText(t, req.Items[0].Text, "# Prior findings", "1. rejected: Behavior already correct", "2. rejected: Scope already correct")
				return passReview(), nil
			})
			f.e.deps.Gate = &landFlakeGate{lands: 1}
			enableRelease(f)
			first := landOnce(f)
			if value := releaseValue(t, first); value.AddedTask != "fix-1" || len(value.Findings) != 2 {
				t.Fatal(first.Result)
			}
			if action == "fixed" {
				checkEmptyLandFix(t, f, head)
				return
			}
			f.e.deps.Hosting = nil
			f.until(func() bool { return f.task("fix-1").Status == graph.Done })
			f.waitJobs()
			checkUnchangedLandFix(t, f, head)
		})
	}
}

func TestE2EUnchangedFixNameWithoutLandOriginFails(t *testing.T) {
	t.Parallel()
	f := newFixture(t, []graph.Task{{ID: "fix-1", Touches: []string{"t1.txt"}}}, nil)
	f.deps.Limits.MaxAttempts = 1
	f.e = New(f.deps)
	f.provider.set("fix-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return unchangedSubmit(), nil
	})
	checkEmptyLandFix(t, f, f.base)
}

func checkUnchangedFixPacket(t *testing.T, req codex.Request, head string) {
	text := req.Items[0].Text
	if !strings.HasPrefix(text, "이 fix Task는 변경 없이 제출됐다.") {
		t.Errorf("missing unchanged fix header: %s", text)
	}
	requireText(t, text, "착륙 gate 실패가 재현되지 않았는지", "rejected 사유가 맞는지", "Diff: "+head+".."+head, "unchanged fix gate passed")
}

func waitUnchangedFixLanding(t *testing.T, f *fixture, head string) {
	f.until(func() bool { goal, err := f.db.Goal(f.ctx, "g1"); return err == nil && goal.LandedCommit != "" })
	f.waitJobs()
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.LandedCommit != head {
		t.Fatalf("wrong landed head: %+v %v", goal, err)
	}
	lands := runsAt(f.runs("fix-1"), "land")
	if len(lands) != 1 || lands[0].Status != "succeeded" || releaseValue(t, lands[0]).Gate != "pass" {
		t.Fatalf("fix did not trigger next landing: %+v", lands)
	}
}

func checkUnchangedLandFix(t *testing.T, f *fixture, head string) {
	task := f.task("fix-1")
	if task.Status != graph.Done || task.Attempt != 1 || task.MergedCommit != head {
		t.Fatalf("unchanged fix not done at base: %+v", task)
	}
	runs := f.runs("fix-1")
	captures := runsAt(runs, "capture")
	if len(captures) != 1 {
		t.Fatalf("capture count: %+v", captures)
	}
	checkLandFixCapture(t, captures[0], head)
	// Landing's own gate is also stored on the final Task; inspect only the
	// stages executed in the fix Task's worktree here.
	var taskRuns []store.Run
	for _, run := range runs {
		if run.Worktree == captures[0].Worktree {
			taskRuns = append(taskRuns, run)
		}
	}
	for _, stage := range []string{"gate", "review", "merge"} {
		rows := runsAt(taskRuns, stage)
		if len(rows) != 1 || rows[0].Status != "succeeded" || rows[0].CandidateCommit != head || rows[0].Round != 1 {
			t.Fatalf("wrong %s: %+v", stage, rows)
		}
	}
	if f.provider.count("fix-1/implementer") != 1 || f.provider.count("fix-1/reviewer") != 1 {
		t.Fatal("unexpected agent calls")
	}
	if got := f.gitCmd("rev-parse", "goal/g1"); got != head {
		t.Fatalf("unchanged fix moved Goal branch: %s != %s", got, head)
	}
}

func checkLandFixCapture(t *testing.T, run store.Run, head string) {
	var value struct {
		Candidate string `json:"candidate_commit"`
		Unchanged bool   `json:"unchanged"`
	}
	if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
		t.Fatal(err)
	}
	if !value.Unchanged || value.Candidate != head || run.Status != "succeeded" || run.Round != 1 || run.BaseCommit != head {
		t.Fatalf("capture not unchanged at base: %+v %+v", run, value)
	}
}

func checkEmptyLandFix(t *testing.T, f *fixture, head string) {
	f.until(func() bool { return f.task("fix-1").Status == graph.Blocked })
	f.waitJobs()
	task := f.task("fix-1")
	if task.BlockedReason != string(graph.EmptyCandidate) || task.MergedCommit != "" {
		t.Fatalf("fixed without changes accepted: %+v", task)
	}
	captures := runsAt(f.runs("fix-1"), "capture")
	if len(captures) != 1 || captures[0].Failure != graph.EmptyCandidate || captures[0].Status != "failed" {
		t.Fatalf("wrong capture failure: %+v", captures)
	}
	if f.provider.count("fix-1/reviewer") != 0 || len(runsAt(f.runs("fix-1"), "gate")) != 0 || f.gitCmd("rev-parse", "goal/g1") != head {
		t.Fatal("empty fix reached gate/review or moved Goal branch")
	}
}
