package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestRunTurn(t *testing.T) {
	t.Parallel()
	t.Run("tree_judgment", caseRunTurnTreeJudgment)
	t.Run("oid_failure_and_once_per_job", caseRunTurnOidAndOnce)
	t.Run("resume_table", caseRunTurnResumeTable)
	t.Run("continuation_and_head_diff", caseRunTurnContinuation)
	t.Run("requestless_and_crash_boundaries", caseRunTurnRequestless)
	t.Run("input_release", caseRunTurnInputRelease)
	t.Run("merge_aborted_and_tree_replace", caseRunTurnMergeAbortedAndReplace)
	t.Run("events_read_once_and_compare", caseRunTurnEventsAndCompare)
	t.Run("incident_reproduction", parallelFixtureBubble(checkRunTurnIncident))
}

func runTurnNote(t *testing.T, f *fixture, runID int64) *store.RunTurnNote {
	t.Helper()
	events, err := f.db.Events(f.ctx, runID)
	designOK(t, err)
	for i := len(events) - 1; i >= 0; i-- {
		var note struct {
			Turn *store.RunTurnNote `json:"run_turn"`
		}
		if events[i].Kind == agent.Note && json.Unmarshal([]byte(events[i].Payload), &note) == nil && note.Turn != nil {
			return note.Turn
		}
	}
	return nil
}

func runStartTree(t *testing.T, f *fixture, runID int64) string {
	t.Helper()
	events, err := f.db.Events(f.ctx, runID)
	designOK(t, err)
	for i := len(events) - 1; i >= 0; i-- {
		var note struct {
			Tree *struct {
				StartTree string `json:"start_tree"`
			} `json:"run_tree"`
		}
		if events[i].Kind == agent.Note && json.Unmarshal([]byte(events[i].Payload), &note) == nil && note.Tree != nil {
			return note.Tree.StartTree
		}
	}
	return ""
}

func startPreparedAttempt(t *testing.T, f *fixture, chain []string) *attemptState {
	t.Helper()
	if len(chain) > 0 {
		f.deps.Roles.Implementer = turnTestRole(chain)
		f.e = New(f.deps)
	}
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	a := f.e.newAttempt(f.task("T-1"), nil)
	designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
	return a
}

func resumeImplementAttempt(t *testing.T, f *fixture) *attemptState {
	t.Helper()
	f.e = New(f.deps)
	a, err := f.e.resume(f.ctx, f.task("T-1"))
	if err != nil || a == nil || a.entry != "implement" {
		t.Fatalf("resume implement = %+v %v", a, err)
	}
	return a
}

func seedImplementRequest(t *testing.T, f *fixture, a *attemptState, model, marker string) {
	t.Helper()
	appendRestartEvent(t, f, a.runID, agent.ModelRequest, codex.Request{
		Model: model,
		Items: []codex.Item{{Kind: "message", Role: "user", Text: "ID: T-1\n" + marker}},
	}, f.clock.Now())
	appendRestartEvent(t, f, a.runID, agent.ModelResponse, codex.Response{
		Provider: "codex", Model: model, Status: "completed",
		Items: []codex.Item{{Kind: "message", Role: "assistant", Text: "ack " + marker}},
	}, f.clock.Now())
}

func openRunAndFail(t *testing.T, f *fixture, a *attemptState, recordTree bool, model, marker string, cause error) {
	t.Helper()
	designOK(t, f.e.openStage(f.ctx, a, "implement"))
	if recordTree {
		f.e.recordRunTree(f.ctx, a)
	}
	if marker != "" {
		seedImplementRequest(t, f, a, model, marker)
	}
	designOK(t, f.e.closeStage(f.ctx, a, cause, ""))
}

func assertTurnState(t *testing.T, f *fixture, a *attemptState, wantModel, wantEntry string, wantStreak int, wantPrior bool) {
	t.Helper()
	note := runTurnNote(t, f, a.runID)
	model := runModelStart(t, f, a.runID)
	if model != wantModel || note == nil || note.Entry != wantEntry || note.Streak != wantStreak || (a.conversation != nil) != wantPrior {
		t.Fatalf("got model=%q note=%+v conv=%v; want model=%q entry=%q streak=%d conv=%v", model, note, a.conversation != nil, wantModel, wantEntry, wantStreak, wantPrior)
	}
}

