package flow

import (
	"reflect"
	"testing"
)

func scopeFixture() DecisionSnapshot {
	s := taskDecisionFixture()
	base := s.Bundle.Tasks[0]
	s.Bundle.Tasks = nil
	s.Nodes = make(map[NodeID]NodeSnapshot)
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		task := base
		task.ID, task.Key = TaskID(id), TaskKey(id)
		task.Graph = ExecutionGraph{
			Revision: GraphRevision{ID: GraphID(id), Revision: 1, SchemaVersion: 1},
			Nodes:    append([]Node(nil), base.Graph.Nodes...), CompletionNodes: []NodeID{NodeID(id)},
		}
		task.Graph.Nodes[0].ID, task.Graph.Nodes[0].Key = NodeID(id), NodeKey(id)
		s.Bundle.Tasks = append(s.Bundle.Tasks, task)
		s.Nodes[NodeID(id)] = NodeSnapshot{State: NodePending}
	}
	s.Bundle.Edges = nil
	for _, edge := range [][2]TaskID{{"a", "b"}, {"a", "c"}, {"b", "d"}, {"c", "e"}, {"d", "f"}, {"e", "f"}, {"f", "g"}} {
		s.Bundle.Edges = append(s.Bundle.Edges, TaskEdge{From: edge[0], To: edge[1], Kind: RequiresSuccess})
	}
	return s
}

func scopeUntil(s DecisionSnapshot, ids ...TaskID) ExecutionScopeSelection {
	selection := ExecutionScopeSelection{Mode: ScopeThroughTasks}
	for _, id := range ids {
		selection.Endpoints = append(selection.Endpoints, ScopeTaskRef{Goal: s.Bundle.ID, Task: id})
	}
	return selection
}

func requiredScopeIDs(d ExecutionScopeDecision) []TaskID {
	var ids []TaskID
	for _, task := range d.Required {
		ids = append(ids, task.Ref.Task)
	}
	return ids
}

func TestExecutionScopeUntilCompletionAndRunning(t *testing.T) {
	for _, tc := range []struct {
		name    string
		done    []NodeID
		running bool
		want    []TaskID
		mode    ScopeEndpointMode
	}{
		{"unfinished", nil, false, []TaskID{"a", "b", "d"}, ScopeUntil},
		{"a_complete", []NodeID{"a"}, false, []TaskID{"b", "d"}, ScopeUntil},
		{"b_complete", []NodeID{"a", "b"}, false, []TaskID{"d"}, ScopeOnly},
		{"b_running", []NodeID{"a"}, true, []TaskID{"b", "d"}, ScopeUntil},
		{"d_complete", []NodeID{"a", "b", "d"}, false, nil, ScopeAlreadyComplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := scopeFixture()
			for _, id := range tc.done {
				s.Nodes[id] = succeeded()
			}
			if tc.running {
				s.Nodes["b"] = NodeSnapshot{State: NodeRunning, ActiveRun: "existing-b"}
			}
			d, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s}, scopeUntil(s, "d"))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(requiredScopeIDs(d), tc.want) || d.Endpoints[0].Mode != tc.mode {
				t.Fatalf("decision: %+v", d)
			}
			if len(d.Reused) != len(tc.done) {
				t.Fatalf("completion evidence: %+v", d.Reused)
			}
			if tc.running && d.Required[0].ActiveRuns[0].Run != "existing-b" {
				t.Fatal(d.Required)
			}
		})
	}
}

func TestExecutionScopeSharedAncestorsAndNoSuccessors(t *testing.T) {
	s := scopeFixture()
	d, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s}, scopeUntil(s, "e", "d", "d"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(requiredScopeIDs(d), []TaskID{"a", "b", "c", "d", "e"}) {
		t.Fatal(d)
	}
	if len(d.Targets) != 2 || !d.Required[0].Automatic || d.Required[3].Automatic {
		t.Fatal(d)
	}
	f, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s}, scopeUntil(s, "f"))
	if err != nil || !reflect.DeepEqual(requiredScopeIDs(f), []TaskID{"a", "b", "c", "d", "e", "f"}) {
		t.Fatal(f, err)
	}
}

func TestExecutionScopeKeepsFailedAndParked(t *testing.T) {
	for _, state := range []NodeState{NodeFailed, NodeParked} {
		s := scopeFixture()
		s.Nodes["b"] = NodeSnapshot{State: state, HasHistory: true}
		d, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s}, scopeUntil(s, "d"))
		if err != nil || !reflect.DeepEqual(requiredScopeIDs(d), []TaskID{"a", "b", "d"}) {
			t.Fatal(d, err)
		}
		if d.Required[1].State != TaskState(state) {
			t.Fatal(d.Required)
		}
	}
}

// Issue #204: explicit endpoint selection permits both siblings and ancestors.
func TestExecutionScopeCheckboxEndpoints(t *testing.T) {
	s := scopeFixture()
	s.Bundle.Edges = []TaskEdge{
		{From: "a", To: "d", Kind: RequiresSuccess},
		{From: "b", To: "d", Kind: RequiresSuccess},
		{From: "c", To: "d", Kind: RequiresSuccess},
		{From: "d", To: "e", Kind: RequiresSuccess},
	}
	s.Nodes["b"] = NodeSnapshot{State: NodeRunning, ActiveRun: "existing-b"}
	for _, tc := range []struct {
		endpoints []TaskID
		want      []TaskID
	}{
		{[]TaskID{"a", "b", "c"}, []TaskID{"a", "b", "c"}},
		{[]TaskID{"d"}, []TaskID{"a", "b", "c", "d"}},
		{[]TaskID{"a", "d"}, []TaskID{"a", "b", "c", "d"}},
	} {
		d, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s}, scopeUntil(s, tc.endpoints...))
		if err != nil || !reflect.DeepEqual(requiredScopeIDs(d), tc.want) {
			t.Fatalf("endpoints %v: %+v, %v", tc.endpoints, d, err)
		}
		if len(d.Required[1].ActiveRuns) != 1 || d.Required[1].ActiveRuns[0].Run != "existing-b" {
			t.Fatalf("running predecessor evidence lost: %+v", d.Required[1])
		}
	}
}
