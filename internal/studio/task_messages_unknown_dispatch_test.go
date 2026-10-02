package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

// This exercises the real credential, invocation preparation, HTTP intent and
// recovery owners. A server reads the POST then drops the connection without a
// terminal event; neither a completed model response nor a Tool effect is invented.
func TestTaskInputUnknownDispatchRetainsPacketAfterReopen(t *testing.T) {
	s, c, authority := configuredProductionRoute(t, false, func(c *AdmissionCommand, _ *admittedRoute) {
		// The existing owner must retain unknown usage under an explicit cap rather
		// than approving checkpoint abandonment as an unlimited-budget model retry.
		c.Budget.InputTokens = &BudgetLimit{Value: 1000000, Source: "fixture-policy", Principal: "operator", Reason: "retain unknown usage"}
	})
	input, boundary := unknownDispatchTaskInput(t, s, c)
	authority.TaskInput = func(_ context.Context, _ CallExecutionClaim, apply func(TaskInputBoundary) error) error {
		return apply(boundary)
	}
	original, err := s.SubmitTaskMessage(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	server, bodies, sends := lostTaskInputResponseServer(t)
	defer server.Close()
	executor := NewCodexExecutor(s)
	executor.transport.endpoint = server.URL
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "input-unknown-transport", WindowSteps: 2}}
	result, err := NewAgentExecutor(s, authority).ExecuteCodex(t.Context(), command, executor)
	if !errors.Is(err, ErrRunWaiting) || sends.Load() != 1 || result.Outcome != "waiting" {
		t.Fatalf("expected one uncertain send, got calls=%d result=%+v err=%v", sends.Load(), result, err)
	}
	wire := <-bodies
	if !strings.Contains(wire, original.Body) {
		t.Fatal("sent packet omitted input")
	}
	prior := assertUnknownTaskDispatch(t, s, c, original)
	assertUnknownTaskRecoveryDisposition(t, s, prior)
	var beforeCursor int64
	if err = s.db.QueryRow(`SELECT cursor FROM studio_loops WHERE run_id=?`, c.Run).Scan(&beforeCursor); err != nil {
		t.Fatal(err)
	}
	late := input
	late.Command = "late-after-unknown"
	late.Body = "MUST_NOT_ENTER_FROZEN_UNKNOWN_CALL"
	if _, err = s.SubmitTaskMessage(t.Context(), late); err != nil {
		t.Fatal(err)
	}
	reopened := reopenUnknownTaskStore(t, s)
	executor = NewCodexExecutor(reopened)
	executor.transport.endpoint = server.URL
	replay, replayErr := NewAgentExecutor(reopened, authority).ExecuteCodex(t.Context(), command, executor)
	if !errors.Is(replayErr, ErrRunWaiting) || sends.Load() != 1 || replay.Outcome != "waiting" {
		t.Fatal("unknown call authorized another send", sends.Load(), replay, replayErr)
	}
	assertUnknownTaskRecoveryDisposition(t, reopened, prior)
	assertUnknownTaskRecoveryWait(t, reopened, c.Run, beforeCursor)
	after := assertUnknownTaskDispatch(t, reopened, c, original)
	if !reflect.DeepEqual(prior, after) {
		t.Fatal("recovery changed original invocation evidence")
	}
	assertUnknownTaskInputReceipts(t, reopened, input, late, prior.Invocation.Request.ID)
}

