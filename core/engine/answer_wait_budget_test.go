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
		t.Run(ending, func(t *testing.T) { checkHumanBudgetCase(t, ending) })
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
	j := f.e.active[taskKey{"g1", "t1"}]
	f.clock.advance(7 * time.Minute)
	if ending == "answer" {
		f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
			requireText(t, requestText(req), "사람의 답")
			f.clock.advance(20 * time.Minute)
			if err := ctx.Err(); err != nil {
				return codex.Response{}, err
			}
			return writeSubmit("t1.txt", "answered after a long wait"), nil
		})
		// The long model turn is simulated on the fixture clock, which is shared with every live deadline; deliver the
		// answer through the same canonical queue without opening a design chat whose write deadline would expire.
		if err := f.db.Tell(f.ctx, ref(f.task("t1")), "사람의 답", "human"); err != nil {
			t.Fatal(err)
		}
		f.e.Wake()
		f.done()
		if f.task("t1").Attempt != 1 || f.provider.count("t1/implementer") != 2 {
			t.Fatal("long wait did not continue the same attempt", f.runs("t1"))
		}
		return
	}
	if ending == "cancel" {
		j.cancel()
	} else {
		f.clock.advance(8 * time.Minute)
	}
	awaitAttempt(f, j)
	runs := runsAt(f.runs("t1"), "implement")
	last := runs[len(runs)-1]
	if last.Failure != graph.Interrupted || f.provider.count("t1/implementer") != 1 {
		t.Fatal("wait lost cancellation/expiry behavior", last)
	}
	if ending == "expiry" {
		f.tick()
		if task := f.task("t1"); task.Status != graph.Paused || task.PauseReason != graph.AnswerWait || task.Attempt != 1 {
			t.Fatal("human deadline did not pause the same attempt", task)
		}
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
