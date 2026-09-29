package flow

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func decisionFixture(keys ...string) DecisionSnapshot {
	b := validBundle()
	g := &b.Tasks[0].Workflow
	template := g.Units[0]
	g.Units = nil
	g.Requirements = nil
	g.Required = nil
	s := DecisionSnapshot{Bundle: b, Units: make(map[WorkID]WorkSnapshot)}
	for _, key := range keys {
		n := template
		n.ID = WorkID(key)
		n.Key = WorkKey(key)
		n.Inputs = nil
		n.Outputs = nil
		g.Units = append(g.Units, n)
		g.Required = append(g.Required, n.ID)
		s.Units[n.ID] = WorkSnapshot{State: WorkPending}
	}
	s.Bundle = b
	return s
}
func setDecisionEdges(s *DecisionSnapshot, edges []WorkDependency, leaves ...WorkID) {
	s.Bundle.Tasks[0].Workflow.Requirements = edges
	s.Bundle.Tasks[0].Workflow.Required = leaves
}
func succeeded() WorkSnapshot {
	return WorkSnapshot{State: WorkSucceeded, AcceptedRun: "run", Outcome: "left"}
}
func decideTest(t *testing.T, s DecisionSnapshot, o DecisionObservation) FrontierDecision {
	t.Helper()
	d, err := DecideFrontier(s.Bundle.Project, s.Bundle.ID, s, o)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func readyIDs(d FrontierDecision) []WorkID {
	var ids []WorkID
	for _, n := range d.Ready {
		ids = append(ids, n.WorkUnit)
	}
	return ids
}
func TestDecisionDiamondAND(t *testing.T) {
	s := decisionFixture("root", "left", "right", "join")
	setDecisionEdges(&s, []WorkDependency{{From: "root", To: "left", Kind: RequiresSuccess}, {From: "root", To: "right", Kind: RequiresSuccess}, {From: "left", To: "join", Kind: RequiresSuccess}, {From: "right", To: "join", Kind: RequiresSuccess}}, "join")
	o := DecisionObservation{}
	s.Units["root"] = succeeded()
	if got := readyIDs(decideTest(t, s, o)); !reflect.DeepEqual(got, []WorkID{"left", "right"}) {
		t.Fatal(got)
	}
	s.Units["left"] = succeeded()
	if got := readyIDs(decideTest(t, s, o)); !reflect.DeepEqual(got, []WorkID{"right"}) {
		t.Fatal(got)
	}
	s.Units["right"] = succeeded()
	if got := readyIDs(decideTest(t, s, o)); !reflect.DeepEqual(got, []WorkID{"join"}) {
		t.Fatal(got)
	}
	s.Units["join"] = succeeded()
	if d := decideTest(t, s, o); d.Goal != GoalSucceeded {
		t.Fatal(d)
	}
}
func TestDecisionOutcomeAndNoORMerge(t *testing.T) {
	s := decisionFixture("root", "left", "right")
	edges := []WorkDependency{{From: "root", To: "left", Kind: OnOutcome, Outcome: "left"}, {From: "root", To: "right", Kind: OnOutcome, Outcome: "right"}}
	setDecisionEdges(&s, edges, "left", "right")
	s.Units["root"] = succeeded()
	o := DecisionObservation{}
	d := decideTest(t, s, o)
	if d.Units["right"].State != WorkSkipped || d.Units["right"].Reasons[0].Code != "branch_not_selected" {
		t.Fatal(d)
	}
	if s.Units["right"].State != WorkPending {
		t.Fatal("mutated borrowed snapshot")
	}
	s.Units["left"] = succeeded()
	if d = decideTest(t, s, o); d.Goal != GoalSucceeded {
		t.Fatal(d)
	}
	join := s.Bundle.Tasks[0].Workflow.Units[0]
	join.ID = "join"
	join.Key = "join"
	s.Bundle.Tasks[0].Workflow.Units = append(s.Bundle.Tasks[0].Workflow.Units, join)
	s.Units["join"] = WorkSnapshot{State: WorkPending}
	edges = append(edges, WorkDependency{From: "left", To: "join", Kind: RequiresSuccess}, WorkDependency{From: "right", To: "join", Kind: RequiresSuccess})
	setDecisionEdges(&s, edges, "join")
	d = decideTest(t, s, o)
	if d.Units["join"].State != WorkSkipped || d.Goal != GoalFailed {
		t.Fatal(d)
	}
}
func TestDecisionImpossibleOverridesWaiting(t *testing.T) {
	s := decisionFixture("a", "b", "c", "join", "end")
	setDecisionEdges(&s, []WorkDependency{{From: "c", To: "join", Kind: RequiresSuccess}, {From: "b", To: "join", Kind: RequiresSuccess}, {From: "a", To: "join", Kind: RequiresSuccess}, {From: "join", To: "end", Kind: RequiresSuccess}}, "end")
	s.Units["a"] = WorkSnapshot{State: WorkFailed}
	s.Units["c"] = WorkSnapshot{State: WorkSkipped}
	d := decideTest(t, s, DecisionObservation{})
	if d.Units["join"].State != WorkSkipped || d.Units["end"].State != WorkSkipped {
		t.Fatal(d)
	}
	r := d.Units["join"].Reasons
	if len(r) != 3 || r[0].SourceWork != "a" || r[1].SourceWork != "b" || r[2].SourceWork != "c" {
		t.Fatal(r)
	}
	if d.Goal != GoalActive {
		t.Fatal("independent pending root must progress", d)
	}
}
func TestDecisionCleanupCannotLaunderFailure(t *testing.T) {
	for _, kind := range []EdgeKind{RequiresTerminal, OrdersAfter} {
		s := decisionFixture("a", "cleanup")
		setDecisionEdges(&s, []WorkDependency{{From: "a", To: "cleanup", Kind: kind}}, "cleanup")
		s.Units["a"] = WorkSnapshot{State: WorkFailed}
		d := decideTest(t, s, DecisionObservation{})
		if !d.Units["cleanup"].Ready || len(d.Units["cleanup"].Inputs) != 0 {
			t.Fatal(d)
		}
		s.Units["cleanup"] = succeeded()
		if d = decideTest(t, s, DecisionObservation{}); d.Goal != GoalFailed {
			t.Fatal(d)
		}
	}
}
func TestDecisionParkRetryAndActiveRun(t *testing.T) {
	tests := []struct {
		name   string
		n      WorkSnapshot
		o      DecisionObservation
		goal   GoalState
		reason string
	}{
		{"park", WorkSnapshot{State: WorkParked}, DecisionObservation{}, GoalParked, "parked"},
		{"retry", WorkSnapshot{State: WorkPending, RetryNotBefore: time.Second}, DecisionObservation{}, GoalActive, "retry_wait"},
		{"active run", WorkSnapshot{State: WorkPending, ActiveRun: "run"}, DecisionObservation{}, GoalActive, "active_run"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := decisionFixture("a")
			s.Units["a"] = tt.n
			d := decideTest(t, s, tt.o)
			if d.Goal != tt.goal || d.Units["a"].Ready || d.Units["a"].Reasons[0].Code != tt.reason {
				t.Fatal(d)
			}
		})
	}
	quarantined := decisionFixture("a")
	quarantined.Units["a"] = WorkSnapshot{State: WorkPending}
	if d := decideTest(t, quarantined, DecisionObservation{}); d.Goal != GoalActive || !d.Units["a"].Ready {
		t.Fatal("quarantined resource consumed executor capacity", d)
	}
	s := decisionFixture("a", "b")
	setDecisionEdges(&s, []WorkDependency{{From: "a", To: "b", Kind: RequiresSuccess}}, "b")
	s.Units["a"] = WorkSnapshot{State: WorkParked}
	s.Units["b"] = WorkSnapshot{State: WorkPending, RetryNotBefore: time.Second}
	if d := decideTest(t, s, DecisionObservation{}); d.Goal != GoalParked {
		t.Fatal(d)
	}
	s = decisionFixture("a")
	s.Units["a"] = WorkSnapshot{State: WorkPending, RetryNotBefore: time.Second}
	if d := decideTest(t, s, DecisionObservation{Now: time.Second}); !d.Units["a"].Ready {
		t.Fatal(d)
	}
}
func TestDecisionScopeAndIntegrity(t *testing.T) {
	s := decisionFixture("a")
	for _, change := range []func(*DecisionSnapshot){
		func(s *DecisionSnapshot) { delete(s.Units, "a") },
		func(s *DecisionSnapshot) { s.Units["a"] = WorkSnapshot{State: "unknown"} },
		func(s *DecisionSnapshot) { s.Units["a"] = WorkSnapshot{State: WorkSucceeded} },
		func(s *DecisionSnapshot) { s.Units["old"] = WorkSnapshot{State: WorkPending} },
	} {
		s = decisionFixture("a")
		change(&s)
		_, err := DecideFrontier(s.Bundle.Project, s.Bundle.ID, s, DecisionObservation{})
		var integrity *IntegrityError
		if !errors.As(err, &integrity) {
			t.Fatalf("want integrity, got %v", err)
		}
	}
	s = decisionFixture("a")
	if _, err := DecideFrontier("other", s.Bundle.ID, s, DecisionObservation{}); err == nil {
		t.Fatal("scope")
	}
	if _, err := DecideFrontier(s.Bundle.Project, "other", s, DecisionObservation{}); err == nil {
		t.Fatal("goal")
	}
}