func caseRunTurnTreeJudgment(t *testing.T) {
	t.Parallel()
	provErr := &agent.RunError{Failure: string(graph.ProviderUnavailable)}
	for _, tc := range []struct {
		name, mode, wantEntry string
		wantStreak            int
		wantPrior             bool
	}{
		{"same_tree_no_progress", "same", "fresh", 1, false},
		{"changed_tree_progress", "changed", "continue", 0, true},
		{"missing_start_tree_walks_back_changed", "walk_changed", "continue", 0, true},
		{"missing_start_tree_walks_back_same", "walk_same", "fresh", 1, false},
		{"missing_start_tree_none_in_section", "none", "fresh", 1, false},
		{"committed_prior_round_not_progress", "committed", "fresh", 1, false},
	} {
		t.Run(tc.name, parallelFixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			a := startPreparedAttempt(t, f, []string{"a", "b"})
			switch tc.mode {
			case "same", "changed":
				designOK(t, f.e.openStage(f.ctx, a, "implement"))
				f.e.recordRunTree(f.ctx, a)
				seedImplementRequest(t, f, a, "a", "r1")
				if tc.mode == "changed" {
					designOK(t, os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("edited\n"), 0600))
				}
				designOK(t, f.e.closeStage(f.ctx, a, provErr, ""))
			case "walk_changed", "walk_same":
				openRunAndFail(t, f, a, true, "a", "r1", context.Canceled)
				a2 := resumeImplementAttempt(t, f)
				designOK(t, f.e.openStage(f.ctx, a2, "implement"))
				if tc.mode == "walk_changed" {
					designOK(t, os.WriteFile(filepath.Join(a2.worktree, "t1.txt"), []byte("walk-edit\n"), 0600))
				}
				designOK(t, f.e.closeStage(f.ctx, a2, provErr, ""))
			case "none":
				designOK(t, f.e.openStage(f.ctx, a, "implement"))
				seedImplementRequest(t, f, a, "a", "r1")
				designOK(t, os.WriteFile(filepath.Join(a.worktree, "t1.txt"), []byte("no-tree\n"), 0600))
				designOK(t, f.e.closeStage(f.ctx, a, provErr, ""))
			case "committed":
				f.provider.set("T-1/a", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
					if n == 0 {
						resp := writeSubmit("t1.txt", "round1\n")
						resp.Provider, resp.Model = "codex", "a"
						return resp, nil
					}
					return codex.Response{}, codex.ErrProviderUnavailable
				})
				f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) { return rejectReview(), nil })
				err := f.e.rounds(f.ctx, a)
				if failure(err) != graph.ProviderUnavailable {
					t.Fatalf("expected provider_unavailable on round 2: %v", err)
				}
				designOK(t, f.e.closeStage(f.ctx, a, err, ""))
			}
			next := resumeImplementAttempt(t, f)
			designOK(t, f.e.openStage(f.ctx, next, "implement"))
			assertTurnState(t, f, next, "a", tc.wantEntry, tc.wantStreak, tc.wantPrior)
		}))
	}
	t.Run("move_not_counted_as_progress", parallelFixtureBubble(checkMoveNotProgress))
}

func checkMoveNotProgress(t *testing.T) {
	f, _ := newConflictFixture(t)
	f.provider.set("T-1/a", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			resp := writeSubmit("base.txt", "candidate\n")
			resp.Provider, resp.Model = "codex", "a"
			return resp, nil
		}
		return codex.Response{}, codex.ErrProviderUnavailable
	})
	a := startPreparedAttempt(t, f, []string{"a", "b"})
	err := f.e.runAttemptStages(f.ctx, a, false)
	if failure(err) != graph.ProviderUnavailable {
		t.Fatalf("conflict round = %v", err)
	}
	designOK(t, f.e.closeStage(f.ctx, a, err, ""))
	next := resumeImplementAttempt(t, f)
	if replace, err := f.e.resumeTree(f.ctx, next); err != nil || replace {
		t.Fatalf("resumeTree = %v %v", replace, err)
	}
	designOK(t, f.e.openStage(f.ctx, next, "implement"))
	assertTurnState(t, f, next, "a", "fresh", 1, false)
}

type recordingSubmitGit struct {
	Git
	mu     sync.Mutex
	bases  []string
	failOn int
	calls  int
}

func (g *recordingSubmitGit) SubmitTree(ctx context.Context, path, base string) (string, []string, error) {
	g.mu.Lock()
	g.calls++
	n := g.calls
	g.bases = append(g.bases, base)
	fail := g.failOn == n
	g.mu.Unlock()
	if fail {
		return "", nil, errors.New("submit tree failed")
	}
	return g.Git.SubmitTree(ctx, path, base)
}

func caseRunTurnOidAndOnce(t *testing.T) {
	t.Parallel()
	provErr := &agent.RunError{Failure: string(graph.ProviderUnavailable)}
	t.Run("oid_failure_continues_and_keeps_streak", parallelFixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		a := startPreparedAttempt(t, f, []string{"a", "b"})
		openRunAndFail(t, f, a, true, "a", "r1", provErr)
		openRunAndFail(t, f, resumeImplementAttempt(t, f), true, "a", "r2", provErr)
		f.deps.Git = &recordingSubmitGit{Git: f.git, failOn: 1}
		a3 := resumeImplementAttempt(t, f)
		designOK(t, f.e.openStage(f.ctx, a3, "implement"))
		assertTurnState(t, f, a3, "a", "continue", 1, true)
		requireText(t, f.log.String(), "run tree unavailable")
	}))
	t.Run("once_per_job_and_full_oid_and_resume_no_git", parallelFixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		g := &recordingSubmitGit{Git: f.git}
		f.deps.Git = g
		a := startPreparedAttempt(t, f, []string{"a", "b"})
		designOK(t, f.e.openStage(f.ctx, a, "implement"))
		a.capturedHead = a.base
		designOK(t, f.e.implement(f.ctx, a))
		designOK(t, f.e.closeStage(f.ctx, a, nil, ""))
		a.round, a.capturedHead = a.round+1, ""
		before := len(g.bases)
		designOK(t, f.e.openStage(f.ctx, a, "implement"))
		if len(g.bases) != before {
			t.Fatalf("second implement in same job called SubmitTree: %d -> %d", before, len(g.bases))
		}
		assertTurnState(t, f, a, "a", "fresh", 0, false)
		f.e.recordRunTree(f.ctx, a)
		if len(g.bases) != before+1 || len(g.bases[len(g.bases)-1]) != 40 || g.bases[len(g.bases)-1] == "HEAD" {
			t.Fatalf("SubmitTree base = %q, want 40-char oid", g.bases[len(g.bases)-1])
		}
		if runStartTree(t, f, a.runID) == "" || strings.Contains(f.log.String(), "run tree") {
			t.Fatalf("start_tree missing or warned: tree=%q log=%s", runStartTree(t, f, a.runID), f.log.String())
		}
		designOK(t, f.e.closeStage(f.ctx, a, context.Canceled, ""))
		beforeResume := len(g.bases)
		_ = resumeImplementAttempt(t, f)
		if len(g.bases) != beforeResume {
			t.Fatalf("resume called SubmitTree: %d -> %d", beforeResume, len(g.bases))
		}
	}))
}

