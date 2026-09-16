package studio

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestTokenTransportRetryPreservesUnknownCall(t *testing.T) {
	for _, fault := range []string{"live", "retry_record", "response", "correction"} {
		t.Run(fault, func(t *testing.T) { testTokenTransportRetry(t, fault) })
	}
}

type lateTokenRetryFixture struct {
	store                *Store
	command              LoopCommand
	reserve              ReservationPort
	executor             *CodexExecutor
	ledger               tokenCheckpointLedger
	supervisors, workers int
}

func newLateTokenRetryFixture(t *testing.T) *lateTokenRetryFixture {
	t.Helper()
	s, admission, reserve := configuredProductionRoute(t, false, func(c *AdmissionCommand, r *admittedRoute) { tokenPolicyFixture(t, c, r) })
	f := &lateTokenRetryFixture{store: s, reserve: reserve}
	f.command = LoopCommand{Lane: admission.Lane, Run: admission.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 2}, AllocationPort: &TokenAllocationPort{Read: f.ledger.read, Grant: f.ledger.grant}}
	reserve.AuthorizeFailure = func(context.Context, FailureAdmission) error { return nil }
	f.executor = newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	f.executor.transport.client = &http.Client{Transport: codexKeysRoundTrip(func(r *http.Request) (*http.Response, error) {
		request, supervisor := readTokenRequest(r)
		if !supervisor {
			f.workers++
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(nativeFinalStream()))}, nil
		}
		f.supervisors++
		assessment := checkpointAssessment(request, tokenCheckpointCase{initial: 100}, 1)
		if f.supervisors == 1 {
			assessment = checkpointAssessment(request, tokenCheckpointCase{initial: 100, state: "recovery_required"}, 2)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tokenAssessmentStream(assessment)))}, nil
	})}
	return f
}

