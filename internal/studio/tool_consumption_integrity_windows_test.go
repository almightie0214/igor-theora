package studio

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func interruptedFileFixture(t *testing.T) (*Store, CodexDispatchCommand, DispatchEvidence, ToolCall) {
	t.Helper()
	s, c, first := dispatchNativeStream(t, codecStream())
	var call ToolCall
	for _, item := range first.Invocation.Result.Content {
		if item.Call != nil {
			var err error
			call, err = decodeNativeTool(*item.Call)
			if err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	call.Lane, call.Run = c.Lane, c.Run
	raw, _ := json.Marshal(call)
	digest := sha256.Sum256(raw)
	receipt, _ := json.Marshal(ToolResult{Run: c.Run, Invocation: call.Invocation, Call: call.ID, Status: ToolEffectUnknown})
	if _, err := s.db.Exec(`INSERT INTO studio_tool_calls(run_id,call_id,request_digest,receipt) VALUES(?,?,?,?)`, call.Run, call.ID, digest[:], receipt); err != nil {
		t.Fatal(err)
	}
	return s, c, first, call
}

func TestInterruptedConsumptionRejectsDamagedRequiredSources(t *testing.T) {
	for _, damage := range []string{"missing_receipt", "corrupt_receipt", "corrupt_snapshot", "corrupt_content", "missing_processing", "wrong_call"} {
		t.Run(damage, func(t *testing.T) {
			s, c, first, call := interruptedFileFixture(t)
			if damage != "missing_receipt" && damage != "corrupt_receipt" {
				if _, err := s.consumeInterruptedTool(t.Context(), call, first.Dispatch); err != nil {
					t.Fatal(err)
				}
			}
			damageConsumptionFixture(t, s, first, &call, damage)
			var err error
			if _, err = s.consumeInterruptedTool(t.Context(), call, first.Dispatch); err == nil {
				t.Fatal("damaged original accepted")
			}
			if damage == "corrupt_snapshot" || damage == "corrupt_content" || damage == "missing_processing" {
				if _, err = s.ConsumeInvocationTurn(t.Context(), c.Lane, c.Run, first.Dispatch); err == nil {
					t.Fatal("damaged consumption replayed")
				}
			}
		})
	}
}

func TestInterruptedConsumptionIsImmutableAndAtomic(t *testing.T) {
	s, c, first, call := interruptedFileFixture(t)
	if _, err := s.db.Exec(`CREATE TRIGGER fail_consumption BEFORE INSERT ON studio_tool_consumptions BEGIN SELECT RAISE(ABORT,'before disposition commit'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.consumeInterruptedTool(t.Context(), call, first.Dispatch); err == nil {
		t.Fatal("expected transaction failure")
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM studio_run_evidence WHERE run_id=? AND command=?`, call.Run, consumptionCommand(first.Dispatch, call.ID)).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial processing evidence", count, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER fail_consumption`); err != nil {
		t.Fatal(err)
	}
	want, err := s.consumeInterruptedTool(t.Context(), call, first.Dispatch)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{`UPDATE studio_tool_consumptions SET content=X''`, `DELETE FROM studio_tool_consumptions`} {
		if _, err := s.db.Exec(statement); err == nil {
			t.Fatal("mutable consumption", statement)
		}
	}
	got, err := s.consumeInterruptedTool(t.Context(), call, first.Dispatch)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("same response changed", err)
	}
	wrong := call
	wrong.Invocation = "other"
	if _, err := s.consumedTool(t.Context(), c.Run, wrong.Invocation, wrong.ID); !errors.Is(err, ErrConflict) {
		t.Fatal("foreign invocation read", err)
	}
}