func caseRunTurnResumeTable(t *testing.T) {
	t.Parallel()
	t.Run("streak_rotates_and_wraps", parallelFixtureBubble(checkRunTurnStreakRotate))
	for _, stopKind := range []string{"user_stop", "answer_wait", "provider_rejected"} {
		t.Run("non_performance_"+stopKind, parallelFixtureBubble(func(t *testing.T) { checkRunTurnNonPerformanceStop(t, stopKind) }))
	}
	t.Run("after_succeeded_round_preserves_model_and_resets_streak", parallelFixtureBubble(checkRunTurnAfterSucceeded))
	t.Run("removed_model_resets_to_chain_first", parallelFixtureBubble(checkRunTurnRemovedModel))
}

func checkRunTurnStreakRotate(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := startPreparedAttempt(t, f, []string{"a", "b"})
	provErr := &agent.RunError{Failure: string(graph.ProviderUnavailable)}
	for i, want := range []struct {
		model, entry string
		streak       int
	}{
		{"a", "fresh", 0}, {"a", "fresh", 1}, {"b", "next", 0}, {"b", "fresh", 1}, {"a", "next", 0},
	} {
		cur := a
		if i > 0 {
			cur = resumeImplementAttempt(t, f)
		}
		designOK(t, f.e.openStage(f.ctx, cur, "implement"))
		f.e.recordRunTree(f.ctx, cur)
		assertTurnState(t, f, cur, want.model, want.entry, want.streak, false)
		seedImplementRequest(t, f, cur, want.model, "step")
		designOK(t, f.e.closeStage(f.ctx, cur, provErr, ""))
	}
}

func checkRunTurnNonPerformanceStop(t *testing.T, kind string) {
	f := newFixture(t, oneTask(), nil)
	a := startPreparedAttempt(t, f, []string{"a", "b"})
	openRunAndFail(t, f, a, true, "a", "r1", &agent.RunError{Failure: string(graph.ProviderUnavailable)})
	a2 := resumeImplementAttempt(t, f)
	designOK(t, f.e.openStage(f.ctx, a2, "implement"))
	f.e.recordRunTree(f.ctx, a2)
	seedImplementRequest(t, f, a2, "a", "r2-keep")
	cause := error(context.Canceled)
	if kind == "answer_wait" {
		a2.result = map[string]bool{"answer_wait": true}
		cause = &agent.RunError{Failure: string(graph.Interrupted)}
	} else if kind == "provider_rejected" {
		cause = &agent.RunError{Failure: string(graph.ProviderRejected)}
	}
	designOK(t, f.e.closeStage(f.ctx, a2, cause, ""))
	a3 := resumeImplementAttempt(t, f)
	designOK(t, f.e.openStage(f.ctx, a3, "implement"))
	assertTurnState(t, f, a3, "a", "continue", 1, true)
}

func checkRunTurnAfterSucceeded(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := startPreparedAttempt(t, f, []string{"a", "b", "c"})
	provErr := &agent.RunError{Failure: string(graph.ProviderUnavailable)}
	openRunAndFail(t, f, a, true, "a", "f1", provErr)
	openRunAndFail(t, f, resumeImplementAttempt(t, f), true, "a", "f2", provErr)

	a3 := resumeImplementAttempt(t, f)
	f.provider.set("T-1/b", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		resp := writeSubmit("t1.txt", "by-b\n")
		resp.Provider, resp.Model = "codex", "b"
		return resp, nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) { return rejectReview(), nil })
	err := f.e.roundStages(f.ctx, a3)
	if failure(err) != graph.ReviewRejected {
		t.Fatalf("expected review_rejected: %v", err)
	}
	designOK(t, f.e.closeStage(f.ctx, a3, err, ""))

	a4 := resumeImplementAttempt(t, f)
	designOK(t, f.e.openStage(f.ctx, a4, "implement"))
	f.e.recordRunTree(f.ctx, a4)
	assertTurnState(t, f, a4, "b", "continue", 0, true)
	seedImplementRequest(t, f, a4, "b", "r2-b")
	designOK(t, f.e.closeStage(f.ctx, a4, provErr, ""))

	a5 := resumeImplementAttempt(t, f)
	designOK(t, f.e.openStage(f.ctx, a5, "implement"))
	assertTurnState(t, f, a5, "b", "fresh", 1, false)
}

