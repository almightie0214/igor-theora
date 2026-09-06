package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestSerializedContextAdmission(t *testing.T) {
	input := ChatInput{Model: "gpt-4.1-2025-04-14", Messages: []ChatMessage{{Role: "system", Content: strings.Repeat("\x00", 180000)}}, MaxOutputTokens: 32}
	if _, err := EncodeChat(input); !errors.Is(err, ErrContextCapacity) {
		t.Fatalf("protected serialized envelope accepted: %v", err)
	}
	input.Messages[0].Content = "small protected contract"
	body, err := EncodeChat(input)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := MeasureContext(input, body)
	if err != nil || observation.EnvelopeBytes != len(body) || observation.EstimatedInputTokens < len(body) || observation.ReserveTokens <= input.MaxOutputTokens {
		t.Fatalf("missing exact measurement: %+v %v", observation, err)
	}
}

func TestContextReplayAndSourceReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "context.sqlite")
	db, s := openJournal(t, path)
	c, reserve := selectionFixture(t, s, true)
	selection, _, err := s.SelectCall(ctx, c, reserve)
	if err != nil {
		t.Fatal(err)
	}
	input := ChatInput{Model: selection.Binding.Route.Model, Messages: []ChatMessage{{Role: "user", Content: "hello"}}, MaxOutputTokens: 32}
	command := DispatchCommand{Lane: c.Lane, Run: c.Run, Selection: selection.ID, Input: input}
	body, _ := EncodeChat(input)
	_, evidence, err := s.beginDispatch(ctx, command, body)
	if err != nil {
		t.Fatal(err)
	}
	evidence.Output.Outcome = ContextCapacityExceeded
	if err = s.saveDispatch(ctx, evidence); err != nil {
		t.Fatal(err)
	}
	source := []byte(strings.Repeat("original", 10000))
	receipt := ToolResult{Run: c.Run, Invocation: "causal-inv", Call: "large", Status: ToolSucceeded, Output: source[:MaxToolOutputBytes], Size: len(source), Digest: sha256.Sum256(source), Truncated: true}
	raw, _ := json.Marshal(receipt)
	if _, err = db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt,source) VALUES(?,?,?,?,?)`, c.Run, "large", []byte("fixture"), raw, source); err != nil {
		t.Fatal(err)
	}
	db.Close()
	_, s = openJournal(t, path)
	if _, _, err = s.beginDispatch(ctx, command, body); !errors.Is(err, ErrContextCapacity) {
		t.Fatalf("replayed rejected envelope: %v", err)
	}
	assertContextSource(t, s, c.Lane, c.Run, receipt, source)
}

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

func TestProviderContextCapacity(t *testing.T) {
	out, err := DecodeChat(400, []byte(`{"error":{"code":"context_length_exceeded"}}`), "gpt-4.1-2025-04-14")
	if err != nil || out.Outcome != ContextCapacityExceeded {
		t.Fatalf("context rejection: %+v %v", out, err)
	}
}
