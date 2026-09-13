package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestConflictRepairFactsReadOnly(t *testing.T) {
	r, c := repairFixture(t, ConflictReprepare)
	ctx := context.Background()
	var before, after int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_events`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	first, err := r.QueryConflictRepairFacts(ctx, c.Project, c.Notification)
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.QueryConflictRepairFacts(ctx, c.Project, c.Notification)
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatal("unstable owner query", err)
	}
	assertCurrentRepairFacts(t, first, c)
	if err = r.store.db.QueryRow(`SELECT count(*) FROM flow_events`).Scan(&after); err != nil || before != after {
		t.Fatal("query wrote owner state", err)
	}
	if _, err = r.QueryConflictRepairFacts(ctx, "foreign", c.Notification); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign project escaped", err)
	}
}

func assertCurrentRepairFacts(t *testing.T, f ConflictRepairFacts, c ConflictRepairCommand) {
	t.Helper()
	if !f.WithinScope || !f.EffectsSettled || f.RemainingRepairs == 0 || f.Revision != c.ExpectedRevision || f.Implementation.Binding.ProducerRun == "" || f.IntentDigest != f.SourceIntentDigest || f.IntentDigest == [32]byte{} {
		t.Fatal("missing current facts", f)
	}
}

func TestConflictRepairReceiptRecoveryAfterScopeChange(t *testing.T) {
	r, c := repairFixture(t, ConflictReprepare)
	ctx := context.Background()
	if _, found, err := r.ConflictRepairReceiptFor(ctx, c); err != nil || found {
		t.Fatal("invented receipt", err)
	}
	receipt, err := r.ApplyConflictRepair(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	excludeRepairTask(t, r, c.Project)
	retained, found, err := r.ConflictRepairReceiptFor(ctx, c)
	if err != nil || !found || !reflect.DeepEqual(retained, receipt) {
		t.Fatal("lost receipt after scope change", err)
	}
	replayed, err := r.ApplyConflictRepair(ctx, c)
	if err != nil || !reflect.DeepEqual(replayed, receipt) {
		t.Fatal("scope change blocked exact replay", err)
	}
}

func TestConflictRepairScopeChangeAfterAssessmentRejectsFreshDelta(t *testing.T) {
	r, c := repairFixture(t, ConflictReprepare)
	facts, err := r.QueryConflictRepairFacts(context.Background(), c.Project, c.Notification)
	if err != nil || !facts.WithinScope {
		t.Fatal(facts, err)
	}
	excludeRepairTask(t, r, c.Project)
	if _, err = r.ApplyConflictRepair(context.Background(), c); !errors.Is(err, ErrConflictRepair) {
		t.Fatal("stale scope changed graph", err)
	}
	if _, found, err := r.ConflictRepairReceiptFor(context.Background(), c); err != nil || found {
		t.Fatal("rejected delta retained receipt", err)
	}
	current, err := r.QueryConflictRepairFacts(context.Background(), c.Project, c.Notification)
	if err != nil || current.WithinScope || current.Revision != facts.Revision {
		t.Fatal("scope or graph observation", current, err)
	}
}

func excludeRepairTask(t *testing.T, r Root, project ProjectKey) {
	t.Helper()
	ctx := context.Background()
	other := GoalBundle{Project: project, ID: "other-goal", Key: "other-goal", Objective: "independent work", Graph: GraphRevision{ID: "other-tasks", Revision: 1, SchemaVersion: 1}, Tasks: []Task{{ID: "other-task", Key: "other-task", Objective: "independent task", Graph: ExecutionGraph{Revision: GraphRevision{ID: "other-execution", Revision: 1, SchemaVersion: 1}, Nodes: []Node{{ID: "other-node", Key: "other-node", ExecutorKey: "fixture", Policy: &RetryPolicy{Revision: 1, OnExhausted: ExhaustedPark}, Outcomes: []string{"done"}}}, CompletionNodes: []NodeID{"other-node"}}}}}
	if _, err := r.Publish(ctx, PublishCommand{Project: project, CommandID: "publish-other", Bundle: other}); err != nil {
		t.Fatal(err)
	}
	p, err := r.PreviewExecutionScope(ctx, ScopePreviewRequest{Project: project, Selection: ExecutionScopeSelection{Mode: ScopeGoals, Goals: []GoalID{other.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.ApproveExecutionScope(ctx, ApproveExecutionScopeCommand{Project: project, CommandID: "select-other", ExpectedScopeRevision: p.ScopeRevision, ExpectedGraphs: p.Graphs, Selection: p.Selection, PreviewDigest: p.CandidateDigest})
	if err != nil {
		t.Fatal(err)
	}
}
