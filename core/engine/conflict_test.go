package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func newConflictFixture(t *testing.T) (*fixture, *mergedCheck) {
	return conflictFixtureFrom(t, newGitFixture)
}

func conflictFixtureFrom(t *testing.T, makeFixture fixtureMaker) (*fixture, *mergedCheck) {
	f := makeFixture(t, oneTask(), nil)
	f.setGate([]string{"go", "test", "./..."})
	g := &mergedCheck{f: f, failures: map[int]gate.CommandResult{}}
	f.e.deps.Gate = g
	f.e.deps.Limits.MaxAttempts = 1
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			f.commitNamed(map[string]string{"base.txt": "upstream\n"}, "Concurrent upstream change")
			f.moveMain("HEAD")
		} else {
			requireText(t, req.Items[0].Text, "통합 head", "충돌 해소였다", "# Conflict files", "base.txt")
		}
		return passReview(), nil
	})
	return f, g
}

func conflictRecord(t *testing.T, f *fixture) (store.Run, *mergedNext) {
	for _, run := range f.runs("t1") {
		if next := conflictContinue(run); next != nil {
			return run, next
		}
	}
	t.Fatal("missing conflict continue")
	return store.Run{}, nil
}

func checkConflictRequest(t *testing.T, f *fixture, req codex.Request) {
	run, next := conflictRecord(t, f)
	requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "# Merge conflict", "# Conflict files", "# Upstream commits", "base.txt", "Concurrent upstream change", next.Base)
	if f.task("t1").Attempt != 1 || f.task("t1").Status != graph.Running {
		t.Fatal("task changed before round")
	}
	if run.Failure != graph.MergeConflict || next.PreviousCandidate != run.CandidateCommit || next.PreviousBase != run.BaseCommit || !reflect.DeepEqual(next.Files, []string{"base.txt"}) {
		t.Fatalf("bad record: %+v %+v", run, next)
	}
	if !f.git.PendingMerge(f.ctx, run.Worktree) || f.gitCmd("-C", run.Worktree, "rev-parse", "HEAD") != next.PreviousCandidate {
		t.Fatal("merge not pending at request")
	}
	data, err := os.ReadFile(filepath.Join(run.Worktree, "base.txt"))
	if err != nil || len(conflictLines(data)) != 3 {
		t.Fatalf("no markers: %s %v", data, err)
	}
	retained := false
	for _, item := range req.Items {
		if item.Name == "write_file" && strings.Contains(item.Arguments, "candidate") {
			retained = true
		}
	}
	if !retained {
		t.Error("conversation lost")
	}
}

func TestE2EMergeConflictOpensRound(t *testing.T) {
	t.Parallel()
	for _, tree := range []string{"combined\n", "candidate\n"} {
		t.Run(strings.TrimSpace(tree), func(t *testing.T) {
			t.Parallel()
			f, g := newConflictFixture(t)
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return writeSubmit("base.txt", "candidate\n"), nil
				}
				checkConflictRequest(t, f, req)
				return writeSubmit("base.txt", tree), nil
			})
			f.done()
			run, next := conflictRecord(t, f)
			task := f.task("t1")
			if task.Attempt != 1 || task.Status != graph.Done || len(g.trees) != 0 {
				t.Fatalf("completion: %+v %+v", task, g.trees)
			}
			if parents := f.gitCmd("show", "-s", "--format=%P", task.MergedCommit); parents != next.PreviousCandidate+" "+next.Base {
				t.Fatal(parents)
			}
			runs := f.runs("t1")
			impl := runsAt(runs, "implement")
			if len(impl) != 2 || impl[1].BaseCommit != next.Base || impl[1].CandidateCommit != "" || strings.Contains(impl[1].Result, "continued_from") {
				t.Fatalf("not fresh round: %+v", impl)
			}
			if err := checkImplementOrder(runs); err != nil {
				t.Fatal(err)
			}
			if gates := runsAt(runs, "gate"); len(gates) != 2 || gates[1].BaseCommit != next.Base || gates[1].CandidateCommit != task.MergedCommit || gates[1].Worktree != run.Worktree {
				t.Fatal("merged task tree not gated")
			}
		})
	}
}

