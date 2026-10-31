package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAttemptActivation(t *testing.T) {
	for _, row := range []struct {
		name, state, verdict string
		kind                 graph.Failure
	}{
		{"capture empty gap", "gap", "continue", graph.EmptyCandidate},
		{"capture internal gap", "gap", "continue", graph.InternalError},
		{"capture exhausted conflict gap", "gap", "continue", graph.MergeConflict},
		{"unconfirmed", "request", "continue", graph.EmptyCandidate},
		{"confirmed unapplied", "confirmed", "continue", graph.EmptyCandidate},
		{"applied", "applied", "continue", graph.EmptyCandidate},
		{"split confirmed", "confirmed", "split", graph.EmptyCandidate},
		{"split applied", "applied", "split", graph.EmptyCandidate},
		{"past context overflow", "request", "continue", graph.ContextOverflow},
	} {
		t.Run(row.name, func(t *testing.T) { checkActivationRoundTrip(t, row.state, row.verdict, row.kind) })
	}
	t.Run("human wait and answer", checkAttemptReturnHuman)
	t.Run("fixed compare", checkAttemptReturnCompare)
	t.Run("past blocked and independent task", checkAttemptReturnBlocked)
	for _, stage := range []string{"gate", "review"} {
		t.Run("past blocked without terminal metadata/"+stage, func(t *testing.T) { checkAttemptReturnPastRound(t, stage) })
	}
	t.Run("later failures after return", checkAttemptReturnLater)
	t.Run("activation rollback and once", checkActivationOnce)
	for _, status := range []graph.Status{graph.Running, graph.Blocked} {
		t.Run("cold selection/"+string(status), func(t *testing.T) { checkActivationCold(t, status) })
	}
}

func checkActivationRoundTrip(t *testing.T, state, verdict string, kind graph.Failure) {
	result := `{}`
	if kind == graph.MergeConflict {
		result = `{"after_abort":{"base":"old","candidate":"tree"},"continue":{"kind":"conflict","base":"old"}}`
	}
	f, a, source := attemptAdviceFixture(t, "capture", kind, result)
	// This is the new writer; neither Open nor the preparation reader activates it.
	designOK(t, f.e.Reset(f.ctx))
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if id := flowRequestID(req); id != 0 {
			requireText(t, requestText(req), "Parent run: "+fmt.Sprint(source), string(kind))
			return response(attemptAdviceReply(id, verdict)), nil
		}
		return passPacketReview(req), nil
	})
	if state == "applied" {
		a.choiceSource = source
		designOK(t, f.e.returnAttempt(f.ctx, a).err)
	} else {
		seedAttemptReturn(t, f, a, source, state, "reset")
	}
	// Repeat the preparation connection/reset before dispatch to exercise interrupted initialization.
	for range 2 {
		activationReader(t, f)
		if state != "applied" {
			prior := f.e.continued[taskKey{"g1", "t1"}]
			if prior == nil || prior.choiceSource != source || prior.entry != "attempt_choice" {
				t.Fatal("preparation reset bypassed the actual capture source", prior)
			}
		}
	}
	if state != "applied" {
		f.tick()
		job := f.e.active[taskKey{"g1", "t1"}]
		if job == nil {
			t.Fatal("preparation tick lost failure judgment", f.log.String())
		}
		awaitAttempt(f, job)
		designOK(t, f.e.collect(f.ctx))
		if f.provider.count("t1/implementer") != 0 {
			t.Fatal("preparation reader reimplemented instead of judging")
		}
	} else {
		f.tick()
		f.waitJobs()
		designOK(t, f.e.collect(f.ctx))
	}
	checkActivationSource(t, f, source)
	// Reopen with the new initialization; the applied source must stay applied.
	returnReader(t, f)
	f.done()
	checkActivationSource(t, f, source)
	if verdict == "split" && f.task("small").Status != graph.Done {
		t.Fatal("round trip lost the split graph")
	}
}

