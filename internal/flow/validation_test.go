package flow

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func validBundle() GoalBundle {
	policy := RetryPolicy{Revision: 1, MaxRetries: 0, RetryDelay: 0, OnExhausted: ExhaustedPark}
	a := Node{ID: "n-a", Key: "a", ExecutorKey: "opaque", Outcomes: []string{"left", "right"}, Policy: &policy,
		Outputs: []Port{{Name: "out", Type: "text", Version: 1}}}
	b := Node{ID: "n-b", Key: "b", ExecutorKey: "other", Outcomes: []string{"done"}, Policy: &policy,
		Inputs: []Port{{Name: "in", Type: "text", Version: 1}}}
	return GoalBundle{Project: "project", ID: "goal-id", Key: "goal", Objective: "objective",
		Graph: GraphRevision{ID: "task-graph", Revision: 1, SchemaVersion: 1},
		Tasks: []Task{{ID: "task-id", Key: "task", Objective: "work", Graph: ExecutionGraph{
			Revision: GraphRevision{ID: "exec-graph", Revision: 1, SchemaVersion: 1}, Nodes: []Node{a, b},
			Edges: []Edge{{From: "n-a", To: "n-b", Kind: Consumes, Output: "out", Input: "in"}}, CompletionNodes: []NodeID{"n-b"}}}}}
}

func TestValidateBundle(t *testing.T) {
	tests := []struct {
		name   string
		change func(*GoalBundle)
		code   ValidationCode
	}{
		{"valid", func(*GoalBundle) {}, ""},
		{"project", func(b *GoalBundle) { b.Project = "other" }, InvalidScope},
		{"empty namespace", func(b *GoalBundle) { b.Project = " " }, InvalidScope},
		{"empty tasks", func(b *GoalBundle) { b.Tasks = nil }, InvalidDefinition},
		{"empty nodes", func(b *GoalBundle) { b.Tasks[0].Graph.Nodes = nil }, InvalidDefinition},
		{"duplicate task", func(b *GoalBundle) { b.Tasks = append(b.Tasks, b.Tasks[0]) }, DuplicateDefinition},
		{"duplicate node", func(b *GoalBundle) { g := &b.Tasks[0].Graph; g.Nodes = append(g.Nodes, g.Nodes[0]) }, DuplicateDefinition},
		{"duplicate node key", func(b *GoalBundle) { b.Tasks[0].Graph.Nodes[1].Key = "a" }, DuplicateDefinition},
		{"dangling", func(b *GoalBundle) { b.Tasks[0].Graph.Edges[0].From = "missing" }, DanglingReference},
		{"self", func(b *GoalBundle) { b.Tasks[0].Graph.Edges = []Edge{{From: "n-a", To: "n-a", Kind: RequiresSuccess}} }, InvalidEdge},
		{"cycle", func(b *GoalBundle) {
			g := &b.Tasks[0].Graph
			g.Edges = append(g.Edges, Edge{From: "n-b", To: "n-a", Kind: OrdersAfter})
		}, CycleDetected},
		{"duplicate edge", func(b *GoalBundle) { g := &b.Tasks[0].Graph; g.Edges = append(g.Edges, g.Edges[0]) }, DuplicateDefinition},
		{"unknown edge", func(b *GoalBundle) { b.Tasks[0].Graph.Edges[0].Kind = "or_join" }, InvalidEdge},
		{"version", func(b *GoalBundle) { b.Graph.SchemaVersion = 2 }, UnsupportedVersion},
		{"outcome", func(b *GoalBundle) {
			g := &b.Tasks[0].Graph
			g.Edges = append(g.Edges, Edge{From: "n-a", To: "n-b", Kind: OnOutcome, Outcome: "unknown"})
		}, InvalidOutcome},
		{"contradictory gate", func(b *GoalBundle) {
			g := &b.Tasks[0].Graph
			g.Edges = append(g.Edges, Edge{From: "n-a", To: "n-b", Kind: OnOutcome, Outcome: "left"}, Edge{From: "n-a", To: "n-b", Kind: OnOutcome, Outcome: "right"})
		}, InvalidOutcome},
		{"empty outcomes", func(b *GoalBundle) { b.Tasks[0].Graph.Nodes[0].Outcomes = nil }, InvalidOutcome},
		{"duplicate outcome", func(b *GoalBundle) { b.Tasks[0].Graph.Nodes[0].Outcomes = []string{"x", "x"} }, InvalidOutcome},
		{"port type", func(b *GoalBundle) { b.Tasks[0].Graph.Nodes[1].Inputs[0].Type = "binary" }, InvalidPort},
		{"port version", func(b *GoalBundle) { b.Tasks[0].Graph.Nodes[1].Inputs[0].Version = 2 }, InvalidPort},
		{"missing output", func(b *GoalBundle) { b.Tasks[0].Graph.Edges[0].Output = "missing" }, InvalidPort},
		{"unbound input", func(b *GoalBundle) { b.Tasks[0].Graph.Edges = nil }, InvalidPort},
		{"duplicate port", func(b *GoalBundle) { n := &b.Tasks[0].Graph.Nodes[0]; n.Outputs = append(n.Outputs, n.Outputs[0]) }, InvalidPort},
		{"empty completion", func(b *GoalBundle) { b.Tasks[0].Graph.CompletionNodes = nil }, InvalidCompletion},
		{"nonleaf completion", func(b *GoalBundle) { b.Tasks[0].Graph.CompletionNodes = []NodeID{"n-a", "n-b"} }, InvalidCompletion},
		{"missing leaf", func(b *GoalBundle) { g := &b.Tasks[0].Graph; g.Edges = nil; g.Nodes[1].Inputs = nil }, InvalidCompletion},
		{"unknown completion", func(b *GoalBundle) { b.Tasks[0].Graph.CompletionNodes = []NodeID{"missing"} }, InvalidCompletion},
		{"duplicate completion", func(b *GoalBundle) { b.Tasks[0].Graph.CompletionNodes = []NodeID{"n-b", "n-b"} }, InvalidCompletion},
		{"missing policy", func(b *GoalBundle) { b.Tasks[0].Graph.Nodes[0].Policy = nil }, InvalidPolicy},
		{"negative retries", func(b *GoalBundle) { b.Tasks[0].Graph.Nodes[0].Policy.MaxRetries = -1 }, InvalidPolicy},
		{"negative delay", func(b *GoalBundle) { b.Tasks[0].Graph.Nodes[0].Policy.RetryDelay = -time.Second }, InvalidPolicy},
		{"missing exhaustion", func(b *GoalBundle) { b.Tasks[0].Graph.Nodes[0].Policy.OnExhausted = "" }, InvalidPolicy},
		{"missing policy revision", func(b *GoalBundle) { b.Tasks[0].Graph.Nodes[0].Policy.Revision = 0 }, InvalidPolicy},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := validBundle()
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
			if ve.Path == "" {
				t.Fatal("missing diagnostic path")
			}
		})
	}
}

func TestValidationDoesNotMutate(t *testing.T) {
	b := validBundle()
	before := validBundle()
	for i := 0; i < 3; i++ {
		if err := ValidateBundle("project", b); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(b, before) {
		t.Fatal("validation mutated definition")
	}
}
