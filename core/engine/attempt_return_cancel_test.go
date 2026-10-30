package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func checkAttemptReturnCancel(t *testing.T) {
	for _, fault := range []bool{false, true} {
		name := "normal"
		if fault {
			name = "record failure"
		}
		t.Run(name, func(t *testing.T) {
			f, a, source := attemptAdviceFixture(t, "capture", graph.EmptyCandidate, `{}`)
			_, err := f.db.RecordAttemptAdvice(f.ctx, ref(a.task), source, f.clock.Now())
			designOK(t, err)
			entered, finished := make(chan struct{}), make(chan struct{})
			f.provider.set("t1/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				close(entered)
				<-ctx.Done()
				close(finished)
				return codex.Response{}, ctx.Err()
			})
			returnReader(t, f)
			designOK(t, f.e.start(f.ctx, ref(a.task)))
			awaitSignal(t, f.waitCtx, entered)
			if fault {
				scopeSQL(t, f, `CREATE TRIGGER deny_choice_end BEFORE UPDATE ON runs WHEN OLD.stage='advisor' BEGIN SELECT RAISE(ABORT,'choice end failed'); END`)
			}
			err = f.e.stop(f.ctx)
			awaitSignal(t, f.waitCtx, finished)
			if fault {
				if err == nil || !strings.Contains(err.Error(), "choice end failed") {
					t.Fatal("cancellation hid record failure", err)
				}
				return
			}
			designOK(t, err)
			if f.task("t1").Status != graph.Running || f.task("t1").Attempt != 1 {
				t.Fatal("cancellation consumed source", f.task("t1"))
			}
			children, err := f.db.LaneRuns(f.ctx, source)
			designOK(t, err)
			if len(children) != 1 || children[0].Status != "interrupted" {
				t.Fatal("child not joined and closed", children)
			}
			returnReader(t, f)
			f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				return response(attemptAdviceReply(flowRequestID(req), "continue")), nil
			})
			designOK(t, f.e.start(f.ctx, ref(a.task)))
			awaitAttempt(f, f.e.active[taskKey{"g1", "t1"}])
			designOK(t, f.e.collect(f.ctx))
			if f.task("t1").Attempt != 2 {
				t.Fatal("interrupted judgment did not retain its source")
			}
		})
	}
}
