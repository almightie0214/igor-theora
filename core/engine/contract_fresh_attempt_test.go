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
	t.Run("retry with same model then next model", checkFreshRetry)
}

// The first exhausted failure retries with the same model in a fresh conversation, then the second rotates to the next model.
func checkFreshRetry(t *testing.T) { synctest.Test(t, bubblecheckFreshRetry) }

func bubblecheckFreshRetry(t *testing.T) {
	f := flowFixture(t)
	f.deps.Roles.Implementer = turnTestRole([]string{"a", "b"})
	f.e = New(f.deps)
	seen := make(chan codex.Request, 4)
	f.provider.set("T-1/a", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		seen <- req
		marker := "old dialogue sentinel"
		if n > 0 {
			marker = "second dialogue sentinel"
		}
		resp := response(codex.Item{Kind: "message", Role: "assistant", Text: marker}, laneTerminal("submit"))
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.provider.set("T-1/b", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		seen <- req
		resp := writeSubmit("t1.txt", "fresh implementation")
		resp.Provider, resp.Model = req.Provider, req.Model
		return resp, nil
	})
	f.done()
	first := awaitSignal(t, f.waitCtx, seen)
	second := awaitSignal(t, f.waitCtx, seen)
	third := awaitSignal(t, f.waitCtx, seen)
	assertFreshRequest(t, first, "a", "a1/", "")
	assertFreshRequest(t, second, "a", "a2/", "old dialogue sentinel")
	assertFreshRequest(t, third, "b", "a3/", "second dialogue sentinel")
	if f.provider.count("T-1/reviewer") != 1 || f.task("T-1").Status != graph.Done {
		t.Fatal("retry reasked a judgment or never finished", f.provider.count("T-1/reviewer"), f.task("T-1"))
	}
	notices, err := f.db.FailureChoiceNotices(f.ctx)
	designOK(t, err)
	if len(notices) != 2 {
		t.Fatal("retries recorded unexpected notice count", notices)
	}
	for i, wantKeep := range []bool{true, false} {
		n := notices[i]
		if n.Choice != "continue" || n.Fallback || n.Keep != wantKeep {
			t.Fatalf("notice[%d] = %+v; want continue keep=%v", i, n, wantKeep)
		}
	}
}

func assertFreshRequest(t *testing.T, req codex.Request, wantModel, wantAttempt, forbidText string) {
	t.Helper()
	if req.Model != wantModel || !strings.Contains(req.CacheKey, wantAttempt) {
		t.Fatalf("request model=%q cache=%q; want model=%q attempt=%q", req.Model, req.CacheKey, wantModel, wantAttempt)
	}
	if forbidText != "" && strings.Contains(requestText(req), forbidText) {
		t.Fatalf("retry carried prior dialogue %q into %s", forbidText, wantAttempt)
	}
}