func TestCaptureRejectsLeftConflictMarkers(t *testing.T) {
	t.Parallel()
	for _, moved := range []bool{false, true} {
		t.Run(map[bool]string{false: "same_path", true: "moved_path"}[moved], func(t *testing.T) {
			t.Parallel()
			f, _ := newConflictFixture(t)
			path := "base.txt"
			if moved {
				path = "moved.md"
			}
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return writeSubmit("base.txt", "candidate\n"), nil
				}
				if n == 1 {
					run, _ := conflictRecord(t, f)
					if moved {
						if err := os.Rename(filepath.Join(run.Worktree, "base.txt"), filepath.Join(run.Worktree, path)); err != nil {
							t.Fatal(err)
						}
					}
					return submitMergedFix(), nil
				}
				requireText(t, req.Items[len(req.Items)-1].Text, "# Round 3", "# Conflict markers left", path, "1")
				captures := runsAt(f.runs("t1"), "capture")
				if captures[len(captures)-1].Failure != graph.ConflictUnresolved {
					t.Fatal("wrong failure")
				}
				run, next := conflictRecord(t, f)
				if f.gitCmd("-C", run.Worktree, "rev-parse", "HEAD") != next.PreviousCandidate {
					t.Fatal("markers committed")
				}
				return writeSubmit(path, "Title\n=======\nresolved\n"), nil
			})
			f.done()
			if f.task("t1").Attempt != 1 || len(runsAt(f.runs("t1"), "implement")) != 3 {
				t.Fatal("markers consumed attempt")
			}
		})
	}
	t.Run("marker_without_merge", func(t *testing.T) {
		t.Parallel()
		f, _ := newConflictFixture(t)
		f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
		f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return writeSubmit("document.md", "<<<<<<< a\nfirst\n=======\nsecond\n>>>>>>> b\n"), nil
			}
			requireText(t, req.Items[len(req.Items)-1].Text, "# Conflict markers left", "document.md", "1 3 5")
			return writeSubmit("document.md", "Title\n=======\ncombined\n"), nil
		})
		f.done()
		if len(runsAt(f.runs("t1"), "implement")) != 2 || f.task("t1").Attempt != 1 {
			t.Fatal("standalone markers not rejected")
		}
	})
	for _, tc := range []struct {
		text  string
		lines []int
	}{{"Title\n=======\n", nil}, {"<<<<<<< a\nx\n=======\ny\n>>>>>>> b\n", []int{1, 3, 5}}, {"<<<<<<< a\n>>>>>>> b\n", nil}, {"=======\n>>>>>>> b\n", nil}, {"<<<<<<< a\r\n=======\r\n>>>>>>> b\r\n", []int{1, 2, 3}}} {
		if got := conflictLines([]byte(tc.text)); !reflect.DeepEqual(got, tc.lines) {
			t.Fatalf("%q: %v", tc.text, got)
		}
	}
}

func seedConflictBoundary(t *testing.T, f *fixture) *attemptState {
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("base.txt", "candidate\n"), nil
	})
	a := seedMergeReady(t, f)
	err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) })
	if failure(err) != graph.MergeConflict {
		t.Fatalf("merge: %v", err)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	if f.git.PendingMerge(f.ctx, a.worktree) || f.treeHead(a.worktree) != a.candidate {
		t.Fatal("merge stage touched task worktree")
	}
	return a
}

func seedConflictStop(t *testing.T, f *fixture, a *attemptState, point string) {
	if point == "before_merge" {
		return
	}
	f.e.continueConflictRound(a)
	if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
		t.Fatal(err)
	}
	if point == "before_request" {
		return
	}
	if err := f.e.moveConflictTree(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	spec := f.e.agentSpec(f.ctx, a, "implementer")
	items := append([]codex.Item(nil), spec.Prior.Items...)
	items = append(items, codex.Item{Kind: "message", Role: "user", Text: spec.RoundMessage})
	appendRestartEvent(t, f, a.runID, "model_request", codex.Request{Items: items}, f.clock.Now())
	if point != "before_capture" {
		return
	}
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("base.txt", "candidate\n"), nil
	})
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
		t.Fatal(err)
	}
}

