package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
	"testing/synctest"
)

func submitMergedFix() codex.Response {
	return response(toolCall("submit", map[string]any{"summary": "TestChanged is unrelated to candidate behavior; retry unchanged", "tests_run": []string{"fixture"}, "dispositions": []any{}}))
}

func caseMergedGateFailureContinuesAttempt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseMergedGateFailureContinuesAttempt)
}

func bubblecaseMergedGateFailureContinuesAttempt(t *testing.T) {

	f, g := newMergedFix(t)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("changed/file.go", "candidate\n"), nil
		}
		if err := checkMergedRequest(t, f, req, true); err != nil {
			return codex.Response{}, err
		}
		return submitMergedFix(), nil
	})
	f.done()
	assertMergedFixDone(t, f, g)
	impl := runsAt(f.runs("t1"), "implement")
	if len(impl) != 2 || impl[1].Round != 2 || strings.Contains(impl[1].Result, "continued_from") {
		t.Fatal("not a fresh-budget fix round")
	}
}

func newMergedFix(t *testing.T) (*fixture, *mergedCheck) {
	f, g := newMergedCheck(t, goPackageFailure("--- FAIL: TestChanged\nFAIL\texample.org/project/changed\t0.100s\n", ""), "changed/file.go")
	return mergedFixFixture(t, f, g)
}

func mergedFixFixture(t *testing.T, f *fixture, g *mergedCheck) (*fixture, *mergedCheck) {
	f.e.deps.Limits.MaxFixRounds = 2
	f.deps = f.e.deps
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			f.write("external.txt", "new head\n")
			f.commit(nil)
			f.moveMain("HEAD")
		} else {
			merge, next, err := mergedFixRecord(t, f)
			if err != nil {
				return codex.Response{}, err
			}
			requireText(t, req.Items[0].Text, "base_commit: "+next.Base, "Diff: "+next.Base+".."+next.Candidate)
			if packetValue(req.Items[0].Text, "base_commit: ") == merge.BaseCommit {
				t.Error("review used old packet base")
			}
		}
		return passReview(), nil
	})
	return f, g
}

func mergedFixRecord(t *testing.T, f *fixture) (store.Run, *mergedNext, error) {
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: f.goalID, ID: "t1"}, nil)
	merges := runsAt(runs, "merge")
	if err != nil || len(merges) == 0 {
		err := fmt.Errorf("missing merge: %v", err)
		t.Error(err)
		return store.Run{}, nil, err
	}
	next := mergeContinue(merges[0])
	if next == nil {
		err := fmt.Errorf("merge missing continue: %+v", merges[0])
		t.Error(err)
		return store.Run{}, nil, err
	}
	return merges[0], next, nil
}

func checkMergedRequest(t *testing.T, f *fixture, req codex.Request, fresh bool) error {
	merge, next, err := mergedFixRecord(t, f)
	if err != nil {
		return err
	}
	task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: f.goalID, ID: "t1"})
	if err != nil {
		t.Error(err)
		return err
	}
	if task.Attempt != 1 || task.Status != graph.Running {
		t.Errorf("task changed: %+v", task)
	}
	head, err := f.git.WorktreeHead(f.ctx, merge.Worktree)
	if err != nil {
		t.Error(err)
		return err
	}
	if head != next.Candidate {
		t.Error("implement did not move to merged tree")
	}
	checkMergedPacket(t, req, fresh, merge, next)
	head, ok, err := f.git.BranchHead(f.ctx, "main")
	if err != nil || !ok {
		err = fmt.Errorf("main branch missing: exists=%t err=%v", ok, err)
		t.Error(err)
		return err
	}
	if head != next.Base {
		t.Error("unchecked merged tree advanced main")
	}
	return nil
}

func checkMergedPacket(t *testing.T, req codex.Request, fresh bool, merge store.Run, next *mergedNext) {
	text := req.Items[len(req.Items)-1].Text
	if fresh {
		requireText(t, text, "# Round 2", "# Merged tree", merge.BaseCommit[:12], next.Base[:12], next.Candidate[:12], "base_commit`은 `"+next.Base, "# Gate output", "TestChanged")
		if strings.Contains(text, "# Findings") || strings.Contains(text, "# Restart") {
			t.Error("merged fix has wrong obligations")
		}
	} else {
		requireText(t, text, "# Restart")
	}
	requireText(t, requestText(req), "# Goal", "# Merged tree")
	retainedCall := false
	for _, item := range req.Items {
		if item.Name == "write_file" && strings.Contains(item.Arguments, "changed/file.go") {
			retainedCall = true
		}
	}
	if !retainedCall {
		t.Error("fix round discarded the implementer conversation")
	}
}

func assertMergedFixDone(t *testing.T, f *fixture, g *mergedCheck) {
	merge, next, err := mergedFixRecord(t, f)
	if err != nil {
		t.Fatal(err)
	}
	runs := f.runs("t1")
	if merge.Failure != graph.MergedGateFailed || len(g.trees) != 1 || f.task("t1").Attempt != 1 || f.task("t1").MergedCommit != next.Candidate {
		t.Fatalf("wrong completion: %+v %+v", f.task("t1"), runs)
	}
	checkMergedFixRows(t, runs, merge, next)
	if f.parents(next.Candidate)[0] != next.Base || f.parents(next.Candidate)[1] != merge.CandidateCommit {
		t.Error("wrong merge parents")
	}
}

func checkMergedFixRows(t *testing.T, runs []store.Run, merge store.Run, next *mergedNext) {
	captures, gates, reviews, merges := runsAt(runs, "capture"), runsAt(runs, "gate"), runsAt(runs, "review"), runsAt(runs, "merge")
	if len(captures) != 2 || len(gates) != 3 || len(reviews) != 2 || len(merges) != 2 {
		t.Fatalf("stages repeated or skipped: %+v", runs)
	}
	if gates[1].ID != next.GateRun || integrationGate(gates[2]) || gates[2].BaseCommit != next.Base || gates[2].CandidateCommit != next.Candidate || merges[1].ID <= gates[2].ID || gates[2].Status != "succeeded" {
		t.Fatal("changed base did not reopen candidate gate before review and merge")
	}
	var capture attemptRunResult
	if err := json.Unmarshal([]byte(captures[1].Result), &capture); err != nil || capture.CandidateCommit != next.Candidate {
		t.Error("unchanged capture lost merged commit")
	}
}

func seedMergeReady(t *testing.T, f *fixture) *attemptState {
	_, a := seedTaskImplementRun(t, f, "t1")
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	a.entry = "capture"
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	return a
}
