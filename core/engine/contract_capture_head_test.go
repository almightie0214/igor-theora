package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseImplementerHead(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"committed", "partly_committed", "reset_write", "unchanged"} {
		t.Run(kind, parallelFixtureBubble(func(t *testing.T) { checkImplementerHead(t, kind) }))
	}
	t.Run("reset_restart", parallelFixtureBubble(checkImplementerResetRestart))
	t.Run("orphan", parallelFixtureBubble(checkImplementerOrphan))
	t.Run("first_committed", parallelFixtureBubble(checkImplementerFirstCommit))
}

func rejectFirstHeadReview(f *fixture) {
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passReview(1), nil
	})
}

func checkImplementerHead(t *testing.T, kind string) {
	f := newFixture(t, oneTask(), nil)
	rejectFirstHeadReview(f)
	path, _ := f.e.taskTree(f.task("T-1"), 1)
	var committed string
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "initial\n"), nil
		}
		if kind == "unchanged" {
			return rejectedFindingSubmit(), nil
		}
		if kind == "reset_write" {
			f.resetTree(path, f.base)
		}
		if err := os.WriteFile(filepath.Join(path, "t1.txt"), []byte("fixed\n"), 0600); err != nil {
			return codex.Response{}, err
		}
		if kind == "committed" || kind == "partly_committed" {
			committed = f.captureTree(path)
		}
		if kind == "partly_committed" {
			if err := os.WriteFile(filepath.Join(path, "extra.txt"), []byte("extra\n"), 0600); err != nil {
				return codex.Response{}, err
			}
		}
		return rejectedFindingSubmit(), nil
	})
	f.done()
	runs := f.runs("T-1")
	captures, reviews := runsAt(runs, "capture"), runsAt(runs, "review")
	if len(captures) != 2 || len(reviews) != 2 {
		t.Fatalf("want two capture/review rounds: %+v", runs)
	}
	candidate := reviews[1].CandidateCommit
	wantBody := "fixed\n"
	switch kind {
	case "committed":
		if candidate != committed {
			t.Errorf("review candidate = %s, implementer commit = %s", candidate, committed)
		}
	case "partly_committed":
		if parents := f.parents(candidate); !reflect.DeepEqual(parents, []string{committed}) {
			t.Errorf("candidate parents = %v, want implementer commit %s", parents, committed)
		}
		if got := f.fileAt(f.task("T-1").MergedCommit, "extra.txt"); got != "extra\n" {
			t.Errorf("uncommitted file did not land: %q", got)
		}
	case "reset_write":
		if parents := f.parents(candidate); !reflect.DeepEqual(parents, []string{f.base}) {
			t.Errorf("reset candidate parents = %v, want base %s", parents, f.base)
		}
	case "unchanged":
		candidate = reviews[0].CandidateCommit
		wantBody = "initial\n"
		if reviews[1].CandidateCommit != candidate {
			t.Errorf("unchanged review lost prior candidate: %+v", reviews)
		}
	}
	checkHeadCapture(t, captures[1], 2, candidate, kind == "unchanged")
	if got := f.fileAt(f.task("T-1").MergedCommit, "t1.txt"); got != wantBody {
		t.Errorf("merged file = %q, want %q", got, wantBody)
	}
	if f.task("T-1").Attempt != 1 {
		t.Fatal("capture consumed an attempt", f.task("T-1"))
	}
}

func checkHeadCapture(t *testing.T, run store.Run, round int, candidate string, unchanged bool) {
	t.Helper()
	requireCapturedCandidate(t, run, round, candidate)
	var result map[string]any
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatal(err)
	}
	value, present := result["unchanged"]
	if unchanged && (!present || value != true) || !unchanged && present {
		t.Errorf("capture unchanged = %v (present %t), want %t: %s", value, present, unchanged, run.Result)
	}
}

