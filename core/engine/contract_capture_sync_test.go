package engine

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func syncFixture(t *testing.T) (*fixture, *mergedCheck) {
	f := configureSyncFixture(t, newFixture(t, oneTask(), nil))
	return f, f.e.deps.Gate.(*mergedCheck)
}

func caseCaptureSyncSkipsMergedGate(t *testing.T) {
	t.Parallel()
	synctest.Test(t, bubblecaseCaptureSyncSkipsMergedGate)
}

// The capture candidate is merged with the moved integration head, and gate and review judge the merge result.
func bubblecaseCaptureSyncSkipsMergedGate(t *testing.T) {

	f, g := syncFixture(t)
	var head string
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		head = moveSyncHead(f, "upstream.txt", "new\n")
		return writeSubmit("t1.txt", "candidate\n"), nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		captures := runsAt(f.runs("T-1"), "capture")
		var value attemptRunResult
		if len(captures) != 1 || json.Unmarshal([]byte(captures[0].Result), &value) != nil || value.Synced == nil || value.Synced.Base != head {
			t.Fatalf("no synced result: %+v", captures)
		}
		requireText(t, req.Items[0].Text, "Diff: "+head+".."+value.Synced.Candidate)
		// The candidate checks and the review run on the synced candidate before its gate.
		if reviews := runsAt(f.runs("T-1"), "review"); len(reviews) != 1 || reviews[0].CandidateCommit != value.Synced.Candidate {
			t.Fatal("final tree not reviewed")
		}
		return passReview(), nil
	})
	f.done()
	if len(g.trees) != 0 {
		t.Fatal("merge tree gate opened")
	}
	gates := runsAt(f.runs("T-1"), "gate")
	if len(gates) != 1 || gates[0].Status != "succeeded" {
		t.Fatalf("candidate gate did not run after review: %+v", gates)
	}
	run := runsAt(f.runs("T-1"), "capture")[0]
	var value attemptRunResult
	if err := json.Unmarshal([]byte(run.Result), &value); err != nil || value.Synced == nil {
		t.Fatalf("synced tree missing: %s %v", run.Result, err)
	}
	merged := f.task("T-1").MergedCommit
	if run.BaseCommit != f.base || value.Synced.Base != head || value.Synced.Candidate != merged {
		t.Fatalf("sync %+v from %s merged %s", value.Synced, run.BaseCommit, merged)
	}
	if parents := f.parents(merged); len(parents) != 2 || parents[1] != head || parents[0] == head {
		t.Fatalf("merged parents %v for sync %+v", parents, value.Synced)
	}
}

func caseEmptySyncedCapture(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"same-commit", "same-content", "main-moved-again", "comparison-error"} {
		t.Run(state, parallelFixtureBubble(func(t *testing.T) {
			f, g := syncFixture(t)
			prepareAttemptChoices(t, f)
			_, a := seedTaskImplementRun(t, f, "T-1")
			if state != "same-commit" {
				syncUnchangedWorktree(t, f, a)
			}
			f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
				if state == "main-moved-again" {
					moveSyncHead(f, "later.txt", "later main\n")
				}
				return response(laneTerminal("submit")), nil
			})
			designOK(t, f.e.implement(f.ctx, a))
			designOK(t, f.e.closeStage(f.ctx, a, nil, ""))
			cause := errors.New("content comparison failed")
			if state == "comparison-error" {
				f.e.deps.Git = contentErrorGit{Git: f.git, err: cause}
			}
			a.entry = "capture"
			out := f.e.runAttempt(f.ctx, a, false)
			if out.err != nil {
				t.Fatal(out.err)
			}
			want := graph.EmptyCandidate
			if state == "comparison-error" {
				want = graph.InternalError
			}
			runs := f.runs("T-1")
			captures := runsAt(runs, "capture")
			if len(captures) != 1 || captures[0].Status != "failed" || captures[0].Failure != want {
				t.Fatalf("empty submission was accepted: %+v", runs)
			}
			if state == "comparison-error" {
				requireText(t, captures[0].Result, cause.Error())
			}
			for _, stage := range []string{"review", "gate", "merge"} {
				if len(runsAt(runs, stage)) != 0 {
					t.Fatal("empty submission reached "+stage, runs)
				}
			}
			if len(g.trees) != 0 || f.provider.count("T-1/reviewer") != 0 {
				t.Fatal("empty submission reached checks, review or gate", runs)
			}
			if f.provider.count("T-1/implementer") != 1 || a.candidate != "" {
				t.Fatal("empty submission continued the round or adopted a candidate")
			}
		}))
	}
}

// Opening synchronization makes a merge commit with the new base's contents, without a Task change.
func syncUnchangedWorktree(t *testing.T, f *fixture, a *attemptState) string {
	t.Helper()
	base := moveSyncHead(f, "upstream.txt", "opening sync\n")
	designOK(t, f.e.syncOpeningImplement(f.ctx, a))
	head := f.treeHead(a.worktree)
	files, err := f.git.ChangedFiles(f.ctx, base, head)
	if err != nil || a.base != base || head == base || len(files) != 0 || a.candidate != "" {
		t.Fatalf("not an unaccepted content-identical merge: base=%s head=%s candidate=%s files=%v err=%v", a.base, head, a.candidate, files, err)
	}
	return head
}

func requireCapturedCandidate(t *testing.T, run store.Run, round int, candidate string) {
	t.Helper()
	var result attemptRunResult
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatal(err)
	}
	if run.Status != "succeeded" || run.Round != round || result.CandidateCommit != candidate {
		t.Fatalf("capture did not retain candidate %s in round %d: %+v", candidate, round, run)
	}
}

type contentErrorGit struct {
	Git
	err error
}

func (g contentErrorGit) ChangedFiles(context.Context, string, string) ([]string, error) {
	return nil, g.err
}
