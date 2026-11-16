package engine

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func caseCaptureRejectsLeftConflictMarkers(t *testing.T) {
	t.Parallel()
	for _, moved := range []bool{false, true} {
		t.Run(map[bool]string{false: "same_path", true: "moved_path"}[moved], parallelFixtureBubble(func(t *testing.T) {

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
				if f.treeHead(run.Worktree) != next.PreviousCandidate {
					t.Fatal("markers committed")
				}
				return writeSubmit(path, "Title\n=======\nresolved\n"), nil
			})
			f.done()
			if f.task("t1").Attempt != 1 || len(runsAt(f.runs("t1"), "implement")) != 3 {
				t.Fatal("markers consumed attempt")
			}
		}))
	}
	t.Run("marker_without_merge", parallelFixtureBubble(func(t *testing.T) {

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
	}))
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"committed_markers", checkCommittedMarkers},
		{"committed_marker_first", checkCommittedMarkerFirst},
		{"reset_marker_commit", checkResetMarkerCommit},
		{"clean_merge_marker", checkCleanMergeMarker},
		{"conflict_prior_restart", checkConflictPriorRestart},
		{"committed_merge", checkCommittedMerge},
		{"marker_limit", checkCommittedMarkerLimit},
	} {
		t.Run(tc.name, parallelFixtureBubble(tc.run))
	}
	for _, tc := range []struct {
		text  string
		lines []int
	}{{"Title\n=======\n", nil}, {"<<<<<<< a\nx\n=======\ny\n>>>>>>> b\n", []int{1, 3, 5}}, {"<<<<<<< a\n>>>>>>> b\n", nil}, {"=======\n>>>>>>> b\n", nil}, {"<<<<<<< a\r\n=======\r\n>>>>>>> b\r\n", []int{1, 2, 3}}} {
		if got := conflictLines([]byte(tc.text)); !reflect.DeepEqual(got, tc.lines) {
			t.Fatalf("%q: %v", tc.text, got)
		}
	}
}

const committedMarkerBody = "<<<<<<< ours\nfirst\n=======\nsecond\n>>>>>>> theirs\n"

func conflictImplementRun(f *fixture) store.Run {
	runs := runsAt(f.runs("t1"), "implement")
	return runs[len(runs)-1]
}

func writeConflictTree(t *testing.T, path, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(path, name), []byte(body), 0600); err != nil {
		t.Error(err)
	}
}

func requireMarkerCapture(t *testing.T, f *fixture, req codex.Request, name string) {
	t.Helper()
	requireText(t, req.Items[len(req.Items)-1].Text, "# Conflict markers left", name)
	captures := runsAt(f.runs("t1"), "capture")
	if len(captures) == 0 || captures[len(captures)-1].Failure != graph.ConflictUnresolved {
		t.Errorf("missing marker rejection: %+v", captures)
	}
	for _, run := range f.runs("t1") {
		if run.Failure == graph.InternalError {
			t.Errorf("marker round failed before implementation: %+v", run)
		}
	}
}

func requireMarkerFreeDone(t *testing.T, f *fixture, name string, attempt int) {
	t.Helper()
	task := f.task("t1")
	if task.Status != graph.Done || task.Attempt != attempt {
		t.Fatalf("wrong completion: %+v", task)
	}
	if got := f.fileAt(task.MergedCommit, name); strings.Contains(got, "<<<<<<<") || len(conflictLines([]byte(got))) != 0 {
		t.Fatalf("markers landed: %s", got)
	}
}

func checkCommittedMarkers(t *testing.T) {
	f, _ := newConflictFixture(t)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return writeSubmit("base.txt", "candidate\n"), nil
		case 1:
			run := conflictImplementRun(f)
			if !f.git.PendingMerge(f.ctx, run.Worktree) {
				t.Error("fixture did not reach an open conflict merge")
			}
			f.captureTree(run.Worktree)
			return submitMergedFix(), nil
		default:
			requireMarkerCapture(t, f, req, "base.txt")
			return writeSubmit("base.txt", "resolved\n"), nil
		}
	})
	f.done()
	requireMarkerFreeDone(t, f, "base.txt", 1)
}

