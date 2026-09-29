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
		task.Workflow = WorkflowSpecification{WorkflowRun: key, Units: []WorkUnit{base.Workflow.Units[0]}, Required: []WorkID{WorkID(key)}}
		task.Workflow.Units[0].ID = WorkID(key)
		task.Workflow.Units[0].Key = WorkKey(key)
		if i == 2 {
			task.Priority = 10
		}
		s.Bundle.Tasks = append(s.Bundle.Tasks, task)
		s.Units[WorkID(key)] = WorkSnapshot{State: WorkPending}
	}
	s.Bundle.Edges = []TaskEdge{{From: "a", To: "b", Kind: RequiresSuccess}}
	return s
}
func TestDecisionTaskDependenciesAndOrder(t *testing.T) {
	s := taskDecisionFixture()
	o := DecisionObservation{}
	d := decideTest(t, s, o)
	if !reflect.DeepEqual(readyIDs(d), []WorkID{"independent", "a"}) || d.Tasks["b"] != TaskPending {
		t.Fatal(d)
	}
	s.Units["a"] = succeeded()
	d = decideTest(t, s, o)
	if !d.Units["b"].Ready {
		t.Fatal(d)
	}
	s.Units["a"] = WorkSnapshot{State: WorkFailed}
	d = decideTest(t, s, o)
	if d.Tasks["b"] != TaskSkipped || d.Units["b"].State != WorkSkipped || d.Goal != GoalActive {
		t.Fatal(d)
	}
	if d.Units["b"].Reasons[0].SourceTask != "a" {
		t.Fatal(d)
	}
	s.Units["independent"] = WorkSnapshot{State: WorkParked}
	if d = decideTest(t, s, o); d.Goal != GoalParked {
		t.Fatal(d)
	}
	s.Units["independent"] = succeeded()
	if d = decideTest(t, s, o); d.Goal != GoalFailed {
		t.Fatal(d)
	}
}
func TestDecisionTaskParkPropagation(t *testing.T) {
	s := taskDecisionFixture()
	s.Units["a"] = WorkSnapshot{State: WorkParked}
	s.Units["independent"] = succeeded()
	d := decideTest(t, s, DecisionObservation{})
	if d.Goal != GoalParked || d.Tasks["b"] != TaskPending {
		t.Fatal(d)
	}
	// A dependency failure must not overwrite already started work.
	s.Units["a"] = WorkSnapshot{State: WorkFailed}
	s.Units["b"] = WorkSnapshot{State: WorkRunning, ActiveRun: "run"}
	d = decideTest(t, s, DecisionObservation{})
	if d.Units["b"].State != WorkRunning || d.Tasks["b"] != TaskActive {
		t.Fatal(d)
	}
}
func TestDecisionEdgeMatrix(t *testing.T) {
	for _, kind := range []EdgeKind{RequiresSuccess, RequiresTerminal, OrdersAfter, OnOutcome, Consumes} {
		for _, state := range []WorkState{WorkPending, WorkRunning, WorkParked, WorkSucceeded, WorkFailed, WorkSkipped} {
			n := succeeded()
			n.State = state
			n.Outputs = map[string]ArtifactBinding{"out": {ID: "artifact", ProducerRun: "run"}}
			e := WorkDependency{From: "a", To: "b", Kind: kind, Outcome: "left", Output: "out"}
			got, err := EvaluateEdge(e, n)
			if err != nil {
				t.Fatal(err)
			}
			want := EdgeWaiting
			if nodeTerminal(state) {
				want = EdgeImpossible
				if state == WorkSucceeded || kind == RequiresTerminal || kind == OrdersAfter {
					want = EdgeSatisfied
				}
			}
			if got.State != want || got.Reason.SourceWork != "a" {
				t.Fatalf("%s %s: %+v", kind, state, got)
			}
		}
	}
}
