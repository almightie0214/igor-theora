package studio

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestTokenTransportRetryPreservesUnknownCall(t *testing.T) {
	for _, fault := range []string{"live", "retry_record", "response", "correction"} {
		t.Run(fault, func(t *testing.T) { testTokenTransportRetry(t, fault) })
	}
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
