package studio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestTokenFormatCorrectionContinuesAfterElapsedTelemetry(t *testing.T) {
	s, dispatch, reserve := configuredProductionRoute(t, false, func(c *AdmissionCommand, r *admittedRoute) {
		tokenPolicyFixture(t, c, r)
	})
	ctx := context.Background()
	c := LoopCommand{Lane: dispatch.Lane, Run: dispatch.Run}
	result, _, err := s.beginLoop(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := s.tokenObservation(ctx, c, &result, true)
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.Manifest(ctx, c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	request := budgetplan.Request{Allocation: budgetplan.Allocation{Policy: *m.Admission.Budget.Allocation}, Observation: observation}
	request.ID = request.Identity()
	request, err = s.prepareTokenAssessment(ctx, c, request)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if err := s.recordCodexElapsed(ctx, c.Run, 60000); err != nil {
			t.Error(err)
		}
		stream := tokenAssessmentStream(checkpointAssessment(request, tokenCheckpointCase{initial: 100}, 1))
		if calls == 1 {
			stream = strings.ReplaceAll(stream, `\"Evidence\":[\"task\"]`, `\"Evidence\":[{\"Source\":\"task\"}]`)
		}
		fmt.Fprint(w, stream)
	}))
	defer server.Close()
	httpExecutor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	httpExecutor.transport.endpoint = server.URL
	if _, err := NewAgentExecutor(s, reserve).executeTokenConductor(ctx, c, httpExecutor, request); err != nil || calls != 2 {
		t.Fatal("elapsed telemetry stopped format correction", calls, err)
	}
}
