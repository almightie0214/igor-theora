package flow

import (
	"encoding/json"
	"reflect"
	"testing"
)

func otherScopeGoal() DecisionSnapshot {
	s := scopeFixture()
	s.Bundle.ID, s.Bundle.Key, s.Bundle.Graph.ID = "other-goal", "other-goal", "other-graph"
	s.Bundle.Tasks = s.Bundle.Tasks[:1]
	task := &s.Bundle.Tasks[0]
	task.ID, task.Key, task.Workflow.WorkflowRun = "other-task", "other-task", "other-task-graph"
	task.Workflow.Units[0].ID, task.Workflow.Units[0].Key = "other-node", "other-node"
	task.Workflow.Required = []WorkID{"other-node"}
	s.Bundle.Edges = nil
	s.Units = map[WorkID]WorkSnapshot{"other-node": {State: WorkPending}}
	return s
}

func TestExecutionScopeProjectAndMultipleGoals(t *testing.T) {
	s, other := scopeFixture(), otherScopeGoal()
	s.Units["a"] = succeeded()
	project, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s, other}, ExecutionScopeSelection{Mode: ScopeProject})
	if err != nil {
		t.Fatal(err)
	}
	goals, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{other, s}, ExecutionScopeSelection{
		Mode: ScopeGoals, Goals: []GoalID{other.Bundle.ID, s.Bundle.ID, other.Bundle.ID},
	})
	if err != nil || !reflect.DeepEqual(project, goals) {
		t.Fatal(project, goals, err)
	}
	if len(project.Required) != 7 || len(project.Reused) != 1 {
		t.Fatal(project)
	}
	one, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s, other}, ExecutionScopeSelection{Mode: ScopeGoals, Goals: []GoalID{other.Bundle.ID}})
	if err != nil || !reflect.DeepEqual(requiredScopeIDs(one), []TaskID{"other-task"}) {
		t.Fatal(one, err)
	}
	selection := scopeUntil(s, "d")
	selection.Endpoints = append(selection.Endpoints, ScopeTaskRef{Goal: other.Bundle.ID, Task: "other-task"})
	multi, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s, other}, selection)
	if err != nil || len(multi.Required) != 3 || len(multi.Reused) != 1 {
		t.Fatal(multi, err)
	}
}

func TestExecutionScopeRejectsInvalidInventory(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*DecisionSnapshot, *DecisionSnapshot)
	}{
		{"cross_goal", func(s, o *DecisionSnapshot) { s.Bundle.Edges[0].From = o.Bundle.Tasks[0].ID }},
		{"cross_project", func(s, o *DecisionSnapshot) { o.Bundle.Project = "foreign" }},
		{"dangling", func(s, o *DecisionSnapshot) { s.Bundle.Edges[0].From = "missing" }},
		{"cycle", func(s, o *DecisionSnapshot) {
			s.Bundle.Edges = append(s.Bundle.Edges, TaskEdge{From: "d", To: "a", Kind: RequiresSuccess})
		}},
		{"unsupported_edge", func(s, o *DecisionSnapshot) { s.Bundle.Edges[0].Kind = OrdersAfter }},
		{"duplicate_goal", func(s, o *DecisionSnapshot) { o.Bundle.ID = s.Bundle.ID }},
		{"duplicate_task", func(s, o *DecisionSnapshot) { o.Bundle.Tasks[0].ID = "a" }},
		{"missing_projection", func(s, o *DecisionSnapshot) { delete(s.Units, "a") }},
		{"historical_projection", func(s, o *DecisionSnapshot) { s.Units["old-node"] = succeeded() }},
		{"unaccepted_success", func(s, o *DecisionSnapshot) { s.Units["a"] = WorkSnapshot{State: WorkSucceeded, Outcome: "ok"} }},
		{"running_without_identity", func(s, o *DecisionSnapshot) { s.Units["a"] = WorkSnapshot{State: WorkRunning} }},
		{"success_with_active_run", func(s, o *DecisionSnapshot) { n := succeeded(); n.ActiveRun = "unsettled"; s.Units["a"] = n }},
		{"stale_dependency", func(s, o *DecisionSnapshot) { s.Units["b"] = succeeded() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, other := scopeFixture(), otherScopeGoal()
			tc.change(&s, &other)
			d, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s, other}, scopeUntil(s, "d"))
			if err == nil || !reflect.DeepEqual(d, ExecutionScopeDecision{}) {
				t.Fatal(d, err)
			}
		})
	}
}

