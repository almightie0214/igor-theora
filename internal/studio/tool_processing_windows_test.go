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
	"time"
)

func nativeFunctionItem(id, callID, name, arguments string) map[string]any {
	return map[string]any{"id": id, "type": "function_call", "status": "completed", "call_id": callID, "name": name, "arguments": arguments}
}

func nativeItemsStream(items ...map[string]any) string {
	events := []any{map[string]any{"type": "response.created", "response": map[string]any{"id": "r1", "status": "in_progress"}}}
	var output []any
	for i, item := range items {
		added := map[string]any{"id": item["id"], "type": item["type"], "call_id": item["call_id"], "name": item["name"], "arguments": ""}
		events = append(events, map[string]any{"type": "response.output_item.added", "output_index": i, "item": added}, map[string]any{"type": "response.output_item.done", "output_index": i, "item": item})
		output = append(output, item)
	}
	events = append(events, map[string]any{"type": "response.completed", "response": map[string]any{"id": "r1", "status": "completed", "output": output, "usage": map[string]any{"input_tokens": 3, "output_tokens": 7}}})
	var out strings.Builder
	for _, event := range events {
		raw, _ := json.Marshal(event)
		fmt.Fprintf(&out, "data: %s\n\n", raw)
	}
	return out.String()
}

func invalidArgumentStream() string {
	return nativeItemsStream(nativeFunctionItem("f1", "c1", "workspace_read", `{"path":"x","extra":true}`))
}

func twoNativeCallStream() string {
	return nativeItemsStream(nativeFunctionItem("f1", "c1", "workspace_read", `{"path":"x"}`), nativeFunctionItem("f2", "c2", "workspace_read", `{"path":"y","extra":true}`))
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
	return s, c, dispatchPreparedStream(t, s, c, stream)
}