func (f *lateTokenRetryFixture) abandonOriginalAssessment(t *testing.T) (budgetplan.Request, string) {
	t.Helper()
	ctx := t.Context()
	if _, err := f.store.db.Exec(`CREATE TRIGGER lose_supervisor_response BEFORE INSERT ON studio_http_responses WHEN NEW.kind='response' BEGIN SELECT RAISE(ABORT,'lose original supervisor response'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := NewAgentExecutor(f.store, f.reserve).ExecuteCodex(ctx, f.command, f.executor); !errors.Is(err, ErrRunWaiting) {
		t.Fatal("missing original response interruption", err)
	}
	if _, err := f.store.db.Exec(`DROP TRIGGER lose_supervisor_response`); err != nil {
		t.Fatal(err)
	}
	var requestRaw []byte
	var invocation string
	if err := f.store.db.QueryRow(`SELECT invocation,request FROM studio_token_assessments WHERE run_id=?`, f.command.Run).Scan(&invocation, &requestRaw); err != nil {
		t.Fatal(err)
	}
	var request budgetplan.Request
	if err := json.Unmarshal(requestRaw, &request); err != nil {
		t.Fatal(err)
	}
	dispatch := invocation + "-http"
	if retried, err := f.executor.retryCheckpointModelCall(ctx, f.command.Lane, f.command.Run, dispatch); err != nil || !retried {
		t.Fatal("original supervisor attempt was not abandoned", retried, err)
	}
	return request, dispatch
}

func (f *lateTokenRetryFixture) recordLateAssessment(t *testing.T, request budgetplan.Request, dispatch string) {
	t.Helper()
	late, found, err := f.store.dispatchEvidence(t.Context(), f.command.Lane, f.command.Run, dispatch)
	if err != nil || found {
		t.Fatal("original intent was not preserved", found, err)
	}
	decoded, err := DecodeCodexInvocation(late.OAuth.Request, []byte(tokenAssessmentStream(checkpointAssessment(request, tokenCheckpointCase{initial: 100, state: "recovery_required"}, 2))))
	if err != nil {
		t.Fatal(err)
	}
	late.Status = http.StatusOK
	if err := captureOAuthResponse(late.OAuth, decoded); err != nil {
		t.Fatal(err)
	}
	if err := f.store.saveDispatch(t.Context(), late); err != nil {
		t.Fatal(err)
	}
}

func (f *lateTokenRetryFixture) assertSuccessorAccepted(t *testing.T, request budgetplan.Request, dispatch string) {
	t.Helper()
	result, err := NewAgentExecutor(f.store, f.reserve).ExecuteCodex(t.Context(), f.command, f.executor)
	if err != nil || result.Outcome != "completed" || f.supervisors != 2 || f.workers != 1 || len(f.ledger.grants) != 1 {
		t.Fatal("late abandoned assessment controlled allocation", result.Outcome, f.supervisors, f.workers, len(f.ledger.grants), err)
	}
	invocation := strings.TrimSuffix(dispatch, "-http")
	original, err := f.store.DispatchEvidence(t.Context(), f.command.Lane, f.command.Run, dispatch)
	if err != nil || original.OAuth.Request.ID != invocation || original.OAuth.Result.Usage.Input.Value == nil || original.OAuth.Result.Usage.Output.Value == nil {
		t.Fatal("original late response identity or usage was lost", err)
	}
	var corrections, results int
	if err := f.store.db.QueryRow(`SELECT count(*) FROM studio_token_corrections WHERE previous=?`, invocation).Scan(&corrections); err != nil {
		t.Fatal(err)
	}
	if err := f.store.db.QueryRow(`SELECT count(*) FROM studio_token_results WHERE event=?`, request.ID).Scan(&results); err != nil || corrections != 1 || results != 1 {
		t.Fatal("successor assessment identity was not preserved", corrections, results, err)
	}
}

func TestTokenTransportRetryIgnoresValidLateAbandonedAssessment(t *testing.T) {
	f := newLateTokenRetryFixture(t)
	request, dispatch := f.abandonOriginalAssessment(t)
	f.recordLateAssessment(t, request, dispatch)
	f.assertSuccessorAccepted(t, request, dispatch)
}

func testTokenTransportRetry(t *testing.T, fault string) {
	s, admission, reserve := configuredProductionRoute(t, false, func(c *AdmissionCommand, r *admittedRoute) { tokenPolicyFixture(t, c, r) })
	ctx := context.Background()
	ledger := tokenCheckpointLedger{}
	c := LoopCommand{Lane: admission.Lane, Run: admission.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 2}, AllocationPort: &TokenAllocationPort{Read: ledger.read, Grant: ledger.grant}}
	reserve.AuthorizeFailure = func(context.Context, FailureAdmission) error { return nil }
	executor := NewCodexExecutor(s, DispatchPort{
		Validate:         func(context.Context, ReservationResult, CallExecutionClaim) error { return nil },
		AuthorizeFailure: reserve.AuthorizeFailure,
		ApplyAction: func(_ context.Context, a SettlementAction) (SettlementAck, error) {
			return SettlementAck{a.Reservation.ReservationID, a.Outcome, a.EvidenceRef, a.Reconcile}, nil
		},
	})
	supervisors, workers := 0, 0
	executor.transport.client = &http.Client{Transport: codexKeysRoundTrip(func(r *http.Request) (*http.Response, error) {
		request, supervisor := readTokenRequest(r)
		stream := nativeFinalStream()
		if supervisor {
			supervisors++
			if supervisors > 4 {
				t.Fatal("supervisor did not recover")
			}
			stream = tokenAssessmentStream(checkpointAssessment(request, tokenCheckpointCase{initial: 1000}, 1))
			if supervisors == 1 {
				stream = "data: {\"type\":\"response.created\",\"response\":{\"id\":\"r\",\"status\":\"in_progress\"}}\n\ndata: {\"type\":\"unsupported-test-event\"}\n\n"
			}
		} else {
			workers++
			if workers > 1 {
				t.Fatal("worker replayed")
			}
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(stream))}, nil
	})}
	if fault != "live" {
		table, condition := "studio_http_responses", "NEW.kind='retry_disposition'"
		if fault == "response" {
			condition = "NEW.kind='response'"
		} else if fault == "correction" {
			table, condition = "studio_token_corrections", "1=1"
		}
		_, err := s.db.Exec(`CREATE TRIGGER stop_retry BEFORE INSERT ON ` + table + ` WHEN ` + condition + ` BEGIN SELECT RAISE(ABORT,'interrupt before retry'); END`)
		if err != nil {
			t.Fatal(err)
		}
	}
	result, err := NewAgentExecutor(s, reserve).ExecuteCodex(ctx, c, executor)
	if fault != "live" {
		if !errors.Is(err, ErrRunWaiting) || supervisors != 1 || workers != 0 {
			t.Fatal("missing interruption", supervisors, workers, err)
		}
		if _, err := s.db.Exec(`DROP TRIGGER stop_retry`); err != nil {
			t.Fatal(err)
		}
		reopened, openErr := OpenStore(ctx, s.db)
		if openErr != nil {
			t.Fatal(openErr)
		}
		s, executor.store = reopened, reopened
		result, err = NewAgentExecutor(s, reserve).ExecuteCodex(ctx, c, executor)
	}
	if err != nil || result.Outcome != "completed" || supervisors < 2 || workers != 1 {
		t.Fatal("supervisor recovery", result.Outcome, supervisors, workers, err)
	}
	assertTokenRetryAccounting(t, s, c, result, fault == "response")
}

func assertTokenRetryAccounting(t *testing.T, s *Store, c LoopCommand, result LoopResult, intentOnly bool) {
	t.Helper()
	if len(result.Budget.ModelRetryCharges) != 1 {
		t.Fatal("missing retry debit")
	}
	id := result.Budget.ModelRetryCharges[0].Invocation
	assertTokenRetrySource(t, s, c, id, intentOnly)
	assertTokenSupervisorRetryDisposition(t, s, id)
	for _, meter := range result.Budget.InvocationMeters {
		if meter.Invocation == id && (meter.Purpose != "token_supervision" || meter.Usage.Input.Value != nil) {
			t.Fatal("supervisor uncertainty or purpose lost", meter)
		}
	}
	used, samples, err := tokenUsage(*result.Budget)
	if err != nil || used == nil || len(samples) != 1 {
		t.Fatal("supervisor retry contaminated worker accounting", used, len(samples), err)
	}
	var corrections int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_token_corrections WHERE previous=?`, id).Scan(&corrections); err != nil || corrections != 1 {
		t.Fatal("retry did not link a unique new invocation", corrections, err)
	}
}

func assertTokenSupervisorRetryDisposition(t *testing.T, s *Store, id string) {
	t.Helper()
	var raw []byte
	if err := s.db.QueryRow(`SELECT evidence FROM studio_http_responses WHERE dispatch=? AND kind='retry_disposition'`, id+"-http").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var disposition checkpointRetryDisposition
	if err := json.Unmarshal(raw, &disposition); err != nil {
		t.Fatal(err)
	}
	if disposition.Purpose != "token_supervision" || disposition.Reason != "supervisor_assessment_incomplete" || disposition.Action != "abandon_and_retry" {
		t.Fatal("supervisor recovery used worker meaning", disposition)
	}
}

func assertTokenRetrySource(t *testing.T, s *Store, c LoopCommand, id string, intentOnly bool) {
	t.Helper()
	original, found, err := s.dispatchEvidence(context.Background(), c.Lane, c.Run, id+"-http")
	if err != nil || found == intentOnly || original.OAuth == nil || original.OAuth.Result.Terminal.Effect == "ended" {
		t.Fatal("original unknown response was altered", err)
	}
	if !intentOnly && original.OAuth.StreamFailure == nil {
		t.Fatal("original stream failure was lost")
	}
}
