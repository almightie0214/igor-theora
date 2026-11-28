package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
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
			f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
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
				captures := runsAt(f.runs("T-1"), "capture")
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
			if f.task("T-1").Attempt != 1 || len(runsAt(f.runs("T-1"), "implement")) != 3 {
				t.Fatal("markers consumed attempt")
			}
		}))
	}
	t.Run("marker_without_merge", parallelFixtureBubble(func(t *testing.T) {

		f, _ := newConflictFixture(t)
		f.provider.set("T-1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
		f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return writeSubmit("document.md", "<<<<<<< a\nfirst\n=======\nsecond\n>>>>>>> b\n"), nil
			}
			requireText(t, req.Items[len(req.Items)-1].Text, "# Conflict markers left", "document.md", "1 3 5")
			return writeSubmit("document.md", "Title\n=======\ncombined\n"), nil
		})
		f.done()
		if len(runsAt(f.runs("T-1"), "implement")) != 2 || f.task("T-1").Attempt != 1 {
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
	runs := runsAt(f.runs("T-1"), "implement")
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
	requireMarkerCaptureRuns(t, f)
}

func requireResumedMarkerCapture(t *testing.T, f *fixture, req codex.Request, name string) {
	t.Helper()
	requireText(t, requestText(req), "# Conflict markers left", name)
	tail := req.Items[len(req.Items)-1].Text
	requireText(t, tail, "직전 요청이 끊겼다")
	if strings.Contains(tail, "# Conflict markers left") {
		t.Errorf("resumed marker round duplicated round message in tail: %s", tail)
	}
	requireMarkerCaptureRuns(t, f)
}

func requireMarkerCaptureRuns(t *testing.T, f *fixture) {
	t.Helper()
	captures := runsAt(f.runs("T-1"), "capture")
	if len(captures) == 0 || captures[len(captures)-1].Failure != graph.ConflictUnresolved {
		t.Errorf("missing marker rejection: %+v", captures)
	}
	for _, run := range f.runs("T-1") {
		if run.Failure == graph.InternalError {
			t.Errorf("marker round failed before implementation: %+v", run)
		}
	}
}

func requireMarkerFreeDone(t *testing.T, f *fixture, name string, attempt int) {
	t.Helper()
	task := f.task("T-1")
	if task.Status != graph.Done || task.Attempt != attempt {
		t.Fatalf("wrong completion: %+v", task)
	}
	if got := f.fileAt(task.MergedCommit, name); strings.Contains(got, "<<<<<<<") || len(conflictLines([]byte(got))) != 0 {
		t.Fatalf("markers landed: %s", got)
	}
}

func checkCommittedMarkers(t *testing.T) {
	f, _ := newConflictFixture(t)
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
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
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("T-1"), nil)
	err := f.e.runAttemptStages(ctx, a, true)
	if ctx.Err() == nil {
		t.Fatalf("request did not interrupt: %v; runs=%+v", err, f.runs("T-1"))
	}
	designOK(t, f.e.closeStage(f.ctx, a, ctx.Err(), ""))
	f.e = New(f.deps)
	prior, err := f.e.resume(f.ctx, f.task("T-1"))
	if err != nil || prior == nil || prior.entry != "implement" {
		t.Fatalf("implement restart missing: %+v %v", prior, err)
	}
	return prior
}

func finishMarkerRestart(t *testing.T, f *fixture, prior *attemptState) {
	t.Helper()
	out := f.e.runAttempt(f.ctx, prior, false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("restart did not merge: %+v; runs=%+v", out, f.runs("T-1"))
	}
	f.transition("T-1", out.event)
}

