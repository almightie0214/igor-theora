package agent

import (
	"encoding/json"
	"github.com/almightie0214/igor-theora/core/codex"

	"strings"
	"testing"
)

func compactionSpec(t *testing.T, window, size int, replies ...codex.Response) (Spec, *queuedProvider) {
	s, p := testSpec(t, replies...)
	s.executor = snapshotExecutor()
	s.BaseCommit = "base"
	s.ContextTokens = window
	p.window = window
	s.ProviderName, s.Model, s.Effort = "codex", "test-model", "high"
	s.Prior = &Conversation{CharsPerToken: 2.4, Items: []codex.Item{
		{Kind: "message", Role: "user", Text: "packet"},
		{Kind: "reasoning", Raw: json.RawMessage(`{"type":"reasoning","secret":"raw-only"}`)},
		{Kind: "function_call", CallID: "old", Name: "run", Arguments: `{"argv":["go","test","./core/agent"]}`},
		{Kind: "function_call_output", CallID: "old", Output: strings.Repeat("x", size) + "\n[exit 7]"},
		{Kind: "message", Role: "assistant", Text: "latest"},
	}}
	return s, p
}

func deltaResponse(text string) codex.Response {
	return response(codex.Item{Kind: "message", Role: "assistant", Text: text})
}
