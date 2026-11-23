package agent

import (
	"fmt"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestAgentRatio(t *testing.T) {
	t.Run("large packet continues without compaction", func(t *testing.T) {
		r, obs, err := runAgentRatioPacket(t, 0)
		if err != nil {
			t.Fatalf("err=%v", err)
		}
		if r.Kind != "submit_review" || obs.turns != 2 || obs.refused || obs.compactions != 0 {
			t.Fatalf("kind=%s obs=%+v", r.Kind, obs)
		}
		if r.Conversation.CharsPerToken != AgentDefaultCharsPerToken || r.Last.Input != 0 {
			t.Fatalf("ratio=%v lastInput=%d", r.Conversation.CharsPerToken, r.Last.Input)
		}
		if obs.secondNeeds <= 0 || obs.secondNeeds > 520000 {
			t.Fatalf("secondNeeds=%d, want 1..520000", obs.secondNeeds)
		}
	})
	t.Run("ratio 1 triggers window refusal and compaction failure", func(t *testing.T) {
		_, obs, err := runAgentRatioPacket(t, 1)
		assertFailure(t, err, "compaction_failed")
		if !obs.refused || obs.secondNeeds <= 520000 {
			t.Fatalf("obs=%+v err=%v", obs, err)
		}
	})
}

type ratioObservation struct {
	turns       int
	secondNeeds int
	refused     bool
	compactions int
}

func runAgentRatioPacket(t *testing.T, priorRatio float64) (Result, ratioObservation, error) {
	t.Helper()
	s, _ := testSpec(t)
	s.Role, s.BaseCommit, s.CandidateCommit = "reviewer", "base", "candidate"
	s.ContextTokens = 520000
	s.Limits.CompactionPercent = 75
	packet := "# Goal review\n" + strings.Repeat("가", 100000) + strings.Repeat("a", 250000)
	s.Packet = packet
	if priorRatio > 0 {
		s.Prior = &Conversation{
			Items:         []codex.Item{{Kind: "message", Role: "user", Text: packet}},
			CharsPerToken: priorRatio,
		}
	}
	s.executor = cliWindowExecutor(strings.Repeat("d", 5000))
	events := cliEvents(&s)
	var obs ratioObservation
	s.Provider = windowProvider(func(req codex.Request) (codex.Response, error) {
		if CheckpointRequest(req) {
			obs.compactions++
			return deltaResponse(`{"notes":["compacted"]}`), nil
		}
		obs.turns++
		if obs.turns == 2 {
			obs.secondNeeds = req.NeedsWindow
		}
		if resp, err := refuseWindow(req, 520000); err != nil {
			obs.refused = true
			return resp, err
		}
		if obs.turns == 1 {
			calls := make([]codex.Item, 8)
			for i := range calls {
				item := call("diff", fmt.Sprintf(`{"path":"file-%d.go"}`, i+1))
				item.CallID = fmt.Sprintf("diff-%d", i+1)
				calls[i] = item
			}
			return cliResponse(calls...), nil
		}
		return cliResponse(roleEnd("reviewer")), nil
	})
	r, err := Run(t.Context(), s)
	for _, e := range *events {
		if compactionNote([]byte(e.Payload)) != nil {
			obs.compactions++
		}
	}
	return r, obs, err
}
