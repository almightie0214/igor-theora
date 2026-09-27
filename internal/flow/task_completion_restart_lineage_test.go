package flow

import (
	"errors"
	"reflect"
	"slices"
	"testing"
)

func TestTaskCompletionRestartRetryKeepsFreshAccountingProvenance(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t, func(b *GoalBundle) {
		g := &b.Tasks[0].Graph
		for i := range g.Development.Executors {
			if g.Development.Executors[i].Stage == DevelopmentImplement {
				g.Development.Executors[i].Policy.MaxRetries = 1
			}
		}
		for i := range g.Nodes {
			if g.Nodes[i].ID == "B" {
				g.Nodes[i].Policy.MaxRetries = 1
			}
		}
	})
	out, err := r.RestartTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	first, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "fresh-retry-first", ReplayClass: ReplaySideEffectFree})
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	fail := successResult(*first.Request)
	fail.CommandID, fail.ResultID = "fresh-retry-failure", "fresh-retry-failure"
	fail.Class, fail.Outcome, fail.Outputs = "retryable_failure", "", nil
	fail.ReplayClass = ReplaySideEffectFree
	if _, err = r.Settle(t.Context(), fail); err != nil {
		t.Fatal(err)
	}
	retry, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "fresh-retry-second", ReplayClass: ReplaySideEffectFree})
	if err != nil || retry.Request == nil {
		t.Fatal(retry, err)
	}
	q := retry.Request
	if !reflect.DeepEqual(q.FreshRecovery, &out.Recovery) || q.ContinuationRun != "" || !slices.Equal(q.ReplacedRuns, []string{first.Request.RunID}) {
		t.Fatal("retry mixed old continuation with fresh lineage", q)
	}
	if slices.Contains(q.ReplacedRuns, c.SourceRun) {
		t.Fatal("old missing manifest entered retry chain")
	}
}

func TestTaskCompletionRestartPreservesGenuinePrerequisite(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t, func(b *GoalBundle) {
		g := &b.Tasks[0].Graph
		g.Nodes = append(g.Nodes, Node{ID: "prerequisite", Key: "zz-prerequisite", ExecutorKey: "opaque", Policy: &RetryPolicy{Revision: 1, OnExhausted: ExhaustedPark}, Outcomes: []string{"ok"}})
		g.Edges = append(g.Edges, Edge{From: "prerequisite", To: NodeID(DevelopmentGate), Kind: RequiresSuccess})
	})
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "real-prerequisite"})
	if err != nil || claim.Request == nil || claim.Request.Node != "prerequisite" {
		t.Fatal(claim, err)
	}
	fail := successResult(*claim.Request)
	fail.CommandID, fail.ResultID = "real-prerequisite-failure", "real-prerequisite-failure"
	fail.Class, fail.Outcome, fail.Outputs = "fatal_failure", "", nil
	if _, err = r.Settle(t.Context(), fail); err != nil {
		t.Fatal(err)
	}
	out, err := r.RestartTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	b := mustQueryBundle(t, r, c.Project, c.Goal)
	if !slices.Contains(lineageTask(b, c.Task).Graph.Edges, Edge{From: "prerequisite", To: out.Implement, Kind: RequiresSuccess}) {
		t.Fatal("real prerequisite disappeared")
	}
	next, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "must-not-bypass-prerequisite"})
	if err != nil || next.Request != nil {
		t.Fatal("failed prerequisite bypassed", next, err)
	}
}

func TestTaskCompletionRestartKeepsIndependentActiveSibling(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t, func(b *GoalBundle) {
		b.Tasks[0].Graph.Nodes = append(b.Tasks[0].Graph.Nodes, Node{ID: "sibling", Key: "zz-sibling", ExecutorKey: "opaque", Policy: &RetryPolicy{Revision: 1, OnExhausted: ExhaustedPark}, Outcomes: []string{"ok"}})
		b.Tasks[0].Graph.Edges = append(b.Tasks[0].Graph.Edges, Edge{From: "sibling", To: NodeID(DevelopmentGate), Kind: RequiresSuccess})
	})
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "active-sibling"})
	if err != nil || claim.Request == nil || claim.Request.Node != "sibling" {
		t.Fatal(claim, err)
	}
	out, err := r.RestartTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	var state NodeState
	if err = r.store.db.QueryRow(`SELECT state FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id='sibling'`, c.Project, out.Revision.ID, out.Revision.Revision).Scan(&state); err != nil || state != NodeRunning {
		t.Fatal("independent sibling changed", state, err)
	}
	result := successResult(*claim.Request)
	result.CommandID, result.ResultID = "sibling-completed", "sibling-completed"
	result.Outcome, result.Outputs = "ok", nil
	if _, err = r.Settle(t.Context(), result); err != nil {
		t.Fatal("sibling lost original claim", err)
	}
}

func TestTaskCompletionRestartPreservesUnresolvedOperation(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	if _, err := r.store.db.Exec(`INSERT INTO flow_execution_operations(project,run_id,operation_id,effect_key,claim,state) VALUES(?,?, 'effect','protected-target','{}','unknown')`, c.Project, c.SourceRun); err != nil {
		t.Fatal(err)
	}
	before := developmentCounts(t, r)
	if _, err := r.RestartTaskCompletion(t.Context(), c); !errors.Is(err, ErrIntegrationReconciliationRequired) {
		t.Fatal("unknown effect allowed fresh work", err)
	}
	if !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("blocked effect changed graph")
	}
	var state string
	if err := r.store.db.QueryRow(`SELECT state FROM flow_execution_operations WHERE project=? AND run_id=?`, c.Project, c.SourceRun).Scan(&state); err != nil || state != "unknown" {
		t.Fatal("effect cleared", state, err)
	}
}
