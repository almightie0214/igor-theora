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

func reasoningSummaryStream(t *testing.T, encrypted bool) string {
	t.Helper()
	var out strings.Builder
	for _, line := range strings.Split(privateToolStream(t), "\n\n") {
		if line == "" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event); err != nil {
			t.Fatal(err)
		}
		if event["type"] == "response.output_item.done" && event["output_index"] == float64(2) {
			for _, kind := range []string{"response.reasoning_summary_part.added", "response.reasoning_summary_text.delta", "response.reasoning_summary_text.done", "response.reasoning_summary_part.done"} {
				extra := map[string]any{"type": kind, "item_id": "p", "summary_index": 0, "delta": "private-summary-sentinel", "text": "private-summary-sentinel", "part": map[string]any{"type": "summary_text", "text": "private-summary-sentinel"}}
				raw, _ := json.Marshal(extra)
				fmt.Fprintf(&out, "data: %s\n\n", raw)
			}
			setReasoningSummary(event["item"].(map[string]any), encrypted)
		}
		if event["type"] == "response.completed" {
			setReasoningSummary(event["response"].(map[string]any)["output"].([]any)[2].(map[string]any), encrypted)
		}
		raw, _ := json.Marshal(event)
		fmt.Fprintf(&out, "data: %s\n\n", raw)
	}
	return out.String()
}

func TestCodexReasoningSummaryToolLoopParksBeforeReplay(t *testing.T) {
	s, c, port := productionRouteSetup(t, false)
	ctx := context.Background()
	calls, noSend := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; fmt.Fprint(w, reasoningSummaryStream(t, true)) }))
	defer server.Close()
	executor := NewCodexExecutor(s, DispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(_ context.Context, _ ReservationResult, e DispatchEvidence) error {
		if e.OAuth.NoDispatch {
			noSend++
		}
		return nil
	}})
	executor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, nil, port)
	result, err := agent.ExecuteCodex(ctx, LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "summary-probe", WindowSteps: 10}}, executor)
	if err != nil || result.Outcome != "invocation_unavailable" || calls != 1 || noSend != 1 {
		t.Fatalf("private boundary outcome=%s calls=%d noSend=%d err=%v", result.Outcome, calls, noSend, err)
	}
	effects, err := s.ToolEffects(ctx, c.Lane, c.Run, "", 100)
	if err != nil || len(effects) != 1 || effects[0].Status != ToolSucceeded {
		t.Fatal("read Tool did not complete", err)
	}
	view, err := s.ContextHead(ctx, c.Lane, c.Run)
	if err != nil || view.Invocation == nil || len(view.Invocation.Private) != 1 {
		t.Fatal("private source dropped", err)
	}
	if result.Budget.Steps != 1 || len(result.Budget.SettlementUnsettled) != 0 || len(result.Budget.UnsettledEffects) != 0 {
		t.Fatal("settlement or charge changed")
	}
}

func setReasoningSummary(item map[string]any, encrypted bool) {
	item["summary"] = []any{map[string]any{"type": "summary_text", "text": "private-summary-sentinel"}}
	if !encrypted {
		delete(item, "encrypted_content")
	}
}

func TestCodexReasoningSummaryKeepsPrivateAndTerminal(t *testing.T) {
	for _, encrypted := range []bool{true, false} {
		r, _ := capacityFixture()
		out, err := DecodeCodexInvocation(r, []byte(reasoningSummaryStream(t, encrypted)))
		if err != nil || out.Result.Terminal.Effect != "ended" || len(out.Private) != 1 {
			t.Fatalf("supported summary/private capture: %v", err)
		}
		public, _ := json.Marshal(out.Events)
		if strings.Contains(string(public), "private-summary-sentinel") || !strings.Contains(string(out.Private[0].Body), "private-summary-sentinel") {
			t.Fatal("private summary lost or published")
		}
		r.Private = []InvocationPrivateRef{out.Private[0].Ref}
		if _, err = EncodeCodexInvocation(r, nil, out.Private); err == nil {
			t.Fatal("unsupported private replay silently enabled")
		}
	}
}