func dispatchPreparedStream(t *testing.T, s *Store, c CodexDispatchCommand, stream string) DispatchEvidence {
	t.Helper()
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
	return first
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

func TestInvocationTurnIgnoresPublicCompanionInsertFailure(t *testing.T) {
	s, c, first := dispatchNativeStream(t, nativeCallStream("workspace_read", "c1", `{"path":"x"}`))
	if _, err := s.db.Exec(`CREATE TRIGGER fail_public_companion BEFORE INSERT ON studio_run_log_observations WHEN NEW.target='call' BEGIN SELECT RAISE(ABORT,'public companion failed'); END`); err != nil {
		t.Fatal(err)
	}
	turn := consumeProcessingTurn(t, s, c, first.Dispatch)
	for _, item := range turn.Content {
		if item.Result != nil && item.Result.Status != ToolSucceeded {
			t.Fatal("public companion changed Tool result", turn.Content)
		}
	}
	var receipts int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=? AND json_extract(receipt,'$.Status')='succeeded'`, c.Run).Scan(&receipts); err != nil || receipts != 1 {
		t.Fatal("authoritative receipt was not preserved", receipts, err)
	}
	var companions int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_run_log_observations WHERE target='call' AND payload LIKE '%call_receipt%'`).Scan(&companions); err != nil || companions != 0 {
		t.Fatal("failed companion was partially persisted", companions, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER fail_public_companion`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.appendRunLogBatch(t.Context(), c.Lane, c.Run, first.Dispatch, []RunLogPublicObservation{publicRunLogUpdate("record/later", c.Request.ID, "record", first.Dispatch+"/later", "call_confirmation", "", "ended")}); err != nil {
		t.Fatal("later independent public update was disabled", err)
	}
}

func TestInvocationTurnIntentPersistFailureStaysUncommitted(t *testing.T) {
	s, c, first := dispatchNativeStream(t, nativeCallStream("workspace_read", "c1", `{"path":"x"}`))
	if _, err := s.db.Exec(`CREATE TRIGGER fail_unknown_intent BEFORE INSERT ON studio_tool_calls WHEN json_extract(NEW.receipt,'$.Status')='effect_unknown' BEGIN SELECT RAISE(ABORT,'intent failed'); END`); err != nil {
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
	if _, err := s.db.Exec(`DROP TRIGGER fail_unknown_intent`); err != nil {
		t.Fatal(err)
	}
	turn := consumeProcessingTurn(t, s, c, first.Dispatch)
	for _, item := range turn.Content {
		if item.Result != nil && (item.Result.Status != ToolSucceeded || strings.Contains(item.Result.Output, string(ToolCodeInvalidArgument))) {
			t.Fatal(turn.Content)
		}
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

func TestLoopIntentPersistFailureWaitsForRetry(t *testing.T) {
	s, c, port := automaticRuntime(t)
	if _, err := s.db.Exec(`CREATE TRIGGER fail_unknown_intent BEFORE INSERT ON studio_tool_calls WHEN json_extract(NEW.receipt,'$.Status')='effect_unknown' BEGIN SELECT RAISE(ABORT,'intent failed'); END`); err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, nativeCallStream("workspace_read", "c1", `{"path":"x"}`))
	}))
	t.Cleanup(server.Close)
	http := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	http.transport.endpoint = server.URL
	result, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, http)
	if !errors.Is(err, ErrRunWaiting) || calls != 1 || len(result.WaitReasons) == 0 || result.WaitReasons[0] != string(ToolCodeProcessingUncommitted) {
		t.Fatal(result.Outcome, calls, result.WaitReasons, err)
	}
	var tools int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, c.Run).Scan(&tools); err != nil || tools != 0 {
		t.Fatal(tools, err)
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

func nativeCallStream(name, callID, arguments string) string {
	return nativeItemsStream(nativeFunctionItem("f1", callID, name, arguments))
}

func extraThenValidStream() string {
	return nativeItemsStream(nativeFunctionItem("f1", "c1", "workspace_read", `{"path":"x","extra":true}`), nativeFunctionItem("f2", "c2", "workspace_read", `{"path":"x"}`))
}

func processingByCall(turn InvocationTurn) map[string]ToolProcessingResult {
	out := map[string]ToolProcessingResult{}
	for _, item := range turn.Content {
		if item.Result == nil {
			continue
		}
		var p ToolProcessingResult
		if json.Unmarshal([]byte(item.Result.Output), &p) == nil && p.Code != "" {
			out[item.Result.Call] = p
		}
	}
	return out
}

func TestInvocationTurnCauseIsTheFailingCall(t *testing.T) {
	s, c, first := dispatchNativeStream(t, twoNativeCallStream())
	assertCauseAttribution(t, first, consumeProcessingTurn(t, s, c, first.Dispatch), ToolCodeInvalidArgument)
}

func TestInvocationTurnPermissionCauseIsTheFailingCall(t *testing.T) {
	s, c, first := dispatchNativeStream(t, nativeItemsStream(nativeFunctionItem("f1", "c1", "workspace_read", `{"path":"x"}`), nativeFunctionItem("f2", "c2", "workspace.write", `{"path":"y","content":"z"}`)))
	assertCauseAttribution(t, first, consumeProcessingTurn(t, s, c, first.Dispatch), ToolCodePermissionDenied)
}

func TestInvocationTurnRevokedTemporaryDoesNotExecuteSiblings(t *testing.T) {
	t.Run("revoked", func(t *testing.T) { testRevokedTemporarySibling(t, false) })
	t.Run("expired", func(t *testing.T) { testRevokedTemporarySibling(t, true) })
}

func testRevokedTemporarySibling(t *testing.T, expired bool) {
	t.Helper()
	s, loop, port := nativeToolsRuntime(t, []string{"workspace.read", "workspace.write", "tool.request"})
	active, expires := true, time.Now().Add(time.Hour)
	bindRevocablePatchGrant(t, s, loop, func() bool { return active && expires.After(time.Now()) })
	c := composeNativeRequest(t, s, loop, port)
	stream := nativeItemsStream(
		nativeFunctionItem("f1", "c1", "workspace_write", `{"path":"y","content":"z"}`),
		nativeFunctionItem("f2", "c2", "workspace_patch", `{"files":[{"path":"p.txt","operation":"create","content":"n"}]}`),
	)
	first := dispatchPreparedStream(t, s, c, stream)
	if expired {
		expires = time.Now().Add(-time.Second)
	} else {
		active = false
	}
	turn := consumeProcessingTurn(t, s, c, first.Dispatch)
	assertCauseAttribution(t, first, turn, ToolCodePermissionDenied)
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.Admission.Execution.Workspace + string(os.PathSeparator) + "y"); err == nil {
		t.Fatal("write executed")
	}
}

func TestInvocationTurnTemporaryQueryFailureDoesNotComplete(t *testing.T) {
	s, loop, port := nativeToolsRuntime(t, []string{"workspace.read", "workspace.write", "tool.request"})
	failQuery := false
	s.BindTemporaryTools(TemporaryToolPort{
		Request: func(context.Context, RunManifest, string, string, string, string) (TemporaryToolDecision, error) {
			return TemporaryToolDecision{Grant: "grant", Tool: "workspace.patch", Status: "granted"}, nil
		},
		Use: func(_ context.Context, _ RunManifest, _ string, apply func() error) error {
			if failQuery {
				return errors.New("temporary states query failed")
			}
			return apply()
		},
	})
	call := ToolCall{Lane: loop.Lane, Run: loop.Run, Invocation: "inv", ID: "request", Tool: "tool.request", RequestedTool: "workspace.patch", Reason: "edit existing file", Impact: "assigned workspace"}
	if _, err := s.DispatchTool(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	c := composeNativeRequest(t, s, loop, port)
	stream := nativeItemsStream(
		nativeFunctionItem("f1", "c1", "workspace_write", `{"path":"y","content":"z"}`),
		nativeFunctionItem("f2", "c2", "workspace_patch", `{"files":[{"path":"p.txt","operation":"create","content":"n"}]}`),
	)
	first := dispatchPreparedStream(t, s, c, stream)
	failQuery = true
	_, err := s.ConsumeInvocationTurn(context.Background(), c.Lane, c.Run, first.Dispatch)
	requireToolInvestigation(t, err)
	var extra int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=? AND call_id<>?`, c.Run, call.ID).Scan(&extra); err != nil || extra != 0 {
		t.Fatal(extra, err)
	}
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.Admission.Execution.Workspace + string(os.PathSeparator) + "y"); err == nil {
		t.Fatal("write executed")
	}
	failQuery = false
	turn := consumeProcessingTurn(t, s, c, first.Dispatch)
	got := processingByCall(turn)
	if len(got) != 0 {
		t.Fatal(got)
	}
}

