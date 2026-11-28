package engine

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestAttemptReturn(t *testing.T) {
	for _, row := range []struct {
		name, state, entry string
		failure            graph.Failure
	}{
		{"capture empty first failure", "request", "ready", graph.EmptyCandidate},
		{"capture internal request", "request", "reset", graph.InternalError},
		{"capture exhausted conflict", "request", "paused", graph.MergeConflict},
	} {
		t.Run(row.name, fixtureBubble(func(t *testing.T) { checkAttemptReturn(t, row.state, row.entry, row.failure) }))
	}
	t.Run("split after a retry", checkAttemptReturnSplit)
	t.Run("nonconsuming and continuation", checkAttemptReturnExcluded)
	t.Run("stale authority", checkAttemptReturnStale)
	t.Run("failure produces choice", checkAttemptReturnProduction)
	t.Run("fixed compare", checkAttemptReturnCompare)
	t.Run("later failures after return", checkAttemptReturnLater)
	t.Run("cold selection stays off", checkAttemptReturnCold)
	t.Run("fresh conversation with inherited tree", checkAttemptReturnConversation)
	t.Run("provider waits before retrying judgment", checkAttemptReturnProvider)
	t.Run("split rejects before the child commits", checkAttemptReturnSplitCheck)
}

func checkAttemptReturn(t *testing.T, state, entry string, kind graph.Failure) {
	f, a, source := attemptAdviceFixture(t, "capture", kind, attemptReturnResult(kind))
	seedAttemptReturn(t, f, a, source, state, entry)
	returnReader(t, f)
	prior, err := f.e.resume(f.ctx, f.task("T-1"))
	designOK(t, err)
	if prior == nil || prior.choiceSource != source || prior.entry != "attempt_choice" {
		t.Fatal("failure was reconstructed as implementation", prior)
	}
	designOK(t, f.e.start(f.ctx, ref(f.task("T-1"))))
	job := f.e.active[taskKey{"G-1", "T-1"}]
	if job == nil {
		t.Fatal("choice job not admitted")
	}
	awaitAttempt(f, job)
	designOK(t, f.e.collect(f.ctx))
	checkRetriedChoice(t, f, source)
}

func attemptReturnResult(kind graph.Failure) string {
	if kind == graph.MergeConflict {
		return `{"after_abort":{"base":"old","candidate":"tree"},"continue":{"kind":"conflict","base":"old"}}`
	}
	return `{}`
}

// checkAttemptReturnSplit records one retry and splits the exhausted retry that follows it.
func checkAttemptReturnSplit(t *testing.T) { synctest.Test(t, bubblecheckAttemptReturnSplit) }

func bubblecheckAttemptReturnSplit(t *testing.T) {
	f, a, second := splitRetryFixture(t, "id corrected")
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "Kind: failure")
		return response(attemptAdviceReply(flowRequestID(req), "split")), nil
	})
	prior, err := f.e.resume(f.ctx, f.task("T-1"))
	designOK(t, err)
	if prior == nil || prior.choiceSource != second {
		t.Fatal("split source was not admitted", prior)
	}
	designOK(t, f.e.start(f.ctx, ref(a.task)))
	job := f.e.active[taskKey{"G-1", "T-1"}]
	if job == nil {
		t.Fatal("split job not admitted")
	}
	awaitAttempt(f, job)
	designOK(t, f.e.collect(f.ctx))
	if task := f.task("T-1"); task.Status != graph.Pending || task.Attempt != 3 {
		t.Fatal("exhausted retry did not split", task, f.log.String())
	}
	if countAttemptAdvice(t, f, second, true) != 1 {
		t.Fatal("split was not applied once")
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 3 || notices[0].Choice != "continue" || !notices[0].Keep || notices[1].Choice != "continue" || notices[1].Keep || notices[2].Choice != "split" || notices[2].Tasks == 0 || notices[2].Fallback {
		t.Fatal("each step leaves one notice", notices)
	}
}

// openCaptureFailure records the attempt's prepare and a failed capture, as a real attempt does.
func openCaptureFailure(t *testing.T, f *fixture) int64 {
	task := f.task("T-1")
	path, branch := f.e.taskTree(task, task.Attempt)
	prepare, err := f.db.StartRun(f.ctx, store.Run{GoalID: task.GoalID, TaskID: task.ID, Attempt: task.Attempt, Round: 1, Stage: "prepare", Worktree: path, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, prepare, "succeeded", "", `{"base_commit":"`+f.base+`"}`, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	a := f.e.newAttempt(task, nil)
	a.base = f.base
	designOK(t, f.e.openStage(f.ctx, a, "capture"))
	source := a.runID
	designOK(t, f.db.FinishRun(f.ctx, source, "failed", graph.EmptyCandidate, `{}`, f.clock.Now()))
	_ = branch
	return source
}

func checkAttemptReturnExcluded(t *testing.T) {
	for _, row := range []struct {
		name, stage, result string
		kind                graph.Failure
	}{
		{"provider", "implement", `{}`, graph.ProviderUnavailable},
		{"publication", "merge", `{"publication_unknown":true}`, graph.MergeRaced},
	} {
		t.Run(row.name, fixtureBubble(func(t *testing.T) {
			f, a, source := attemptAdviceFixture(t, row.stage, row.kind, row.result)
			prior, err := f.e.resume(f.ctx, a.task)
			// A nonconsuming source never opens the failure-choice entry; the restart reads the recorded stage instead.
			if err != nil || prior != nil && prior.entry == "attempt_choice" {
				t.Fatal("nonconsuming became a new attempt", prior, err)
			}
			out := f.e.returnAttempt(f.ctx, &attemptState{task: a.task, choiceSource: source})
			if out.err == nil {
				t.Fatal("nonconsuming source produced a choice", out)
			}
			if countAttemptAdvice(t, f, source, false) != 0 || f.provider.count("T-1/reviewer") != 0 || f.task("T-1").Attempt != 1 {
				t.Fatal("nonconsuming request produced a judgment")
			}
		}))
	}
}

func seedAttemptReturn(t *testing.T, f *fixture, a *attemptState, source int64, state, entry string) {
	if state == "request" {
		_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
		designOK(t, err)
	}
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "Parent run: ", "Kind: failure")
		return response(attemptAdviceReply(flowRequestID(req), "continue")), nil
	})
	if entry == "paused" {
		scopeSQL(t, f, "UPDATE tasks SET status='paused',pause_reason='user_stop' WHERE goal_id='G-1' AND id='T-1'")
	}
	if entry == "ready" {
		scopeSQL(t, f, "UPDATE tasks SET status='ready' WHERE goal_id='G-1' AND id='T-1'")
	}
}

