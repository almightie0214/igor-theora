package flow

import (
	"bytes"
	"context"
	"testing"
)

func TestConfirmedConflictRepairCompletesWithoutRewritingSource(t *testing.T) {
	r, c := repairFixture(t, ConflictReprepare)
	ctx := context.Background()
	var sourceRun, stateBefore string
	var resultBefore []byte
	ns, err := r.QueryIntegrationConflicts(ctx, c.Project, false)
	if err != nil {
		t.Fatal(err)
	}
	sourceRun = ns[0].RunID
	if err = r.store.db.QueryRow(`SELECT state,result FROM flow_runs WHERE project=? AND id=?`, c.Project, sourceRun).Scan(&stateBefore, &resultBefore); err != nil {
		t.Fatal(err)
	}
	release := conflictReleaseCommand(t, r)
	release.ExpectedRevision = c.ExpectedRevision
	if _, err = r.SettleIntegrationReservation(ctx, release); err != nil {
		t.Fatal(err)
	}
	if _, err = r.ApplyConflictRepair(ctx, c); err != nil {
		t.Fatal(err)
	}
	confirmation := finishRepairedBranchForConfirmation(t, r, c)
	if _, err = r.ConfirmIntegration(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	current, err := r.QueryRuntime(ctx, c.Project, c.Goal)
	if err != nil {
		t.Fatal(err)
	}
	if current.Tasks[c.Task] != TaskSucceeded {
		t.Fatalf("confirmed repair kept Task %s; source=%s", current.Tasks[c.Task], current.Snapshot.Nodes[ns[0].Node].State)
	}
	var stateAfter string
	var resultAfter []byte
	if err = r.store.db.QueryRow(`SELECT state,result FROM flow_runs WHERE project=? AND id=?`, c.Project, sourceRun).Scan(&stateAfter, &resultAfter); err != nil {
		t.Fatal(err)
	}
	if stateAfter != stateBefore || !bytes.Equal(resultBefore, resultAfter) {
		t.Fatal("rewrote historical source execution")
	}
}

func finishRepairedBranchForConfirmation(t *testing.T, r Root, c ConflictRepairCommand) ConfirmIntegrationCommand {
	t.Helper()
	ctx := context.Background()
	var candidate IntegrationCandidateEvidence
	for _, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview} {
		claimed, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "complete-" + string(stage)})
		if err != nil || claimed.Request == nil {
			t.Fatal(claimed, err)
		}
		result := freshReentryStageResult(*claimed.Request, stage, reviewFixtureBinding())
		receipt, err := r.SettleDevelopment(ctx, result, developmentApplication(t, r, result))
		if err != nil {
			t.Fatal(err)
		}
		if receipt.Readiness != nil {
			candidate = receipt.Readiness.Command.Candidate
		}
	}
	claimed, err := r.Claim(ctx, ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "complete-publish"})
	if err != nil || claimed.Request == nil {
		t.Fatal(claimed, err)
	}
	return admitConfirmationFixture(t, r, AdmitIntegrationCommand{CommandID: "complete-intent", Request: *claimed.Request, Candidate: candidate})
}

func TestConfirmedConflictSourceRejectsUnsafeOrUnrelatedHistory(t *testing.T) {
	r, c := repairFixture(t, ConflictReprepare)
	receipt, err := r.ApplyConflictRepair(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	ns, err := r.QueryIntegrationConflicts(context.Background(), c.Project, false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.QueryBundle(context.Background(), c.Project, c.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	g := lineageTask(b, c.Task).Graph
	publish, _ := developmentBinding(g, receipt.Nodes[len(receipt.Nodes)-1])
	item := confirmedConflictSource{source: ns[0], repair: receipt}
	original := DevelopmentExpansionNode{ID: ns[0].Node, Stage: DevelopmentPrepare, Round: 1, BranchID: publish.BranchID, State: NodeParked, RunID: ns[0].RunID, EffectState: "settled"}
	if !confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Nodes: []DevelopmentExpansionNode{original}}, publish, item) {
		t.Fatal("valid source proof rejected")
	}
	for name, change := range map[string]func(*DevelopmentExpansionNode){
		"unknown effect": func(n *DevelopmentExpansionNode) { n.EffectState = "unknown" },
		"running":        func(n *DevelopmentExpansionNode) { n.State = NodeRunning },
		"other run":      func(n *DevelopmentExpansionNode) { n.RunID = "new-attempt" },
		"other branch":   func(n *DevelopmentExpansionNode) { n.BranchID = "independent" },
	} {
		t.Run(name, func(t *testing.T) {
			n := original
			change(&n)
			if confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Nodes: []DevelopmentExpansionNode{n}}, publish, item) {
				t.Fatal("unsafe history retired")
			}
		})
	}
}
