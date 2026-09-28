package studio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestCallOperationEvidenceClassifiesPreIntentAndIntentOnly(t *testing.T) {
	ctx := context.Background()
	noSend := terminalPreparationRecoveryFixture(t)
	view, err := noSend.store.recoverTerminalCodexPreparation(ctx, noSend.command, noSend.reserve)
	if err != nil {
		t.Fatal(err)
	}
	operation, err := noSend.store.CallOperationEvidence(ctx, noSend.command.Lane, noSend.command.Run, noSend.reservation.Binding.Dispatch)
	if err != nil || operation.Outcome != "not_dispatched" || operation.Intent || operation.Route != noSend.reservation.Binding.Route || operation.Digest == ([32]byte{}) || operation.Reference != "studio-context:"+view.ID {
		t.Fatalf("pre-intent evidence: %+v %v", operation, err)
	}

	s, command, _ := productionRouteFixture(t)
	wire, err := EncodeCodexInvocation(command.Request, command.Mappings, command.Private)
	if err != nil {
		t.Fatal(err)
	}
	_, intent, err := s.beginOAuthDispatch(ctx, command, wire)
	if err != nil {
		t.Fatal(err)
	}
	operation, err = s.CallOperationEvidence(ctx, command.Lane, command.Run, intent.Dispatch)
	if err != nil || operation.Outcome != "effect_unknown" || !operation.Intent || operation.Response || operation.Invocation != command.Request.ID || operation.Account != command.Prepared.ID || operation.Digest == ([32]byte{}) {
		t.Fatalf("intent-only evidence: %+v %v", operation, err)
	}
	executor := newTestCodexExecutor(s, fixtureDispatchPort{})
	if retried, err := executor.retryCheckpointModelCall(ctx, command.Lane, command.Run, intent.Dispatch); err != nil || !retried {
		t.Fatal("retry disposition", retried, err)
	}
	operation, err = s.CallOperationEvidence(ctx, command.Lane, command.Run, intent.Dispatch)
	if err != nil || operation.Outcome != "effect_unknown" || len(operation.Records) != 1 || operation.Records[0].Kind != "retry_disposition" || operation.Records[0].Recovery == nil {
		t.Fatalf("retry evidence: %+v %v", operation, err)
	}
}

func TestCallOperationEvidenceReplaysResponseWithoutWrites(t *testing.T) {
	ctx := context.Background()
	s, command, _ := productionRouteFixture(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(nativeFinalStream()))
	}))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{})
	executor.transport.endpoint = server.URL
	dispatched, err := executor.Dispatch(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	var beforeMeters, beforeEvidence int
	if err = s.db.QueryRow(`SELECT json_array_length(json_extract(summary,'$.InvocationMeters')) FROM studio_budget_accounts WHERE head=?`, command.Run).Scan(&beforeMeters); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_run_evidence WHERE run_id=?`, command.Run).Scan(&beforeEvidence); err != nil {
		t.Fatal(err)
	}
	first, err := s.CallOperationEvidence(ctx, command.Lane, command.Run, dispatched.Dispatch)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.CallOperationEvidence(ctx, command.Lane, command.Run, dispatched.Dispatch)
	if err != nil || !reflect.DeepEqual(first, second) || first.Outcome != "terminated" || !first.Response || first.Usage == nil || first.Digest == ([32]byte{}) {
		t.Fatalf("response evidence: first=%+v second=%+v err=%v", first, second, err)
	}
	if _, replayErr := executor.Dispatch(ctx, command); replayErr == nil {
		t.Fatal("stored response authorized duplicate transport")
	}
	var afterMeters, afterEvidence int
	if err = s.db.QueryRow(`SELECT json_array_length(json_extract(summary,'$.InvocationMeters')) FROM studio_budget_accounts WHERE head=?`, command.Run).Scan(&afterMeters); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_run_evidence WHERE run_id=?`, command.Run).Scan(&afterEvidence); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || beforeMeters != afterMeters || beforeEvidence != afterEvidence {
		t.Fatal("evidence replay caused side effects", calls, beforeMeters, afterMeters, beforeEvidence, afterEvidence)
	}
}

func TestCallOperationEvidenceIsolatesSupervisorUsage(t *testing.T) {
	s, command, reserve, request := tokenConductorFixture(t)
	ctx := context.Background()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		fmt.Fprint(w, tokenAssessmentStream(checkpointAssessment(request, tokenCheckpointCase{initial: 100}, 1)))
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{})
	httpExecutor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, reserve)
	if _, err := agent.executeTokenConductor(ctx, command, httpExecutor, request); err != nil {
		t.Fatal(err)
	}
	id := "supervisor-" + request.ID + "-http"
	operation, err := s.CallOperationEvidence(ctx, command.Lane, command.Run, id)
	if err != nil || operation.Purpose != CallPurposeTokenSupervision || operation.Outcome != "terminated" || operation.Usage == nil || operation.Digest == ([32]byte{}) {
		t.Fatalf("supervisor evidence: %+v %v", operation, err)
	}
	var raw []byte
	if err = s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, command.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var budget BudgetSummary
	if err = strictNativeJSON(raw, &budget); err != nil {
		t.Fatal(err)
	}
	used, samples, err := tokenUsage(budget)
	if err != nil || used == nil || *used != 0 || len(samples) != 0 || calls != 1 {
		t.Fatal("supervisor entered worker usage", used, samples, calls, err)
	}
	var tools int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, command.Run).Scan(&tools); err != nil || tools != 0 {
		t.Fatal("supervisor gained tool evidence", tools, err)
	}
}
