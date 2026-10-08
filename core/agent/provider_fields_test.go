package agent

import (
	"context"
	"errors"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestContextOverflowIsBudgetExhausted(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		resp    codex.Response
		err     error
		failure string
	}{
		{resp: codex.Response{Status: "failed", ErrorCode: "context_length_exceeded", Error: "too long"}, failure: "budget_exhausted"},
		{err: codex.ErrContextOverflow, failure: "budget_exhausted"},
		{resp: codex.Response{Status: "failed", ErrorCode: "invalid_model", Error: "bad model"}, failure: "provider_rejected"},
		{resp: codex.Response{Status: "failed", Error: "context_length_exceeded"}, failure: "provider_rejected"},
		{err: &codex.ErrProviderRejected{Status: 400, Body: "invalid model"}, failure: "provider_rejected"},
	} {
		s, p := testSpec(t, tc.resp)
		p.err = tc.err
		s.CacheKey = "g/t/a2/implementer"
		_, err := Run(context.Background(), s)
		var failure *RunError
		if !errors.As(err, &failure) || failure.Failure != tc.failure {
			t.Fatalf("want %s: %v", tc.failure, err)
		}
		if len(p.requests) != 1 || p.requests[0].CacheKey != s.CacheKey {
			t.Fatalf("cache key not passed: %+v", p.requests)
		}
	}
}