// Interruption leaves the request's persisted run available to the new engine.
func restartMarkerAttempt(t *testing.T, f *fixture, stop *context.CancelFunc) *attemptState {
	t.Helper()
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	*stop = cancel
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("t1"), nil)
	err := f.e.runAttemptStages(ctx, a, true)
	if ctx.Err() == nil {
		t.Fatalf("request did not interrupt: %v; runs=%+v", err, f.runs("t1"))
	}
	designOK(t, f.e.closeStage(f.ctx, a, ctx.Err(), ""))
	f.e = New(f.deps)
	prior, err := f.e.resume(f.ctx, f.task("t1"))
	if err != nil || prior == nil || prior.entry != "capture" {
		t.Fatalf("capture restart missing: %+v %v", prior, err)
	}
	return prior
}

func finishMarkerRestart(t *testing.T, f *fixture, prior *attemptState) {
	t.Helper()
	out := f.e.runAttempt(f.ctx, prior, false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("restart did not merge: %+v; runs=%+v", out, f.runs("t1"))
	}
	f.transition("t1", out.event)
}

func checkCommittedMarkerFirst(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	var stop context.CancelFunc
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			run := conflictImplementRun(f)
			writeConflictTree(t, run.Worktree, "t1.txt", committedMarkerBody)
			f.captureTree(run.Worktree)
			return submitMergedFix(), nil
		case 1:
			requireMarkerCapture(t, f, req, "t1.txt")
			if run := conflictImplementRun(f); run.CandidateCommit != "" {
				t.Errorf("unvalidated marker head became prior candidate: %+v", run)
			}
			stop()
			return codex.Response{}, context.Canceled
		default:
			requireMarkerCapture(t, f, req, "t1.txt")
			return writeSubmit("t1.txt", "resolved\n"), nil
		}
	})
	prior := restartMarkerAttempt(t, f, &stop)
	if prior.candidate != "" {
		t.Errorf("restart invented a candidate before successful capture: %s", prior.candidate)
	}
	finishMarkerRestart(t, f, prior)
	captures := runsAt(f.runs("t1"), "capture")
	if len(captures) != 3 || captures[0].Failure != graph.ConflictUnresolved || captures[1].Failure != graph.ConflictUnresolved {
		t.Fatalf("restart lost committed marker rejection: %+v", captures)
	}
	requireMarkerFreeDone(t, f, "t1.txt", 1)
}

func markerReviewFix(f *fixture) {
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passPacketReview(req), nil
	})
}

func checkResetMarkerCommit(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	markerReviewFix(f)
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return writeSubmit("t1.txt", "candidate\n"), nil
		case 1:
			run := conflictImplementRun(f)
			f.resetTree(run.Worktree, f.base)
			writeConflictTree(t, run.Worktree, "t1.txt", committedMarkerBody)
			f.captureTree(run.Worktree)
			return rejectedFindingSubmit(), nil
		default:
			requireMarkerCapture(t, f, req, "t1.txt")
			return writeSubmit("t1.txt", "resolved\n"), nil
		}
	})
	f.done()
	requireMarkerFreeDone(t, f, "t1.txt", 1)
}

func rejectedFindingSubmit() codex.Response {
	return response(toolCall("submit", map[string]any{"summary": "Fixture finding does not apply", "tests_run": []string{"fixture"}, "dispositions": []any{map[string]any{"finding": 1, "action": "rejected", "reason": "Fixture evidence"}}}))
}

func checkCleanMergeMarker(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	parent := f.base
	f.base = f.commit(map[string]string{"upstream.txt": "upstream\n"})
	f.moveMain(f.base)
	markerReviewFix(f)
	var marker string
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return writeSubmit("t1.txt", "candidate\n"), nil
		case 1:
			run := conflictImplementRun(f)
			f.resetTree(run.Worktree, parent)
			writeConflictTree(t, run.Worktree, "marker.txt", committedMarkerBody)
			marker = f.captureTree(run.Worktree)
			return rejectedFindingSubmit(), nil
		case 2:
			requireMarkerCapture(t, f, req, "marker.txt")
			run := conflictImplementRun(f)
			head := f.treeHead(run.Worktree)
			if head == marker || !reflect.DeepEqual(f.parents(head), []string{marker, f.base}) {
				t.Errorf("fixture did not cleanly merge base into marker head: %s %v", head, f.parents(head))
			}
			return submitMergedFix(), nil
		default:
			requireMarkerCapture(t, f, req, "marker.txt")
			return writeSubmit("marker.txt", "resolved\n"), nil
		}
	})
	f.done()
	captures := runsAt(f.runs("t1"), "capture")
	if len(captures) != 4 || captures[1].Failure != graph.ConflictUnresolved || captures[2].Failure != graph.ConflictUnresolved {
		t.Fatalf("clean merge bypassed marker capture: %+v", captures)
	}
	requireMarkerFreeDone(t, f, "marker.txt", 1)
}

