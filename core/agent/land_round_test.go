package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestEmptyRoundMessageIsNotAppended(t *testing.T) {
	t.Parallel()
	for _, withPrior := range []bool{false, true} {
		s, p := testSpec(t, response(call("submit", `{"summary":"done","tests_run":[],"dispositions":[]}`)))
		first := s.Packet
		if withPrior {
			first = "existing conversation"
			s.Prior = &Conversation{Items: []codex.Item{{Kind: "message", Role: "user", Text: first}}}
		}
		_, err := Run(context.Background(), s)
		if err != nil || len(p.requests) != 1 {
			t.Fatalf("prior=%v error=%v requests=%d", withPrior, err, len(p.requests))
		}
		if got := p.requests[0].Items; len(got) != 1 || got[0].Text != first {
			t.Fatalf("empty round appended with prior=%v: %+v", withPrior, got)
		}
	}
}

func TestRoundMessageWithoutPriorIsSentAndEnforced(t *testing.T) {
	t.Parallel()
	s, p := testSpec(t,
		response(call("submit", `{"summary":"missing","tests_run":[],"dispositions":[]}`)),
		response(call("submit", `{"summary":"partial","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"tested"}]}`)),
		response(call("submit", `{"summary":"fixed","tests_run":[],"dispositions":[{"finding":1,"action":"fixed","reason":"tested"},{"finding":2,"action":"rejected","reason":"absent under the contract"}]}`)),
	)
	s.RoundMessage = BuildRoundMessage(1, "", []Finding{{File: "x.go", Summary: "first landing finding"}, {File: "y.go", Summary: "second landing finding"}})
	result, err := Run(context.Background(), s)
	if err != nil || result.Submit == nil || len(result.Submit.Dispositions) != 2 || len(p.requests) != 3 {
		t.Fatalf("result %+v %v requests %d", result, err, len(p.requests))
	}
	first := p.requests[0].Items
	if len(first) != 2 || first[0].Text != s.Packet || first[1].Text != s.RoundMessage {
		t.Fatalf("first request %+v", first)
	}
	for _, req := range p.requests[1:] {
		items := req.Items
		if !strings.Contains(items[len(items)-1].Output, "dispositions must cover every finding exactly once") {
			t.Fatal("invalid round 1 submission was not rejected")
		}
	}
}