func checkCommittedMarkerFirst(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	prepareAttemptChoices(t, f)
	var stop context.CancelFunc
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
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
		case 2:
			requireResumedMarkerCapture(t, f, req, "t1.txt")
			if run := conflictImplementRun(f); run.CandidateCommit != "" {
				t.Errorf("resumed marker round invented prior candidate: %+v", run)
			}
			return submitMergedFix(), nil
		default:
			return writeSubmit("t1.txt", "resolved\n"), nil
		}
	})
	prior := restartMarkerAttempt(t, f, &stop)
	if prior.candidate != "" {
		t.Errorf("restart invented a candidate before successful capture: %s", prior.candidate)
	}
	out := f.e.runAttempt(f.ctx, prior, false)
	if out.err != nil || f.task("T-1").Attempt != 2 {
		t.Fatalf("marker loop restart: %+v %+v", out, f.task("T-1"))
	}
	f.done()
	captures := runsAt(f.runs("T-1"), "capture")
	if len(captures) != 3 || captures[0].Failure != graph.ConflictUnresolved || captures[1].Failure != graph.MergeConflict {
		t.Fatalf("restart lost committed marker rejection: %+v", captures)
	}
	requireMarkerFreeDone(t, f, "t1.txt", 2)
}

func markerReviewFix(f *fixture) {
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passPacketReview(req), nil
	})
}

func checkResetMarkerCommit(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	markerReviewFix(f)
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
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
	return response(toolCall("submit", map[string]any{"summary": "Fixture finding does not apply", "tests_run": []string{}, "dispositions": []any{map[string]any{"finding": 1, "action": "rejected", "reason": "Fixture evidence"}}}))
}

func checkCleanMergeMarker(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	prepareAttemptChoices(t, f)
	parent := f.base
	f.base = f.commit(map[string]string{"upstream.txt": "upstream\n"})
	f.moveMain(f.base)
	markerReviewFix(f)
	var marker string
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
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
			return writeSubmit("marker.txt", "resolved\n"), nil
		}
	})
	f.done()
	captures := runsAt(f.runs("T-1"), "capture")
	if len(captures) != 4 || captures[1].Failure != graph.ConflictUnresolved || captures[2].Failure != graph.MergeConflict {
		t.Fatalf("clean merge bypassed marker capture: %+v", captures)
	}
	requireMarkerFreeDone(t, f, "marker.txt", 2)
}

func checkConflictPriorRestart(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	var stop context.CancelFunc
	markerReviewFix(f)
	var candidate string
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			return writeSubmit("t1.txt", "candidate\n"), nil
		case 1:
			run := conflictImplementRun(f)
			candidate = run.CandidateCommit
			writeConflictTree(t, run.Worktree, "t1.txt", committedMarkerBody)
			f.captureTree(run.Worktree)
			return rejectedFindingSubmit(), nil
		case 2:
			requireMarkerCapture(t, f, req, "t1.txt")
			run := conflictImplementRun(f)
			if run.CandidateCommit != candidate {
				t.Errorf("conflict implement lost prior: got %s want %s", run.CandidateCommit, candidate)
			}
			f.resetTree(run.Worktree, f.base)
			stop()
			return codex.Response{}, context.Canceled
		default:
			requireResumedMarkerCapture(t, f, req, "t1.txt")
			if run := conflictImplementRun(f); run.CandidateCommit != candidate {
				t.Errorf("resumed conflict implement lost prior: got %s want %s", run.CandidateCommit, candidate)
			}
			return submitMergedFix(), nil
		}
	})
	prior := restartMarkerAttempt(t, f, &stop)
	if prior.candidate != candidate {
		t.Errorf("restart lost prior candidate: %s want %s", prior.candidate, candidate)
	}
	finishMarkerRestart(t, f, prior)
	captures := runsAt(f.runs("T-1"), "capture")
	last := captures[len(captures)-1]
	var result attemptRunResult
	designOK(t, json.Unmarshal([]byte(last.Result), &result))
	if last.CandidateCommit != candidate || result.CandidateCommit != f.base || last.Failure != "" {
		t.Fatalf("recapture did not classify base using prior: %+v result=%+v", last, result)
	}
	if f.task("T-1").Attempt != 1 || f.task("T-1").MergedCommit != f.base {
		t.Fatalf("base candidate did not finish same attempt: %+v", f.task("T-1"))
	}
}