func TestConflictRoundRestoresAfterRestart(t *testing.T) {
	t.Parallel()
	for _, point := range []string{"before_merge", "before_request", "after_request", "before_capture"} {
		t.Run(point, func(t *testing.T) {
			t.Parallel()
			f, g := newConflictFixture(t)
			a := seedConflictBoundary(t, f)
			seedConflictStop(t, f, a, point)
			if err := f.e.interruptOpenRuns(f.ctx, a.task); err != nil {
				t.Fatal(err)
			}
			f.e = New(f.e.deps)
			restored := mustRestartConflict(t, f, a.task)
			if restored.base != a.conflictTree.Next.Base || restored.round != 2 {
				t.Fatalf("state: %+v", restored)
			}
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				heading := "# Merge conflict"
				if point == "after_request" {
					heading = "# Restart"
				}
				requireText(t, req.Items[len(req.Items)-1].Text, heading)
				if !f.git.PendingMerge(f.ctx, restored.worktree) {
					t.Fatal("no pending merge")
				}
				return writeSubmit("base.txt", "candidate\n"), nil
			})
			result := f.e.runAttempt(f.ctx, restored, false)
			if result.err != nil || result.event.Kind != graph.AttemptMerged || len(g.trees) != 0 {
				t.Fatalf("run: %+v", result)
			}
			if parents := f.gitCmd("show", "-s", "--format=%P", result.event.Commit); parents != a.conflictTree.Next.PreviousCandidate+" "+a.conflictTree.Next.Base {
				t.Fatal(parents)
			}
		})
	}
}

func mustRestartConflict(t *testing.T, f *fixture, task graph.Task) *attemptState {
	a, err := f.e.restartAttempt(f.ctx, task)
	if err != nil || a == nil {
		t.Fatalf("restart: %v", err)
	}
	return a
}

func TestConflictRoundsDoNotCountAsFixRounds(t *testing.T) {
	t.Parallel()
	t.Run("review_cap", func(t *testing.T) {
		t.Parallel()
		f, _ := conflictFixtureFrom(t, newFixture)
		original := f.provider.scripts["t1/reviewer"]
		f.provider.set("t1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return original(ctx, req, n)
			}
			if n > 1 {
				return rejectReview(1), nil
			}
			return rejectReview(), nil
		})
		f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return writeSubmit("base.txt", "candidate\n"), nil
			}
			if n == 1 {
				return writeSubmit("base.txt", "combined\n"), nil
			}
			requireText(t, req.Items[len(req.Items)-1].Text, "# Round 3", "# Findings")
			return response(toolCall("submit", map[string]any{"summary": "Checked behavior", "tests_run": []string{"fixture"}, "dispositions": []any{map[string]any{"finding": 1, "action": "rejected", "reason": "Tested behavior"}}})), nil
		})
		f.until(func() bool { return f.task("t1").Status == graph.Blocked })
		if f.task("t1").BlockedReason != "review_rejected" || len(runsAt(f.runs("t1"), "implement")) != 3 {
			t.Fatalf("wrong cap: %+v", f.runs("t1"))
		}
		ordinary, conflicts := roundCounts(f.runs("t1"), 3)
		if ordinary != 2 || conflicts != 1 {
			t.Fatalf("counts %d %d", ordinary, conflicts)
		}
		f.e = New(f.e.deps)
		restored := mustRestartConflict(t, f, f.task("t1"))
		again, count, err := f.e.attemptRoundCounts(f.ctx, restored)
		if err != nil || again != 2 || count != 1 {
			t.Fatalf("restored counts %d %d %v", again, count, err)
		}
		if err := f.e.rounds(f.ctx, restored); failure(err) != graph.ReviewRejected {
			t.Fatalf("restored cap: %v", err)
		}
		if len(runsAt(f.runs("t1"), "implement")) != 3 {
			t.Fatal("restart reopened exhausted fix round")
		}
	})
	t.Run("third_conflict_abort", func(t *testing.T) {
		t.Parallel()
		seedConflictExhausted(t)
	})
	t.Run("retry_same_attempt", testRetryConflictRounds)
	t.Run("pending_failure_abort", func(t *testing.T) {
		t.Parallel()
		f, _ := conflictFixtureFrom(t, newFixture)
		a := seedConflictBoundary(t, f)
		first := a.conflictTree.Next
		seedConflictStop(t, f, a, "after_request")
		result := f.e.fail(f.ctx, a, &agent.RunError{Failure: string(graph.BudgetExhausted), Budget: "context"})
		if result.err != nil || result.event.Failure != graph.BudgetExhausted {
			t.Fatalf("failed: %+v", result)
		}
		assertConflictAbort(t, f, a, first)
	})
}

