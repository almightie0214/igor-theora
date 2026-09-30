package studio

import (
	"context"

	"testing"
)

func budgetRun(t *testing.T, s *Store, c LoopCommand, b BudgetSnapshot) LoopCommand {
	t.Helper()
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	a := m.Admission
	crew, err := CaptureCrewMaterial(a.Crew, a.CrewDigest)
	if err != nil {
		t.Fatal(err)
	}
	a.Origin.WorkExecution.RunID += "-budget"
	m, err = admitSessionFixture(s, context.Background(), AdmissionCommand{Lane: c.Lane, Origin: a.Origin, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: b})
	if err != nil {
		t.Fatal(err)
	}
	c.Run = m.ID
	return c
}