func checkConflictPriorRestart(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	var stop context.CancelFunc
	markerReviewFix(f)
	var candidate string
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return writeSubmit("t1.txt", "candidate\n"), nil
		case 1:
			run := conflictImplementRun(f)
			candidate = run.CandidateCommit
			writeConflictTree(t, run.Worktree, "t1.txt", committedMarkerBody)
			f.captureTree(run.Worktree)
			return rejectedFindingSubmit(), nil
		default:
			requireMarkerCapture(t, f, req, "t1.txt")
			run := conflictImplementRun(f)
			if run.CandidateCommit != candidate {
				t.Errorf("conflict implement lost prior: got %s want %s", run.CandidateCommit, candidate)
			}
			f.resetTree(run.Worktree, f.base)
			stop()
			return codex.Response{}, context.Canceled
		}
	})
	prior := restartMarkerAttempt(t, f, &stop)
	if prior.candidate != candidate {
		t.Errorf("restart lost prior candidate: %s want %s", prior.candidate, candidate)
	}
	finishMarkerRestart(t, f, prior)
	captures := runsAt(f.runs("t1"), "capture")
	last := captures[len(captures)-1]
	var result attemptRunResult
	designOK(t, json.Unmarshal([]byte(last.Result), &result))
	if last.CandidateCommit != candidate || result.CandidateCommit != f.base || last.Failure != "" {
		t.Fatalf("recapture did not classify base using prior: %+v result=%+v", last, result)
	}
	if f.task("t1").Attempt != 1 || f.task("t1").MergedCommit != f.base {
		t.Fatalf("base candidate did not finish same attempt: %+v", f.task("t1"))
	}
}

func checkCommittedMerge(t *testing.T) {
	f, _ := newConflictFixture(t)
	var committed string
	var parents []string
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return writeSubmit("base.txt", "candidate\n"), nil
		}
		run := conflictImplementRun(f)
		_, next := conflictRecord(t, f)
		parents = []string{next.PreviousCandidate, next.Base}
		writeConflictTree(t, run.Worktree, "base.txt", "resolved\n")
		committed = f.captureTree(run.Worktree)
		return submitMergedFix(), nil
	})
	f.done()
	captures := runsAt(f.runs("t1"), "capture")
	last := captures[len(captures)-1]
	var result map[string]any
	designOK(t, json.Unmarshal([]byte(last.Result), &result))
	if result["candidate_commit"] != committed || result["unchanged"] != nil || !reflect.DeepEqual(f.parents(committed), parents) {
		t.Fatalf("committed merge was not adopted: result=%v parents=%v want=%v", result, f.parents(committed), parents)
	}
	requireMarkerFreeDone(t, f, "base.txt", 1)
}

func checkCommittedMarkerLimit(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	prepareAttemptChoices(t, f)
	var markers []string
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n >= 3 {
			return writeSubmit("t1.txt", "resolved\n"), nil
		}
		if n > 0 {
			requireMarkerCapture(t, f, req, "t1.txt")
		}
		run := conflictImplementRun(f)
		writeConflictTree(t, run.Worktree, "t1.txt", strings.Repeat("line\n", n)+committedMarkerBody)
		markers = append(markers, f.captureTree(run.Worktree))
		return submitMergedFix(), nil
	})
	f.done()
	captures := runsAt(f.runs("t1"), "capture")
	if len(captures) != 4 || captures[2].Failure != graph.MergeConflict || captures[2].Attempt != 1 {
		t.Fatalf("third marker did not exhaust attempt: %+v", captures)
	}
	for _, stage := range []string{"review", "merge"} {
		for _, run := range runsAt(f.runs("t1"), stage) {
			for _, marker := range markers {
				if run.CandidateCommit == marker {
					t.Fatalf("marker commit reached %s: %+v", stage, run)
				}
			}
		}
	}
	requireMarkerFreeDone(t, f, "t1.txt", 2)
}

func mustRestartConflict(t *testing.T, f *fixture, task graph.Task) *attemptState {
	a, err := f.e.resume(f.ctx, task)
	if err != nil || a == nil {
		t.Fatalf("restart: %v", err)
	}
	return a
}