func checkActivationSource(t *testing.T, f *fixture, source int64) {
	events, err := f.db.Events(f.ctx, source)
	designOK(t, err)
	children := laneRows(t, f, source)
	decisions, err := f.db.Decisions(f.ctx, ref(f.task("t1")))
	designOK(t, err)
	if countAttemptNotes(events, "attempt_applied") != 1 || len(children) != 1 || children[0].ParentRun != source || len(decisions) != 1 {
		t.Fatal("round trip duplicated source, decision or application", events, children, decisions)
	}
}

// The reset driver is fixed to 18cecd6b2eba01f0cc0ff5c6e00af0ad301b0fbf.
// Its stage/choice consumers are unchanged; this does not execute a historical binary.
func activationReader(t *testing.T, f *fixture) {
	turnOpenAgain(t, f)
	f.e = New(f.deps)
	e, ctx := f.e, f.ctx
	designOK(t, validateDeps(e.deps))
	_, err := e.mainRemote(ctx)
	designOK(t, err)
	designOK(t, e.deps.Store.ActivateTaskInputs(ctx))
	e.resetRunTemp(ctx)
	for _, reset := range []func(context.Context) error{e.resetAssetState, e.resetSideRuns, e.interruptPausedComparisons, e.resetRunningTasks} {
		designOK(t, reset(ctx))
	}
	_, err = e.deps.Git.PrepareIntegration(ctx)
	designOK(t, err)
	designOK(t, e.resetTaskQuestions(ctx))
	e.reset = true
}

func checkActivationOnce(t *testing.T) {
	f := flowFixture(t)
	scopeSQL(t, f, `CREATE TRIGGER deny_attempt_activation BEFORE UPDATE OF attempt_choices_active ON run_control BEGIN SELECT RAISE(ABORT,'activation failed'); END`)
	if err := f.e.Tick(f.ctx); err == nil || !strings.Contains(err.Error(), "activation failed") {
		t.Fatal("initialization ignored activation failure", err)
	}
	active, err := f.db.AttemptChoicesActive(f.ctx)
	designOK(t, err)
	if active || f.e.reset || f.provider.requestCount() != 0 || f.task("t1").Attempt != 0 || len(f.runs("t1")) != 0 {
		t.Fatal("failed activation admitted work or retained a partial update")
	}
	scopeSQL(t, f, `DROP TRIGGER deny_attempt_activation`)
	designOK(t, f.e.Reset(f.ctx))
	active, err = f.db.AttemptChoicesActive(f.ctx)
	designOK(t, err)
	if !active {
		t.Fatal("Engine initialization did not activate the prepared policy")
	}
	scopeSQL(t, f, `CREATE TRIGGER deny_reactivation BEFORE UPDATE OF attempt_choices_active ON run_control BEGIN SELECT RAISE(ABORT,'activation repeated'); END`)
	returnReader(t, f)
	f.done()
}

func checkActivationCold(t *testing.T, status graph.Status) {
	f, a, source := attemptAdviceFixture(t, "capture", graph.EmptyCandidate, `{}`)
	if status == graph.Blocked {
		f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.EmptyCandidate})
	}
	designOK(t, f.e.Reset(f.ctx))
	if status == graph.Running {
		_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
		designOK(t, err)
	}
	_, err := f.db.ResetExecution(f.ctx)
	designOK(t, err)
	activationReader(t, f)
	f.tick()
	returnReader(t, f)
	f.tick()
	selected, err := f.db.TaskExecution(f.ctx, ref(a.task))
	designOK(t, err)
	active, err := f.db.AttemptChoicesActive(f.ctx)
	designOK(t, err)
	if selected.Selected || !active || f.provider.requestCount() != 0 || f.task("t1").Attempt != 1 {
		t.Fatal("round trip selected cold-start work or rewound activation", selected)
	}
}
