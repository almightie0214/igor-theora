package studio

import (
	"context"
	"encoding/json"

	"sync"
	"testing"
)

func budgetSuccessor(t *testing.T, s *Store, c LoopCommand, name, approval string, b BudgetSnapshot) LoopCommand {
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
	a.Origin.WorkExecution.RunID = name
	a.Origin.WorkExecution.BudgetReference = approval
	m, err = admitSessionFixture(s, context.Background(), AdmissionCommand{Lane: c.Lane, Origin: a.Origin, Crew: crew, Execution: a.Execution, ContextView: a.ContextView, Budget: b})
	if err != nil {
		t.Fatal(err)
	}
	c.Run = m.ID
	return c
}

func TestBudgetConcurrentClaimsAndReopen(t *testing.T) {
	s, c, _ := loopFixture(t)
	m, _ := s.Manifest(context.Background(), c.Lane, c.Run)
	other := budgetSuccessor(t, s, c, "branch", "", m.Admission.Budget)
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan bool, 2)
	var wg sync.WaitGroup
	for i, command := range []LoopCommand{c, other} {
		wg.Add(1)
		go func(i int, command LoopCommand) {
			defer wg.Done()
			<-start
			_, fresh, err := []*Store{s, reopened}[i].beginLoop(context.Background(), command)
			results <- fresh && err == nil
		}(i, command)
	}
	close(start)
	wg.Wait()
	close(results)
	winners := 0
	for fresh := range results {
		if fresh {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("claims=%d", winners)
	}
	for _, command := range []LoopCommand{c, other} {
		if _, _, err = reopened.beginLoop(context.Background(), command); err == nil {
			t.Fatal("interrupted allowance reused")
		}
	}
}

func TestBudgetRequiresCompleteCurrentMeterLineage(t *testing.T) {
	for _, b := range []BudgetSummary{
		{Steps: 1},
		{Steps: 1, InvocationMeters: []InvocationMeterReceipt{{Scope: InvocationScope{Protocol: "retired"}}}},
		{Checkpoint: ProgressCheckpoint{ContextView: "unbound"}},
	} {
		before, _ := json.Marshal(b)
		if validateBudgetLineage(b) == nil {
			t.Fatal("incomplete lineage admitted")
		}
		after, _ := json.Marshal(b)
		if string(before) != string(after) {
			t.Fatal("lineage was repaired")
		}
	}
	if validateBudgetLineage(BudgetSummary{}) != nil {
		t.Fatal("fresh budget rejected")
	}
}