func checkRunTurnRemovedModel(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := startPreparedAttempt(t, f, []string{"a", "b"})
	openRunAndFail(t, f, a, true, "a", "on-a", context.Canceled)
	f.deps.Roles.Implementer = turnTestRole([]string{"c", "d"})
	next := resumeImplementAttempt(t, f)
	designOK(t, f.e.openStage(f.ctx, next, "implement"))
	assertTurnState(t, f, next, "c", "fresh", 0, false)
}

func caseRunTurnContinuation(t *testing.T) {
	t.Parallel()
	t.Run("round2_same_round_continue_dispositions_and_tools", parallelFixtureBubble(checkRound2SameRoundContinue))
	t.Run("prior_round_restart_appends_round_message", parallelFixtureBubble(checkPriorRoundRestartContinue))
	t.Run("head_diff_first_in_job_only", parallelFixtureBubble(checkHeadDiffFirstInJobOnly))
}

func fixedFindingSubmit(summary string) codex.Response {
	resp := response(
		toolCall("write_file", map[string]any{"path": "t1.txt", "content": summary + "\n"}),
		toolCall("submit", map[string]any{
			"summary":      summary,
			"tests_run":    []string{},
			"dispositions": []any{map[string]any{"finding": 1, "action": "fixed", "reason": "updated", "cause": "fixed root"}},
		}),
	)
	resp.Provider, resp.Model = "codex", "a"
	return resp
}

func checkRound2SameRoundContinue(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	var resumedReq codex.Request
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passPacketReview(req), nil
	})
	f.provider.set("T-1/a", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			resp := writeSubmit("t1.txt", "v1\n")
			resp.Provider, resp.Model = "codex", "a"
			return resp, nil
		case 1:
			resp := response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "v2-wip\n"}))
			resp.Provider, resp.Model = "codex", "a"
			return resp, nil
		case 2:
			return codex.Response{}, codex.ErrProviderUnavailable
		default:
			resumedReq = req
			return fixedFindingSubmit("fix finding 1"), nil
		}
	})
	a := startPreparedAttempt(t, f, []string{"a", "b"})
	err := f.e.rounds(f.ctx, a)
	if failure(err) != graph.ProviderUnavailable || a.round != 2 {
		t.Fatalf("round 2 setup = round %d err %v", a.round, err)
	}
	designOK(t, f.e.closeStage(f.ctx, a, err, ""))
	out := f.e.runAttempt(f.ctx, resumeImplementAttempt(t, f), false)
	if out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("resumed round 2 = %+v; log=%s", out, f.log.String())
	}
	roundHeadings := 0
	for _, item := range resumedReq.Items {
		if strings.HasPrefix(item.Text, "# Round 2") {
			roundHeadings++
		}
	}
	if roundHeadings != 1 {
		t.Fatalf("same-round continue # Round 2 count = %d, want 1", roundHeadings)
	}
	requireText(t, resumedReq.Items[len(resumedReq.Items)-1].Text, "직전 요청이 끊겼다(provider_unavailable)", "# Files differing from HEAD", "t1.txt")
	hasAsk := slices.ContainsFunc(resumedReq.Tools, func(t codex.ToolSpec) bool { return t.Name == "ask_reviewer" })
	hasWait := slices.ContainsFunc(resumedReq.Tools, func(t codex.ToolSpec) bool { return t.Name == "wait_answer" })
	if !hasAsk || !hasWait {
		t.Fatalf("continued run missing advisor tools: ask=%v wait=%v", hasAsk, hasWait)
	}
}

func checkPriorRoundRestartContinue(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	var round2Req codex.Request
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passPacketReview(req), nil
	})
	f.provider.set("T-1/a", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			resp := writeSubmit("t1.txt", "v1\n")
			resp.Provider, resp.Model = "codex", "a"
			return resp, nil
		}
		round2Req = req
		return fixedFindingSubmit("address finding 1"), nil
	})
	a := startPreparedAttempt(t, f, []string{"a", "b"})
	err := f.e.roundStages(f.ctx, a)
	if failure(err) != graph.ReviewRejected {
		t.Fatalf("round 1 review = %v", err)
	}
	designOK(t, f.e.closeStage(f.ctx, a, err, ""))
	if out := f.e.runAttempt(f.ctx, resumeImplementAttempt(t, f), false); out.err != nil || out.event.Kind != graph.AttemptMerged {
		t.Fatalf("prior-round restart = %+v", out)
	}
	requireText(t, round2Req.Items[len(round2Req.Items)-2].Text, "# Round 2", "# Findings")
	requireText(t, round2Req.Items[len(round2Req.Items)-1].Text, "직전 요청이 끊겼다(succeeded)")
}

