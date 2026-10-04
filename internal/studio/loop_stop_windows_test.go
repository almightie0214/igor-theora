package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Stop withdraws admission before cancelling the original executor. Its late
// native receipt proves local cleanup, not semantic effect success. This Studio
// fixture supplies a fresh same-Run claim to test consumption and observation;
// it does not establish that Flow can resume a suspended unknown execution.
func TestStoppedLoopTakeoverConsumesEndedProcessWithoutReexecution(t *testing.T) {
	s, c, port := nativeToolsRuntime(t, []string{"process.run", "workspace.read"})
	current := recoveryClaimFixture(t, s, &c, &port)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	held := false
	stopped := false
	guard := port.Guard
	port.Guard = func(ctx context.Context, claim CallExecutionClaim, apply func() error) error {
		if !stopped {
			var ready int
			if err := s.db.QueryRow(`SELECT count(*) FROM studio_budget_accounts WHERE head=? AND coalesce(json_array_length(summary,'$.Unsettled'),0)=0 AND EXISTS(SELECT 1 FROM studio_process_calls WHERE run_id=?) AND EXISTS(SELECT 1 FROM studio_http_responses WHERE kind='response')`, c.Run, c.Run).Scan(&ready); err != nil {
				return err
			}
			if ready != 0 {
				stopped, held = true, true
				cancel()
			}
		}
		if held {
			return ErrConflict
		}
		return guard(ctx, claim, apply)
	}
	wire := &stoppedProcessWire{}
	executor := stoppedProcessExecutor(t, s, c, wire)
	first, err := NewAgentExecutor(s, port).ExecuteCodex(ctx, c, executor)
	if err == nil || wire.calls != 1 || !stopped {
		t.Fatalf("stop boundary not reached: calls=%d outcome=%s error=%v", wire.calls, first.Outcome, err)
	}
	assertStoppedLoopWait(t, s, c.Run)
	held = false
	nextRecoveryClaim(&c, current)
	reopened, err := OpenStore(t.Context(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	executor.store = reopened
	result, err := NewAgentExecutor(reopened, port).ExecuteCodex(t.Context(), c, executor)
	if err != nil || result.Outcome != "completed" || wire.calls != 3 {
		t.Fatalf("same-Run continuation: calls=%d outcome=%s error=%v", wire.calls, result.Outcome, err)
	}
	assertStoppedProcessConsumption(t, reopened, c, wire)
	if _, err = NewAgentExecutor(reopened, port).ExecuteCodex(t.Context(), c, executor); err != nil || wire.calls != 3 {
		t.Fatal("completed replay repeated an invocation", wire.calls, err)
	}
}

type stoppedProcessWire struct {
	calls    int
	call     ToolCall
	original []byte
	nextBody string
}

func stoppedProcessExecutor(t *testing.T, s *Store, c LoopCommand, wire *stoppedProcessWire, prefix ...string) *CodexExecutor {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wire.calls++
		if wire.calls <= len(prefix) {
			fmt.Fprint(w, prefix[wire.calls-1])
			return
		}
		switch wire.calls - len(prefix) {
		case 1:
			seedStoppedProcessReceipt(t, s, c, wire, len(prefix)+1)
			fmt.Fprint(w, nativeCallStream("process_run", "stopped", `{"executable":"must-not-be-executed-again","args":[]}`))
		case 2:
			raw, _ := io.ReadAll(r.Body)
			wire.nextBody = string(raw)
			fmt.Fprint(w, nativeCallStream("workspace_read", "observe", `{"path":"x"}`))
		default:
			fmt.Fprint(w, nativeFinalStream())
		}
	}))
	t.Cleanup(server.Close)
	executor := NewCodexExecutor(s)
	executor.transport.endpoint = server.URL
	return executor
}

func seedStoppedProcessReceipt(t *testing.T, s *Store, c LoopCommand, wire *stoppedProcessWire, ordinal ...int) {
	t.Helper()
	n := 1
	if len(ordinal) != 0 {
		n = ordinal[0]
	}
	invocation := fmt.Sprintf("%s-inv-%d", c.Run, n)
	call := ToolCall{Lane: c.Lane, Run: c.Run, Invocation: invocation, ID: invocation + "/item/0/call", Tool: "process.run", Executable: "must-not-be-executed-again", Args: []string{}}
	wire.call = call
	request, _ := json.Marshal(processRequest{Lane: call.Lane, Run: call.Run, Invocation: call.Invocation, Call: call.ID, Executable: call.Executable, Args: call.Args})
	wire.original, _ = json.Marshal(processReceipt{Run: c.Run, Invocation: call.Invocation, Call: call.ID, RequestDigest: sha256.Sum256(request), Status: ToolEffectUnknown, Activated: true, Exited: true, DrainComplete: true, DescendantsCleared: true, StopReason: "canceled"})
	if _, err := s.db.Exec(`INSERT INTO studio_process_calls VALUES(?,?,?)`, c.Run, call.ID, wire.original); err != nil {
		t.Error(err)
	}
}

func assertStoppedLoopWait(t *testing.T, s *Store, run AgentRunID) {
	t.Helper()
	var state string
	var raw []byte
	if err := s.db.QueryRow(`SELECT state,result FROM studio_loops WHERE run_id=?`, run).Scan(&state, &raw); err != nil || state != "waiting" || len(raw) != 0 {
		t.Fatal("original stopped loop did not durably wait", state, len(raw), err)
	}
}

func assertStoppedProcessConsumption(t *testing.T, s *Store, c LoopCommand, wire *stoppedProcessWire) {
	t.Helper()
	if !strings.Contains(wire.nextBody, "tool_interrupted") || !strings.Contains(wire.nextBody, "partial effects") {
		t.Fatal("next model request lost original uncertainty")
	}
	var count int
	var receipt, consumed []byte
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_process_calls WHERE run_id=?`, c.Run).Scan(&count); err != nil || count != 1 {
		t.Fatal("process repeated", count, err)
	}
	if err := s.db.QueryRow(`SELECT p.receipt,c.receipt FROM studio_process_calls p JOIN studio_tool_consumptions c USING(run_id,call_id) WHERE p.run_id=? AND p.call_id=?`, c.Run, wire.call.ID).Scan(&receipt, &consumed); err != nil {
		t.Fatal(err)
	}
	if string(receipt) != string(wire.original) || string(consumed) != string(wire.original) {
		t.Fatal("native uncertainty was rewritten")
	}
}
