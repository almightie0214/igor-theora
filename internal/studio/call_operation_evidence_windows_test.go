package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestCallOperationEvidenceClassifiesPreIntentAndIntentOnly(t *testing.T) {
	ctx := context.Background()
	noSend := terminalPreparationRecoveryFixture(t)
	view, err := noSend.store.recoverTerminalCodexPreparation(ctx, noSend.command)
	if err != nil {
		t.Fatal(err)
	}
	operation := requireCallOperationEvidence(t, noSend.store, noSend.command.Lane, noSend.command.Run, noSend.reservation.Binding.Dispatch)
	assertPreIntentEvidence(t, operation, noSend.reservation.Binding.Route, "studio-context:"+view.ID)

	s, command, _ := productionRouteFixture(t)
	wire, err := EncodeCodexInvocation(command.Request, command.Mappings, command.Private)
	if err != nil {
		t.Fatal(err)
	}
	_, intent, err := s.beginOAuthDispatch(ctx, command, wire)
	if err != nil {
		t.Fatal(err)
	}
	operation = requireCallOperationEvidence(t, s, command.Lane, command.Run, intent.Dispatch)
	assertIntentOnlyEvidence(t, operation, command)
	executor := newTestCodexExecutor(s, fixtureCallObserver{})
	if retried, err := executor.retryCheckpointModelCall(ctx, command.Lane, command.Run, intent.Dispatch); err != nil || !retried {
		t.Fatal("retry disposition", retried, err)
	}
	operation = requireCallOperationEvidence(t, s, command.Lane, command.Run, intent.Dispatch)
	assertRetryEvidence(t, operation)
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
	executor := newTestCodexExecutor(s, fixtureCallObserver{})
	executor.transport.endpoint = server.URL
	dispatched, err := executor.Dispatch(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	beforeMeters, beforeEvidence := callEvidenceCounts(t, s, command.Run)
	first := requireCallOperationEvidence(t, s, command.Lane, command.Run, dispatched.Dispatch)
	second := requireCallOperationEvidence(t, s, command.Lane, command.Run, dispatched.Dispatch)
	if !reflect.DeepEqual(first, second) || first.Outcome != "terminated" || !first.Response || first.Usage == nil || first.Digest == ([32]byte{}) {
		t.Fatalf("response evidence: first=%+v second=%+v", first, second)
	}
	if _, replayErr := executor.Dispatch(ctx, command); replayErr == nil {
		t.Fatal("stored response authorized duplicate transport")
	}
	afterMeters, afterEvidence := callEvidenceCounts(t, s, command.Run)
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
	httpExecutor := newTestCodexExecutor(s, fixtureCallObserver{})
	httpExecutor.transport.endpoint = server.URL
	agent := NewAgentExecutor(s, reserve)
	if _, err := agent.executeTokenConductor(ctx, command, httpExecutor, request); err != nil {
		t.Fatal(err)
	}
	id := "supervisor-" + request.ID + "-http"
	operation := requireCallOperationEvidence(t, s, command.Lane, command.Run, id)
	if operation.Purpose != CallPurposeTokenSupervision || operation.Outcome != "terminated" || operation.Usage == nil || operation.Digest == ([32]byte{}) {
		t.Fatalf("supervisor evidence: %+v", operation)
	}
	var raw []byte
	if err := s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, command.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var budget BudgetSummary
	if err := strictNativeJSON(raw, &budget); err != nil {
		t.Fatal(err)
	}
	used, samples, err := tokenUsage(budget)
	if err != nil || used == nil || *used != 0 || len(samples) != 0 || calls != 1 {
		t.Fatal("supervisor entered worker usage", used, samples, calls, err)
	}
	var tools int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, command.Run).Scan(&tools); err != nil || tools != 0 {
		t.Fatal("supervisor gained tool evidence", tools, err)
	}
}

func TestTokenSupervisorSelectionOnlyReopensWithoutDuplicateIntent(t *testing.T) {
	s, command, reserve, request := tokenConductorFixture(t)
	ctx := t.Context()
	id := "supervisor-" + request.ID
	if _, _, err := s.SelectCall(ctx, SelectionCommand{Lane: command.Lane, Run: command.Run, Invocation: id, Dispatch: id + "-http"}); err != nil {
		t.Fatal(err)
	}
	operations, err := s.CallOperationEvidenceForRun(ctx, command.Lane, command.Run)
	if err != nil || len(operations) != 1 || operations[0].Outcome != "not_dispatched" || operations[0].Purpose != CallPurposeTokenSupervision || operations[0].Intent {
		t.Fatal("selection-only evidence", operations, err)
	}

	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		fmt.Fprint(w, tokenAssessmentStream(checkpointAssessment(request, tokenCheckpointCase{initial: 100}, 1)))
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(reopened, fixtureCallObserver{})
	httpExecutor.transport.endpoint = server.URL
	assessment, err := NewAgentExecutor(reopened, reserve).executeTokenConductor(ctx, command, httpExecutor, request)
	if err != nil || assessment.Request != request.ID {
		t.Fatal(assessment.Request, err)
	}
	var selections, requests, intents int
	if err := reopened.db.QueryRow(`SELECT
(SELECT count(*) FROM studio_selections WHERE json_extract(owner,'$.Studio.AgentRun')=? AND invocation=?),
(SELECT count(*) FROM studio_token_requests WHERE invocation=?),
(SELECT count(*) FROM studio_http_intents WHERE json_extract(owner,'$.Studio.AgentRun')=?)`, command.Run, id, id, command.Run).Scan(&selections, &requests, &intents); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || selections != 1 || requests != 1 || intents != 1 {
		t.Fatal("selection-only recovery duplicated work", calls, selections, requests, intents)
	}
}