func TestInterruptedProcessRetainsPhysicalReceiptAndStableTokenEvidence(t *testing.T) {
	s, c, _ := nativeToolsRuntime(t, []string{"workspace.read"})
	call := ToolCall{Lane: c.Lane, Run: c.Run, Invocation: "interrupted-inv", ID: "process-call", Tool: "process.run", Executable: "process.exe", Args: []string{"partial"}}
	raw, _ := json.Marshal(processRequest{Lane: call.Lane, Run: call.Run, Invocation: call.Invocation, Call: call.ID, Executable: call.Executable, Args: call.Args})
	p := processReceipt{Run: call.Run, Invocation: call.Invocation, Call: call.ID, RequestDigest: sha256.Sum256(raw), Status: ToolEffectUnknown, StopReason: "cancelled", Stdout: []byte("partial output"), Exited: true, DescendantsCleared: true}
	physical, _ := json.Marshal(p)
	if _, err := s.db.Exec(`INSERT INTO studio_process_calls(run_id,call_id,receipt) VALUES(?,?,?)`, call.Run, call.ID, physical); err != nil {
		t.Fatal(err)
	}
	consumed, err := s.consumeInterruptedTool(t.Context(), call, "interrupted-response")
	if err != nil {
		t.Fatal(err)
	}
	var saved []byte
	if err := s.db.QueryRow(`SELECT receipt FROM studio_tool_consumptions WHERE run_id=? AND call_id=?`, call.Run, call.ID).Scan(&saved); err != nil || string(saved) != string(physical) {
		t.Fatal("physical process receipt replaced", err)
	}
	dispatch := DispatchEvidence{Operation: CallOperation{Binding: CallBinding{AgentRun: string(call.Run)}}, Invocation: &InvocationDispatchEvidence{Result: InvocationResult{Content: []InvocationContent{{Call: &InvocationToolCall{ID: call.ID, Invocation: call.Invocation, Name: call.Tool}}}}}}
	read := func() tokenWorkEvidence {
		var work tokenWorkEvidence
		err := s.transaction(t.Context(), func(tx *sql.Tx) error { return appendTokenToolEvidence(t.Context(), tx, dispatch, &work) })
		if err != nil {
			t.Fatal(err)
		}
		return work
	}
	want := read()
	p.Status, p.Stdout = ToolSucceeded, []byte("late output")
	late, _ := json.Marshal(p)
	if _, err := s.db.Exec(`UPDATE studio_process_calls SET receipt=? WHERE run_id=? AND call_id=?`, late, call.Run, call.ID); err != nil {
		t.Fatal(err)
	}
	if got := read(); !reflect.DeepEqual(got, want) || got.ToolResults[0].Consumption == nil {
		t.Fatal("late physical receipt changed token evidence")
	}
	got, err := s.privateSourceToolResult(t.Context(), call.Run, InvocationToolCall{ID: call.ID, Invocation: call.Invocation, Name: call.Tool})
	if err != nil || !reflect.DeepEqual(got, consumed.Content) {
		t.Fatal("private continuation changed", err)
	}
}

func damageConsumptionFixture(t *testing.T, s *Store, first DispatchEvidence, call *ToolCall, damage string) {
	t.Helper()
	var err error
	switch damage {
	case "missing_receipt":
		_, err = s.db.Exec(`DELETE FROM studio_tool_calls WHERE run_id=? AND call_id=?`, call.Run, call.ID)
	case "corrupt_receipt":
		_, err = s.db.Exec(`UPDATE studio_tool_calls SET receipt='broken' WHERE run_id=? AND call_id=?`, call.Run, call.ID)
	case "corrupt_snapshot", "corrupt_content":
		if _, err = s.db.Exec(`DROP TRIGGER studio_tool_consumptions_no_update`); err != nil {
			t.Fatal(err)
		}
		column := "receipt"
		if damage == "corrupt_content" {
			column = "content"
		}
		_, err = s.db.Exec(`UPDATE studio_tool_consumptions SET `+column+`='broken' WHERE run_id=? AND call_id=?`, call.Run, call.ID)
	case "missing_processing":
		if _, err = s.db.Exec(`DROP TRIGGER studio_run_evidence_no_update`); err != nil {
			t.Fatal(err)
		}
		_, err = s.db.Exec(`UPDATE studio_run_evidence SET reference='unreadable' WHERE run_id=? AND command=?`, call.Run, consumptionCommand(first.Dispatch, call.ID))
	case "wrong_call":
		call.Path = "forged"
	}
	if err != nil {
		t.Fatal(err)
	}
}
