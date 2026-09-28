package studio

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
)

func tokenConductorFixture(t *testing.T) (*Store, LoopCommand, ExecutionAuthority, budgetplan.Request) {
	t.Helper()
	s, dispatch, authority := configuredProductionRoute(t, false, func(c *AdmissionCommand, r *admittedRoute) { tokenPolicyFixture(t, c, r) })
	c := LoopCommand{Lane: dispatch.Lane, Run: dispatch.Run}
	result, _, err := s.beginLoop(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := s.tokenObservation(context.Background(), c, &result, true)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := s.Manifest(context.Background(), c.Lane, c.Run)
	request := budgetplan.Request{Allocation: budgetplan.Allocation{Policy: *m.Admission.Budget.Allocation}, Observation: observation}
	request.ID = request.Identity()
	request, err = s.prepareTokenAssessment(context.Background(), c, request)
	if err != nil {
		t.Fatal(err)
	}
	return s, c, authority, request
}
