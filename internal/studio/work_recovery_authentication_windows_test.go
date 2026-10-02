package studio

import (
	"reflect"
	"testing"
)

func TestWorkRecoveryUnavailableSelectionOnlyExecution(t *testing.T) {
	s, old, budget := selectionOnlyWorkRecoveryFixture(t)
	retainUnavailableExecution(t, s, old)
	crew, err := CaptureCrewMaterial(old.Admission.Crew, old.Admission.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	c := recoveryCommand(t, old, crew)
	evidence, err := s.QueryWorkRecovery(t.Context(), *c.Origin.WorkExecution.FreshRecovery)
	if err != nil || !evidence.FreshEligible || !evidence.AccountingObserved || evidence.Continuation != nil {
		t.Fatal(evidence, err)
	}
	fresh, err := s.AdmitFreshWork(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	result, started, err := s.beginLoop(t.Context(), LoopCommand{Run: fresh.ID, Lane: fresh.Admission.Lane})
	if err != nil || !started || result.Budget.Identity != budget.Identity || !reflect.DeepEqual(result.Budget.InvocationMeters, budget.InvocationMeters) {
		t.Fatal(result, started, err)
	}
}