func TestWorkRecoveryAllowsSelectionOnlySupervisorSuccessor(t *testing.T) {
	s, m, budget := selectionOnlyWorkRecoveryFixture(t)
	binding := recoveryBinding(*m.Admission.Origin.WorkExecution)
	evidence, err := s.QueryWorkRecovery(t.Context(), binding)
	if err != nil || !evidence.FreshEligible || !evidence.AccountingObserved || evidence.Blocker != "" {
		t.Fatal("selection-only supervisor blocked successor", evidence, err)
	}
	crew, err := CaptureCrewMaterial(m.Admission.Crew, m.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.AdmitFreshWork(t.Context(), recoveryCommand(t, m, crew))
	if err != nil {
		t.Fatal(err)
	}
	continued, fresh, err := s.beginLoop(t.Context(), LoopCommand{Lane: next.Admission.Lane, Run: next.ID})
	if err != nil || !fresh || continued.Budget.Identity != budget.Identity || len(continued.Budget.InvocationMeters) != 1 || continued.Budget.InvocationMeters[0].Usage.CacheWrite.Value != nil {
		t.Fatal("successor reset frozen accounting", continued, fresh, err)
	}
}

func selectionOnlyWorkRecoveryFixture(t *testing.T) (*Store, RunManifest, BudgetSummary) {
	t.Helper()
	s, command, _, request := tokenConductorFixture(t)
	ctx := t.Context()
	m, err := s.Manifest(ctx, command.Lane, command.Run)
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err = s.db.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, command.Run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var budget BudgetSummary
	if err = json.Unmarshal(raw, &budget); err != nil {
		t.Fatal(err)
	}
	usage, err := decodeCodexUsage(json.RawMessage(`{"input_tokens":1,"output_tokens":1}`))
	if err != nil || usage.CacheWrite.Value != nil {
		t.Fatal("fixture must retain nullable cache_write", err)
	}
	scope := invocationFixture().Scope
	scope.Protocol = CodexProtocol
	if err = budget.ObserveInvocationMeter(InvocationMeterReceipt{Invocation: "settled-worker", Scope: scope, Usage: usage}); err != nil {
		t.Fatal(err)
	}
	budget.Steps++
	if err = s.recordBudget(ctx, command.Run, budget); err != nil {
		t.Fatal(err)
	}
	id := "supervisor-" + request.ID
	if _, _, err = s.SelectCall(ctx, SelectionCommand{Lane: command.Lane, Run: command.Run, Invocation: id, Dispatch: id + "-http"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE studio_loops SET state='waiting',reason='["execution_investigation_required"]' WHERE run_id=?`, command.Run); err != nil {
		t.Fatal(err)
	}
	return s, m, budget
}

func requireCallOperationEvidence(t *testing.T, s *Store, lane LaneRef, run AgentRunID, dispatch string) CallOperationEvidence {
	t.Helper()
	operation, err := s.CallOperationEvidence(context.Background(), lane, run, dispatch)
	if err != nil {
		t.Fatal(err)
	}
	return operation
}

func assertPreIntentEvidence(t *testing.T, operation CallOperationEvidence, route SelectionRoute, reference string) {
	t.Helper()
	if operation.Outcome != "not_dispatched" || operation.Intent || operation.Route != route || operation.Digest == ([32]byte{}) || operation.Reference != reference {
		t.Fatal("pre-intent evidence", operation)
	}
}

func assertIntentOnlyEvidence(t *testing.T, operation CallOperationEvidence, command CodexDispatchCommand) {
	t.Helper()
	if operation.Outcome != "effect_unknown" || !operation.Intent || operation.Response || operation.Invocation != command.Request.ID || operation.Account != command.Prepared.ID || operation.Digest == ([32]byte{}) {
		t.Fatal("intent-only evidence", operation)
	}
}

func assertRetryEvidence(t *testing.T, operation CallOperationEvidence) {
	t.Helper()
	if operation.Outcome != "effect_unknown" || len(operation.Records) != 1 || operation.Records[0].Kind != "retry_disposition" || operation.Records[0].Recovery == nil {
		t.Fatal("retry evidence", operation)
	}
}

func callEvidenceCounts(t *testing.T, s *Store, run AgentRunID) (meters, evidence int) {
	t.Helper()
	err := s.db.QueryRow(`SELECT
(SELECT json_array_length(json_extract(summary,'$.InvocationMeters')) FROM studio_budget_accounts WHERE head=?),
(SELECT count(*) FROM studio_run_evidence WHERE run_id=?)`, run, run).Scan(&meters, &evidence)
	if err != nil {
		t.Fatal(err)
	}
	return meters, evidence
}
