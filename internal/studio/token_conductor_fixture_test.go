package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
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

func tokenPolicyFixture(t *testing.T, c *AdmissionCommand, route *admittedRoute) {
	t.Helper()
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	contract := "Independent budget Conductor contract"
	digest := sha256.Sum256([]byte(contract))
	material["Contract"] = map[string]any{"Digest": digest, "Content": contract}
	material["Role"] = map[string]any{"ID": "budget-conductor", "Output": "token_assessment"}
	material["Agent"] = map[string]any{"ID": "supervisor"}
	material["Route"], material["Tools"] = route, []string{}
	raw, _ := json.Marshal(material)
	c.Budget.Supervisor = raw
	c.Budget.Allocation = &budgetplan.Policy{Reference: "authorized-policy", Supervisor: fmt.Sprintf("%x", digest)}
}