func TestConflictRoundsDoNotCountAsFixRounds(t *testing.T) {
	t.Parallel()
	t.Run("review_cap", parallelFixtureBubble(func(t *testing.T) {

		f, _ := newConflictFixture(t)
		prepareAttemptChoices(t, f)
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
		f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
		a := f.e.newAttempt(f.task("t1"), nil)
		cause := f.e.runAttemptStages(f.ctx, a, true)
		designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
		if len(runsAt(f.runs("t1"), "implement")) != 3 {
			t.Fatalf("wrong cap: %+v", f.runs("t1"))
		}
		ordinary, conflicts := roundCounts(f.runs("t1"), 3)
		if ordinary != 2 || conflicts != 1 {
			t.Fatalf("counts %d %d", ordinary, conflicts)
		}
		f.e = New(f.e.deps)
		restored, err := f.e.resume(f.ctx, f.task("t1"))
		designOK(t, err)
		if _, err := f.e.resumeTree(f.ctx, restored); err != nil {
			t.Fatal(err)
		}
		again, count, err := f.e.attemptRoundCounts(f.ctx, restored)
		if err != nil || again != 2 || count != 1 {
			t.Fatalf("restored counts %d %d %v", again, count, err)
		}
		if err := f.e.rounds(f.ctx, restored); failure(err) == "" {
			t.Fatal("restart finished an exhausted attempt")
		}
		if len(runsAt(f.runs("t1"), "implement")) != 3 {
			t.Fatal("restart reopened exhausted fix round")
		}
	}))
	t.Run("third_conflict_abort", parallelFixtureBubble(func(t *testing.T) {

		seedConflictExhausted(t)
	}))
	t.Run("pending_failure_abort", parallelFixtureBubble(func(t *testing.T) {

		f, _ := newConflictFixture(t)
		a := seedConflictBoundary(t, f)
		first := a.conflictTree.Next
		seedConflictStop(t, f, a, "after_request")
		designOK(t, f.e.abortConflict(f.ctx, a))
		patch, err := f.e.salvage(f.ctx, a)
		designOK(t, err)
		designOK(t, f.e.closeStage(f.ctx, a, &agent.RunError{Failure: string(graph.ContextOverflow)}, patch))
		assertConflictAbort(t, f, a, first)
	}))
}

func seedConflictExhausted(t *testing.T) *fixture {
	f, _ := newConflictFixture(t)
	prepareAttemptChoices(t, f)
	a := seedConflictBoundary(t, f)
	first := a.conflictTree.Next
	seedConflictStop(t, f, a, "after_request")
	for i := 0; i < 2; i++ {
		// The restarted attempt carries no submission of its own; the fixture needs one to leave markers.
		a.submit = &agent.Submit{Summary: "Leave markers for test"}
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
			// A restarted attempt re-enters its conflict round through capture, which keeps the recorded base.
			if err := f.e.openStage(f.ctx, a, "capture"); err != nil {
				t.Fatal(err)
			}
			if err := f.e.moveConflictTree(f.ctx, a); err != nil {
				t.Fatal(err)
			}
			if err := f.e.openStage(f.ctx, a, "implement"); err != nil {
				t.Fatal(err)
			}
		} else {
			if failure(err) != graph.MergeConflict {
				t.Fatal(err)
			}
			designOK(t, f.e.abortConflict(f.ctx, a))
			patch, salvageErr := f.e.salvage(f.ctx, a)
			designOK(t, salvageErr)
			designOK(t, f.e.closeStage(f.ctx, a, err, patch))
		}
	}
	assertConflictAbort(t, f, a, first)
	return f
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
	// The patch names the run that owned the worktree, so a later failure cannot overwrite it.
	matches, globErr := filepath.Glob(filepath.Join(f.dir, ".theora", "salvage", "g1--t1--a1-r*.patch"))
	if globErr != nil || len(matches) == 0 {
		t.Fatalf("salvage patch missing: %v %v", matches, globErr)
	}
	patch, err := os.ReadFile(matches[len(matches)-1])
	if err != nil || strings.Contains(string(patch), "<<<<<<<") {
		t.Fatalf("salvage: %s %v", patch, err)
	}
}

func newConflictFixture(t *testing.T) (*fixture, *mergedCheck) {
	f := newFixture(t, oneTask(), nil)
	f.setGate([]string{"go", "test", "./..."})
	g := &mergedCheck{f: f, failures: map[int]gate.CommandResult{}}
	f.e.deps.Gate = g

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

func makeSyncConflict(t *testing.T, f *fixture, path, file, target string) []byte {
	if files, err := f.git.MergeHead(f.ctx, path, target); err != nil || len(files) == 0 {
		t.Fatal("expected conflict", files, err)
	}
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return before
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