func bindRevocablePatchGrant(t *testing.T, s *Store, loop LoopCommand, live func() bool) {
	t.Helper()
	s.BindTemporaryTools(TemporaryToolPort{
		Request: func(context.Context, RunManifest, string, string, string, string) (TemporaryToolDecision, error) {
			return TemporaryToolDecision{Grant: "grant", Tool: "workspace.patch", Status: "granted"}, nil
		},
		Use: func(_ context.Context, _ RunManifest, _ string, apply func() error) error {
			if !live() {
				return errors.New("Tool denied")
			}
			return apply()
		},
	})
	call := ToolCall{Lane: loop.Lane, Run: loop.Run, Invocation: "inv", ID: "request", Tool: "tool.request", RequestedTool: "workspace.patch", Reason: "edit existing file", Impact: "assigned workspace"}
	if _, err := s.DispatchTool(context.Background(), call); err != nil {
		t.Fatal(err)
	}
}

func composeNativeRequest(t *testing.T, s *Store, loop LoopCommand, port ReservationPort) CodexDispatchCommand {
	t.Helper()
	ctx := context.Background()
	firstID := fmt.Sprintf("%s-inv-1", loop.Run)
	selected, _, err := s.SelectCall(ctx, SelectionCommand{Lane: loop.Lane, Run: loop.Run, Invocation: firstID, Dispatch: firstID + "-http"}, port)
	if err != nil {
		t.Fatal(err)
	}
	account, err := s.Account(ctx, AccountID(selected.Binding.Route.Account))
	if err != nil {
		t.Fatal(err)
	}
	request, err := s.ComposeCodexRequest(ctx, loop.Lane, loop.Run, selected, CodexRequestInput{Content: []InvocationContent{{ID: "user", Kind: "text", Role: "user", Text: "review"}}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.ComposeInvocationContext(ctx, InvocationContextCommand{Lane: loop.Lane, Run: loop.Run, Checkpoint: "checkpoint", RemainingWork: "work", Request: request})
	if err != nil || view.Invocation == nil {
		t.Fatal(err)
	}
	return CodexDispatchCommand{Lane: loop.Lane, Run: loop.Run, Selection: selected.ID, Prepared: account, Request: *view.Invocation, ContextView: view.ID}
}

func assertCauseAttribution(t *testing.T, first DispatchEvidence, turn InvocationTurn, code ToolProcessingCode) {
	t.Helper()
	got := processingByCall(turn)
	var ids []string
	for _, item := range first.OAuth.Result.Content {
		if item.Call != nil {
			ids = append(ids, item.Call.ID)
		}
	}
	if len(ids) != 2 || got[ids[0]].Code != ToolCodeNotExecuted || got[ids[1]].Code != code || got[ids[0]].CauseCall != ids[1] {
		t.Fatalf("%v %+v", ids, got)
	}
}

func TestInvocationTurnCompletesPartialRejectWithoutDispatch(t *testing.T) {
	s, c, first := dispatchNativeStream(t, extraThenValidStream())
	var causeID, siblingID string
	var causeCall ToolCall
	for _, item := range first.OAuth.Result.Content {
		if item.Call == nil {
			continue
		}
		if causeID == "" {
			causeID = item.Call.ID
			decoded, err := decodeNativeTool(*item.Call)
			if err == nil {
				t.Fatal("cause call decoded")
			}
			causeCall = decoded
			causeCall.Lane, causeCall.Run = c.Lane, c.Run
			continue
		}
		siblingID = item.Call.ID
	}
	result, err := s.recordToolProcessing(context.Background(), causeCall, first.Dispatch, processingOutcome(ToolCodeInvalidArgument, causeCall, first.Dispatch, "argument fields do not match the Tool schema", "", nil))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != ToolFailed {
		t.Fatal(result)
	}
	turn := consumeProcessingTurn(t, s, c, first.Dispatch)
	got := processingByCall(turn)
	if got[causeID].Code != ToolCodeInvalidArgument || got[siblingID].Code != ToolCodeNotExecuted || got[siblingID].CauseCall != causeID {
		t.Fatalf("%+v", got)
	}
}

func TestInvocationTurnRejectBatchIsAtomic(t *testing.T) {
	s, c, first := dispatchNativeStream(t, extraThenValidStream())
	if _, err := s.db.Exec(`CREATE TRIGGER fail_second BEFORE INSERT ON studio_tool_calls WHEN (SELECT count(*) FROM studio_tool_calls WHERE run_id=NEW.run_id) >= 1 BEGIN SELECT RAISE(ABORT,'second'); END`); err != nil {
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
	if _, err := s.db.Exec(`DROP TRIGGER fail_second`); err != nil {
		t.Fatal(err)
	}
	turn := consumeProcessingTurn(t, s, c, first.Dispatch)
	if len(processingByCall(turn)) != 2 {
		t.Fatal(turn.Content)
	}
}

func nativeToolsRuntime(t *testing.T, tools []string) (*Store, LoopCommand, ReservationPort) {
	t.Helper()
	s, c, port := automaticRuntime(t)
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	var material map[string]any
	if err := json.Unmarshal(m.Admission.Crew, &material); err != nil {
		t.Fatal(err)
	}
	material["Tools"] = tools
	raw, _ := json.Marshal(material)
	captured, err := CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	origin := m.Admission.Origin
	origin.NodeRun.RunID += "-tools"
	next, err := s.Admit(context.Background(), AdmissionCommand{Lane: c.Lane, Origin: origin, Crew: captured, Execution: m.Admission.Execution, ContextView: m.Admission.ContextView, Budget: m.Admission.Budget})
	if err != nil {
		t.Fatal(err)
	}
	return s, LoopCommand{Lane: c.Lane, Run: next.ID, Progress: c.Progress}, port
}

func executeCodexCorrection(t *testing.T, s *Store, c LoopCommand, port ReservationPort, firstStream, want string) {
	t.Helper()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			fmt.Fprint(w, firstStream)
			return
		}
		raw, _ := json.Marshal(map[string]any{})
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		} else {
			raw, _ = json.Marshal(body)
		}
		if !strings.Contains(string(raw), want) {
			t.Error("missing correction", string(raw))
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	t.Cleanup(server.Close)
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	result, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, executor)
	if err != nil || result.Outcome != "completed" || calls != 2 {
		t.Fatalf("outcome=%s calls=%d wait=%v err=%v", result.Outcome, calls, result.WaitReasons, err)
	}
}

func TestLoopCorrectsUnknownToolAndBrokenJSON(t *testing.T) {
	for _, tc := range []struct {
		name, stream, want string
	}{
		{"unknown", nativeCallStream("workspace_delete", "c1", `{"path":"x"}`), string(ToolCodeUnknownTool)},
		{"broken json", nativeCallStream("workspace_read", "c1", `{"path":`), string(ToolCodeInvalidArgument)},
		{"missing call id", nativeCallStream("workspace_read", "", `{"path":"x"}`), malformedBindingGuidance},
		{"duplicate call id", nativeItemsStream(nativeFunctionItem("f1", "c1", "workspace_read", `{"path":"x"}`), nativeFunctionItem("f2", "c1", "workspace_read", `{"path":"y"}`)), malformedBindingGuidance},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, c, port := automaticRuntime(t)
			executeCodexCorrection(t, s, c, port, tc.stream, tc.want)
		})
	}
}