func checkCommittedMerge(t *testing.T) {
	f, _ := newConflictFixture(t)
	var committed string
	var parents []string
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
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
	captures := runsAt(f.runs("T-1"), "capture")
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
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n >= 2 {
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
	captures := runsAt(f.runs("T-1"), "capture")
	if len(captures) != 3 || captures[1].Failure != graph.MergeConflict || captures[1].Attempt != 1 {
		t.Fatalf("third marker did not exhaust attempt: %+v", captures)
	}
	for _, stage := range []string{"review", "merge"} {
		for _, run := range runsAt(f.runs("T-1"), stage) {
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
		original := f.provider.scripts["T-1/reviewer"]
		f.provider.set("T-1/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return original(ctx, req, n)
			}
			if n > 1 {
				return rejectReview(1), nil
			}
			return rejectReview(), nil
		})
		f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
			if n == 0 {
				return writeSubmit("base.txt", "candidate\n"), nil
			}
			if n == 1 {
				return writeSubmit("base.txt", "combined\n"), nil
			}
			requireText(t, req.Items[len(req.Items)-1].Text, fmt.Sprintf("# Round %d", n+1), "# Findings")
			return response(toolCall("submit", map[string]any{"summary": "Checked behavior", "tests_run": []string{}, "dispositions": []any{map[string]any{"finding": 1, "action": "rejected", "reason": "Tested behavior"}}})), nil
		})
		f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
		f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
		a := f.e.newAttempt(f.task("T-1"), nil)
		cause := f.e.runAttemptStages(f.ctx, a, true)
		designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
		if len(runsAt(f.runs("T-1"), "implement")) != 4 || a.roundEnd == nil || a.roundEnd.Loop != "review" {
			t.Fatalf("wrong review loop: %+v %+v", a.roundEnd, f.runs("T-1"))
		}
		f.e = New(f.e.deps)
		restored, err := f.e.resume(f.ctx, f.task("T-1"))
		designOK(t, err)
		if restored == nil || restored.entry != "loop" {
			t.Fatalf("missing exhausted entry: %+v", restored)
		}
		out := f.e.runAttempt(f.ctx, restored, false)
		if out.err != nil || f.task("T-1").Attempt != 2 || len(runsAt(f.runs("T-1"), "implement")) != 4 {
			t.Fatalf("restart reopened exhausted round: %+v", out)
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
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"resume_keep_implement_merge", checkResumeKeepImplementMerge},
		{"resume_keep_capture_held_submit", checkResumeKeepCaptureHeld},
		{"resume_keep_capture_before_commit", checkResumeKeepCaptureBeforeCommit},
		{"resume_abort_capture_sync", checkResumeAbortCaptureSync},
		{"resume_sync_then_gate_or_merge", checkResumeSyncThenGateOrMerge},
		{"resume_keep_non_conflict_and_mismatch", checkResumeKeepNonConflictAndMismatch},
		{"resume_abort_implement_wrong_merge", checkResumeAbortImplementWrongMerge},
	} {
		t.Run(tc.name, parallelFixtureBubble(tc.run))
	}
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
		if failure(err) != graph.ConflictUnresolved {
			t.Fatal(err)
		}
		end, loopErr := f.e.detectAttemptLoop(f.ctx, a, err)
		designOK(t, loopErr)
		if i == 0 {
			if end != nil {
				t.Fatalf("first marker looped: %+v", end)
			}
			designOK(t, f.e.closeStage(f.ctx, a, err, ""))
			a.round++
			designOK(t, f.e.openStage(f.ctx, a, "implement"))
		} else {
			if end == nil || end.Loop != "conflict" {
				t.Fatalf("missing marker loop: %+v", end)
			}
			a.roundEnd = end
			err = &agent.RunError{Failure: string(graph.MergeConflict), Cause: err}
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
	runs := f.runs("T-1")
	var value attemptRunResult
	if err := json.Unmarshal([]byte(runs[len(runs)-1].Result), &value); err != nil {
		t.Fatal(err)
	}
	if value.AfterAbort == nil || value.AfterAbort.Base != first.PreviousBase || value.AfterAbort.Candidate != first.PreviousCandidate || a.base != first.PreviousBase {
		t.Fatalf("after_abort: %+v", value)
	}
	// The patch names the run that owned the worktree, so a later failure cannot overwrite it.
	matches, globErr := filepath.Glob(filepath.Join(f.dir, ".theora", "salvage", "G-1--T-1--a1-r*.patch"))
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

	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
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
	for _, run := range f.runs("T-1") {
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
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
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
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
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

func hasMergeAbortedNote(t *testing.T, f *fixture, runID int64) bool {
	t.Helper()
	events, err := f.db.Events(f.ctx, runID)
	designOK(t, err)
	for _, ev := range events {
		var note struct {
			Aborted bool `json:"merge_aborted"`
		}
		if ev.Kind == "note" && json.Unmarshal([]byte(ev.Payload), &note) == nil && note.Aborted {
			return true
		}
	}
	return false
}

type mergeOpGit struct {
	Git
	head string
}

func (g mergeOpGit) TaskState(ctx context.Context, path, branch string) (gitops.TaskState, error) {
	state, err := g.Git.TaskState(ctx, path, branch)
	state.Operations = []string{"MERGE_HEAD=" + g.head}
	return state, err
}

func checkResumeKeepImplementMerge(t *testing.T) {
	f, _ := newConflictFixture(t)
	a := seedConflictBoundary(t, f)
	seedConflictStop(t, f, a, "after_request")
	designOK(t, f.e.interruptOpenRuns(f.ctx, a.task))
	f.e = New(f.e.deps)
	prior := mustRestartConflict(t, f, f.task("T-1"))
	if prior.entry != "implement" || prior.round != 2 || prior.conflictTree == nil || prior.base != prior.conflictTree.Next.Base {
		t.Fatalf("conflict implement restart = %+v", prior)
	}
	aborts := len(f.calls("AbortMerge"))
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		if !f.git.PendingMerge(f.ctx, conflictImplementRun(f).Worktree) {
			t.Error("matching pending merge was aborted")
		}
		return writeSubmit("base.txt", "resolved\n"), nil
	})
	out := f.e.runAttempt(f.ctx, prior, false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged || len(f.calls("AbortMerge")) != aborts || f.fileAt(out.event.Commit, "base.txt") != "resolved\n" {
		t.Fatalf("implement merge resume = %+v aborts=%d/%d", out, len(f.calls("AbortMerge")), aborts)
	}
	for _, run := range f.runs("T-1") {
		if hasMergeAbortedNote(t, f, run.ID) {
			t.Fatalf("unexpected merge_aborted note on run %d", run.ID)
		}
	}
}

func checkResumeKeepCaptureHeld(t *testing.T) {
	f, _ := newConflictFixture(t)
	a := seedConflictBoundary(t, f)
	seedConflictStop(t, f, a, "after_request")
	writeConflictTree(t, a.worktree, "base.txt", "resolved\n")
	a.submit = &agent.Submit{Summary: "Resolved held conflict", TestsRun: []string{}}
	a.result = a.submit
	designOK(t, f.e.closeStage(f.ctx, a, context.Canceled, ""))
	f.e = New(f.e.deps)
	prior := mustRestartConflict(t, f, f.task("T-1"))
	if prior.entry != "capture" || prior.round != 2 || prior.conflictTree != nil {
		t.Fatalf("held conflict submit restart = %+v", prior)
	}
	aborts := len(f.calls("AbortMerge"))
	replace, err := f.e.resumeTree(f.ctx, prior)
	if replace || err != nil || !f.git.PendingMerge(f.ctx, prior.worktree) || prior.conflictTree == nil || prior.conflictTree.Next.Base != prior.base {
		t.Fatalf("resumeTree held capture: replace=%v err=%v tree=%+v", replace, err, prior.conflictTree)
	}
	out := f.e.runAttempt(f.ctx, prior, false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged || len(f.calls("AbortMerge")) != aborts || len(runsAt(f.runs("T-1"), "implement")) != 2 || len(runsAt(f.runs("T-1"), "capture")) != 2 {
		t.Fatalf("held conflict capture = %+v runs=%+v", out, f.runs("T-1"))
	}
}

func checkResumeKeepCaptureBeforeCommit(t *testing.T) {
	f, _ := newConflictFixture(t)
	a := seedConflictBoundary(t, f)
	seedConflictStop(t, f, a, "before_capture")
	designOK(t, f.e.interruptOpenRuns(f.ctx, a.task))
	f.e = New(f.e.deps)
	prior := mustRestartConflict(t, f, f.task("T-1"))
	if prior.entry != "capture" || prior.round != 2 {
		t.Fatalf("before_capture restart = %+v", prior)
	}
	aborts := len(f.calls("AbortMerge"))
	out := f.e.runAttempt(f.ctx, prior, false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged || len(f.calls("AbortMerge")) != aborts || len(runsAt(f.runs("T-1"), "implement")) != 2 {
		t.Fatalf("before_capture merge = %+v runs=%+v", out, f.runs("T-1"))
	}
	for _, run := range runsAt(f.runs("T-1"), "capture") {
		if run.Failure == graph.EmptyCandidate {
			t.Fatalf("unexpected empty_candidate: %+v", run)
		}
	}
	f2, _ := newConflictFixture(t)
	a2 := seedConflictBoundary(t, f2)
	seedConflictStop(t, f2, a2, "before_capture")
	designOK(t, f2.e.interruptOpenRuns(f2.ctx, a2.task))
	f2.e = New(f2.e.deps)
	prior2 := mustRestartConflict(t, f2, f2.task("T-1"))
	replace, err := f2.e.resumeTree(f2.ctx, prior2)
	if replace || err != nil || prior2.conflictTree == nil {
		t.Fatalf("resumeTree before_capture conflictTree: replace=%v err=%v tree=%+v", replace, err, prior2.conflictTree)
	}
	designOK(t, f2.e.abortConflict(f2.ctx, prior2))
}

func checkResumeAbortCaptureSync(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := seedSubmittedAttempt(t, f)
	to := f.commit(map[string]string{"t1.txt": "upstream\n"})
	f.moveMain(to)
	err := f.e.stage(f.ctx, a, "capture", func() error { return f.e.capture(f.ctx, a) })
	if failure(err) != graph.MergeConflict {
		t.Fatalf("capture sync conflict = %v", err)
	}
	designOK(t, f.e.closeStage(f.ctx, a, err, ""))
	f.e = New(f.deps)
	prior := mustRestartConflict(t, f, f.task("T-1"))
	if prior.entry != "capture" || prior.base != f.base {
		t.Fatalf("sync conflict restart = %+v", prior)
	}
	replace, treeErr := f.e.resumeTree(f.ctx, prior)
	if replace || treeErr != nil || f.git.PendingMerge(f.ctx, prior.worktree) || prior.entry != "capture" {
		t.Fatalf("sync abort resumeTree: replace=%v err=%v pending=%v entry=%s", replace, treeErr, f.git.PendingMerge(f.ctx, prior.worktree), prior.entry)
	}
	for _, run := range f.runs("T-1") {
		if hasMergeAbortedNote(t, f, run.ID) {
			t.Fatalf("capture sync abort wrote merge_aborted on run %d (%s)", run.ID, run.Stage)
		}
	}
}

func checkResumeSyncThenGateOrMerge(t *testing.T) {
	for _, stage := range []string{"gate", "merge"} {
		f, _ := newConflictFixture(t)
		a := seedConflictBoundary(t, f)
		seedConflictStop(t, f, a, "before_capture")
		syncedBase := f.commit(map[string]string{"extra.txt": "sync\n"})
		f.moveMain(syncedBase)
		designOK(t, f.e.captureForRound(f.ctx, a))
		designOK(t, f.e.closeStage(f.ctx, a, nil, ""))
		if a.base != syncedBase {
			t.Fatalf("%s: capture did not sync base: %s != %s", stage, a.base, syncedBase)
		}
		designOK(t, f.e.openStage(f.ctx, a, stage))
		designOK(t, f.e.closeStage(f.ctx, a, context.Canceled, ""))
		f.e = New(f.deps)
		prior := mustRestartConflict(t, f, f.task("T-1"))
		if stage == "merge" {
			if prior.entry != "merge_confirm" {
				t.Fatalf("merge restart entry = %s", prior.entry)
			}
			prior.entry = "capture"
		} else if prior.entry != "capture" {
			t.Fatalf("gate restart entry = %s", prior.entry)
		}
		replace, err := f.e.resumeTree(f.ctx, prior)
		if replace || err != nil || prior.base != syncedBase || prior.conflictTree != nil {
			t.Fatalf("%s: synced restart clobbered base/conflictTree: replace=%v err=%v base=%s want=%s tree=%+v", stage, replace, err, prior.base, syncedBase, prior.conflictTree)
		}
	}
}

func checkResumeKeepNonConflictAndMismatch(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := seedSubmittedAttempt(t, f)
	designOK(t, f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureForRound(f.ctx, a) }))
	f.provider.set("T-1/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return rejectReview(), nil })
	revErr := f.e.stage(f.ctx, a, "review", func() error { return f.e.reviewRound(f.ctx, a) })
	designOK(t, f.e.closeStage(f.ctx, a, revErr, ""))
	f.e.continueFixRound(a, graph.ReviewRejected)
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return rejectedFindingSubmit(), nil
	})
	designOK(t, f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }))
	designOK(t, f.e.openStage(f.ctx, a, "capture"))
	designOK(t, f.e.closeStage(f.ctx, a, context.Canceled, ""))
	f.deps.Git = mergeOpGit{Git: f.git, head: a.base}
	f.e = New(f.deps)
	prior := mustRestartConflict(t, f, f.task("T-1"))
	replace, err := f.e.resumeTree(f.ctx, prior)
	if replace || err != nil || prior.conflictTree != nil || prior.base != a.base {
		t.Fatalf("non-conflict keep filled conflictTree: replace=%v err=%v base=%s tree=%+v", replace, err, prior.base, prior.conflictTree)
	}

	f2, _ := newConflictFixture(t)
	a2 := seedConflictBoundary(t, f2)
	seedConflictStop(t, f2, a2, "before_capture")
	designOK(t, f2.e.interruptOpenRuns(f2.ctx, a2.task))
	other := f2.commit(map[string]string{"extra.txt": "other\n"})
	f2.deps.Git = mergeOpGit{Git: f2.git, head: other}
	f2.e = New(f2.deps)
	prior2 := mustRestartConflict(t, f2, f2.task("T-1"))
	prior2.base = other
	replace, err = f2.e.resumeTree(f2.ctx, prior2)
	if replace || err != nil || prior2.conflictTree != nil || prior2.base != other {
		t.Fatalf("mismatched conflict base filled conflictTree: replace=%v err=%v base=%s tree=%+v", replace, err, prior2.base, prior2.conflictTree)
	}
}

