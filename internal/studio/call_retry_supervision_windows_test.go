package studio

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCheckpointModelRetryKeepsTokenSupervision(t *testing.T) {
	s, c, reserve := configuredProductionRoute(t, false, func(c *AdmissionCommand, r *admittedRoute) { tokenPolicyFixture(t, c, r) })
	ledger := tokenCheckpointLedger{}
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 2}, AllocationPort: &TokenAllocationPort{Read: ledger.read, Grant: ledger.grant}}
	reserve.AuthorizeFailure = func(context.Context, FailureAdmission) error { return nil }
	supervisors, workers := 0, 0
	executor := NewCodexExecutor(s, DispatchPort{
		Validate:         func(context.Context, ReservationResult, CallExecutionClaim) error { return nil },
		AuthorizeFailure: reserve.AuthorizeFailure,
		ApplyAction: func(_ context.Context, a SettlementAction) (SettlementAck, error) {
			return SettlementAck{a.Reservation.ReservationID, a.Outcome, a.EvidenceRef, a.Reconcile}, nil
		},
	})
	executor.transport.client = &http.Client{Transport: codexKeysRoundTrip(func(r *http.Request) (*http.Response, error) {
		request, supervisor := readTokenRequest(r)
		body := io.NopCloser(strings.NewReader(nativeFinalStream()))
		if supervisor {
			supervisors++
			if supervisors > 3 {
				t.Fatal("supervisor retry loop")
			}
			body = io.NopCloser(strings.NewReader(tokenAssessmentStream(checkpointAssessment(request, tokenCheckpointCase{initial: 1000}, 1))))
		} else {
			workers++
			if workers == 1 {
				body = interruptedModelBody{}
			}
			if workers > 2 {
				t.Fatal("worker replay")
			}
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: body}, nil
	})}
	r, err := NewAgentExecutor(s, reserve).ExecuteCodex(context.Background(), command, executor)
	if err != nil || r.Outcome != "completed" || workers != 2 || supervisors < 2 {
		t.Fatal("supervised retry", r.Outcome, workers, supervisors, err)
	}
	if len(r.Budget.ModelRetryCharges) != 1 || r.Budget.InvocationMeterTotal("input").Value != nil {
		t.Fatal("retry accounting lost")
	}
}
