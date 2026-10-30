package agent

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestContinuedUsage(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"continued conversation usage", checkContinuedRunUsage},
		{"target change usage", checkModelSwitchUsage},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkContinuedRunUsage(t *testing.T) {
	t.Parallel()
	first := response(call("submit", `{"summary":"first","tests_run":[]}`))
	first.Usage = codex.Usage{Input: 1000001, Output: 1001, CachedInput: 899019}
	first.Tried = []codex.Tried{{Provider: "claude", Model: "failed", Usage: codex.Usage{Input: 2000000, Output: 7}}}
	s, p := testSpec(t, first)
	p.before = func() { s.Clock.(*fixedClock).advance(3 * time.Hour) }
	prior, err := Run(context.Background(), s)
	if err != nil || prior.Kind != "submit" || prior.Usage != (codex.Usage{Input: 3000001, Output: 1008, CachedInput: 899019}) {
		t.Fatalf("prior=%+v error=%v", prior, err)
	}
	second := response(call("list_dir", `{"path":"."}`))
	second.Usage = codex.Usage{Input: 900000, Output: 10, CachedInput: 899020}
	second.Tried = []codex.Tried{{Provider: "claude", Model: "failed", Usage: codex.Usage{Input: 1000001, CachedInput: 800000, Output: 3}}}
	third := response(call("submit", `{"summary":"done","tests_run":[]}`))
	third.Usage = codex.Usage{Input: 900000, Output: 10, CachedInput: 899019}
	p = &queuedProvider{responses: []codex.Response{second, third}}
	s.Provider, s.Prior = p, &prior.Conversation
	s.RoundMessage = "# Restart\nContinue"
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
	if err != nil || result.Kind != "submit" {
		t.Fatalf("result=%+v error=%v", result, err)
	}
	want := codex.Usage{Input: 2800001, CachedInput: 2598039, Output: 23}
	if result.Usage != want || len(p.requests) != 2 || len(events) != 2 {
		t.Fatalf("usage=%+v want=%+v requests=%d events=%d", result.Usage, want, len(p.requests), len(events))
	}
	for i, reply := range []codex.Response{second, third} {
		if events[i].Usage != reply.Usage {
			t.Fatalf("event %d usage=%+v want=%+v", i, events[i].Usage, reply.Usage)
		}
		loopEqual(t, events[i].Tried, reply.Tried)
	}
	for i, item := range prior.Conversation.Items {
		loopEqual(t, p.requests[0].Items[i], item)
	}
	if p.requests[0].NeedsWindow <= 0 || result.Conversation.CharsPerToken <= 0 {
		t.Fatal("continued input measure lost")
	}
}

func checkModelSwitchUsage(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"model", "account", "provider", "none", "old event"} {
		t.Run(change, func(t *testing.T) {
			first := response(call("list_dir", `{"path":"."}`))
			first.Provider, first.Model, first.Account = "codex", "first", "codex"
			first.Usage = codex.Usage{Input: 1000001, Output: 2}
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
			result, err := Run(context.Background(), spec)
			if err != nil || result.Kind != "submit" {
				t.Fatal(result, err)
			}
			if result.Usage != (codex.Usage{Input: 1001001, Output: 5, CachedInput: 20}) {
				t.Fatal(result.Usage)
			}
		})
	}
}
