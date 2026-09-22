//go:build theora_fixture && windows

package studio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func TestSupervisorSelectionRefusalPreservesAllCompletedToolMappings(t *testing.T) {
	s, c, port := configuredProductionRoute(t, false, func(c *AdmissionCommand, route *admittedRoute) { tokenPolicyFixture(t, c, route) })
	ledger := tokenCheckpointLedger{}
	command := LoopCommand{Lane: c.Lane, Run: c.Run, Progress: ProgressPolicy{Revision: "fixture", WindowSteps: 10}, AllocationPort: &TokenAllocationPort{Read: ledger.read, Grant: ledger.grant}}
	workers := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, supervisor := readTokenRequest(r)
		if supervisor {
			a := budgetplan.Assessment{Request: request.ID, State: "advancing", Evidence: []string{"task"}, Plan: "read two sources then finish", Remaining: []budgetplan.WorkEstimate{{Work: "read", Basis: "two Tool turns", Calls: 1, InputPerCall: 9, OutputPerCall: 9}}, MarginBasis: "fixture", Assumptions: "fixture", Confidence: "medium"}
			fmt.Fprint(w, tokenAssessmentStream(a))
			return
		}
		workers++
		fmt.Fprint(w, codecStream())
	}))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error {
		if workers == 2 {
			withdrawSelectionModel(t, s)
		}
		return nil
	}})
	executor.transport.endpoint = server.URL
	r, err := NewAgentExecutor(s, port).ExecuteCodex(t.Context(), command, executor)
	if err != nil || r.Outcome != "model_capability_options_unavailable" || workers != 2 || len(r.Calls) != 2 {
		t.Fatal("missing supervisor refusal after two Tool turns", r.Outcome, workers, r.Calls, err)
	}
	head, err := s.ContextHead(t.Context(), c.Lane, c.Run)
	if err != nil || head.Invocation == nil || len(head.Mappings) != 2 {
		t.Fatal("supervisor refusal lost earlier Tool mapping", len(head.Mappings), err)
	}
	if _, err := EncodeCodexInvocation(*head.Invocation, head.Mappings, nil); err != nil {
		t.Fatal("retained Tool transcript cannot be encoded", err)
	}
}
