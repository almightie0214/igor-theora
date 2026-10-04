package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInterruptedToolConsumptionReplaysAndStartsNextInvocation(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(fmt.Sprintf("late_receipt_%t", late), func(t *testing.T) { interruptedConsumptionReplay(t, late) })
	}
}

func interruptedConsumptionReplay(t *testing.T, upgrade bool) {
	s, c, port := nativeToolsRuntime(t, []string{"workspace.read", "workspace.write"})
	recoveryClaimFixture(t, s, &c, &port)
	executor, wire := interruptedWireFixture(t, s, c)
	if _, err := s.db.Exec(`CREATE TRIGGER interrupt_tool_receipt BEFORE UPDATE OF receipt ON studio_tool_calls WHEN NEW.call_id LIKE '%/item/1/call' BEGIN SELECT RAISE(ABORT,'lost physical receipt'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER interrupt_consumption_ack BEFORE INSERT ON studio_progress WHEN EXISTS (SELECT 1 FROM studio_tool_consumptions WHERE run_id=NEW.run_id) BEGIN SELECT RAISE(ABORT,'lost consumption acknowledgment'); END`); err != nil {
		t.Fatal(err)
	}

	var rendered []byte
	waits := 0
	c.OnWaiting = func(_ context.Context, first LoopResult) error {
		waits++
		if waits > 2 || wire.calls != 1 {
			t.Fatal("interruption did not reach checkpoint", first.Outcome, waits, wire.calls)
		}
		if waits == 1 {
			captureInterruptedTool(t, s, c, first, wire)
			assertPublicLoopReplayRejected(t, s, c, port, executor)
			if _, err := s.db.Exec(`DROP TRIGGER interrupt_tool_receipt`); err != nil {
				return err
			}
			s.signalAvailability()
			return nil
		}
		if err := s.db.QueryRow(`SELECT content FROM studio_tool_consumptions WHERE run_id=? AND call_id=?`, c.Run, wire.call.ID).Scan(&rendered); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`DROP TRIGGER interrupt_consumption_ack`); err != nil {
			return err
		}
		// A late physical completion cannot rewrite the already consumed interruption.
		late, _ := json.Marshal(ToolResult{Run: c.Run, Invocation: wire.call.Invocation, Call: wire.call.ID, Status: ToolSucceeded, Output: []byte("late completion")})
		if upgrade {
			if _, err := s.db.Exec(`UPDATE studio_tool_calls SET receipt=? WHERE run_id=? AND call_id=?`, late, c.Run, wire.call.ID); err != nil {
				return err
			}
		}
		assertPublicLoopReplayRejected(t, s, c, port, executor)
		staleClaim := *c.Claim
		staleClaim.RunID += "-retired"
		stale := context.WithValue(t.Context(), loopExecutionKey{}, loopExecutionContext{claim: &staleClaim, guard: port.Guard})
		if _, err := s.consumeInterruptedTool(stale, wire.call, first.Dispatches[0]); !errors.Is(err, ErrConflict) {
			t.Fatal("stale execution consumed a disposition", err)
		}
		s.signalAvailability()
		return nil
	}
	result, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), c, executor)
	if err != nil || result.Outcome != "completed" || wire.calls != 3 || len(result.Calls) != 3 || waits != 2 {
		t.Fatal("next invocation did not finish", result.Outcome, wire.calls, result.Calls, err)
	}

	assertInterruptedReplay(t, s, c, wire, rendered, wire.workspace, upgrade)
}

type interruptionWire struct {
	calls     int
	nextBody  string
	original  []byte
	call      ToolCall
	workspace string
}

