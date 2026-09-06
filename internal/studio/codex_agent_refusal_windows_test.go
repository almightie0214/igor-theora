package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCodexAgentUnsupportedPrivateIsDurableNoSend(t *testing.T) {
	s, c, port := productionRouteSetup(t, false)
	calls, settles := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; fmt.Fprint(w, privateToolStream(t)) }))
	defer server.Close()
	executor := NewCodexExecutor(s, DispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(_ context.Context, _ ReservationResult, e DispatchEvidence) error {
		if e.OAuth.NoDispatch {
			settles++
		}
		return nil
	}})
	executor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, nil, port)
	r, err := agent.ExecuteCodex(context.Background(), LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}, executor)
	if err != nil || r.Outcome != "invocation_unavailable" || calls != 1 || settles != 1 {
		t.Fatalf("private boundary: outcome=%s calls=%d settles=%d err=%v", r.Outcome, calls, settles, err)
	}
	v, err := s.ContextHead(context.Background(), c.Lane, c.Run)
	if err != nil || v.Invocation == nil || len(v.Invocation.Private) != 1 {
		t.Fatal("private reference was dropped", err)
	}
	if r.Budget.Steps != 1 || len(r.Budget.SettlementUnsettled) != 0 {
		t.Fatal("no-send charged or unresolved")
	}
	if _, err = agent.CompleteContextPark(context.Background(), c.Lane, c.Run, v.ID); err != nil {
		t.Fatal("private refusal readback", err)
	}
}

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
	agent := NewAgentExecutor(s, nil, port)
	executor := NewCodexExecutor(s, DispatchPort{})
	_, err = agent.ExecuteCodex(context.Background(), LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}, executor)
	if err == nil {
		t.Fatal("old pending preparation executed")
	}
	after, err := s.ContextHead(context.Background(), c.Lane, c.Run)
	if err != nil || after.ID != before.ID {
		t.Fatal("old context rewritten", err)
	}
}