func checkRetriedChoice(t *testing.T, f *fixture, source int64) {
	if task := f.task("T-1"); task.Status != graph.ReadyStatus || task.Attempt != 2 {
		t.Fatal(task)
	}
	if f.provider.count("T-1/implementer") != 0 || f.provider.count("T-1/reviewer") != 0 {
		t.Fatal("implementation bypass or rejudgment")
	}
	if countAttemptAdvice(t, f, source, true) != 1 {
		t.Fatal("application not exactly once")
	}
	returnReader(t, f)
	if pending, err := f.db.PendingAttemptChoice(f.ctx, ref(f.task("T-1"))); err != nil || pending != 0 {
		t.Fatal("applied choice repeated", pending, err)
	}
}

func returnReader(t *testing.T, f *fixture) {
	turnOpenAgain(t, f)
	f.e = New(f.deps)
	designOK(t, f.e.Reset(f.ctx))
}

// Stage-only fixtures isolate failure recording from the source-bound choice.
func prepareAttemptChoices(t *testing.T, f *fixture) {
	designOK(t, f.e.Reset(f.ctx))
}

func continueAttemptChoices(t *testing.T, f *fixture) {
	designOK(t, f.e.Reset(f.ctx))
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Write only the smaller prerequisite tasks. ", 110))
	f.write(".theora/roles/advisor/tools.md", "Read only; end with submit_advice.")
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			return response(attemptAdviceReply(id, "split")), nil
		}
		return passPacketReview(req), nil
	})
}

func countAttemptAdvice(t *testing.T, f *fixture, source int64, applied bool) (count int) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer db.Close()
	query := `SELECT COUNT(*) FROM attempt_advice WHERE run_id=?`
	if applied {
		query += ` AND applied_verdict IS NOT NULL`
	}
	designOK(t, db.QueryRowContext(f.ctx, query, source).Scan(&count))
	return count
}

func countAttemptNotes(events []store.Event, key string) int {
	count := 0
	for _, event := range events {
		if strings.Contains(event.Payload, `"`+key+`"`) {
			count++
		}
	}
	return count
}

func checkAttemptReturnStale(t *testing.T) {
	for _, mutation := range []string{"execution_selected=0", "spec='changed'"} {
		t.Run(mutation, fixtureBubble(func(t *testing.T) {
			f, a, source := attemptAdviceFixture(t, "capture", graph.EmptyCandidate, `{}`)
			_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
			designOK(t, err)
			scopeSQL(t, f, "UPDATE tasks SET "+mutation+" WHERE goal_id='G-1' AND id='T-1'")
			out := f.e.returnAttempt(f.ctx, &attemptState{task: a.task, choiceSource: source})
			if mutation == "execution_selected=0" {
				if out.err != nil || out.event.Failure != graph.Interrupted {
					t.Fatal("deselection was not normal interruption", out)
				}
			} else if out.err == nil {
				t.Fatal("stale authority was accepted", out)
			}
			if f.provider.requestCount() != 0 || f.task("T-1").Attempt != 1 {
				t.Fatal("stale choice ran", out)
			}
		}))
	}
}

func checkAttemptReturnProduction(t *testing.T) { synctest.Test(t, bubblecheckAttemptReturnProduction) }

func bubblecheckAttemptReturnProduction(t *testing.T) {
	f := flowFixture(t)
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "split")), nil
	})
	f.provider.set("T-1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(laneTerminal("submit")), nil
	})
	f.transition("T-1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("T-1", graph.Event{Kind: graph.AttemptStarted})
	out := f.e.attempt(f.ctx, f.task("T-1"), nil)
	if out.err != nil {
		t.Fatal(out.err)
	}
	designOK(t, f.e.applyCompleted(f.ctx, f.task("T-1"), out))
	task := f.task("T-1")
	if task.Attempt != 2 || task.Status != graph.ReadyStatus || f.provider.count("T-1/reviewer") != 0 {
		t.Fatal("first exhausted failure did not retry the next attempt", task)
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 1 || notices[0].Choice != "continue" || notices[0].Fallback || !notices[0].Keep {
		t.Fatal("retry left one notice", notices)
	}
}
