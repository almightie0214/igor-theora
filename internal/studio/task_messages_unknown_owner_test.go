package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// This fixture begins with a durable unresolved intent, not a successful model
// or effect. It isolates owner recovery classification without an OS credential
// backend; the separate HTTP test is still required to verify actual transport.
func unknownTaskOwnerFixture(t *testing.T) (*Store, LoopCommand, LoopResult, TaskMessageCommand, InvocationRequest) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "unknown-owner.sqlite"))
	admission := manifestFixture(t, s)
	admission.Budget.InputTokens = &BudgetLimit{Value: 1000000, Source: "fixture-policy", Principal: "operator", Reason: "unknown usage stays fenced"}
	m, err := admitSessionFixture(s, t.Context(), admission)
	if err != nil {
		t.Fatal(err)
	}
	claim := originExecutionClaim(m.Admission.Origin.WorkExecution)
	c := LoopCommand{Lane: m.Admission.Lane, Run: m.ID, Claim: &claim, cursor: new(int64)}
	result, _, err := s.beginLoop(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	result.Run, result.owner, result.cursor = c.Run, c.Claim, c.cursor
	input, boundary := unknownDispatchTaskInput(t, s, CodexDispatchCommand{Lane: c.Lane, Run: c.Run})
	if _, err = s.SubmitTaskMessage(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	executor := NewAgentExecutor(s, ExecutionAuthority{TaskInput: func(_ context.Context, _ CallExecutionClaim, apply func(TaskInputBoundary) error) error {
		return apply(boundary)
	}})
	request := InvocationRequest{ID: fmt.Sprintf("%s-inv-1", c.Run), Scope: InvocationScope{Provider: "openai", Protocol: CodexProtocol}, OutputContract: "implementation_result"}
	if err = executor.appendLaneMessageInput(t.Context(), c, &request); err != nil {
		t.Fatal(err)
	}
	dispatch := request.ID + "-http"
	out := DispatchEvidence{Dispatch: dispatch, Operation: CallOperation{OperationID: "unresolved-operation", Binding: CallBinding{AgentRun: string(c.Run), Invocation: request.ID}}, Invocation: &InvocationDispatchEvidence{Request: request}}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO studio_http_intents(dispatch,owner,selection,evidence) VALUES(?,(SELECT json_object('Kind','studio','Project',project,'Studio',json_object('AgentRun',run_id,'Execution',json_extract(admission,'$.Origin.WorkExecution.RunID'),'Epoch',json_extract(admission,'$.Origin.WorkExecution.Epoch'),'ClaimToken',json_extract(admission,'$.Origin.WorkExecution.ClaimToken'))) FROM studio_runs WHERE run_id=?),?,?)`, dispatch, c.Run, out.Operation.OperationID, raw); err != nil {
		t.Fatal(err)
	}
	budget := *result.Budget
	budget.Unsettled = []string{request.ID}
	budget.UnsettledEffects = []string{dispatch}
	if err = s.recordBudget(t.Context(), c.Run, budget); err != nil {
		t.Fatal(err)
	}
	return s, c, result, input, request
}

func TestTaskInputUnknownOwnerReplayKeepsWaiting(t *testing.T) {
	s, c, result, input, request := unknownTaskOwnerFixture(t)
	executor := NewCodexExecutor(s)
	wait := executor.retryCheckpointModelCalls(t.Context(), c.Lane, c.Run)
	if got := tokenWaitReasons(wait); len(got) != 1 || got[0] != tokenUsageOwnerDecisionWait {
		t.Fatalf("unknown budget cap escaped typed owner wait: %v (%v)", wait, got)
	}
	if err := s.suspendLoop(t.Context(), c, request, &result, wait); !errors.Is(err, ErrRunWaiting) {
		t.Fatal("unknown call became an investigation/conflict instead of waiting", err)
	}
	assertUnknownTaskRecoveryWait(t, s, c.Run, 0)
	late := input
	late.Command = "late-unknown-owner"
	if _, err := s.SubmitTaskMessage(t.Context(), late); err != nil {
		t.Fatal(err)
	}
	s = reopenUnknownTaskStore(t, s)
	if acquired, err := s.acquireLoop(t.Context(), c); err != nil || !acquired {
		t.Fatal("normal owner takeover rejected", acquired, err)
	}
	executor = NewCodexExecutor(s)
	wait = executor.retryCheckpointModelCalls(t.Context(), c.Lane, c.Run)
	if got := tokenWaitReasons(wait); len(got) != 1 || got[0] != tokenUsageOwnerDecisionWait {
		t.Fatal(wait, got)
	}
	if err := s.suspendLoop(t.Context(), c, request, &result, wait); !errors.Is(err, ErrRunWaiting) {
		t.Fatal(err)
	}
	assertUnknownTaskInputReceipts(t, s, input, late, request.ID)
	assertUnknownIntentRecoveryDecision(t, s, c.Run, request.ID+"-http")
}

func assertUnknownIntentRecoveryDecision(t *testing.T, s *Store, run AgentRunID, dispatch string) {
	t.Helper()
	var raw []byte
	var count int
	if err := s.db.QueryRow(`SELECT evidence FROM studio_http_responses WHERE dispatch=? AND kind='recovery_decision'`, dispatch).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var d checkpointRetryDisposition
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	if d.Run != run || d.EvidenceKind != "intent" || d.Action != "wait_for_policy" || d.Reason != "budget_uncertainty" {
		t.Fatal(d)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE dispatch=? AND kind='recovery_decision'`, dispatch).Scan(&count); err != nil || count != 1 {
		t.Fatal("replay duplicated disposition", count, err)
	}
}

func TestTaskInputRecoveryDoesNotWaitOnSettledDisposition(t *testing.T) {
	for _, kind := range []string{"no-send", "terminal", "confirmed"} {
		t.Run(kind, func(t *testing.T) {
			s, c, _, _, request := unknownTaskOwnerFixture(t)
			dispatch := request.ID + "-http"
			seedSettledRecoveryQueryFact(t, s, c, dispatch, kind)
			if err := NewCodexExecutor(s).retryCheckpointModelCalls(t.Context(), c.Lane, c.Run); err != nil {
				t.Fatal("settled disposition became a new uncertainty wait", err)
			}
			var waits int
			if err := s.db.QueryRow(`SELECT count(*) FROM studio_http_responses WHERE dispatch=? AND kind='recovery_decision'`, dispatch).Scan(&waits); err != nil || waits != 0 {
				t.Fatal(waits, err)
			}
		})
	}
}

// These are isolated query facts, not provider verification or authority to
// execute. This test only proves the replay classifier leaves settled cases out.
func seedSettledRecoveryQueryFact(t *testing.T, s *Store, c LoopCommand, dispatch, kind string) {
	t.Helper()
	out, err := s.DispatchEvidence(t.Context(), c.Lane, c.Run, dispatch)
	if err != nil {
		t.Fatal(err)
	}
	recordKind := "response"
	var value any
	switch kind {
	case "no-send":
		out.Invocation.NoDispatch = true
		value = out
	case "terminal":
		out.Invocation.Result.Terminal.Effect = "ended"
		value = out
	case "confirmed":
		recordKind = "confirmation"
		value = CallConfirmation{Run: c.Run, Dispatch: dispatch, Effect: "not_dispatched"}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO studio_http_responses(call_id,dispatch,record_id,sequence,kind,evidence,digest) VALUES((SELECT selection FROM studio_http_intents WHERE dispatch=?1),?1,?,1,?,?,?)`, dispatch, recordKind, recordKind, raw, responseDigest(raw)); err != nil {
		t.Fatal(err)
	}
}