func interruptedWireFixture(t *testing.T, s *Store, c LoopCommand) (*CodexExecutor, *interruptionWire) {
	t.Helper()
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	wire := &interruptionWire{workspace: m.Admission.Execution.Workspace}
	if err := os.WriteFile(filepath.Join(wire.workspace, "partial.txt"), []byte("partial work remains"), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wire.calls++
		if wire.calls > 3 {
			t.Error("unexpected extra invocation", wire.calls)
			http.Error(w, "unexpected fixture invocation", http.StatusBadRequest)
			return
		}
		if wire.calls == 1 {
			fmt.Fprint(w, nativeItemsStream(nativeFunctionItem("f1", "c1", "workspace_write", `{"path":"completed.txt","content":"kept"}`), nativeFunctionItem("f2", "c2", "workspace_write", `{"path":"partial.txt","content":"uncertain"}`)))
		} else if wire.calls == 2 {
			raw, _ := io.ReadAll(r.Body)
			wire.nextBody = string(raw)
			fmt.Fprint(w, nativeItemsStream(nativeFunctionItem("observe", "read-partial", "workspace_read", `{"path":"partial.txt"}`)))
		} else {
			fmt.Fprint(w, nativeFinalStream())
		}
	}))
	t.Cleanup(server.Close)
	executor := NewCodexExecutor(s)
	executor.transport.endpoint = server.URL
	return executor, wire
}

func captureInterruptedTool(t *testing.T, s *Store, c LoopCommand, first LoopResult, wire *interruptionWire) {
	t.Helper()
	if len(first.Dispatches) != 1 {
		t.Fatal("missing original dispatch", first.Dispatches)
	}
	evidence, err := s.DispatchEvidence(t.Context(), c.Lane, c.Run, first.Dispatches[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range evidence.Invocation.Result.Content {
		if item.Call == nil {
			continue
		}
		call, err := decodeNativeTool(*item.Call)
		if err != nil {
			t.Fatal(err)
		}
		if call.Path != "partial.txt" {
			continue
		}
		call.Lane, call.Run = c.Lane, c.Run
		wire.call = call
		if err := s.db.QueryRow(`SELECT receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, c.Run, call.ID).Scan(&wire.original); err != nil {
			t.Fatal(err)
		}
		var original ToolResult
		if err := json.Unmarshal(wire.original, &original); err != nil || original.Status != ToolEffectUnknown {
			t.Fatal("missing original unknown receipt", original.Status, err)
		}
		return
	}
	t.Fatal("missing interrupted Tool call")
}

func assertInterruptedReplay(t *testing.T, s *Store, c LoopCommand, wire *interruptionWire, rendered []byte, workspace string, upgrade bool) {
	t.Helper()
	if !strings.Contains(wire.nextBody, "interrupted") || strings.Contains(wire.nextBody, "late completion") {
		t.Fatal("next request lost immutable interruption", wire.nextBody)
	}
	var snapshot, after []byte
	var count int
	if err := s.db.QueryRow(`SELECT receipt,content FROM studio_tool_consumptions WHERE run_id=? AND call_id=?`, c.Run, wire.call.ID).Scan(&snapshot, &after); err != nil || string(snapshot) != string(wire.original) || string(after) != string(rendered) {
		t.Fatal("consumption changed", err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM studio_tool_calls WHERE run_id=?`, c.Run).Scan(&count); err != nil || count != 3 {
		t.Fatal("duplicate effects", count, err)
	}
	if raw, err := os.ReadFile(filepath.Join(workspace, "partial.txt")); err != nil || string(raw) != "partial work remains" {
		t.Fatal("partial file changed", err)
	}
	if raw, err := os.ReadFile(filepath.Join(workspace, "completed.txt")); err != nil || string(raw) != "kept" {
		t.Fatal("completed file lost", err)
	}
	if !upgrade {
		var receipt []byte
		if err := s.db.QueryRow(`SELECT receipt FROM studio_tool_calls WHERE run_id=? AND call_id=?`, c.Run, wire.call.ID).Scan(&receipt); err != nil || string(receipt) != string(wire.original) {
			t.Fatal("physical unknown changed", err)
		}
	}
}
