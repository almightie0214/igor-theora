package engine

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func checkHumanWaitBudget(t *testing.T) {
	for _, ending := range []string{"expiry", "answer", "cancel"} {
		t.Run(ending, fixtureBubble(func(t *testing.T) { checkHumanBudgetCase(t, ending) }))
	}
}

func checkHumanBudgetCase(t *testing.T, ending string) {
	f, entered := humanWaitFixture(t)
	f.tick()
	awaitAnswerDuration(t, f, entered, 20*time.Minute)
	f.clock.advance(3 * time.Minute)
	entered = restartHumanWait(t, f)
	awaitAnswerDuration(t, f, entered, 17*time.Minute)
	f.clock.advance(2 * time.Minute)
	entered = restartHumanWait(t, f)
	awaitAnswerDuration(t, f, entered, 15*time.Minute)
	j := f.e.active[taskKey{"G-1", "T-1"}]
	f.clock.advance(7 * time.Minute)
	if ending == "answer" {
		f.provider.set("T-1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
			requireText(t, requestText(req), "사람의 답")
			requireNoDeadline(t, f.clock, ctx, "answered implement request")
			return writeSubmit("t1.txt", "answered after a long wait"), nil
		})
		humanAnswer(t, f, "T-1")
		f.done()
		if f.task("T-1").Attempt != 1 || f.provider.count("T-1/implementer") != 2 {
			t.Fatal("long wait did not continue the same attempt", f.runs("T-1"))
		}
		return
	}
	if ending == "cancel" {
		j.cancel()
	} else {
		f.clock.advance(8 * time.Minute)
	}
	awaitAttempt(f, j)
	runs := runsAt(f.runs("T-1"), "implement")
	last := runs[len(runs)-1]
	if last.Failure != graph.Interrupted || f.provider.count("T-1/implementer") != 1 {
		t.Fatal("wait lost cancellation/expiry behavior", last)
	}
	if ending == "expiry" {
		f.tick()
		if task := f.task("T-1"); task.Status != graph.Paused || task.PauseReason != graph.AnswerWait || task.Attempt != 1 {
			t.Fatal("human deadline did not pause the same attempt", task)
		}
	}
}

func restartHumanWait(t *testing.T, f *fixture) <-chan time.Duration {
	j := f.e.active[taskKey{"G-1", "T-1"}]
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
