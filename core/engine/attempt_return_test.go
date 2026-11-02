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
		t.Run(row.name, func(t *testing.T) { checkAttemptReturn(t, row.state, row.entry, row.failure) })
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
	t.Run("publication unknown keeps merge admission", checkAttemptReturnPublication)
	t.Run("split rejects before the child commits", checkAttemptReturnSplitCheck)
	t.Run("reset isolates a choice read error", checkResetIsolatesChoiceReadError)
}

// One Task's unreadable failure choice must not stop every Task from restarting.
func checkResetIsolatesChoiceReadError(t *testing.T) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"one"}}, {ID: "t2", Touches: []string{"two"}}}, nil)
	a, source := returnSource(t, f)
	if _, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	scopeSQL(t, f, `UPDATE attempt_advice SET definition_hash='' WHERE run_id=?`, source)
	scopeSQL(t, f, `UPDATE tasks SET status='running',attempt=1,execution_selected=1 WHERE goal_id='g1' AND id='t2'`)
	returnReader(t, f)
	if task := f.task("t1"); task.Status != graph.Running || task.Attempt != 1 {
		t.Fatal("unreadable choice was not isolated to its Task", task)
	}
	if task := f.task("t2"); task.Status != graph.ReadyStatus {
		t.Fatal("independent Task was not reset", task)
	}
}

func checkAttemptReturn(t *testing.T, state, entry string, kind graph.Failure) {
	f, a, source := attemptAdviceFixture(t, "capture", kind, attemptReturnResult(kind))
	seedAttemptReturn(t, f, a, source, state, entry)
	returnReader(t, f)
	var prior *attemptState
	var err error
	if entry == "ready" {
		prior, err = f.e.readyEntry(f.ctx, f.task("t1"))
	} else {
		prior, err = f.e.restartAttempt(f.ctx, f.task("t1"))
	}
	designOK(t, err)
	if prior == nil || prior.choiceSource != source || prior.entry != "attempt_choice" {
		t.Fatal("failure was reconstructed as implementation", prior)
	}
	designOK(t, f.e.start(f.ctx, ref(f.task("t1"))))
	job := f.e.active[taskKey{"g1", "t1"}]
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
func checkAttemptReturnSplit(t *testing.T) {
	f, a, second := splitRetryFixture(t, "id corrected")
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "Kind: failure")
		return response(attemptAdviceReply(flowRequestID(req), "split")), nil
	})
	prior, err := f.e.restartAttempt(f.ctx, f.task("t1"))
	designOK(t, err)
	if prior == nil || prior.choiceSource != second {
		t.Fatal("split source was not admitted", prior)
	}
	designOK(t, f.e.start(f.ctx, ref(a.task)))
	job := f.e.active[taskKey{"g1", "t1"}]
	if job == nil {
		t.Fatal("split job not admitted")
	}
	awaitAttempt(f, job)
	designOK(t, f.e.collect(f.ctx))
	if task := f.task("t1"); task.Status != graph.Pending || task.Attempt != 2 {
		t.Fatal("exhausted retry did not split", task, f.log.String())
	}
	if countAttemptAdvice(t, f, second, true) != 1 {
		t.Fatal("split was not applied once")
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 2 || notices[0].Choice != "continue" || notices[1].Choice != "split" || notices[1].Tasks == 0 || notices[1].Fallback {
		t.Fatal("each step leaves one notice", notices)
	}
}

func openCaptureFailure(t *testing.T, f *fixture) int64 {
	a := f.e.newAttempt(f.task("t1"), nil)
	designOK(t, f.e.openStage(f.ctx, a, "capture"))
	source := a.runID
	designOK(t, f.db.FinishRun(f.ctx, source, "failed", graph.EmptyCandidate, `{}`, f.clock.Now()))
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
		t.Run(row.name, func(t *testing.T) {
			f, a, source := attemptAdviceFixture(t, row.stage, row.kind, row.result)
			prior, err := f.e.attemptReturnEntry(f.ctx, a.task)
			if err != nil || prior != nil {
				t.Fatal("nonconsuming became a new attempt", prior, err)
			}
			out := f.e.returnAttempt(f.ctx, &attemptState{task: a.task, choiceSource: source})
			if out.err == nil {
				t.Fatal("nonconsuming source produced a choice", out)
			}
			if countAttemptAdvice(t, f, source, false) != 0 || f.provider.count("t1/reviewer") != 0 || f.task("t1").Attempt != 1 {
				t.Fatal("nonconsuming request produced a judgment")
			}
		})
	}
}

func seedAttemptReturn(t *testing.T, f *fixture, a *attemptState, source int64, state, entry string) {
	if state == "request" {
		_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
		designOK(t, err)
	}
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "Parent run: ", "Kind: failure")
		return response(attemptAdviceReply(flowRequestID(req), "continue")), nil
	})
	if entry == "paused" {
		scopeSQL(t, f, "UPDATE tasks SET status='paused',pause_reason='user_stop' WHERE goal_id='g1' AND id='t1'")
	}
	if entry == "ready" {
		scopeSQL(t, f, "UPDATE tasks SET status='ready' WHERE goal_id='g1' AND id='t1'")
	}
}

func checkRetriedChoice(t *testing.T, f *fixture, source int64) {
	if task := f.task("t1"); task.Status != graph.ReadyStatus || task.Attempt != 2 {
		t.Fatal(task)
	}
	if f.provider.count("t1/implementer") != 0 || f.provider.count("t1/reviewer") != 0 {
		t.Fatal("implementation bypass or rejudgment")
	}
	if countAttemptAdvice(t, f, source, true) != 1 {
		t.Fatal("application not exactly once")
	}
	returnReader(t, f)
	if pending, err := f.db.PendingAttemptChoice(f.ctx, ref(f.task("t1"))); err != nil || pending != 0 {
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
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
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
		t.Run(mutation, func(t *testing.T) {
			f, a, source := attemptAdviceFixture(t, "capture", graph.EmptyCandidate, `{}`)
			_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
			designOK(t, err)
			scopeSQL(t, f, "UPDATE tasks SET "+mutation+" WHERE goal_id='g1' AND id='t1'")
			out := f.e.returnAttempt(f.ctx, &attemptState{task: a.task, choiceSource: source})
			if mutation == "execution_selected=0" {
				if out.err != nil || out.event.Failure != graph.Interrupted {
					t.Fatal("deselection was not normal interruption", out)
				}
			} else if out.err == nil {
				t.Fatal("stale authority was accepted", out)
			}
			if f.provider.requestCount() != 0 || f.task("t1").Attempt != 1 {
				t.Fatal("stale choice ran", out)
			}
		})
	}
}

func checkAttemptReturnProduction(t *testing.T) {
	f := flowFixture(t)
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		return response(attemptAdviceReply(flowRequestID(req), "split")), nil
	})
	f.provider.set("t1/implementer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(laneTerminal("submit")), nil
	})
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	out := f.e.attempt(f.ctx, f.task("t1"), nil)
	if out.err != nil {
		t.Fatal(out.err)
	}
	designOK(t, f.e.applyCompleted(f.ctx, f.task("t1"), out))
	task := f.task("t1")
	if task.Attempt != 2 || task.Status != graph.ReadyStatus || f.provider.count("t1/reviewer") != 0 {
		t.Fatal("first exhausted failure did not retry the next attempt", task)
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 1 || notices[0].Choice != "continue" || notices[0].Fallback {
		t.Fatal("retry left one notice", notices)
	}
}
