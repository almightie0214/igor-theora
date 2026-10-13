package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestE2EMaestroGrantsBudget(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxTotalTokens = 100
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			r := response(toolCall("write_file", map[string]string{"path": "t1.txt", "content": "partial"}))
			r.Usage = codex.Usage{Output: 99}
			return r, nil
		}
		if n == 1 {
			r := response(codex.Item{Kind: "message", Role: "assistant", Text: "remaining concrete work"})
			r.Usage = codex.Usage{Output: 2}
			return r, nil
		}
		if !strings.Contains(itemsText(req.Items), "Operator: budget granted — finish the file") {
			t.Errorf("grant direction absent: %s", itemsText(req.Items))
		}
		return writeSubmit("t1.txt", "done"), nil
	})
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("grant_budget", map[string]string{"reason": "finish the file"})), nil
	})
	f.done()
	runs := runsAt(f.runs("t1"), "implement")
	if len(runs) != 2 || runs[0].Attempt != runs[1].Attempt || runs[0].Round != runs[1].Round {
		t.Fatalf("grant changed attempt: %+v", runs)
	}
}

func TestMaestroRetryReason(t *testing.T) {
	t.Parallel()
	f := newFixture(t, oneTask(), nil)
	f.e.deps.Limits.MaxAttempts = 1
	f.e.deps.Limits.MaxFixRounds = 1
	f.provider.set("t1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return rejectReview(), nil
		}
		return passReview(), nil
	})
	f.provider.set("t1/maestro", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("retry", map[string]string{"reason": "take a simpler approach"})), nil
	})
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 && !strings.Contains(itemsText(req.Items), "retry — take a simpler approach") {
			t.Errorf("retry direction missing: %s", itemsText(req.Items))
		}
		return writeSubmit("t1.txt", strings.Repeat("new", n+1)), nil
	})
	f.done()
}
