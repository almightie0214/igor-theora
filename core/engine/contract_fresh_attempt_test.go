package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"testing/synctest"
)

func TestFreshAttempt(t *testing.T) {
	t.Run("retry with the next model", checkFreshRetry)
}

// The first exhausted failure retries with the next model in a fresh conversation.
func checkFreshRetry(t *testing.T) { synctest.Test(t, bubblecheckFreshRetry) }

func bubblecheckFreshRetry(t *testing.T) {
	f := flowFixture(t)
	f.deps.Roles.Implementer = turnTestRole([]string{"a", "b"})
	f.e = New(f.deps)
	seen := make(chan codex.Request, 4)
	f.provider.set("t1/a", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		resp := response(codex.Item{Kind: "message", Role: "assistant", Text: "old dialogue sentinel"}, laneTerminal("submit"))
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.provider.set("t1/b", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		resp := writeSubmit("t1.txt", "fresh implementation")
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.done()
	first := awaitSignal(t, f.waitCtx, seen)
	next := awaitSignal(t, f.waitCtx, seen)
	if first.Model != "a" || !strings.Contains(first.CacheKey, "a1/") {
		t.Fatal("first attempt did not start on the first model", first.CacheKey)
	}
	if next.Model != "b" || !strings.Contains(next.CacheKey, "a2/") || strings.Contains(requestText(next), "old dialogue sentinel") {
		t.Fatal("retry did not rotate the model and start a fresh conversation", next.Model, next.CacheKey)
	}
	if f.provider.count("t1/reviewer") != 1 || f.task("t1").Status != graph.Done {
		t.Fatal("retry reasked a judgment or never finished", f.provider.count("t1/reviewer"), f.task("t1"))
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 1 || notices[0].Choice != "continue" || notices[0].Fallback {
		t.Fatal("retry recorded one notice", notices)
	}
}
