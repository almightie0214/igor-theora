package engine

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func checkAttemptReturnSame(t *testing.T) {
	for _, mode := range []string{"fix continuation", "provider failure"} {
		t.Run(mode, func(t *testing.T) {
			f := flowFixture(t)
			scopeSQL(t, f, "UPDATE run_control SET attempt_choices_active=1 WHERE id=1")
			f.setGate(gateArgs("content", "t1.txt", "fixed\n"))
			f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
				if req.CacheKey != "g1/t1/a1/implementer" {
					t.Error("nonconsuming result rotated the attempt", req.CacheKey)
				}
				if mode == "provider failure" && n == 0 {
					return codex.Response{}, codex.ErrProviderUnavailable
				}
				body := "fixed\n"
				if mode == "fix continuation" && n == 0 {
					body = "bad\n"
				}
				return writeSubmit("t1.txt", body), nil
			})
			f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
			f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
			out := f.e.attempt(f.ctx, f.task("t1"), nil)
			if mode == "provider failure" {
				if out.err != nil || out.event.Failure != graph.ProviderUnavailable {
					t.Fatal(out)
				}
				designOK(t, f.e.applyCompleted(f.ctx, f.task("t1"), out))
				f.clock.advance(time.Minute)
				prior, err := f.e.readyEntry(f.ctx, f.task("t1"))
				designOK(t, err)
				f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
				if prior != nil {
					prior.task = f.task("t1")
				}
				out = f.e.attempt(f.ctx, f.task("t1"), prior)
			}
			if out.err != nil || out.event.Kind != graph.AttemptMerged || f.task("t1").Attempt != 1 {
				t.Fatal("same-attempt path was replaced", out, f.task("t1"))
			}
			if f.provider.count("t1/implementer") != 2 || f.provider.count("t1/reviewer") != 1 {
				t.Fatal("unexpected judgment or implementation requests")
			}
			decisions, err := f.db.Decisions(f.ctx, ref(f.task("t1")))
			designOK(t, err)
			cycles, err := f.db.ModelCycles(f.ctx)
			designOK(t, err)
			if len(decisions) != 0 || len(cycles) != 0 {
				t.Fatal("nonconsuming path produced choices or rotation", decisions, cycles)
			}
		})
	}
}