func unknownDispatchTaskInput(t *testing.T, s *Store, c CodexDispatchCommand) (TaskMessageCommand, TaskInputBoundary) {
	t.Helper()
	m, err := s.Manifest(t.Context(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	o := m.Admission.Origin.WorkExecution
	input := TaskMessageCommand{Project: c.Lane.Room.Project, Goal: string(o.Goal), Task: string(o.Task), Command: "before-unknown", Body: "TASK_INPUT_BEFORE_TRANSPORT_FAILURE", RequirementsRevision: "1"}
	boundary := TaskInputBoundary{Project: input.Project, Goal: input.Goal, Task: input.Task, Target: string(o.WorkUnit), RequirementsRevision: "1", Requirements: o.Material.TaskObjective, Eligible: true, AllowUntargeted: true}
	return input, boundary
}

func assertUnknownTaskDispatch(t *testing.T, s *Store, c CodexDispatchCommand, original TaskMessageReceipt) DispatchEvidence {
	t.Helper()
	var dispatch string
	if err := s.db.QueryRow(`SELECT dispatch FROM studio_http_intents WHERE run_id=?`, c.Run).Scan(&dispatch); err != nil {
		t.Fatal(err)
	}
	out, err := s.DispatchEvidence(t.Context(), c.Lane, c.Run, dispatch)
	if err != nil || out.Invocation == nil {
		t.Fatal(out, err)
	}
	if out.Invocation.NoDispatch || out.Invocation.Result.Terminal.Effect != "" {
		t.Fatal("unknown send changed into no-send/terminal", out.Invocation)
	}
	raw, err := json.Marshal(out.Invocation.Request)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), original.Body) || strings.Contains(string(raw), "MUST_NOT_ENTER_FROZEN_UNKNOWN_CALL") {
		t.Fatal("original request changed")
	}
	var count int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_http_intents WHERE run_id=?`, c.Run).Scan(&count); err != nil || count != 1 {
		t.Fatal("duplicate invocation intent", count, err)
	}
	return out
}

func reopenUnknownTaskStore(t *testing.T, s *Store) *Store {
	t.Helper()
	var sequence int
	var name, path string
	if err := s.db.QueryRow(`PRAGMA database_list`).Scan(&sequence, &name, &path); err != nil {
		t.Fatal(err)
	}
	s.Shutdown()
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	_, reopened := openJournal(t, path)
	return reopened
}

func assertUnknownTaskInputReceipts(t *testing.T, s *Store, input, late TaskMessageCommand, invocation string) {
	t.Helper()
	receipt, err := s.TaskMessage(t.Context(), input.Project, input.Goal, input.Task, input.Command)
	if err != nil || receipt.State != "invocation_received" || receipt.Invocation != invocation {
		t.Fatal(receipt, err)
	}
	replay, err := s.SubmitTaskMessage(t.Context(), input)
	if err != nil || replay != receipt {
		t.Fatal("original receipt replay changed", replay, err)
	}
	waiting, err := s.TaskMessage(t.Context(), late.Project, late.Goal, late.Task, late.Command)
	if err != nil || waiting.State != "waiting" || waiting.Invocation != "" || waiting.Run != "" {
		t.Fatal("late input consumed by unresolved call", waiting, err)
	}
	var raw []byte
	if err = s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, receipt.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var budget BudgetSummary
	if err = json.Unmarshal(raw, &budget); err != nil {
		t.Fatal(err)
	}
	if runBudgetSettled(budget) || len(budget.ModelRetryCharges) != 0 {
		t.Fatal("unknown effect/usage was settled or abandoned", budget)
	}
}

func lostTaskInputResponseServer(t *testing.T) (*httptest.Server, <-chan string, *atomic.Int32) {
	t.Helper()
	var sends atomic.Int32
	bodies := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sends.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		bodies <- string(body)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_ = conn.Close()
	}))
	return server, bodies, &sends
}

// Require the exact owner's disposition, bound to the original response, rather
// than accepting an unrelated failure which happened before recovery was reached.
func assertUnknownTaskRecoveryDisposition(t *testing.T, s *Store, out DispatchEvidence) {
	t.Helper()
	var raw, digest, response []byte
	err := s.db.QueryRow(`SELECT r.evidence,r.digest,p.evidence FROM studio_http_responses r JOIN studio_http_responses p ON p.dispatch=r.dispatch AND p.kind='response' WHERE r.dispatch=? AND r.kind='recovery_decision' ORDER BY r.sequence DESC LIMIT 1`, out.Dispatch).Scan(&raw, &digest, &response)
	if err != nil {
		t.Fatal("unknown recovery owner recorded no disposition", err)
	}
	var d checkpointRetryDisposition
	if err = json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(digest, responseDigest(raw)) || !bytes.Equal(d.EvidenceDigest, responseDigest(response)) {
		t.Fatal("recovery disposition lost original evidence binding")
	}
	if d.Run != AgentRunID(out.Operation.Binding.AgentRun) || d.Dispatch != out.Dispatch || d.EvidenceKind != "response" || d.Action != "wait_for_policy" || d.Reason != "budget_uncertainty" || d.NextAction != "approve_uncertainty_or_confirm_usage" {
		t.Fatal("unexpected recovery disposition", d)
	}
}

func assertUnknownTaskRecoveryWait(t *testing.T, s *Store, run AgentRunID, before int64) {
	t.Helper()
	var state string
	var cursor int64
	var result []byte
	if err := s.db.QueryRow(`SELECT state,cursor,result FROM studio_loops WHERE run_id=?`, run).Scan(&state, &cursor, &result); err != nil {
		t.Fatal(err)
	}
	if state != "waiting" || cursor <= before || len(result) != 0 {
		t.Fatal("replay did not acquire and preserve the owner wait", state, cursor, before, string(result))
	}
}