func checkResumeAbortImplementWrongMerge(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedRestartAttempt(t, f)
	writeConflictTree(t, a.worktree, "base.txt", "local\n")
	f.captureTree(a.worktree)
	other := f.commit(map[string]string{"base.txt": "other\n"})
	makeSyncConflict(t, f, a.worktree, filepath.Join(a.worktree, "base.txt"), other)
	implID := a.runID
	designOK(t, f.e.interruptOpenRuns(f.ctx, a.task))
	f.e = New(f.deps)
	prior := mustRestartConflict(t, f, f.task("T-1"))
	if prior.entry != "implement" || prior.submit != nil {
		t.Fatalf("round 1 wrong merge restart = %+v", prior)
	}
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("t1.txt", "clean\n"), nil
	})
	out := f.e.runAttempt(f.ctx, prior, false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged || !hasMergeAbortedNote(t, f, implID) {
		t.Fatalf("round 1 wrong merge abort = %+v noted=%v", out, hasMergeAbortedNote(t, f, implID))
	}

	f2, _ := newConflictFixture(t)
	a2 := seedConflictBoundary(t, f2)
	seedConflictStop(t, f2, a2, "after_request")
	designOK(t, f2.git.AbortMerge(f2.ctx, a2.worktree))
	other2 := f2.commit(map[string]string{"base.txt": "wrong upstream\n"})
	makeSyncConflict(t, f2, a2.worktree, filepath.Join(a2.worktree, "base.txt"), other2)
	implID2 := a2.runID
	designOK(t, f2.e.interruptOpenRuns(f2.ctx, a2.task))
	f2.e = New(f2.e.deps)
	prior2 := mustRestartConflict(t, f2, f2.task("T-1"))
	f2.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return writeSubmit("base.txt", "resolved\n"), nil
	})
	out2 := f2.e.runAttempt(f2.ctx, prior2, false)
	if out2.err != nil || out2.event.Kind != graph.AttemptMerged || !hasMergeAbortedNote(t, f2, implID2) || f2.fileAt(out2.event.Commit, "base.txt") != "resolved\n" {
		t.Fatalf("round 2 wrong merge abort = %+v noted=%v", out2, hasMergeAbortedNote(t, f2, implID2))
	}
}
