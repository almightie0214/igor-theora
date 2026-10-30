package engine

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type adviceCutClock struct {
	Clock
	count  atomic.Int64
	armed  atomic.Bool
	target int64
	cut    func()
}

func (c *adviceCutClock) Now() time.Time {
	if c.armed.Load() && c.count.Add(1) == c.target {
		c.armed.Store(false)
		c.cut()
	}
	return c.Clock.Now()
}

func checkAttemptReturnAdmissionStop(t *testing.T) {
	for _, mode := range []string{"admission", "answer follow-up"} {
		t.Run(mode, func(t *testing.T) { checkAdmissionStopRow(t, mode) })
	}
}

func checkAdmissionStopRow(t *testing.T, mode string) {
	f := newFixture(t, []graph.Task{{ID: "t1", Touches: []string{"one"}}, {ID: "t2", Touches: []string{"two"}}}, nil)
	a, source := returnSource(t, f)
	_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
	designOK(t, err)
	returnReader(t, f)
	before, err := f.db.LatestAttemptAdvice(f.ctx, ref(a.task), source)
	designOK(t, err)
	cut := make(chan error, 1)
	clock := &adviceCutClock{Clock: f.clock, target: 2}
	clock.cut = func() {
		control, err := f.db.ExecutionControl(f.ctx)
		if err == nil {
			_, err = f.db.SelectExecution(f.ctx, store.ExecutionRequest{Action: "stop", Scope: "task", Target: "g1/t1", ExpectedGeneration: control.Generation})
		}
		cut <- err
	}
	f.e.deps.Clock = clock
	entered, release := make(chan struct{}, 2), make(chan struct{})
	if mode == "admission" {
		f.e.beforeAttempt = func() { clock.armed.Store(true) }
	} else {
		clock.target = 1
		f.e.afterAnswerJoin = func() {
			entered <- struct{}{}
			select {
			case <-release:
			case <-f.waitCtx.Done():
			}
		}
		f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
			return response(attemptAdviceReply(flowRequestID(req), "human")), nil
		})
	}
	designOK(t, f.e.start(f.ctx, ref(a.task)))
	job := f.e.active[taskKey{"g1", "t1"}]
	if mode != "admission" {
		awaitSignal(t, f.waitCtx, entered)
		designOK(t, f.db.Tell(f.ctx, ref(a.task), "answer before stop", "human"))
		clock.armed.Store(true)
		f.e.Wake()
		close(release)
	}
	designOK(t, awaitSignal(t, f.waitCtx, cut))
	awaitAttempt(f, job)
	if job.userStop {
		t.Fatal("management canceled before the admission writer saw stop")
	}
	f.e.beforeAttempt = nil
	f.e.afterAnswerJoin = nil
	f.tick()
	if task := f.task("t1"); task.Status != graph.Paused || task.PauseReason != graph.UserStop || task.Attempt != 1 {
		t.Fatal(task)
	}
	f.until(func() bool { return f.task("t2").Status == graph.Done })
	latest, err := f.db.LatestAttemptAdvice(f.ctx, ref(a.task), source)
	designOK(t, err)
	if latest.Seq != before.Seq || f.provider.count("t1/implementer") != 0 {
		t.Fatal("stop created a new judgment or implementation", latest)
	}
	want := 0
	if mode != "admission" {
		want = 1
	}
	if f.provider.count("t1/reviewer") != want {
		t.Fatal("stop dispatched follow-up judgment", f.log.String())
	}
}
