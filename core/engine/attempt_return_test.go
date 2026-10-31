package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestAttemptReturn(t *testing.T) {
	for _, row := range []struct {
		name, state, entry, verdict string
		failure                     graph.Failure
	}{
		{"capture empty gap", "gap", "reset", "continue", graph.EmptyCandidate},
		{"capture internal request", "request", "ready", "continue", graph.InternalError},
		{"capture exhausted conflict", "confirmed", "paused", "continue", graph.MergeConflict},
		{"split confirmed", "confirmed", "reset", "split", graph.EmptyCandidate},
		{"file incomplete", "file", "reset", "continue", graph.EmptyCandidate},
		{"saved choice with zero bit", "zero", "reset", "continue", graph.EmptyCandidate},
	} {
		t.Run(row.name, func(t *testing.T) { checkAttemptReturn(t, row.state, row.entry, row.verdict, row.failure) })
	}
	t.Run("nonconsuming and continuation", checkAttemptReturnExcluded)
	t.Run("same attempt actual requests", checkAttemptReturnSame)
	t.Run("malformed is not reset", checkAttemptReturnMalformed)
	t.Run("saved request retains explicit terminal meaning", checkAttemptReturnSavedEnd)
	t.Run("stale authority", checkAttemptReturnStale)
	t.Run("production bit", checkAttemptReturnProduction)
	t.Run("choice read error isolation", checkAttemptReturnIsolation)
	t.Run("explicit start retains unresolved state", checkAttemptReturnStart)
	t.Run("cold selection stays off", checkAttemptReturnCold)
	t.Run("fresh conversation with inherited tree", checkAttemptReturnConversation)
	t.Run("provider waits before retrying judgment", checkAttemptReturnProvider)
	t.Run("cancel joins and retains record errors", checkAttemptReturnCancel)
	t.Run("worker observes stop before collection", checkAttemptReturnStop)
	t.Run("start after stopped judgment before collection", checkAttemptReturnReselect)
	t.Run("implementation stop before collection", checkAttemptReturnImplementStop)
	t.Run("publication unknown keeps merge admission", checkAttemptReturnPublication)
	t.Run("stop between read and admission write", checkAttemptReturnAdmissionStop)
	t.Run("stop before human wait writer", checkAttemptReturnBeginWaitStop)
	t.Run("stop before past failure queue writer", checkAttemptReturnQueueStop)
	t.Run("human publication error before cancellation", checkAttemptReturnWriteCancel)
	t.Run("split rejects before judgment commits", checkAttemptReturnSplitCheck)
}

func checkAttemptReturn(t *testing.T, state, entry, verdict string, kind graph.Failure) {
	result := `{}`
	if kind == graph.MergeConflict {
		result = `{"after_abort":{"base":"old","candidate":"tree"},"continue":{"kind":"conflict","base":"old"}}`
	}
	f, a, source := attemptAdviceFixture(t, "capture", kind, result)
	scopeSQL(t, f, "UPDATE run_control SET attempt_choices_active=1 WHERE id=1")
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "Parent run: "+fmt.Sprint(source), "Kind: failure")
		return response(attemptAdviceReply(flowRequestID(req), verdict)), nil
	})
	seedAttemptReturn(t, f, a, source, state, entry)
	activationReader(t, f)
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
	checkReturnedChoice(t, f, source, verdict)
	if verdict == "split" {
		f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			if flowRequestID(req) != 0 {
				t.Error("applied split was judged again")
			}
			return passPacketReview(req), nil
		})
		f.until(func() bool { return f.task("t1").Status == graph.Done })
		if f.provider.count("t1/implementer") != 1 {
			t.Fatal("split did not return to integration")
		}
	}
}

func seedAttemptReturn(t *testing.T, f *fixture, a *attemptState, source int64, state, entry string) {
	if state == "request" || state == "zero" {
		_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
		designOK(t, err)
	}
	target := filepath.Join(f.dir, ".theora", "decisions", "g1", "t1.md")
	if state == "file" {
		designOK(t, os.MkdirAll(target, 0700))
	}
	if state == "confirmed" || state == "file" {
		_, err := f.e.attemptAdvice(f.ctx, a, source)
		if state == "file" {
			if err == nil {
				t.Fatal("file failure missing")
			}
			designOK(t, os.Remove(target))
		} else {
			designOK(t, err)
		}
	}
	if state == "zero" {
		scopeSQL(t, f, "UPDATE run_control SET attempt_choices_active=0 WHERE id=1")
	}
	if entry == "paused" {
		scopeSQL(t, f, "UPDATE tasks SET status='paused',pause_reason='user_stop' WHERE goal_id='g1' AND id='t1'")
	}
	if entry == "ready" {
		scopeSQL(t, f, "UPDATE tasks SET status='ready' WHERE goal_id='g1' AND id='t1'")
	}
}

