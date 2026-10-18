package agent

import (
	"context"
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"
	"testing"
	"time"
)

func TestContinuedBudget(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"ContinuedRunSkipsFirstInput", checkContinuedRunSkipsFirstInput},
		{"ModelSwitchSkipsFirstInputInBudget", checkModelSwitchSkipsFirstInputInBudget},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkContinuedRunSkipsFirstInput(t *testing.T) {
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

func checkModelSwitchSkipsFirstInputInBudget(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"model", "account", "provider", "none", "old event"} {
		t.Run(change, func(t *testing.T) {
			first := response(call("list_dir", `{"path":"."}`))
			first.Provider, first.Model, first.Account = "codex", "first", "codex"
			first.Usage = codex.Usage{Input: 10, Output: 2}
			second := response(call("submit", `{"summary":"done","tests_run":[]}`))
			second.Provider, second.Model, second.Account = first.Provider, first.Model, first.Account
			second.Usage = codex.Usage{Input: 1000, Output: 3, CachedInput: 20}
			switch change {
			case "model":
				second.Model = "second"
			case "account":
				second.Account = "codex-2"
			case "provider":
				second.Provider = "xai"
			case "old event":
				first.Model = ""
			}
			spec, _ := testSpec(t, first, second)
			spec.Limits.MaxTotalTokens = 20
			result, err := Run(context.Background(), spec)
			if change == "none" || change == "old event" {
				assertFailure(t, err, "budget_exhausted")
			} else if err != nil || result.Kind != "submit" {
				t.Fatal(result, err)
			}
			if result.Usage != (codex.Usage{Input: 1010, Output: 5, CachedInput: 20}) {
				t.Fatal(result.Usage)
			}
		})
	}
}
