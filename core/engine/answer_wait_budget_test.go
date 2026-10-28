package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func checkHumanWaitBudget(t *testing.T) {
	for _, answered := range []bool{false, true} {
		t.Run(map[bool]string{false: "expiry in restored wait", true: "answer uses remaining time"}[answered], func(t *testing.T) {
			checkHumanBudgetCase(t, answered)
		})
	}
}

func checkHumanBudgetCase(t *testing.T, answered bool) {
	f, entered := humanWaitFixture(t)
	f.e.deps.Limits.MaxRunDuration = 10 * time.Minute
	f.deps.Limits.MaxRunDuration = 10 * time.Minute
	f.tick()
	awaitAnswerDuration(t, f, entered, 20*time.Minute)
	f.clock.advance(3 * time.Minute)
	entered = restartHumanWait(t, f)
	awaitAnswerDuration(t, f, entered, 17*time.Minute)
	f.clock.advance(2 * time.Minute)
	entered = restartHumanWait(t, f)
	awaitAnswerDuration(t, f, entered, 15*time.Minute)
	j := f.e.active[taskKey{"g1", "t1"}]
	if answered {
		requested := make(chan struct{})
		f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
			requireText(t, requestText(req), "사람의 답")
			close(requested)
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		})
		f.clock.advance(time.Minute)
		humanAnswer(t, f, "t1")
		awaitAnswerDuration(t, f, entered, 4*time.Minute)
		awaitSignal(t, f.waitCtx, requested)
		f.clock.advance(4 * time.Minute)
	} else {
		f.clock.advance(5 * time.Minute)
	}
	awaitAttempt(f, j)
	f.tick()
	task := f.task("t1")
	if task.Status != graph.Blocked || !strings.HasPrefix(task.BlockedReason, "budget_exhausted: ") || task.Attempt != 1 {
		t.Fatal("restored wait bypassed duration limit", task)
	}
	runs := runsAt(f.runs("t1"), "implement")
	last := runs[len(runs)-1]
	if last.Failure != graph.BudgetExhausted || !strings.Contains(last.Result, `"budget":"limit"`) {
		t.Fatal("duration used a different failure path", last)
	}
	wantRequests := 1
	if answered {
		wantRequests++
	}
	if f.provider.count("t1/implementer") != wantRequests {
		t.Fatal("wait made an unexpected request")
	}
}

func restartHumanWait(t *testing.T, f *fixture) <-chan time.Duration {
	j := f.e.active[taskKey{"g1", "t1"}]
	j.cancel()
	awaitAttempt(f, j)
	entered := make(chan time.Duration, 10)
	f.deps.Clock = answerClock{f.clock, entered}
	f.e = New(f.deps)
	f.tick()
	return entered
}

func awaitAnswerDuration(t *testing.T, f *fixture, entered <-chan time.Duration, want time.Duration) {
	for {
		if got := awaitSignal(t, f.waitCtx, entered); got == want {
			return
		}
	}
}