func checkReturnedChoice(t *testing.T, f *fixture, source int64, verdict string) {
	target := filepath.Join(f.dir, ".theora", "decisions", "g1", "t1.md")
	task := f.task("t1")
	if verdict == "split" {
		if task.Status != graph.Pending || task.Attempt != 1 {
			t.Fatal(task)
		}
	} else if task.Status != graph.ReadyStatus || task.Attempt != 2 {
		t.Fatal(task)
	}
	if f.provider.count("t1/implementer") != 0 || f.provider.count("t1/reviewer") != 1 {
		t.Fatal("implementation bypass or rejudgment")
	}
	events, err := f.db.Events(f.ctx, source)
	designOK(t, err)
	if countAttemptNotes(events, "attempt_applied") != 1 {
		t.Fatal("application not exactly once", events)
	}
	decisions, err := f.db.Decisions(f.ctx, ref(task))
	designOK(t, err)
	body, err := os.ReadFile(target)
	designOK(t, err)
	if len(decisions) != 1 || string(body) != renderDecisions(decisions) {
		t.Fatal("decision incomplete", decisions, string(body))
	}
	returnReader(t, f)
	if pending, err := f.db.PendingAttemptChoice(f.ctx, ref(task)); err != nil || pending != 0 {
		t.Fatal("applied choice repeated", pending, err)
	}
}

func returnReader(t *testing.T, f *fixture) {
	turnOpenAgain(t, f)
	f.e = New(f.deps)
	designOK(t, f.e.Reset(f.ctx))
}

// Stage-only fixtures isolate failure recording from the source-bound judgment.
func prepareAttemptChoices(t *testing.T, f *fixture) {
	designOK(t, f.e.Reset(f.ctx))
	scopeSQL(t, f, "UPDATE run_control SET attempt_choices_active=0 WHERE id=1")
}

func continueAttemptChoices(t *testing.T, f *fixture) {
	designOK(t, f.e.Reset(f.ctx))
	f.write(".theora/roles/advisor/agent.md", strings.Repeat("Judge only the failed source and original task. ", 110))
	f.write(".theora/roles/advisor/tools.md", "Read only; end with submit_advice.")
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			return response(attemptAdviceReply(id, "continue")), nil
		}
		return passPacketReview(req), nil
	})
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

func checkAttemptReturnExcluded(t *testing.T) {
	for _, row := range []struct {
		name, stage, result string
		kind                graph.Failure
	}{
		{"provider", "implement", `{}`, graph.ProviderUnavailable},
		{"limit", "implement", `{"budget":"limit"}`, graph.BudgetExhausted},
		{"publication", "merge", `{"publication_unknown":true}`, graph.MergeRaced},
		{"conflict", "capture", `{"continue":{"kind":"conflict","base":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","previous_base":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","previous_candidate":"cccccccccccccccccccccccccccccccccccccccc"}}`, graph.MergeConflict},
		{"fix", "gate", `{"attempt_end":{"max_fix_rounds":2,"ordinary_rounds":1,"consuming":false}}`, graph.GateFailed},
	} {
		t.Run(row.name, func(t *testing.T) {
			f, a, source := attemptAdviceFixture(t, row.stage, row.kind, row.result)
			scopeSQL(t, f, "UPDATE run_control SET attempt_choices_active=1 WHERE id=1")
			prior, err := f.e.attemptReturnEntry(f.ctx, a.task)
			if err != nil || prior != nil {
				t.Fatal("nonconsuming became a new attempt", prior, err)
			}
			events, err := f.db.Events(f.ctx, source)
			designOK(t, err)
			if countAttemptNotes(events, "attempt_advice") != 0 || f.task("t1").Attempt != 1 {
				t.Fatal("nonconsuming request produced")
			}
		})
	}
}