func TestDecisionConditionalRequiredSelectionNeedsActualCompletion(t *testing.T) {
	for _, outcome := range []string{"left", "right"} {
		t.Run(outcome, func(t *testing.T) {
			s := decisionFixture("root", "left", "right")
			setDecisionEdges(&s, []WorkDependency{{From: "root", To: "left", Kind: OnOutcome, Outcome: "left"}, {From: "root", To: "right", Kind: OnOutcome, Outcome: "right"}}, "left", "right")
			source := succeeded()
			source.Outcome = outcome
			s.Units["root"] = source
			selected := WorkID(outcome)
			d := decideTest(t, s, DecisionObservation{})
			if d.Goal == GoalSucceeded || !d.Units[selected].Ready {
				t.Fatal("excluded peer fabricated selected completion", d)
			}
			s.Units[selected] = succeeded()
			if d = decideTest(t, s, DecisionObservation{}); d.Goal != GoalSucceeded {
				t.Fatal("accepted selected required branch did not complete", d)
			}
		})
	}
	s := decisionFixture("root", "left", "right")
	setDecisionEdges(&s, []WorkDependency{{From: "root", To: "left", Kind: OnOutcome, Outcome: "left"}, {From: "root", To: "right", Kind: OnOutcome, Outcome: "left"}}, "left", "right")
	source := succeeded()
	source.Outcome = "right"
	s.Units["root"] = source
	if d := decideTest(t, s, DecisionObservation{}); d.Goal == GoalSucceeded {
		t.Fatal("all excluded required work fabricated Task success", d)
	}
}
