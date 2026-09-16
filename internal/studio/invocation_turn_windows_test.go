package studio

import (
	"context"

	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func nativeFinalStream() string {
	text := `{"contract":"findings_and_verdict","summary":"reviewed","verdict":"pass","findings":[]}`
	content := []any{map[string]any{"type": "output_text", "text": text}}
	item := map[string]any{"id": "m2", "type": "message", "status": "completed", "content": content}
	events := []any{
		map[string]any{"type": "response.created", "response": map[string]any{"id": "r2", "status": "in_progress"}},
		map[string]any{"type": "response.output_item.added", "output_index": 0, "item": map[string]any{"id": "m2", "type": "message"}},
		map[string]any{"type": "response.output_item.done", "output_index": 0, "item": item},
		map[string]any{"type": "response.completed", "response": map[string]any{"id": "r2", "status": "completed", "output": []any{item}, "usage": map[string]any{"input_tokens": 3, "output_tokens": 7}}},
	}
	var out strings.Builder
	for _, event := range events {
		raw, _ := json.Marshal(event)
		fmt.Fprintf(&out, "data: %s\n\n", raw)
	}
	return out.String()
}

func TestInvocationTurnConsumesNativeToolResult(t *testing.T) {
	s, c := nativeHTTPFixture(t)
	ctx := context.Background()
	count := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		if count == 1 {
			fmt.Fprint(w, codecStream())
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		raw, _ := json.Marshal(body)
		if !strings.Contains(string(raw), "function_call_output") || !strings.Contains(string(raw), "native read material") {
			t.Error("missing native result", string(raw))
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	if _, _, err := s.beginLoop(ctx, LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}); err != nil {
		t.Fatal(err)
	}
	first, err := executor.Dispatch(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.ConsumeInvocationTurn(ctx, c.Lane, c.Run, first.Dispatch)
	if err != nil || turn.Output != nil {
		t.Fatalf("turn: %+v %v", turn, err)
	}
	replay, replayedEffects := replayTurnWithUnknownEffect(t, s, c, first.Dispatch, turn)
	c.Request.ID = "native-second"
	c.Request.Content = append(c.Request.Content, replay.Content...)
	c.Mappings = first.OAuth.Mappings
	port := ReservationPort{Availability: func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{Available: true, Capacity: 2}, nil
	}, Reserve: func(_ context.Context, b CallBinding, claim CallExecutionClaim) (ReservationResult, error) {
		return ReservationResult{ReservationID: "native-second-reservation", Binding: b}, nil
	}}
	selection, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: c.Request.ID, Dispatch: "native-second-dispatch"}, port)
	if err != nil {
		t.Fatal(err)
	}
	c.Selection = selection.ID
	second, err := executor.Dispatch(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	final, err := s.ConsumeInvocationTurn(ctx, c.Lane, c.Run, second.Dispatch)
	if err != nil || final.Output == nil || final.Output.Verdict != "pass" || count != 2 {
		t.Fatalf("final %+v %v count=%d", final, err, count)
	}
	finalEffects, err := s.ToolEffects(ctx, c.Lane, c.Run, "", 10)
	if err != nil || !reflect.DeepEqual(finalEffects, replayedEffects) {
		t.Fatal("completed replay redispatched an effect", finalEffects, err)
	}
}

func replayTurnWithUnknownEffect(t *testing.T, s *Store, c CodexDispatchCommand, dispatch string, turn InvocationTurn) (InvocationTurn, []ToolEffect) {
	t.Helper()
	ctx := context.Background()
	unknown, _ := json.Marshal(processReceipt{Run: c.Run, Invocation: "unrelated-invocation", Call: "unrelated-process", Status: ToolEffectUnknown})
	if _, err := s.db.Exec(`INSERT INTO studio_process_calls(run_id,call_id,receipt) VALUES(?,?,?)`, c.Run, "unrelated-process", unknown); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := reopened.ConsumeInvocationTurn(ctx, c.Lane, c.Run, dispatch)
	if err != nil || !reflect.DeepEqual(replay, turn) {
		t.Fatal("receipt replay", replay, err)
	}
	effects, err := reopened.ToolEffects(ctx, c.Lane, c.Run, "", 10)
	if err != nil || len(effects) != 2 {
		t.Fatal("replay changed durable effects", effects, err)
	}
	return replay, effects
}

func TestInvocationToolAuthorityRejectsHiddenAndChangedSchema(t *testing.T) {
	s, c := nativeHTTPFixture(t)
	ctx := context.Background()
	for _, tools := range [][]InvocationToolDefinition{
		nativeToolDefinitions([]string{"workspace.write"}),
		{{Name: "workspace.read", Schema: json.RawMessage(`{"type":"object"}`)}},
	} {
		request := c.Request
		request.Tools = tools
		if err := s.authorizeInvocationRequest(ctx, c.Lane, c.Run, request); err == nil {
			t.Fatal("authority/schema bypass")
		}
	}
	if _, err := s.InvocationTools(ctx, LaneRef{}, c.Run); err == nil {
		t.Fatal("foreign lane")
	}
}

func nativeHTTPFixture(t *testing.T) (*Store, CodexDispatchCommand) {
	t.Helper()
	s, c, _ := productionRouteFixture(t)
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(m.Admission.Execution.Workspace, "x"), []byte("native read material"), 0600); err != nil {
		t.Fatal(err)
	}
	return s, c
}