func checkImplementerFirstCommit(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	path, _ := f.e.taskTree(f.task("T-1"), 1)
	var committed string
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		if err := os.WriteFile(filepath.Join(path, "t1.txt"), []byte("first committed\n"), 0600); err != nil {
			return codex.Response{}, err
		}
		committed = f.captureTree(path)
		return response(toolCall("submit", map[string]any{"summary": "Committed implementation", "tests_run": []string{}})), nil
	})
	f.done()
	captures, reviews := runsAt(f.runs("T-1"), "capture"), runsAt(f.runs("T-1"), "review")
	if len(captures) != 1 || len(reviews) != 1 || reviews[0].CandidateCommit != committed {
		t.Fatal("first implementer commit not reviewed", f.runs("T-1"))
	}
	checkHeadCapture(t, captures[0], 1, committed, false)
	if got := f.fileAt(f.task("T-1").MergedCommit, "t1.txt"); got != "first committed\n" {
		t.Errorf("first committed contents did not land: %q", got)
	}
}

func checkImplementerOrphan(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	rejectFirstHeadReview(f)
	path, _ := f.e.taskTree(f.task("T-1"), 1)
	var orphan string
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "initial\n"), nil
		}
		orphan = f.orphanCommit(map[string]string{"t1.txt": "orphan\n"})
		f.resetTree(path, orphan)
		return rejectedFindingSubmit(), nil
	})
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("T-1"), nil)
	cause := f.e.runAttemptStages(f.ctx, a, true)
	if failure(cause) != graph.EmptyCandidate {
		t.Fatalf("orphan capture = %v, want empty_candidate", cause)
	}
	designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	runs := f.runs("T-1")
	captures := runsAt(runs, "capture")
	if len(captures) != 2 || captures[1].Round != 2 || captures[1].Failure != graph.EmptyCandidate || captures[1].Status != "failed" {
		t.Fatalf("orphan capture not recorded as failed: %+v", runs)
	}
	var result map[string]any
	designOK(t, json.Unmarshal([]byte(captures[1].Result), &result))
	if result["head"] != orphan || result["base"] != f.base || result["rejected"] != "head_without_base" {
		t.Errorf("orphan rejection lacks provenance: %s", captures[1].Result)
	}
	for _, stage := range []string{"review", "gate", "merge"} {
		for _, run := range runsAt(runs, stage) {
			if run.Round == 2 || run.CandidateCommit == orphan {
				t.Errorf("orphan reached %s: %+v", stage, run)
			}
		}
	}
	if f.remoteHead() != f.base {
		t.Fatal("orphan capture advanced main")
	}
}

func checkImplementerResetRestart(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.base = f.commit(map[string]string{"t1.txt": "base contents\n"})
	f.moveMain(f.base)
	f.e = New(f.deps)
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	path, _ := f.e.taskTree(f.task("T-1"), 1)
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		if n == 1 {
			return rejectReview(1), nil
		}
		return passPacketReview(req), nil
	})
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("t1.txt", "initial\n"), nil
		}
		if n == 1 {
			f.resetTree(path, f.base)
			return rejectedFindingSubmit(), nil
		}
		requireText(t, requestText(req), "# Round 3")
		if n == 2 {
			cancel()
			return codex.Response{}, ctx.Err()
		}
		return rejectedFindingSubmit(), nil
	})
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("T-1"), nil)
	cause := f.e.runAttemptStages(ctx, a, true)
	if !errors.Is(cause, context.Canceled) || a.round != 3 {
		t.Fatalf("did not interrupt third implementer request: round %d, %v", a.round, cause)
	}
	designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
	f.e = New(f.deps)
	f.done()
	runs := f.runs("T-1")
	captures, reviews := runsAt(runs, "capture"), runsAt(runs, "review")
	if len(captures) != 3 || len(reviews) != 3 {
		t.Fatalf("restart did not recapture base candidate: %+v", runs)
	}
	checkHeadCapture(t, captures[1], 2, f.base, false)
	checkHeadCapture(t, captures[2], 3, f.base, true)
	if reviews[1].CandidateCommit != f.base || reviews[2].CandidateCommit != f.base {
		t.Errorf("reset candidate not retained through restart: %+v", reviews)
	}
	if task := f.task("T-1"); task.Status != graph.Done || task.Attempt != 1 {
		t.Fatalf("reset restart did not finish same attempt: %+v", task)
	}
	if got := f.fileAt(f.remoteHead(), "t1.txt"); got != "base contents\n" {
		t.Errorf("initial candidate landed after reset: %q", got)
	}
}
