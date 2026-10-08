package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestModelSwitchSkipsFirstInputInBudget(t *testing.T) {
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

func TestPriorTargetSwitchSkipsInputAcrossRuns(t *testing.T) {
	t.Parallel()
	reply := response(call("submit", `{"summary":"done","tests_run":[]}`))
	reply.Provider, reply.Model, reply.Account = "codex", "next", "codex"
	reply.Usage = codex.Usage{Input: 1000, Output: 3}
	spec, _ := testSpec(t, reply)
	spec.Prior = &Conversation{Items: []codex.Item{{Kind: "message", Role: "user", Text: "prior"}}}
	spec.PriorTarget = codex.TargetAccount{Provider: "codex", Model: "before", Account: "codex"}
	spec.Limits.MaxTotalTokens = 10
	result, err := Run(context.Background(), spec)
	if err != nil || result.Kind != "submit" || result.Usage != reply.Usage {
		t.Fatal(result, err)
	}
}

type triedProvider struct {
	resp     codex.Response
	err      error
	requests []codex.Request
}

func (p *triedProvider) Complete(_ context.Context, req codex.Request) (codex.Response, error) {
	p.requests = append(p.requests, req)
	return p.resp, p.err
}

func TestTriedUsageCounted(t *testing.T) {
	t.Parallel()
	for _, compact := range []bool{false, true} {
		for _, ending := range []string{"success", "rejected", "exhausted"} {
			t.Run(fmt.Sprintf("%v/%s", compact, ending), func(t *testing.T) { checkAgentTried(t, compact, ending) })
		}
	}
}

func checkAgentTried(t *testing.T, compact bool, ending string) {
	reply := response(call("submit", `{"summary":"done","tests_run":[]}`))
	if compact {
		reply = deltaResponse(`{"notes":[]}`)
	}
	reply.Usage = codex.Usage{Input: 10, Output: 2}
	reply.Tried = []codex.Tried{{Provider: "xai", Model: "first", Account: "xai", ErrorCode: "denied", Usage: codex.Usage{Input: 1000, Output: 1000, CachedInput: 20}}}
	p := &triedProvider{resp: reply}
	switch ending {
	case "rejected":
		p.err = &codex.ErrProviderRejected{Status: 400, Body: "no"}
	case "exhausted":
		p.err = &codex.ErrAccountExhausted{}
	}
	if p.err != nil {
		p.resp = codex.Response{Tried: reply.Tried}
	}
	spec, _ := testSpec(t)
	if compact {
		spec, _ = compactionSpec(t, 10000, 15000)
	}
	spec.Provider = p
	spec.Limits.MaxTotalTokens = 20
	spec.Fallback = []codex.Target{{Provider: "xai", Model: "second", Effort: "low"}}
	var notes, responses int
	spec.Sink = func(kind string, data json.RawMessage) error {
		if kind == ModelResponse {
			responses++
		}
		if kind == Note && strings.Contains(string(data), "provider_tried") {
			notes++
		}
		return nil
	}
	var result Result
	var err error
	if compact {
		l := loop{spec: spec, started: spec.Clock.Now()}
		l.result.Conversation = *spec.Prior
		err = l.compactIfNeeded(context.Background())
		result = l.result
		wantBudget := 0
		if ending == "success" {
			wantBudget = reply.Usage.Output
		}
		if l.budgetTokens != wantBudget {
			t.Fatal("Tried affected compaction budget", l.budgetTokens, wantBudget)
		}
	} else {
		result, err = Run(context.Background(), spec)
	}
	expected := codex.Usage{Input: 1010, Output: 1002, CachedInput: 20}
	if ending != "success" {
		expected = reply.Tried[0].Usage
	}
	if result.Usage != expected || len(p.requests) != 1 || !reflect.DeepEqual(p.requests[0].Fallback, spec.Fallback) {
		t.Fatal(result, err, p.requests)
	}
	checkTriedEvents(t, ending, err, notes, responses)
}

func checkTriedEvents(t *testing.T, ending string, err error, notes, responses int) {
	if ending == "success" {
		if err != nil || notes != 0 || responses != 1 {
			t.Fatal(err, notes, responses)
		}
	} else if err == nil || notes != 1 || responses != 0 {
		t.Fatal(err, notes, responses)
	}
}

func TestRequestEventOmitsFallback(t *testing.T) {
	t.Parallel()
	reply := response(call("submit", `{"summary":"done","tests_run":[]}`))
	reply.Provider, reply.Model, reply.Account = "codex", "chosen", "codex-2"
	spec, p := testSpec(t, reply)
	spec.Fallback = []codex.Target{{Provider: "xai", Model: "hidden", Effort: "high"}}
	var request, resp json.RawMessage
	spec.Sink = func(kind string, data json.RawMessage) error {
		if kind == ModelRequest {
			request = append(json.RawMessage(nil), data...)
		}
		if kind == ModelResponse {
			resp = append(json.RawMessage(nil), data...)
		}
		return nil
	}
	if _, err := Run(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if len(p.requests[0].Fallback) != 1 || strings.Contains(string(request), "Fallback") || strings.Contains(string(request), "hidden") {
		t.Fatal(string(request), p.requests)
	}
	var stored codex.Response
	if err := json.Unmarshal(resp, &stored); err != nil || stored.Target() != reply.Target() {
		t.Fatal(string(resp), err)
	}
}
