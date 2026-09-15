package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func invalidArgumentStream() string {
	item := map[string]any{"id": "f1", "type": "function_call", "status": "completed", "call_id": "c1", "name": "workspace_read", "arguments": `{"path":"x","extra":true}`}
	events := []any{
		map[string]any{"type": "response.created", "response": map[string]any{"id": "r1", "status": "in_progress"}},
		map[string]any{"type": "response.output_item.added", "output_index": 0, "item": map[string]any{"id": "f1", "type": "function_call", "call_id": "c1", "name": "workspace_read", "arguments": ""}},
		map[string]any{"type": "response.output_item.done", "output_index": 0, "item": item},
		map[string]any{"type": "response.completed", "response": map[string]any{"id": "r1", "status": "completed", "output": []any{item}, "usage": map[string]any{"input_tokens": 3, "output_tokens": 7}}},
	}
	var out strings.Builder
	for _, event := range events {
		raw, _ := json.Marshal(event)
		fmt.Fprintf(&out, "data: %s\n\n", raw)
	}
	return out.String()
}

func twoNativeCallStream() string {
	first := map[string]any{"id": "f1", "type": "function_call", "status": "completed", "call_id": "c1", "name": "workspace_read", "arguments": `{"path":"x"}`}
	second := map[string]any{"id": "f2", "type": "function_call", "status": "completed", "call_id": "c2", "name": "workspace_read", "arguments": `{"path":"y","extra":true}`}
	events := []any{
		map[string]any{"type": "response.created", "response": map[string]any{"id": "r1", "status": "in_progress"}},
		map[string]any{"type": "response.output_item.added", "output_index": 0, "item": map[string]any{"id": "f1", "type": "function_call", "call_id": "c1", "name": "workspace_read", "arguments": ""}},
		map[string]any{"type": "response.output_item.done", "output_index": 0, "item": first},
		map[string]any{"type": "response.output_item.added", "output_index": 1, "item": map[string]any{"id": "f2", "type": "function_call", "call_id": "c2", "name": "workspace_read", "arguments": ""}},
		map[string]any{"type": "response.output_item.done", "output_index": 1, "item": second},
		map[string]any{"type": "response.completed", "response": map[string]any{"id": "r1", "status": "completed", "output": []any{first, second}, "usage": map[string]any{"input_tokens": 3, "output_tokens": 7}}},
	}
	var out strings.Builder
	for _, event := range events {
		raw, _ := json.Marshal(event)
		fmt.Fprintf(&out, "data: %s\n\n", raw)
	}
	return out.String()
}

func TestInvocationTurnRecordsInvalidArguments(t *testing.T) {
	s, c, first := dispatchNativeStream(t, invalidArgumentStream())
	turn := consumeProcessingTurn(t, s, c, first.Dispatch)
	requireTurnCode(t, turn, ToolCodeInvalidArgument)
	log, err := s.QueryRunLog(context.Background(), c.Lane, c.Run, first.Dispatch)
	if err != nil || len(log.ToolResults) != 1 || log.ToolResults[0].Code != string(ToolCodeInvalidArgument) || log.ToolResults[0].NextAction != "correct_arguments" {
		t.Fatalf("%+v %v", log.ToolResults, err)
	}
	if _, err := s.DispatchTool(context.Background(), ToolCall{Lane: c.Lane, Run: c.Run, Invocation: "later", ID: "write", Tool: "workspace.write", Path: "new.txt", Content: []byte("no")}); classifyToolError(err).Code != ToolCodePermissionDenied {
		t.Fatal(err)
	}
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := reopened.ConsumeInvocationTurn(context.Background(), c.Lane, c.Run, first.Dispatch)
	if err != nil || len(replay.Content) != len(turn.Content) {
		t.Fatal(err)
	}
}

func dispatchNativeStream(t *testing.T, stream string) (*Store, CodexDispatchCommand, DispatchEvidence) {
	t.Helper()
	s, c := nativeHTTPFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, stream) }))
	t.Cleanup(server.Close)
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	if _, _, err := s.beginLoop(context.Background(), LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}}); err != nil {
		t.Fatal(err)
	}
	first, err := executor.Dispatch(context.Background(), c)
	if err != nil || first.OAuth == nil {
		t.Fatal(err)
	}
	return s, c, first
}

func consumeProcessingTurn(t *testing.T, s *Store, c CodexDispatchCommand, dispatch string) InvocationTurn {
	t.Helper()
	turn, err := s.ConsumeInvocationTurn(context.Background(), c.Lane, c.Run, dispatch)
	if err != nil || turn.Output != nil || len(turn.Content) == 0 {
		t.Fatalf("%+v %v", turn, err)
	}
	return turn
}

func requireTurnCode(t *testing.T, turn InvocationTurn, code ToolProcessingCode) {
	t.Helper()
	for _, item := range turn.Content {
		if item.Result != nil && item.Result.Status == ToolFailed && strings.Contains(item.Result.Output, string(code)) {
			return
		}
	}
	t.Fatal(turn.Content)
}

