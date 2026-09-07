package studio

import (
	"context"

	"encoding/json"

	"testing"
)

func assertContextSource(t *testing.T, s *Store, lane LaneRef, run AgentRunID, receipt ToolResult, source []byte) {
	t.Helper()
	ctx := context.Background()
	message, err := s.ToolContextMessage(ctx, lane, run, "large", 100)
	if err != nil {
		t.Fatal(err)
	}
	var projection struct {
		Receipt   ToolResult
		ExactOpen string
	}
	if err = json.Unmarshal([]byte(message.Content), &projection); err != nil {
		t.Fatal(err)
	}
	if projection.Receipt.Call != receipt.Call || projection.Receipt.Invocation != receipt.Invocation || projection.Receipt.Digest != receipt.Digest || len(projection.Receipt.Output) != 100 || projection.ExactOpen == "" {
		t.Fatal("lost causal identity or bounds")
	}
	reopened, err := s.toolSource(ctx, ToolCall{Run: run, Source: "large", Offset: len(source) - 20, Limit: 20})
	if err != nil || string(reopened) != string(source[len(source)-20:]) {
		t.Fatal("original unavailable", err)
	}
	foreign := lane
	foreign.Agent = "foreign"
	if _, err = s.ToolContextMessage(ctx, foreign, run, "large", 100); err == nil {
		t.Fatal("private source leaked")
	}
}
