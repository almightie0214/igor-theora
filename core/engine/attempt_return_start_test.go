package engine

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func checkAttemptReturnStart(t *testing.T) {
	for _, mode := range []string{"unanswered", "answered while stopped", "answer follow-up pending", "confirmed continue"} {
		t.Run(mode, func(t *testing.T) { checkReturnStartRow(t, mode) })
	}
}

func checkReturnStartRow(t *testing.T, mode string) {
	f, a, source := attemptAdviceFixture(t, "capture", graph.EmptyCandidate, `{}`)
	human := mode != "confirmed continue"
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		verdict := "continue"
		if human {
			verdict = "human"
		}
		return response(attemptAdviceReply(flowRequestID(req), verdict)), nil
	})
	child, err := f.e.attemptAdvice(f.ctx, a, source)
	designOK(t, err)
	before, err := f.db.LatestAttemptAdvice(f.ctx, ref(a.task), source)
	designOK(t, err)
	old, err := f.e.attemptReturnEntry(f.ctx, a.task)
	designOK(t, err)
	var wait store.AnswerWait
	if human {
		wait, err = f.db.BeginAnswerWait(f.ctx, source, f.clock.Now(), 20*time.Minute)
		designOK(t, err)
	}
	if mode == "answer follow-up pending" {
		designOK(t, f.db.Tell(f.ctx, ref(a.task), "original answer", "human"))
		before, err = f.db.ContinueAttemptAdvice(f.ctx, ref(a.task), source, child.ID, old.choiceGeneration, f.clock.Now())
		designOK(t, err)
	}
	selectReturnTask(t, f, "stop")
	designOK(t, f.e.transition(f.ctx, f.task("t1"), graph.Event{Kind: graph.UserStopped}))
	if mode == "answered while stopped" {
		designOK(t, f.db.Tell(f.ctx, ref(a.task), "original answer", "human"))
	}
	selectReturnTask(t, f, "start")
	if out := f.e.returnAttempt(f.ctx, old); out.err == nil {
		t.Fatal("old job renewed its authority")
	}
	entered := make(chan struct{}, 2)
	f.e.afterAnswerJoin = func() { entered <- struct{}{} }
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if human {
			requireText(t, requestText(req), "original answer")
		}
		return response(attemptAdviceReply(flowRequestID(req), "continue")), nil
	})
	designOK(t, f.e.start(f.ctx, ref(a.task)))
	job := f.e.active[taskKey{"g1", "t1"}]
	if job == nil {
		t.Fatal("explicit start did not admit judgment")
	}
	if mode == "unanswered" {
		awaitSignal(t, f.waitCtx, entered)
		current, err := f.db.TaskAnswerWait(f.ctx, ref(a.task))
		designOK(t, err)
		if current != wait || f.provider.count("t1/reviewer") != 1 {
			t.Fatal("human wait replaced by new judgment", current, wait)
		}
		latest, err := f.db.LatestAttemptAdvice(f.ctx, ref(a.task), source)
		designOK(t, err)
		if latest.Seq != before.Seq {
			t.Fatal("unanswered human request replaced")
		}
		designOK(t, f.db.Tell(f.ctx, ref(a.task), "original answer", "human"))
		f.e.Wake()
	}
	awaitAttempt(f, job)
	designOK(t, f.e.collect(f.ctx))
	checkReturnStartResult(t, f, source, human)
}

func checkReturnStartResult(t *testing.T, f *fixture, source int64, human bool) {
	if f.task("t1").Attempt != 2 || f.provider.count("t1/reviewer") != 2 || f.provider.count("t1/implementer") != 0 {
		t.Fatal("start bypassed judgment", f.task("t1"), f.log.String())
	}
	latest, err := f.db.LatestAttemptAdvice(f.ctx, ref(f.task("t1")), source)
	designOK(t, err)
	if human && !strings.Contains(latest.Payload, `"attempt_answer"`) {
		t.Fatal("answer provenance lost", latest)
	}
	events, err := f.db.Events(f.ctx, source)
	designOK(t, err)
	if countAttemptNotes(events, "attempt_applied") != 1 {
		t.Fatal("duplicate application")
	}
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer db.Close()
	var questions int
	designOK(t, db.QueryRowContext(f.ctx, `SELECT COUNT(*) FROM human_questions h JOIN runs r ON r.id=h.advisor_run WHERE r.parent_run=?`, source).Scan(&questions))
	if human && questions != 1 {
		t.Fatal("question reposted", questions)
	}
}

func selectReturnTask(t *testing.T, f *fixture, action string) {
	control, err := f.db.ExecutionControl(f.ctx)
	designOK(t, err)
	_, err = f.db.SelectExecution(f.ctx, store.ExecutionRequest{Action: action, Scope: "task", Target: f.goalID + "/t1", ExpectedGeneration: control.Generation})
	designOK(t, err)
}
