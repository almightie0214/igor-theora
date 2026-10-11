package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/release"
)

func TestSettingsReloadLandGate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	addLandGoal(t, f)
	enableRelease(f)
	calls := 0
	f.e.deps.Gate = inspectLandGate{t: t, check: func(string) { calls++ }}
	rn := f.e.releaser()
	if rn.SkipGate {
		t.Fatal("initial land gate disabled")
	}
	// The admitted runner keeps its value even if settings change before gate.
	s := f.e.settings()
	s.Limits.LandGate = false
	useSettings(f, s)
	f.e.reloadSettings(f.ctx)
	if err := rn.Release(f.ctx, release.Target{Task: f.task("t1"), Head: f.task("t1").MergedCommit}, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	if value := releaseValue(t, releaseRuns(f)[0]); value.Gate != "pass" || calls != 1 {
		t.Fatal("active run changed with settings", value, calls)
	}
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "착륙 gate 꺼짐(limits.land_gate=false), Task gate 결과만 있다")
		if got := f.gitCmd("-C", f.e.releaser().Path(), "rev-parse", "HEAD"); got != f.gitCmd("rev-parse", "goal/g2") {
			t.Error("review did not get candidate checkout", got)
		}
		return passReview(), nil
	})
	next := f.e.releaser()
	target, ok, err := next.Next(f.ctx, false)
	if err != nil || !ok || target.Task.GoalID != "g2" {
		t.Fatal(target, ok, err)
	}
	if err := next.Release(f.ctx, target, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	checkReloadedLand(t, f, calls)
	// Reloading true also restores gate for the next admission.
	s.Limits.LandGate = true
	useSettings(f, s)
	f.e.reloadSettings(f.ctx)
	if f.e.releaser().SkipGate {
		t.Fatal("gate not re-enabled")
	}
}

func checkReloadedLand(t *testing.T, f *fixture, calls int) {
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "g2", ID: "t2"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	land := runsAt(runs, "land")
	if len(land) != 1 || releaseValue(t, land[0]).Gate != "skipped" || calls != 1 {
		t.Fatal("next land did not use new setting", land, calls)
	}
	goal, err := f.db.Goal(f.ctx, "g2")
	if err != nil || goal.LandedCommit == "" || f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main") != goal.LandedCommit {
		t.Fatal("next land did not push", goal, err)
	}
}

func TestLandDisabledGateReviewReadsSyncedCandidate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	moveRemoteMain(f, "external.txt")
	f.e.deps.Limits.LandGate = false
	calls := 0
	f.e.deps.Gate = inspectLandGate{t: t, check: func(string) { calls++ }}
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			requireText(t, req.Items[0].Text, "착륙 gate 꺼짐(limits.land_gate=false), Task gate 결과만 있다")
			external := toolCall("read_file", map[string]any{"path": "external.txt"})
			external.CallID = "external"
			candidate := toolCall("read_file", map[string]any{"path": "t1.txt"})
			candidate.CallID = "candidate"
			return response(toolCall("diff", map[string]any{}), external, candidate), nil
		}
		checkDisabledReviewTools(t, req)
		return passReview(), nil
	})
	enableRelease(f)
	run := waitRelease(f, 1)
	value := releaseValue(t, run)
	if run.Status != "succeeded" || value.Gate != "skipped" || !value.Synced || value.MergedCommit == "" || calls != 0 {
		t.Fatal("disabled gate changed review or push", run, calls)
	}
	if f.provider.count("/reviewer") != 2 || f.gitCmd("--git-dir="+f.fixtureRemote, "rev-parse", "main") != value.MergedCommit {
		t.Fatal("review tools or push did not complete")
	}
	assertReleaseTreeGone(t, f)
}

func checkDisabledReviewTools(t *testing.T, req codex.Request) {
	outputs := map[string]string{}
	for _, item := range req.Items {
		if item.Kind == "function_call_output" {
			outputs[item.CallID] = item.Output
		}
	}
	for id, want := range map[string]string{"diff": "+implemented", "external": "1: external main change", "candidate": "1: implemented"} {
		if !strings.Contains(outputs[id], want) || strings.Contains(outputs[id], "tool_error:") {
			t.Fatalf("review tool %s output = %q; want %q", id, outputs[id], want)
		}
	}
}

func TestLandRestartAfterPushWithSkippedGate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	prepareRelease(f)
	head := f.task("t1").MergedCommit
	h := enableRelease(f)
	f.e.deps.Limits.LandGate = false
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	f.e.deps.Git = stoppedPushGit{Git: f.git, cancel: cancel}
	rn := f.e.releaser()
	if err := rn.Release(ctx, release.Target{Task: f.task("t1"), Head: head}, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	checkPushBoundary(t, f, head)
	if releaseValue(t, releaseRuns(f)[0]).Gate != "skipped" {
		t.Fatal("interrupted run lost skipped gate")
	}
	gates := len(runsAt(f.runs("t1"), "gate"))
	// Current settings now enable gate; completion must use the prior run value.
	f.deps.Limits.LandGate = true
	f.deps.Hosting = mergedHosting{h}
	reopenLand(t, f)
	f.e.deps.Gate = inspectLandGate{t: t, check: func(string) { t.Error("restarted landing called gate") }}
	run := waitRelease(f, 2)
	value := releaseValue(t, run)
	goal, err := f.db.Goal(f.ctx, "g1")
	if err != nil || goal.LandedCommit != head || run.Status != "succeeded" || value.MergedCommit != head || value.Gate != "skipped" {
		t.Fatal("skipped landing not completed", goal, run, err)
	}
	if len(runsAt(f.runs("t1"), "gate")) != gates || f.provider.count("/reviewer") != 1 {
		t.Fatal("restarted landing repeated gate or review")
	}
	if _, exists, err := f.git.BranchHead(f.ctx, "goal/g1"); err != nil || exists {
		t.Fatal("Goal branch not deleted", err)
	}
	_, comment := h.snapshot()
	requireText(t, comment, "## Verdict: PASS", "착륙 gate 꺼짐(limits.land_gate=false), Task gate 결과만 있다")
	assertReleaseTreeGone(t, f)
}