func TestInvocationTurnRejectsSiblingsAndPreservesReceipt(t *testing.T) {
	s, c, first := dispatchNativeStream(t, twoNativeCallStream())
	var firstCall, secondCall string
	var decoded ToolCall
	for _, item := range first.OAuth.Result.Content {
		if item.Call == nil {
			continue
		}
		if firstCall == "" {
			firstCall = item.Call.ID
			var err error
			decoded, err = decodeNativeTool(*item.Call)
			if err != nil {
				t.Fatal(err)
			}
			decoded.Lane, decoded.Run = c.Lane, c.Run
			continue
		}
		secondCall = item.Call.ID
	}
	call := decoded
	receipt, err := json.Marshal(ToolResult{Run: c.Run, Invocation: decoded.Invocation, Call: firstCall, Status: ToolSucceeded, Output: []byte("native read material")})
	if err != nil {
		t.Fatal(err)
	}
	request, _ := json.Marshal(call)
	digest := sha256.Sum256(request)
	if _, err := s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt) VALUES(?,?,?,?)`, c.Run, firstCall, digest[:], receipt); err != nil {
		t.Fatal(err)
	}
	turn, err := s.ConsumeInvocationTurn(context.Background(), c.Lane, c.Run, first.Dispatch)
	if err != nil {
		t.Fatal(err)
	}
	var statuses []string
	for _, item := range turn.Content {
		if item.Result != nil {
			statuses = append(statuses, string(item.Result.Status)+":"+item.Result.Call)
		}
	}
	if strings.Join(statuses, ",") != "succeeded:"+firstCall+",failed:"+secondCall {
		t.Fatal(statuses)
	}
	if _, err := os.Stat("x"); err == nil {
		t.Fatal("sibling executed")
	}
}

func TestInvocationTurnPersistFailureStaysUncommitted(t *testing.T) {
	s, c, first := dispatchNativeStream(t, invalidArgumentStream())
	if _, err := s.db.Exec(`CREATE TRIGGER fail_processing BEFORE INSERT ON studio_tool_calls BEGIN SELECT RAISE(ABORT,'persist failed'); END`); err != nil {
		t.Fatal(err)
	}
	_, err := s.ConsumeInvocationTurn(context.Background(), c.Lane, c.Run, first.Dispatch)
	if err == nil || toolWaitReasons(err)[0] != string(ToolCodeProcessingUncommitted) {
		t.Fatal(err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, c.Run).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}

func TestLoopCrashAfterRejectedToolStillCorrects(t *testing.T) {
	s, c, port := automaticRuntime(t)
	current := recoveryClaimFixture(t, s, &c, &port)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			fmt.Fprint(w, invalidArgumentStream())
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		raw, _ := json.Marshal(body)
		if !strings.Contains(string(raw), string(ToolCodeInvalidArgument)) {
			t.Error("missing correction after reopen", string(raw))
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	defer server.Close()
	http := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }})
	http.transport.endpoint = server.URL
	if _, err := s.db.Exec(`CREATE TRIGGER interrupt_rejected BEFORE INSERT ON studio_progress BEGIN SELECT RAISE(ABORT,'crash after rejected tool'); END`); err != nil {
		t.Fatal(err)
	}
	first, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, http)
	if !errors.Is(err, ErrRunWaiting) || calls != 1 {
		t.Fatal(first.Outcome, calls, err)
	}
	var tools int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, c.Run).Scan(&tools); err != nil || tools != 1 {
		t.Fatal(tools, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER interrupt_rejected`); err != nil {
		t.Fatal(err)
	}
	nextRecoveryClaim(&c, current)
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	http.store = reopened
	result, err := NewAgentExecutor(reopened, port).ExecuteCodex(context.Background(), c, http)
	if err != nil || result.Outcome != "completed" || calls != 2 {
		t.Fatal(result.Outcome, calls, result.WaitReasons, err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, c.Run).Scan(&tools); err != nil || tools != 1 {
		t.Fatal("repeated processing", tools, err)
	}
}

func TestLoopCorrectsInvalidToolArguments(t *testing.T) {
	s, c, port := automaticRuntime(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			fmt.Fprint(w, invalidArgumentStream())
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		raw, _ := json.Marshal(body)
		if !strings.Contains(string(raw), "function_call_output") || !strings.Contains(string(raw), string(ToolCodeInvalidArgument)) {
			t.Error("missing correction", string(raw))
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	result, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, executor)
	if err != nil || result.Outcome != "completed" || calls != 2 {
		t.Fatalf("outcome=%s calls=%d wait=%v err=%v", result.Outcome, calls, result.WaitReasons, err)
	}
	if len(result.WaitReasons) != 0 {
		t.Fatal(result.WaitReasons)
	}
}
