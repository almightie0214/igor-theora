package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
)

func TestTokenObservationReadsProcessOwnerReceipt(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	p := processReceipt{Run: c.Run, Invocation: "process-inv", Call: "process-call", Status: ToolSucceeded, Exited: true, DrainComplete: true, DescendantsCleared: true, Stdout: []byte("completed process output")}
	raw, _ := json.Marshal(p)
	if _, err := s.db.Exec(`INSERT INTO studio_process_calls VALUES(?,?,?)`, c.Run, p.Call, raw); err != nil {
		t.Fatal(err)
	}
	call := InvocationToolCall{ID: p.Call, Invocation: p.Invocation, Name: "process.run"}
	err := s.transaction(context.Background(), func(tx *sql.Tx) error {
		result, err := tokenToolReceipt(context.Background(), tx, c.Run, call)
		if err != nil {
			return err
		}
		if result.Status != ToolSucceeded || result.Invocation != p.Invocation || len(result.Output) == 0 {
			t.Fatal(result)
		}
		wrong := call
		wrong.Invocation = "foreign"
		if _, err := tokenToolReceipt(context.Background(), tx, c.Run, wrong); err == nil {
			t.Fatal("foreign invocation receipt accepted")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTokenObservationReadsRejectedProcessProcessingReceipt(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	call := ToolCall{Lane: c.Lane, Run: c.Run, Invocation: "process-rejected-inv", ID: "process-rejected-call", Tool: "process.run"}
	want, err := s.recordToolProcessing(t.Context(), call, "process-rejected-dispatch", processingOutcome(ToolCodeInvalidArgument, call, "process-rejected-dispatch", "invalid process admission", "", nil))
	if err != nil {
		t.Fatal(err)
	}
	err = s.transaction(t.Context(), func(tx *sql.Tx) error {
		got, err := tokenToolReceipt(t.Context(), tx, c.Run, InvocationToolCall{ID: call.ID, Invocation: call.Invocation, Name: call.Tool})
		if err != nil {
			return err
		}
		if got.Status != want.Status || got.Error != want.Error || string(got.Output) != string(want.Output) {
			t.Fatal(got, want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTokenObservationSkipsContextUpdateReceipt(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	tool := InvocationToolCall{ID: "workspace-read", Invocation: "context-invocation", Name: "workspace.read"}
	receipt, _ := json.Marshal(ToolResult{Run: c.Run, Invocation: tool.Invocation, Call: tool.ID, Status: ToolSucceeded})
	if _, err := s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt) VALUES(?,?,?,?)`, c.Run, tool.ID, make([]byte, 32), receipt); err != nil {
		t.Fatal(err)
	}
	dispatch := DispatchEvidence{
		Operation: CallOperation{Binding: CallBinding{AgentRun: string(c.Run)}},
		Invocation: &InvocationDispatchEvidence{Result: InvocationResult{Content: []InvocationContent{
			{Call: &InvocationToolCall{ID: "context-update", Invocation: "context-invocation", Name: "context.update"}},
			{Call: &tool},
		}}},
	}
	var work tokenWorkEvidence
	err := s.transaction(t.Context(), func(tx *sql.Tx) error {
		return appendTokenToolEvidence(t.Context(), tx, dispatch, &work)
	})
	if err != nil || len(work.ToolResults) != 1 || work.ToolResults[0].Call != tool.ID {
		t.Fatal("runtime context control required a generic Tool receipt", work.ToolResults, err)
	}
}
