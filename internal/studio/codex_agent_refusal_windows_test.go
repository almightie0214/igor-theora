package studio

import (
	"context"
	"encoding/json"
	"fmt"

	"strings"
	"testing"
)

func privateToolStream(t *testing.T) string {
	t.Helper()
	item := map[string]any{"id": "p", "type": "reasoning", "encrypted_content": "synthetic-private", "summary": []any{}}
	var stream strings.Builder
	for _, line := range strings.Split(codecStream(), "\n\n") {
		if line == "" {
			continue
		}
		var event map[string]any
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event) != nil {
			t.Fatal("fixture stream")
		}
		if event["type"] == "response.completed" {
			for _, extra := range []any{map[string]any{"type": "response.output_item.added", "output_index": 2, "item": map[string]any{"id": "p", "type": "reasoning"}}, map[string]any{"type": "response.output_item.done", "output_index": 2, "item": item}} {
				raw, _ := json.Marshal(extra)
				fmt.Fprintf(&stream, "data: %s\n\n", raw)
			}
			response := event["response"].(map[string]any)
			response["output"] = append(response["output"].([]any), item)
		}
		raw, _ := json.Marshal(event)
		fmt.Fprintf(&stream, "data: %s\n\n", raw)
	}
	return stream.String()
}

func TestCodexAgentOldPreparedRunCannotUpgrade(t *testing.T) {
	s, c, port := productionRouteFixture(t)
	before, err := s.ContextHead(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	agent := NewAgentExecutor(s, port)
	executor := newTestCodexExecutor(s, fixtureCallObserver{})
	_, err = agent.ExecuteCodex(context.Background(), LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}, executor)
	if err == nil {
		t.Fatal("existing preparation executed twice")
	}
	after, err := s.ContextHead(context.Background(), c.Lane, c.Run)
	if err != nil || after.ID != before.ID {
		t.Fatal("existing context rewritten", err)
	}
}