func checkHeadDiffFirstInJobOnly(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	var reqs []codex.Request
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passPacketReview(req), nil
	})
	f.provider.set("T-1/a", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		reqs = append(reqs, req)
		if n == 0 {
			resp := writeSubmit("t1.txt", "v1\n")
			resp.Provider, resp.Model = "codex", "a"
			return resp, nil
		}
		return fixedFindingSubmit("round 2 fix"), nil
	})
	a := startPreparedAttempt(t, f, []string{"a", "b"})
	if out := f.e.runAttempt(f.ctx, a, false); out.err != nil || out.event.Kind != graph.AttemptMerged || len(reqs) != 2 {
		t.Fatalf("same-job rounds = %+v reqs=%d", out, len(reqs))
	}
	if len(reqs[0].Items) != 1 {
		t.Fatalf("clean round 1 fresh added extra item: %+v", reqs[0].Items)
	}
	if strings.Contains(requestText(reqs[1]), "# Files differing from HEAD") || strings.Contains(requestText(reqs[1]), "직전 요청이 끊겼다") {
		t.Fatalf("same-job round 2 attached ResumeNote/head diff: %s", requestText(reqs[1]))
	}
	impls := runsAt(f.runs("T-1"), "implement")
	if note := runTurnNote(t, f, impls[1].ID); note == nil || note.Entry != "continue" || note.Streak != 0 {
		t.Fatalf("same-job round 2 note = %+v, want {continue, 0}", note)
	}

	f2 := newFixture(t, oneTask(), nil)
	a2 := startPreparedAttempt(t, f2, []string{"a", "b"})
	designOK(t, os.WriteFile(filepath.Join(a2.worktree, "dirty.txt"), []byte("leftover\n"), 0600))
	var dirtyReq codex.Request
	f2.provider.set("T-1/a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		dirtyReq = req
		resp := writeSubmit("dirty.txt", "final\n")
		resp.Provider, resp.Model = "codex", "a"
		return resp, nil
	})
	designOK(t, f2.e.stage(f2.ctx, a2, "implement", func() error { return f2.e.implement(f2.ctx, a2) }))
	if len(dirtyReq.Items) != 2 || strings.Contains(dirtyReq.Items[1].Text, "직전 요청이 끊겼다") {
		t.Fatalf("dirty fresh round 1 items = %+v", dirtyReq.Items)
	}
	requireText(t, dirtyReq.Items[1].Text, "# Files differing from HEAD", "dirty.txt")
}

func caseRunTurnRequestless(t *testing.T) {
	t.Parallel()
	t.Run("fresh_and_next_stopped_before_request", parallelFixtureBubble(checkRequestlessFreshAndNext))
	t.Run("continue_skips_requestless_refresh_and_double_continue", parallelFixtureBubble(checkRequestlessContinueAndRefresh))
	t.Run("start_run_without_note_keeps_prior_and_inputs", parallelFixtureBubble(checkStartRunWithoutNoteCrash))
}

func checkRequestlessFreshAndNext(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	provErr := &agent.RunError{Failure: string(graph.ProviderUnavailable)}
	a := startPreparedAttempt(t, f, []string{"a", "b"})
	openRunAndFail(t, f, a, true, "a", "r1-on-a", provErr)
	// Run 2 opens as fresh (streak 1) on a, stops BEFORE any request.
	openRunAndFail(t, f, resumeImplementAttempt(t, f), false, "", "", context.Canceled)
	// Run 3 stays fresh on a (streak 1), fails no-progress -> Run 4 opens as next on b, stops BEFORE any request.
	a3 := resumeImplementAttempt(t, f)
	designOK(t, f.e.openStage(f.ctx, a3, "implement"))
	f.e.recordRunTree(f.ctx, a3)
	assertTurnState(t, f, a3, "a", "fresh", 1, false)
	seedImplementRequest(t, f, a3, "a", "r3-on-a")
	designOK(t, f.e.closeStage(f.ctx, a3, provErr, ""))

	a4 := resumeImplementAttempt(t, f)
	designOK(t, f.e.openStage(f.ctx, a4, "implement"))
	assertTurnState(t, f, a4, "b", "next", 0, false)
	designOK(t, f.e.closeStage(f.ctx, a4, context.Canceled, ""))

	// Run 5 stays fresh on b (streak 0); b must NOT continue a's conversation.
	a5 := resumeImplementAttempt(t, f)
	designOK(t, f.e.openStage(f.ctx, a5, "implement"))
	assertTurnState(t, f, a5, "b", "fresh", 0, false)
}

func checkRequestlessContinueAndRefresh(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := startPreparedAttempt(t, f, []string{"a", "b"})
	openRunAndFail(t, f, a, true, "a", "origin-marker", context.Canceled)

	a2 := resumeImplementAttempt(t, f)
	designOK(t, f.e.openStage(f.ctx, a2, "implement"))
	appendRestartEvent(t, f, a2.runID, agent.ModelRequest, codex.Request{Model: "a", Refresh: true}, f.clock.Now())
	designOK(t, f.e.closeStage(f.ctx, a2, context.Canceled, ""))

	a3 := resumeImplementAttempt(t, f)
	designOK(t, f.e.openStage(f.ctx, a3, "implement"))
	f.e.recordRunTree(f.ctx, a3)
	assertTurnState(t, f, a3, "a", "continue", 0, true)
	requireText(t, requestText(codex.Request{Items: a3.conversation.Items}), "origin-marker")
	seedImplementRequest(t, f, a3, "a", "second-marker")
	designOK(t, os.WriteFile(filepath.Join(a3.worktree, "t1.txt"), []byte("step2\n"), 0600))
	designOK(t, f.e.closeStage(f.ctx, a3, &agent.RunError{Failure: string(graph.ProviderUnavailable)}, ""))

	a4 := resumeImplementAttempt(t, f)
	designOK(t, f.e.openStage(f.ctx, a4, "implement"))
	assertTurnState(t, f, a4, "a", "continue", 0, true)
	requireText(t, requestText(codex.Request{Items: a4.conversation.Items}), "second-marker")
}