func TestExecutionScopeSelectionValidation(t *testing.T) {
	s := scopeFixture()
	for _, selection := range []ExecutionScopeSelection{
		{}, {Mode: "only"}, {Mode: ScopeGoals}, {Mode: ScopeThroughTasks},
		{Mode: ScopeProject, Goals: []GoalID{s.Bundle.ID}},
		{Mode: ScopeProject, Endpoints: scopeUntil(s, "d").Endpoints},
		{Mode: ScopeGoals, Goals: []GoalID{"missing"}},
		{Mode: ScopeGoals, Goals: []GoalID{s.Bundle.ID}, Endpoints: scopeUntil(s, "d").Endpoints},
		{Mode: ScopeThroughTasks, Goals: []GoalID{s.Bundle.ID}, Endpoints: scopeUntil(s, "d").Endpoints},
		{Mode: ScopeThroughTasks, Endpoints: []ScopeTaskRef{{Goal: "foreign", Task: "d"}}},
		scopeUntil(s, "missing"),
	} {
		if _, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s}, selection); err == nil {
			t.Fatal(selection)
		}
	}
	if _, err := DecideExecutionScope("", nil, ExecutionScopeSelection{Mode: ScopeProject}); err == nil {
		t.Fatal("empty project accepted")
	}
	d, err := DecideExecutionScope(s.Bundle.Project, nil, ExecutionScopeSelection{Mode: ScopeProject})
	if err != nil || len(d.Required) != 0 {
		t.Fatal(d, err)
	}
}

func TestExecutionScopeReusesOwnedArtifactEvidence(t *testing.T) {
	s := scopeFixture()
	s.Bundle.Tasks[0].Workflow.Units[0].Outputs = []Port{{Name: "out", Type: "text"}}
	n := succeeded()
	n.Outputs = map[string]ArtifactBinding{"out": {ID: "artifact", Project: s.Bundle.Project, ProducerRun: n.AcceptedRun, Type: "text"}}
	s.Units["a"] = n
	before, _ := json.Marshal(s)
	d, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s}, scopeUntil(s, "d"))
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(s)
	if string(before) != string(after) {
		t.Fatal("snapshot mutated")
	}
	if d.Reused[0].WorkflowRun != s.Bundle.Tasks[0].Workflow.WorkflowRun || d.Reused[0].Units["a"].Outputs["out"] != n.Outputs["out"] {
		t.Fatal(d.Reused)
	}
	delete(d.Reused[0].Units["a"].Outputs, "out")
	if len(s.Units["a"].Outputs) != 1 {
		t.Fatal("result aliases input")
	}
	for _, artifact := range []ArtifactBinding{
		{}, {ID: "artifact", Project: "foreign", ProducerRun: n.AcceptedRun, Type: "text"},
		{ID: "artifact", Project: s.Bundle.Project, ProducerRun: "old-run", Type: "text"},
		{ID: "artifact", Project: s.Bundle.Project, ProducerRun: n.AcceptedRun, Type: "old-type"},
	} {
		n.Outputs["out"] = artifact
		if _, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s}, scopeUntil(s, "d")); err == nil {
			t.Fatal(artifact)
		}
	}
}

func TestExecutionScopeWaitsForTemplateCompletion(t *testing.T) {
	s := decisionFixture("implement", "publish")
	setDecisionEdges(&s, []WorkDependency{{From: "implement", To: "publish", Kind: RequiresSuccess}}, "publish")
	s.Units["implement"] = succeeded()
	selection := scopeUntil(s, s.Bundle.Tasks[0].ID)
	d, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s}, selection)
	if err != nil || len(d.Required) != 1 || len(d.Reused) != 0 {
		t.Fatal(d, err)
	}
	s.Units["publish"] = succeeded()
	d, err = DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s}, selection)
	if err != nil || len(d.Required) != 0 || len(d.Reused) != 1 || len(d.Reused[0].Units) != 2 {
		t.Fatal(d, err)
	}
}

func TestExecutionScopeHistoryIsNotCurrentCompletion(t *testing.T) {
	s := scopeFixture()
	// Current projection was reset by the owner after revision/input changed.
	// A previous accepted Run still being in history must not complete this Task.
	s.Units["a"] = WorkSnapshot{State: WorkPending, HasHistory: true}
	s.Bundle.Tasks[0].Workflow.WorkflowRun += "-replacement"
	d, err := DecideExecutionScope(s.Bundle.Project, []DecisionSnapshot{s}, scopeUntil(s, "d"))
	if err != nil || len(d.Reused) != 0 || len(d.Required) != 3 {
		t.Fatal(d, err)
	}
}
