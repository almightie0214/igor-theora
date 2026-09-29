package studio

import (
	"context"
	"encoding/json"
	"testing"
)

func TestRunDetailLogBrokerResults(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	ctx := context.Background()
	wire, err := EncodeCodexInvocation(c.Request, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, d, err := s.beginOAuthDispatch(ctx, c, wire)
	if err != nil {
		t.Fatal(err)
	}
	call := InvocationToolCall{ID: "read", Invocation: c.Request.ID, Name: "workspace.read", Arguments: json.RawMessage(`{"path":"README.md"}`)}
	d.Invocation.Events = []InvocationEvent{{Kind: "content", Content: &InvocationContent{Call: &call}}, {Kind: "content", Content: &InvocationContent{Call: &call}}}
	if err = s.saveDispatch(ctx, d); err != nil {
		t.Fatal(err)
	}
	got, err := s.QueryRunLog(ctx, c.Lane, c.Run, d.Dispatch)
	if err != nil || len(got.ToolResults) != 0 || got.OutputContract != c.Request.OutputContract {
		t.Fatal(got, err)
	}
	r := ToolResult{Run: c.Run, Invocation: call.Invocation, Call: call.ID, Status: ToolFailed, Output: []byte("permission denied"), Error: "read failed", Size: 17, Truncated: true}
	raw, _ := json.Marshal(r)
	if _, err = s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt) VALUES(?,?,?,?)`, c.Run, call.ID, make([]byte, 32), raw); err != nil {
		t.Fatal(err)
	}
	got, err = s.QueryRunLog(ctx, c.Lane, c.Run, d.Dispatch)
	if err != nil || len(got.ToolResults) != 1 {
		t.Fatal(got, err)
	}
	result := got.ToolResults[0]
	expected := RunLogToolResult{Call: call.ID, Status: "failed", Output: "permission denied", Error: "read failed", Size: 17, Truncated: true}
	if result != expected {
		t.Fatal(result)
	}
	// A receipt for the same call in a different invocation is never joined.
	r.Invocation = "foreign"
	raw, _ = json.Marshal(r)
	if _, err = s.db.Exec(`UPDATE studio_tool_calls SET receipt=? WHERE run_id=? AND call_id=?`, raw, c.Run, call.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.QueryRunLog(ctx, c.Lane, c.Run, d.Dispatch); err == nil {
		t.Fatal("foreign invocation receipt accepted")
	}
}