func checkStartRunWithoutNoteCrash(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := startPreparedAttempt(t, f, []string{"a", "b"})
	tellTaskInput(t, f, "delivered-in-r1")
	designOK(t, f.e.openStage(f.ctx, a, "implement"))
	deliverInputOnRun(t, f, a.runID, "a", "r1-conv")
	designOK(t, f.e.closeStage(f.ctx, a, context.Canceled, ""))

	crashedID, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Round: 1, Stage: "implement", Worktree: a.worktree, BaseCommit: a.base, StartedAt: f.clock.Now()})
	designOK(t, err)
	designOK(t, f.db.FinishRun(f.ctx, crashedID, "interrupted", graph.Interrupted, `{}`, f.clock.Now()))

	a3 := resumeImplementAttempt(t, f)
	designOK(t, f.e.openStage(f.ctx, a3, "implement"))
	assertTurnState(t, f, a3, "a", "continue", 0, true)
	if pending, err := f.db.PendingTaskInputs(f.ctx, a3.runID); err != nil || len(pending) != 0 {
		t.Fatalf("continuation released input after note-less crash: %+v %v", pending, err)
	}
}

func deliverInputOnRun(t *testing.T, f *fixture, runID int64, model, marker string) {
	t.Helper()
	pending, err := f.db.PendingTaskInputs(f.ctx, runID)
	designOK(t, err)
	ids := make([]int64, len(pending))
	for i, in := range pending {
		ids[i] = in.ID
	}
	data, err := json.Marshal(codex.Request{Model: model, Items: []codex.Item{{Kind: "message", Role: "user", Text: "ID: T-1\n" + marker}}})
	designOK(t, err)
	designOK(t, f.db.AppendTaskRequest(f.ctx, runID, string(data), ids, f.clock.Now()))
	appendRestartEvent(t, f, runID, agent.ModelResponse, codex.Response{Provider: "codex", Model: model, Status: "completed"}, f.clock.Now())
}

func caseRunTurnInputRelease(t *testing.T) {
	t.Parallel()
	provErr := &agent.RunError{Failure: string(graph.ProviderUnavailable)}
	t.Run("fresh_releases_only_current_conversation_chain", parallelFixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		a := startPreparedAttempt(t, f, []string{"a", "b"})
		tellTaskInput(t, f, "input-m")
		designOK(t, f.e.openStage(f.ctx, a, "implement"))
		f.e.recordRunTree(f.ctx, a)
		deliverInputOnRun(t, f, a.runID, "a", "m")
		designOK(t, f.e.closeStage(f.ctx, a, provErr, ""))

		aN := resumeImplementAttempt(t, f)
		designOK(t, f.e.openStage(f.ctx, aN, "implement"))
		f.e.recordRunTree(f.ctx, aN)
		taskInputSQL(t, f, `UPDATE task_inputs SET delivered_run=`+jsonInt(a.runID)+` WHERE body='input-m'`)
		tellTaskInput(t, f, "input-n")
		deliverInputOnRun(t, f, aN.runID, "a", "n")
		designOK(t, f.e.closeStage(f.ctx, aN, context.Canceled, ""))

		aN1 := resumeImplementAttempt(t, f)
		designOK(t, f.e.openStage(f.ctx, aN1, "implement"))
		f.e.recordRunTree(f.ctx, aN1)
		if pending, err := f.db.PendingTaskInputs(f.ctx, aN1.runID); err != nil || len(pending) != 0 {
			t.Fatalf("continue released input-n: %+v %v", pending, err)
		}
		tellTaskInput(t, f, "input-n1")
		deliverInputOnRun(t, f, aN1.runID, "a", "n1")
		designOK(t, f.e.closeStage(f.ctx, aN1, provErr, ""))

		aN2 := resumeImplementAttempt(t, f)
		designOK(t, f.e.openStage(f.ctx, aN2, "implement"))
		pending, err := f.db.PendingTaskInputs(f.ctx, aN2.runID)
		designOK(t, err)
		var bodies []string
		for _, in := range pending {
			bodies = append(bodies, in.Body)
		}
		if !reflect.DeepEqual(bodies, []string{"input-n", "input-n1"}) {
			t.Fatalf("released inputs = %v, want [input-n input-n1]", bodies)
		}
	}))
	t.Run("crash_between_fresh_note_and_release", parallelFixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		a := startPreparedAttempt(t, f, []string{"a", "b"})
		tellTaskInput(t, f, "stuck-input")
		designOK(t, f.e.openStage(f.ctx, a, "implement"))
		f.e.recordRunTree(f.ctx, a)
		deliverInputOnRun(t, f, a.runID, "a", "r1")
		designOK(t, f.e.closeStage(f.ctx, a, provErr, ""))

		runN, err := f.db.StartRun(f.ctx, store.Run{GoalID: "G-1", TaskID: "T-1", Attempt: 1, Round: 1, Stage: "implement", Worktree: a.worktree, BaseCommit: a.base, StartedAt: f.clock.Now()})
		designOK(t, err)
		appendRestartEvent(t, f, runN, agent.Note, map[string]any{
			"model_start": codex.Target{Provider: "codex", Model: "a"},
			"run_turn":    store.RunTurnNote{Entry: "fresh", Streak: 1},
		}, f.clock.Now())
		designOK(t, f.db.FinishRun(f.ctx, runN, "interrupted", graph.Interrupted, `{}`, f.clock.Now()))

		aNext := resumeImplementAttempt(t, f)
		designOK(t, f.e.openStage(f.ctx, aNext, "implement"))
		if pending, err := f.db.PendingTaskInputs(f.ctx, aNext.runID); err != nil || len(pending) != 1 || pending[0].Body != "stuck-input" {
			t.Fatalf("pending after crash-before-release = %+v %v", pending, err)
		}
	}))
}