func checkAttemptReturnMalformed(t *testing.T) {
	f, a, source := attemptAdviceFixture(t, "capture", graph.EmptyCandidate, `{}`)
	designOK(t, f.db.AppendEvent(f.ctx, source, "note", `{"attempt_advice":42}`, f.clock.Now()))
	returnReader(t, f)
	if f.task("t1").Status != graph.Running {
		t.Fatal("invalid choice fell through graph.Reset")
	}
	if _, err := f.e.restartAttempt(f.ctx, a.task); err == nil {
		t.Fatal("invalid choice fell through restart")
	}
	if _, err := f.e.readyEntry(f.ctx, a.task); err == nil {
		t.Fatal("invalid choice fell through ready")
	}
	if f.provider.requestCount() != 0 {
		t.Fatal("invalid choice dispatched model")
	}
}

func checkAttemptReturnStale(t *testing.T) {
	for _, mutation := range []string{"execution_selected=0", "command_generation=command_generation+1", "spec='changed'"} {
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

func checkAttemptReturnHuman(t *testing.T) {
	f, a, source := attemptAdviceFixture(t, "capture", graph.EmptyCandidate, `{}`)
	designOK(t, f.e.Reset(f.ctx))
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		verdict := "human"
		if n > 0 {
			verdict = "continue"
			requireText(t, requestText(req), "결과를 유지한다")
		}
		return response(attemptAdviceReply(flowRequestID(req), verdict)), nil
	})
	entered := make(chan struct{}, 4)
	f.e.afterAnswerJoin = func() { entered <- struct{}{} }
	a.choiceSource = source
	state, err := f.db.TaskExecution(f.ctx, ref(a.task))
	designOK(t, err)
	a.choiceGeneration = state.Generation
	done := make(chan outcome, 1)
	go func() { done <- f.e.returnAttempt(f.ctx, a) }()
	awaitSignal(t, f.waitCtx, entered)
	wait, err := f.db.TaskAnswerWait(f.ctx, ref(a.task))
	designOK(t, err)
	if wait.ID == 0 {
		t.Fatal("source wait not durable")
	}
	f.clock.advance(20 * time.Minute)
	f.e.Wake()
	out := awaitSignal(t, f.waitCtx, done)
	if out.err != nil || out.event.Kind != graph.AnswerWaitExpired {
		t.Fatal(out)
	}
	designOK(t, f.e.applyCompleted(f.ctx, a.task, out))
	activationReader(t, f)
	if f.task("t1").PauseReason != graph.AnswerWait {
		t.Fatal("reset lost human wait")
	}
	again, err := f.db.TaskAnswerWait(f.ctx, ref(a.task))
	designOK(t, err)
	if again != wait {
		t.Fatal("deadline changed", again, wait)
	}
	designOK(t, f.db.Tell(f.ctx, ref(a.task), "결과를 유지한다", "human"))
	designOK(t, f.e.start(f.ctx, ref(a.task)))
	job := f.e.active[taskKey{"g1", "t1"}]
	if job == nil {
		t.Fatal("answer did not restart judgment")
	}
	awaitAttempt(f, job)
	designOK(t, f.e.collect(f.ctx))
	if f.task("t1").Attempt != 2 || f.provider.count("t1/reviewer") != 2 || f.provider.count("t1/implementer") != 0 {
		t.Fatal("answer bypassed or repeated judgment", f.log.String())
	}
	questions, err := f.db.HumanQuestions(f.ctx, ref(a.task))
	designOK(t, err)
	if len(questions) != 0 {
		t.Fatal("question reposted", questions)
	}
	returnReader(t, f)
	if pending, err := f.db.PendingAttemptChoice(f.ctx, ref(f.task("t1"))); err != nil || pending != 0 {
		t.Fatal("new initialization repeated the answered source", pending, err)
	}
}

func checkAttemptReturnProduction(t *testing.T) {
	for _, active := range []int{0, 1} {
		t.Run(fmt.Sprint(active), func(t *testing.T) {
			f := flowFixture(t)
			scopeSQL(t, f, fmt.Sprintf("UPDATE run_control SET attempt_choices_active=%d WHERE id=1", active))

			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				return response(attemptAdviceReply(flowRequestID(req), "continue")), nil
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
			if active == 0 {
				if task.Status != graph.Blocked || task.Attempt != 1 || f.provider.count("t1/reviewer") != 0 {
					t.Fatal(task)
				}
			} else if task.Status != graph.ReadyStatus || task.Attempt != 2 || f.provider.count("t1/reviewer") != 1 {
				t.Fatal(task)
			}
		})
	}
}
