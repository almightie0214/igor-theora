package flow

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func decisionFixture(keys ...string) DecisionSnapshot {
	b := validBundle()
	g := &b.Tasks[0].Graph
	template := g.Nodes[0]
	g.Nodes = nil
	g.Edges = nil
	g.CompletionNodes = nil
	s := DecisionSnapshot{Bundle: b, Nodes: make(map[NodeID]NodeSnapshot)}
	for _, key := range keys {
		n := template
		n.ID = NodeID(key)
		n.Key = NodeKey(key)
		n.Inputs = nil
		n.Outputs = nil
		g.Nodes = append(g.Nodes, n)
		g.CompletionNodes = append(g.CompletionNodes, n.ID)
		s.Nodes[n.ID] = NodeSnapshot{State: NodePending}
	}
	s.Bundle = b
	return s
}
func setDecisionEdges(s *DecisionSnapshot, edges []Edge, leaves ...NodeID) {
	s.Bundle.Tasks[0].Graph.Edges = edges
	s.Bundle.Tasks[0].Graph.CompletionNodes = leaves
}
func succeeded() NodeSnapshot {
	return NodeSnapshot{State: NodeSucceeded, AcceptedRun: "run", Outcome: "left"}
}
func decideTest(t *testing.T, s DecisionSnapshot, o DecisionObservation) FrontierDecision {
	t.Helper()
	d, err := DecideFrontier(s.Bundle.Project, s.Bundle.ID, s, o)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func readyIDs(d FrontierDecision) []NodeID {
	var ids []NodeID
	for _, n := range d.Ready {
		ids = append(ids, n.Node)
	}
	return ids
}
func TestDecisionDiamondAND(t *testing.T) {
	s := decisionFixture("root", "left", "right", "join")
	setDecisionEdges(&s, []Edge{{From: "root", To: "left", Kind: RequiresSuccess}, {From: "root", To: "right", Kind: RequiresSuccess}, {From: "left", To: "join", Kind: RequiresSuccess}, {From: "right", To: "join", Kind: RequiresSuccess}}, "join")
	o := DecisionObservation{Capacity: 2}
	s.Nodes["root"] = succeeded()
	if got := readyIDs(decideTest(t, s, o)); !reflect.DeepEqual(got, []NodeID{"left", "right"}) {
		t.Fatal(got)
	}
	s.Nodes["left"] = succeeded()
	if got := readyIDs(decideTest(t, s, o)); !reflect.DeepEqual(got, []NodeID{"right"}) {
		t.Fatal(got)
	}
	s.Nodes["right"] = succeeded()
	if got := readyIDs(decideTest(t, s, o)); !reflect.DeepEqual(got, []NodeID{"join"}) {
		t.Fatal(got)
	}
	s.Nodes["join"] = succeeded()
	if d := decideTest(t, s, o); d.Goal != GoalSucceeded {
		t.Fatal(d)
	}
}
func TestDecisionOutcomeAndNoORMerge(t *testing.T) {
	s := decisionFixture("root", "left", "right")
	edges := []Edge{{From: "root", To: "left", Kind: OnOutcome, Outcome: "left"}, {From: "root", To: "right", Kind: OnOutcome, Outcome: "right"}}
	setDecisionEdges(&s, edges, "left", "right")
	s.Nodes["root"] = succeeded()
	o := DecisionObservation{Capacity: 1}
	d := decideTest(t, s, o)
	if d.Nodes["right"].State != NodeSkipped || d.Nodes["right"].Reasons[0].Code != "branch_not_selected" {
		t.Fatal(d)
	}
	if s.Nodes["right"].State != NodePending {
		t.Fatal("mutated borrowed snapshot")
	}
	s.Nodes["left"] = succeeded()
	if d = decideTest(t, s, o); d.Goal != GoalSucceeded {
		t.Fatal(d)
	}
	join := s.Bundle.Tasks[0].Graph.Nodes[0]
	join.ID = "join"
	join.Key = "join"
	s.Bundle.Tasks[0].Graph.Nodes = append(s.Bundle.Tasks[0].Graph.Nodes, join)
	s.Nodes["join"] = NodeSnapshot{State: NodePending}
	edges = append(edges, Edge{From: "left", To: "join", Kind: RequiresSuccess}, Edge{From: "right", To: "join", Kind: RequiresSuccess})
	setDecisionEdges(&s, edges, "join")
	d = decideTest(t, s, o)
	if d.Nodes["join"].State != NodeSkipped || d.Goal != GoalFailed {
		t.Fatal(d)
	}
}
func TestDecisionImpossibleOverridesWaiting(t *testing.T) {
	s := decisionFixture("a", "b", "c", "join", "end")
	setDecisionEdges(&s, []Edge{{From: "c", To: "join", Kind: RequiresSuccess}, {From: "b", To: "join", Kind: RequiresSuccess}, {From: "a", To: "join", Kind: RequiresSuccess}, {From: "join", To: "end", Kind: RequiresSuccess}}, "end")
	s.Nodes["a"] = NodeSnapshot{State: NodeFailed}
	s.Nodes["c"] = NodeSnapshot{State: NodeSkipped}
	d := decideTest(t, s, DecisionObservation{Capacity: 1})
	if d.Nodes["join"].State != NodeSkipped || d.Nodes["end"].State != NodeSkipped {
		t.Fatal(d)
	}
	r := d.Nodes["join"].Reasons
	if len(r) != 3 || r[0].SourceNode != "a" || r[1].SourceNode != "b" || r[2].SourceNode != "c" {
		t.Fatal(r)
	}
	if d.Goal != GoalActive {
		t.Fatal("independent pending root must progress", d)
	}
}
func TestDecisionCleanupCannotLaunderFailure(t *testing.T) {
	for _, kind := range []EdgeKind{RequiresTerminal, OrdersAfter} {
		s := decisionFixture("a", "cleanup")
		setDecisionEdges(&s, []Edge{{From: "a", To: "cleanup", Kind: kind}}, "cleanup")
		s.Nodes["a"] = NodeSnapshot{State: NodeFailed}
		d := decideTest(t, s, DecisionObservation{Capacity: 1})
		if !d.Nodes["cleanup"].Ready || len(d.Nodes["cleanup"].Inputs) != 0 {
			t.Fatal(d)
		}
		s.Nodes["cleanup"] = succeeded()
		if d = decideTest(t, s, DecisionObservation{Capacity: 1}); d.Goal != GoalFailed {
			t.Fatal(d)
		}
	}
}
func TestDecisionParkRetryCapacity(t *testing.T) {
	tests := []struct {
		name   string
		n      NodeSnapshot
		o      DecisionObservation
		goal   GoalState
		reason string
	}{
		{"park", NodeSnapshot{State: NodeParked}, DecisionObservation{Capacity: 1}, GoalParked, "parked"},
		{"retry", NodeSnapshot{State: NodePending, RetryNotBefore: time.Second}, DecisionObservation{Capacity: 1}, GoalActive, "retry_wait"},
		{"capacity", NodeSnapshot{State: NodePending}, DecisionObservation{Capacity: 1, ActiveSlots: 1}, GoalActive, "capacity_wait"},
		{"active run", NodeSnapshot{State: NodePending, ActiveRun: "run"}, DecisionObservation{Capacity: 1}, GoalActive, "active_run"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := decisionFixture("a")
			s.Nodes["a"] = tt.n
			d := decideTest(t, s, tt.o)
			if d.Goal != tt.goal || d.Nodes["a"].Ready || d.Nodes["a"].Reasons[0].Code != tt.reason {
				t.Fatal(d)
			}
		})
	}
	quarantined := decisionFixture("a")
	quarantined.Nodes["a"] = NodeSnapshot{State: NodePending}
	if d := decideTest(t, quarantined, DecisionObservation{Capacity: 1, QuarantinedSlots: 1}); d.Goal != GoalActive || !d.Nodes["a"].Ready {
		t.Fatal("quarantined resource consumed executor capacity", d)
	}
	s := decisionFixture("a", "b")
	setDecisionEdges(&s, []Edge{{From: "a", To: "b", Kind: RequiresSuccess}}, "b")
	s.Nodes["a"] = NodeSnapshot{State: NodeParked}
	s.Nodes["b"] = NodeSnapshot{State: NodePending, RetryNotBefore: time.Second}
	if d := decideTest(t, s, DecisionObservation{Capacity: 1}); d.Goal != GoalParked {
		t.Fatal(d)
	}
	s = decisionFixture("a")
	s.Nodes["a"] = NodeSnapshot{State: NodePending, RetryNotBefore: time.Second}
	if d := decideTest(t, s, DecisionObservation{Capacity: 1, Now: time.Second}); !d.Nodes["a"].Ready {
		t.Fatal(d)
	}
}
func TestDecisionScopeAndIntegrity(t *testing.T) {
	s := decisionFixture("a")
	for _, change := range []func(*DecisionSnapshot){
		func(s *DecisionSnapshot) { delete(s.Nodes, "a") },
		func(s *DecisionSnapshot) { s.Nodes["a"] = NodeSnapshot{State: "unknown"} },
		func(s *DecisionSnapshot) { s.Nodes["a"] = NodeSnapshot{State: NodeSucceeded} },
		func(s *DecisionSnapshot) { s.Nodes["old"] = NodeSnapshot{State: NodePending} },
	} {
		s = decisionFixture("a")
		change(&s)
		_, err := DecideFrontier(s.Bundle.Project, s.Bundle.ID, s, DecisionObservation{Capacity: 1})
		var integrity *IntegrityError
		if !errors.As(err, &integrity) {
			t.Fatalf("want integrity, got %v", err)
		}
	}
	s = decisionFixture("a")
	if _, err := DecideFrontier("other", s.Bundle.ID, s, DecisionObservation{Capacity: 1}); err == nil {
		t.Fatal("scope")
	}
	if _, err := DecideFrontier(s.Bundle.Project, "other", s, DecisionObservation{Capacity: 1}); err == nil {
		t.Fatal("goal")
	}
}