func jsonInt(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func caseRunTurnMergeAbortedAndReplace(t *testing.T) {
	t.Parallel()
	t.Run("merge_aborted_fresh_and_survives_crash", parallelFixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		g := &recordingSubmitGit{Git: f.git}
		f.deps.Git = g
		a := startPreparedAttempt(t, f, []string{"a", "b"})
		openRunAndFail(t, f, a, true, "a", "r1", &agent.RunError{Failure: string(graph.ProviderUnavailable)})

		a2 := resumeImplementAttempt(t, f)
		tellTaskInput(t, f, "aborted-input")
		designOK(t, f.e.openStage(f.ctx, a2, "implement"))
		f.e.recordRunTree(f.ctx, a2)
		deliverInputOnRun(t, f, a2.runID, "a", "r2")
		designOK(t, f.e.closeStage(f.ctx, a2, context.Canceled, ""))

		other := f.commit(map[string]string{"other.txt": "x\n"})
		fg := f.git.(*fakeGit)
		fg.state.mu.Lock()
		wt := fg.state.worktrees[a2.worktree]
		wt.pending, wt.target = true, other
		fg.state.worktrees[a2.worktree] = wt
		fg.state.mu.Unlock()

		a3 := resumeImplementAttempt(t, f)
		if replace, err := f.e.resumeTree(f.ctx, a3); err != nil || replace || a3.entry != "implement" {
			t.Fatalf("resumeTree on mismatched merge = %v %q %v", replace, a3.entry, err)
		}
		beforeSubmit := len(g.bases)
		a4 := resumeImplementAttempt(t, f)
		designOK(t, f.e.openStage(f.ctx, a4, "implement"))
		if len(g.bases) != beforeSubmit {
			t.Fatalf("merge_aborted called SubmitTree: %d -> %d", beforeSubmit, len(g.bases))
		}
		assertTurnState(t, f, a4, "a", "fresh", 1, false)
		if pending, err := f.db.PendingTaskInputs(f.ctx, a4.runID); err != nil || len(pending) != 1 || pending[0].Body != "aborted-input" {
			t.Fatalf("merge_aborted did not release input: %+v %v", pending, err)
		}
	}))
	t.Run("tree_replacement_uses_model_turn_and_releases_inputs", parallelFixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		a := startPreparedAttempt(t, f, []string{"a", "b"})
		tellTaskInput(t, f, "pre-replace-input")
		designOK(t, f.e.openStage(f.ctx, a, "implement"))
		f.e.recordRunTree(f.ctx, a)
		deliverInputOnRun(t, f, a.runID, "a", "r1")
		designOK(t, f.e.closeStage(f.ctx, a, context.Canceled, ""))

		a.prepareFromScratch()
		designOK(t, f.e.removeTaskTree(f.ctx, a.worktree, a.branch))
		a.modelTurn = &store.ModelTurn{BasisProvider: "codex", BasisModel: "a", Step: 2, Keep: false}
		designOK(t, f.e.stage(f.ctx, a, "prepare", func() error { return f.e.prepare(f.ctx, a) }))
		designOK(t, f.e.openStage(f.ctx, a, "implement"))
		assertTurnState(t, f, a, "b", "fresh", 0, false)
		if pending, err := f.db.PendingTaskInputs(f.ctx, a.runID); err != nil || len(pending) != 1 || pending[0].Body != "pre-replace-input" {
			t.Fatalf("tree replacement did not release pre-replace input: %+v %v", pending, err)
		}
	}))
}

