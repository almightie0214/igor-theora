package agent

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestContinuedRunSkipsFirstInput(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		continued bool
		firstOut  int
		second    *codex.Usage
		budget    bool
	}{
		{name: "continued first input", continued: true, firstOut: 10},
		{name: "ordinary first input", firstOut: 10, budget: true},
		{name: "continued first output counts", continued: true, firstOut: 1001, budget: true},
		{name: "second input counts", continued: true, firstOut: 10, second: &codex.Usage{Input: 1000, Output: 10}, budget: true},
		{name: "second cached input excluded", continued: true, firstOut: 10, second: &codex.Usage{Input: 900000, CachedInput: 899020, Output: 10}},
		{name: "first output remains in total", continued: true, firstOut: 10, second: &codex.Usage{Input: 900000, CachedInput: 899019, Output: 10}, budget: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := response(call("submit", `{"summary":"done","tests_run":[]}`))
			first.Usage = codex.Usage{Input: 900000, Output: tc.firstOut}
			replies := []codex.Response{first}
			wantUsage := first.Usage
			if tc.second != nil {
				replies[0].Items = []codex.Item{call("list_dir", `{"path":"."}`)}
				second := response(call("submit", `{"summary":"done","tests_run":[]}`))
				second.Usage = *tc.second
				replies = append(replies, second)
				wantUsage.Input += second.Usage.Input
				wantUsage.CachedInput += second.Usage.CachedInput
				wantUsage.Output += second.Usage.Output
			}
			s, p := testSpec(t, replies...)
			s.Continued = tc.continued
			s.Limits.MaxTotalTokens = 1000
			s.Limits.MaxRunDuration = time.Minute
			var events []codex.Response
			s.Sink = func(kind string, data json.RawMessage) error {
				if kind == ModelResponse {
					var resp codex.Response
					if err := json.Unmarshal(data, &resp); err != nil {
						return err
					}
					events = append(events, resp)
				}
				return nil
			}
			result, err := Run(context.Background(), s)
			if tc.budget {
				assertFailure(t, err, "budget_exhausted")
				if result.Kind != "" {
					t.Fatalf("over-budget terminal call executed: %s", result.Kind)
				}
			} else if err != nil || result.Kind != "submit" {
				t.Fatalf("result=%+v error=%v", result, err)
			}
			if result.Usage != wantUsage || len(p.requests) != len(replies) || len(events) != len(replies) {
				t.Fatalf("usage=%+v want=%+v requests=%d events=%d", result.Usage, wantUsage, len(p.requests), len(events))
			}
			for i, event := range events {
				if event.Usage != replies[i].Usage {
					t.Fatalf("event %d usage=%+v want=%+v", i, event.Usage, replies[i].Usage)
				}
			}
		})
	}
}

func TestContinuedRunUsesSuppliedLimits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		tokens   int
		duration time.Duration
	}{
		{name: "zero tokens", duration: time.Minute},
		{name: "negative tokens", tokens: -1, duration: time.Minute},
		{name: "zero duration", tokens: 1000},
		{name: "negative duration", tokens: 1000, duration: -time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := testSpec(t)
			s.Continued = true
			s.Limits.MaxTotalTokens = tc.tokens
			s.Limits.MaxRunDuration = tc.duration
			result, err := Run(context.Background(), s)
			assertFailure(t, err, "budget_exhausted")
			if len(p.requests) != 0 || result.Usage != (codex.Usage{}) {
				t.Fatalf("requests=%d usage=%+v", len(p.requests), result.Usage)
			}
		})
	}
	t.Run("reduced duration", func(t *testing.T) {
		reply := response(call("submit", `{"summary":"done","tests_run":[]}`))
		reply.Usage = codex.Usage{Input: 900000, Output: 10}
		s, p := testSpec(t, reply)
		s.Continued = true
		s.Limits.MaxTotalTokens = 1000
		s.Limits.MaxRunDuration = time.Second
		clock := s.Clock.(*fixedClock)
		p.before = func() { clock.advance(2 * time.Second) }
		result, err := Run(context.Background(), s)
		assertFailure(t, err, "budget_exhausted")
		if len(p.requests) != 1 || result.Kind != "" || result.Usage != reply.Usage {
			t.Fatalf("requests=%d result=%+v", len(p.requests), result)
		}
	})
}
