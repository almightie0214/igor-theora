package flow

import (
	"errors"
	"testing"
)

func twoTaskBundle() GoalBundle {
	b := validBundle()
	second := validBundle().Tasks[0]
	second.ID = "task-2"
	second.Key = "second"
	second.Workflow.WorkflowRun = "graph-2"
	second.Workflow.Units[0].ID = "n-c"
	second.Workflow.Units[1].ID = "n-d"
	second.Workflow.Requirements[0].From = "n-c"
	second.Workflow.Requirements[0].To = "n-d"
	second.Workflow.Required = []WorkID{"n-d"}
	b.Tasks = append(b.Tasks, second)
	b.Edges = []TaskEdge{{From: "task-id", To: "task-2", Kind: RequiresSuccess}}
	return b
}

func TestTaskTopology(t *testing.T) {
	tests := []struct {
		name   string
		change func(*GoalBundle)
		code   ValidationCode
	}{
		{"valid dependency", func(*GoalBundle) {}, ""},
		{"cycle", func(b *GoalBundle) {
			b.Edges = append(b.Edges, TaskEdge{From: "task-2", To: "task-id", Kind: RequiresSuccess})
		}, CycleDetected},
		{"duplicate", func(b *GoalBundle) { b.Edges = append(b.Edges, b.Edges[0]) }, DuplicateDefinition},
		{"dangling", func(b *GoalBundle) { b.Edges[0].To = "foreign" }, DanglingReference},
		{"self", func(b *GoalBundle) { b.Edges[0].To = "task-id" }, InvalidEdge},
		{"unsupported kind", func(b *GoalBundle) { b.Edges[0].Kind = RequiresTerminal }, InvalidEdge},
		{"cross task node edge", func(b *GoalBundle) { b.Tasks[0].Workflow.Requirements[0].To = "n-d" }, DanglingReference},
		{"cross task node identity", func(b *GoalBundle) { b.Tasks[1].Workflow.Units[0].ID = "n-a" }, DuplicateDefinition},
		{"duplicate task key", func(b *GoalBundle) { b.Tasks[1].Key = b.Tasks[0].Key }, DuplicateDefinition},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := twoTaskBundle()
			tt.change(&b)
			err := ValidateBundle("project", b)
			if tt.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var ve *ValidationError
			if !errors.As(err, &ve) || ve.Code != tt.code {
				t.Fatalf("got %v, want %s", err, tt.code)
			}
		})
	}
}

func TestOutcomeBranchesAndEdgeKinds(t *testing.T) {
	for _, kind := range []EdgeKind{RequiresSuccess, RequiresTerminal, OrdersAfter, OnOutcome} {
		t.Run(string(kind), func(t *testing.T) {
			b := validBundle()
			g := &b.Tasks[0].Workflow
			g.Units[1].Inputs = nil
			edge := WorkDependency{From: "n-a", To: "n-b", Kind: kind}
			if kind == OnOutcome {
				edge.Outcome = "left"
			}
			g.Requirements = []WorkDependency{edge}
			if err := ValidateBundle("project", b); err != nil {
				t.Fatal(err)
			}
		})
	}
	b := validBundle()
	g := &b.Tasks[0].Workflow
	g.Units[1].Inputs = nil
	right := g.Units[1]
	right.ID = "n-right"
	right.Key = "right"
	g.Units = append(g.Units, right)
	g.Requirements = []WorkDependency{{From: "n-a", To: "n-b", Kind: OnOutcome, Outcome: "left"}, {From: "n-a", To: "n-right", Kind: OnOutcome, Outcome: "right"}}
	g.Required = []WorkID{"n-b", "n-right"}
	if err := ValidateBundle("project", b); err != nil {
		t.Fatal(err)
	}
}

func TestRejectMultipleInputProducers(t *testing.T) {
	b := validBundle()
	g := &b.Tasks[0].Workflow
	producer := g.Units[0]
	producer.ID = "producer-2"
	producer.Key = "second"
	g.Units = append(g.Units, producer)
	g.Requirements = append(g.Requirements, WorkDependency{From: producer.ID, To: "n-b", Kind: Consumes, Output: "out", Input: "in"})
	var ve *ValidationError
	if err := ValidateBundle("project", b); !errors.As(err, &ve) || ve.Code != InvalidPort {
		t.Fatalf("got %v", err)
	}
}

func TestPublishedWorkflowsHaveIndependentOwnerIdentity(t *testing.T) {
	b := twoTaskBundle()
	b.Tasks[1].Workflow.WorkflowRun = b.Tasks[0].Workflow.WorkflowRun
	r, err := Open(t.Context(), fileDatabase(t, storePath(t)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Publish(t.Context(), PublishCommand{Project: b.Project, CommandID: "publish-distinct-workflows", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	first, err := r.QueryCurrentWorkflow(t.Context(), b.Project, b.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := r.QueryCurrentWorkflow(t.Context(), b.Project, b.Tasks[1].ID)
	if err != nil || first.ID == "" || second.ID == "" || first.ID == second.ID {
		t.Fatal("Tasks shared runtime identity", first, second, err)
	}
	for i, w := range []WorkflowRun{first, second} {
		var count int
		if err = r.store.db.QueryRow("SELECT count(*) FROM flow_work_units WHERE project=? AND workflow_id=?", b.Project, w.ID).Scan(&count); err != nil || count != len(b.Tasks[i].Workflow.Units) {
			t.Fatal("registered work missing", w, count, err)
		}
	}
}