func caseRunTurnEventsAndCompare(t *testing.T) {
	t.Parallel()
	t.Run("events_read_at_most_one_run", parallelFixtureBubble(func(t *testing.T) {
		for _, lastHasReq := range []bool{false, true} {
			f := newFixture(t, oneTask(), nil, "events")
			a := startPreparedAttempt(t, f, []string{"a", "b"})
			for i := range 4 {
				cur := a
				if i > 0 {
					cur = resumeImplementAttempt(t, f)
				}
				marker := "req"
				if i == 3 && !lastHasReq {
					marker = ""
				}
				openRunAndFail(t, f, cur, false, "a", marker, context.Canceled)
			}
			next := resumeImplementAttempt(t, f)
			reads := installReadCounters(t, f, "events")
			_, err := f.db.ImplementRunTurns(f.ctx, ref(next.task), next.task.Attempt)
			designOK(t, err)
			queryReads := reads()["events"]
			s := f.e.settings()
			if _, err := f.e.prepareRunTurn(f.ctx, next, &s); err != nil {
				t.Fatal(err)
			}
			// prepareRunTurn executes ImplementRunTurns once plus Store.Events for at most one run (L or source).
			if got := reads()["events"]; got != queryReads+1 || next.conversation == nil {
				t.Fatalf("lastHasReq=%v: events reads=%d (query=%d) conv=%v, want query+1", lastHasReq, got, queryReads, next.conversation != nil)
			}
		}
	}))
	t.Run("compare_keeps_model_at_streak_2", parallelFixtureBubble(func(t *testing.T) {
		f := newFixture(t, oneTask(), nil)
		meta := compareMeta{Source: "s/t", Pair: 1, Base: f.base, Arm: "arm", Role: turnTestRole([]string{"arm-a", "arm-b"}), Reviewer: f.deps.Roles.Reviewer, Grader: f.deps.Roles.Reviewer}
		raw, err := json.Marshal(meta)
		designOK(t, err)
		scopeSQL(t, f, `UPDATE tasks SET compare=? WHERE goal_id='G-1' AND id='T-1'`, string(raw))
		a := startPreparedAttempt(t, f, []string{"other-a", "other-b"})
		provErr := &agent.RunError{Failure: string(graph.ProviderUnavailable)}
		for i := range 3 {
			cur := a
			if i > 0 {
				cur = resumeImplementAttempt(t, f)
			}
			designOK(t, f.e.openStage(f.ctx, cur, "implement"))
			f.e.recordRunTree(f.ctx, cur)
			if i == 2 {
				assertTurnState(t, f, cur, "arm-a", "fresh", 0, false)
			} else if runModelStart(t, f, cur.runID) != "arm-a" {
				t.Fatalf("compare run %d model = %q, want arm-a", i+1, runModelStart(t, f, cur.runID))
			}
			seedImplementRequest(t, f, cur, "arm-a", "cmp")
			designOK(t, f.e.closeStage(f.ctx, cur, provErr, ""))
		}
	}))
}

func checkRunTurnIncident(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	var models, entries []string
	var hadPrior []bool
	f.provider.set("T-1/a", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0:
			models = append(models, req.Model)
			hadPrior = append(hadPrior, strings.Contains(joinedRequest(req), "progress"))
			resp := response(toolCall("write_file", map[string]any{"path": "t1.txt", "content": "progress\n"}))
			resp.Provider, resp.Model = "codex", "a"
			return resp, nil
		case 1:
			return codex.Response{}, codex.ErrProviderUnavailable
		case 2:
			models = append(models, req.Model)
			hadPrior = append(hadPrior, strings.Contains(joinedRequest(req), "progress"))
			requireText(t, req.Items[len(req.Items)-1].Text, "직전 요청이 끊겼다(provider_unavailable)", "# Files differing from HEAD", "t1.txt")
			return codex.Response{}, codex.ErrProviderUnavailable
		default:
			models = append(models, req.Model)
			hadPrior = append(hadPrior, strings.Contains(joinedRequest(req), "progress"))
			requireText(t, req.Items[len(req.Items)-1].Text, "# Files differing from HEAD", "t1.txt")
			return codex.Response{}, codex.ErrProviderUnavailable
		}
	})
	f.provider.set("T-1/b", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		models = append(models, req.Model)
		hadPrior = append(hadPrior, strings.Contains(joinedRequest(req), "progress"))
		requireText(t, req.Items[len(req.Items)-1].Text, "# Files differing from HEAD", "t1.txt")
		resp := writeSubmit("t1.txt", "finished by b\n")
		resp.Provider, resp.Model = "codex", "b"
		return resp, nil
	})
	a := startPreparedAttempt(t, f, []string{"a", "b"})
	for i := range 4 {
		cur := a
		if i > 0 {
			cur = resumeImplementAttempt(t, f)
		}
		out := f.e.runAttempt(f.ctx, cur, false)
		if i < 3 {
			if out.err != nil || out.event.Failure != graph.ProviderUnavailable {
				t.Fatalf("incident attempt %d = %+v", i+1, out)
			}
			f.transition("T-1", out.event)
			f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
			continue
		}
		if out.err != nil || out.event.Kind != graph.AttemptMerged {
			t.Fatalf("incident final attempt = %+v; log=%s", out, f.log.String())
		}
	}
	for _, r := range runsAt(f.runs("T-1"), "implement") {
		if n := runTurnNote(t, f, r.ID); n != nil {
			entries = append(entries, n.Entry)
		}
	}
	if !slices.Equal(models, []string{"a", "a", "a", "b"}) || !slices.Equal(entries, []string{"fresh", "continue", "fresh", "next"}) || !slices.Equal(hadPrior, []bool{false, true, false, false}) {
		t.Fatalf("incident got models=%v entries=%v hadPrior=%v", models, entries, hadPrior)
	}
}