func seedConflictExhausted(t *testing.T) *fixture {
	f, _ := conflictFixtureFrom(t, newFixture)
	a := seedConflictBoundary(t, f)
	first := a.conflictTree.Next
	seedConflictStop(t, f, a, "after_request")
	for i := 0; i < 2; i++ {
		a.submit.Summary = "Leave markers for test"
		if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
			t.Fatal(err)
		}
		err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) })
		if i == 0 {
			if failure(err) != graph.ConflictUnresolved {
				t.Fatal(err)
			}
			if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
				t.Fatal(err)
			}
			ordinary, conflicts := roundCounts(f.runs("t1"), a.round)
			if ordinary != 1 || conflicts != 2 {
				t.Fatalf("counts %d %d", ordinary, conflicts)
			}
			a = mustRestartConflict(t, f, a.task)
			if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
				t.Fatal(err)
			}
		} else {
			if failure(err) != graph.MergeConflict {
				t.Fatal(err)
			}
			result := f.e.fail(f.ctx, a, err)
			if result.err != nil || result.event.Failure != graph.MergeConflict {
				t.Fatalf("fail: %+v", result)
			}
			f.transition("t1", result.event)
		}
	}
	assertConflictAbort(t, f, a, first)
	return f
}

func testRetryConflictRounds(t *testing.T) {
	t.Parallel()
	f := seedConflictExhausted(t)
	if err := f.db.Retry(f.ctx, ref(f.task("t1")), "human", "try conflict resolution again"); err != nil {
		t.Fatal(err)
	}
	calls := 0
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		calls++
		if calls == 1 {
			return writeSubmit("base.txt", "candidate\n"), nil
		}
		requireText(t, req.Items[len(req.Items)-1].Text, "# Round 2", "# Merge conflict")
		return writeSubmit("base.txt", "combined\n"), nil
	})
	f.provider.set("t1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
	f.until(func() bool { return f.task("t1").Status == graph.Done || f.task("t1").Status == graph.Blocked })
	task := f.task("t1")
	if task.Status != graph.Done || task.Attempt != 1 || calls != 2 {
		t.Fatalf("retry failed to open first conflict round: %+v, implement calls %d", task, calls)
	}
	runs, err := f.db.Runs(f.ctx, ref(task), &task.Attempt)
	if err != nil {
		t.Fatal(err)
	}
	ordinary, conflicts := roundCounts(runs, 2)
	if ordinary != 1 || conflicts != 1 {
		t.Fatalf("retry counts %d %d; runs %+v", ordinary, conflicts, runs)
	}
}

func assertConflictAbort(t *testing.T, f *fixture, a *attemptState, first mergedNext) {
	if f.git.PendingMerge(f.ctx, a.worktree) || f.treeHead(a.worktree) != first.PreviousCandidate {
		t.Fatal("pending merge carried to salvage")
	}
	runs := f.runs("t1")
	var value attemptRunResult
	if err := json.Unmarshal([]byte(runs[len(runs)-1].Result), &value); err != nil {
		t.Fatal(err)
	}
	if value.AfterAbort == nil || value.AfterAbort.Base != first.PreviousBase || value.AfterAbort.Candidate != first.PreviousCandidate || a.base != first.PreviousBase {
		t.Fatalf("after_abort: %+v", value)
	}
	commit, base := recordedCommit(runs, 1, 0)
	if commit != first.PreviousCandidate || base != first.PreviousBase {
		t.Fatalf("selected %s %s", commit, base)
	}
	patch, err := os.ReadFile(filepath.Join(f.dir, ".theora", "salvage", "g1--t1--a1.patch"))
	if err != nil || strings.Contains(string(patch), "<<<<<<<") {
		t.Fatalf("salvage: %s %v", patch, err)
	}
}
