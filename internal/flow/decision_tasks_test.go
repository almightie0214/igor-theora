package flow

import (
	"reflect"
	"testing"
)

func taskDecisionFixture() DecisionSnapshot {
	s := decisionFixture("a")
	base := s.Bundle.Tasks[0]
	s.Bundle.Tasks = nil
	for i, key := range []string{"a", "b", "independent"} {
		task := base
		task.ID = TaskID(key)
		task.Key = TaskKey(key)
		task.Graph = ExecutionGraph{Revision: GraphRevision{ID: GraphID(key), Revision: 1, SchemaVersion: 1}, Nodes: []Node{base.Graph.Nodes[0]}, CompletionNodes: []NodeID{NodeID(key)}}
		task.Graph.Nodes[0].ID = NodeID(key)
		task.Graph.Nodes[0].Key = NodeKey(key)
		if i == 2 {
			task.Priority = 10
		}
		s.Bundle.Tasks = append(s.Bundle.Tasks, task)
		s.Nodes[NodeID(key)] = NodeSnapshot{State: NodePending}
	}
	s.Bundle.Edges = []TaskEdge{{From: "a", To: "b", Kind: RequiresSuccess}}
	return s
}
func TestDecisionTaskDependenciesAndOrder(t *testing.T) {
	s := taskDecisionFixture()
	o := DecisionObservation{Capacity: 2}
	d := decideTest(t, s, o)
	if !reflect.DeepEqual(readyIDs(d), []NodeID{"independent", "a"}) || d.Tasks["b"] != TaskPending {
		t.Fatal(d)
	}
	s.Nodes["a"] = succeeded()
	d = decideTest(t, s, o)
	if !d.Nodes["b"].Ready {
		t.Fatal(d)
	}
	s.Nodes["a"] = NodeSnapshot{State: NodeFailed}
	d = decideTest(t, s, o)
	if d.Tasks["b"] != TaskSkipped || d.Nodes["b"].State != NodeSkipped || d.Goal != GoalActive {
		t.Fatal(d)
	}
	if d.Nodes["b"].Reasons[0].SourceTask != "a" {
		t.Fatal(d)
	}
	s.Nodes["independent"] = NodeSnapshot{State: NodeParked}
	if d = decideTest(t, s, o); d.Goal != GoalParked {
		t.Fatal(d)
	}
	s.Nodes["independent"] = succeeded()
	if d = decideTest(t, s, o); d.Goal != GoalFailed {
		t.Fatal(d)
	}
}
func TestDecisionTaskParkPropagation(t *testing.T) {
	s := taskDecisionFixture()
	s.Nodes["a"] = NodeSnapshot{State: NodeParked}
	s.Nodes["independent"] = succeeded()
	d := decideTest(t, s, DecisionObservation{Capacity: 1})
	if d.Goal != GoalParked || d.Tasks["b"] != TaskPending {
		t.Fatal(d)
	}
	// A dependency failure must not overwrite already started work.
	s.Nodes["a"] = NodeSnapshot{State: NodeFailed}
	s.Nodes["b"] = NodeSnapshot{State: NodeRunning, ActiveRun: "run"}
	d = decideTest(t, s, DecisionObservation{Capacity: 1, ActiveSlots: 1})
	if d.Nodes["b"].State != NodeRunning || d.Tasks["b"] != TaskActive {
		t.Fatal(d)
	}
}
func TestDecisionEdgeMatrix(t *testing.T) {
	for _, kind := range []EdgeKind{RequiresSuccess, RequiresTerminal, OrdersAfter, OnOutcome, Consumes} {
		for _, state := range []NodeState{NodePending, NodeRunning, NodeParked, NodeSucceeded, NodeFailed, NodeSkipped} {
			n := succeeded()
			n.State = state
			n.Outputs = map[string]ArtifactBinding{"out": {ID: "artifact", ProducerRun: "run"}}
			e := Edge{From: "a", To: "b", Kind: kind, Outcome: "left", Output: "out"}
			got, err := EvaluateEdge(e, n)
			if err != nil {
				t.Fatal(err)
			}
			want := EdgeWaiting
			if nodeTerminal(state) {
				want = EdgeImpossible
				if state == NodeSucceeded || kind == RequiresTerminal || kind == OrdersAfter {
					want = EdgeSatisfied
				}
			}
			if got.State != want || got.Reason.SourceNode != "a" {
				t.Fatalf("%s %s: %+v", kind, state, got)
			}
		}
	}
}