func TestLoopCorrectsInvalidProcessArguments(t *testing.T) {
	s, c, port := nativeToolsRuntime(t, []string{"workspace.read", "process.run"})
	executeCodexCorrection(t, s, c, port, nativeCallStream("process_run", "c1", `{"executable":"go","args":"version"}`), string(ToolCodeInvalidArgument))
	var processes int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_process_calls WHERE run_id=?`, c.Run).Scan(&processes); err != nil || processes != 0 {
		t.Fatal(processes, err)
	}
}

func TestCapabilityWaitDoesNotRecordMalformedBinding(t *testing.T) {
	s, c, port := nativeToolsRuntime(t, []string{"workspace.read", "process.run"})
	current := recoveryClaimFixture(t, s, &c, &port)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, nativeCallStream("process_run", "c1", `{"executable":"go","args":["version"]}`))
	}))
	t.Cleanup(server.Close)
	http := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	http.transport.endpoint = server.URL
	result, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, http)
	if !errors.Is(err, ErrRunWaiting) || calls != 1 || len(result.Dispatches) != 1 {
		t.Fatal(result.Outcome, calls, result.Dispatches, err)
	}
	dispatch := result.Dispatches[0]
	assertNoMalformedBinding(t, s, c.Run, dispatch, result.WaitReasons)
	nextRecoveryClaim(&c, current)
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	http.store = reopened
	result, err = NewAgentExecutor(reopened, port).ExecuteCodex(context.Background(), c, http)
	if !errors.Is(err, ErrRunWaiting) || calls != 1 {
		t.Fatal(result.Outcome, calls, err)
	}
	assertNoMalformedBinding(t, reopened, c.Run, dispatch, result.WaitReasons)
	var processes int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_process_calls WHERE run_id=?`, c.Run).Scan(&processes); err != nil || processes != 0 {
		t.Fatal(processes, err)
	}
}

func assertNoMalformedBinding(t *testing.T, s *Store, run AgentRunID, dispatch string, reasons []string) {
	t.Helper()
	if len(reasons) == 0 || reasons[0] != string(ToolCodeCapabilityUnavailable) {
		t.Fatal(reasons)
	}
	code, found, err := s.responseProcessingRecorded(context.Background(), run, dispatch)
	if err != nil || found && code == string(ToolCodeMalformedBinding) {
		t.Fatal(code, found, err)
	}
}
