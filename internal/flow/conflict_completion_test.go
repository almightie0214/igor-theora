package flow

import (
	"bytes"
	"context"
	"database/sql"
	"testing"
)

func TestConfirmedCommonConflictRepairCompletesWithoutRewritingSource(t *testing.T) {
	r, command, source, _ := acceptedCommonConflictInvestigation(t, ConflictReprepare, []ConflictRepairAction{ConflictReprepare})
	ctx := context.Background()
	if decision, err := r.ApplyInvestigation(ctx, command); err != nil || !decision.Resumed {
		t.Fatal(decision, err)
	}
	var stateBefore string
	var resultBefore []byte
	if err := r.store.db.QueryRow(`SELECT state,result FROM flow_runs WHERE project=? AND id=?`, source.Project, source.Run).Scan(&stateBefore, &resultBefore); err != nil {
		t.Fatal(err)
	}
	confirmation := finishCommonConflictBranchForConfirmation(t, r, source.Project, source.Goal)
	if _, err := r.ConfirmIntegration(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	current, err := r.QueryRuntime(ctx, source.Project, source.Goal)
	if err != nil {
		t.Fatal(err)
	}
	if current.Tasks[source.Task] != TaskSucceeded || current.Snapshot.Nodes[source.Conflict.Node].State != NodeSkipped {
		t.Fatalf("confirmed common repair kept Task/source active: task=%s source=%s", current.Tasks[source.Task], current.Snapshot.Nodes[source.Conflict.Node].State)
	}
	var stateAfter string
	var resultAfter []byte
	if err = r.store.db.QueryRow(`SELECT state,result FROM flow_runs WHERE project=? AND id=?`, source.Project, source.Run).Scan(&stateAfter, &resultAfter); err != nil {
		t.Fatal(err)
	}
	if stateAfter != stateBefore || !bytes.Equal(resultBefore, resultAfter) {
		t.Fatal("rewrote historical source execution")
	}
}

func finishCommonConflictBranchForConfirmation(t *testing.T, r Root, project ProjectKey, goal GoalID) ConfirmIntegrationCommand {
	t.Helper()
	ctx := context.Background()
	var candidate IntegrationCandidateEvidence
	for _, stage := range []DevelopmentStage{DevelopmentPrepare, DevelopmentGate, DevelopmentReview} {
		claimed, err := r.Claim(ctx, ClaimCommand{Project: project, Goal: goal, CommandID: "complete-common-" + string(stage)})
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
	claimed, err := r.Claim(ctx, ClaimCommand{Project: project, Goal: goal, CommandID: "complete-common-publish"})
	if err != nil || claimed.Request == nil {
		t.Fatal(claimed, err)
	}
	return admitConfirmationFixture(t, r, AdmitIntegrationCommand{CommandID: "complete-common-intent", Request: *claimed.Request, Candidate: candidate})
}

func TestConfirmedCommonConflictSourceRequiresExactActionTargetAndEffects(t *testing.T) {
	r, command, source, _ := acceptedCommonConflictInvestigation(t, ConflictReprepare, []ConflictRepairAction{ConflictReprepare})
	if decision, err := r.ApplyInvestigation(context.Background(), command); err != nil || !decision.Resumed {
		t.Fatal(decision, err)
	}
	b := mustQueryBundle(t, r, source.Project, source.Goal)
	g := lineageTask(b, source.Task).Graph
	authority := commonConflictAuthorityForTest(t, r, g)
	publish, ok := commonConflictSuccessorPublishForTest(g, authority)
	if !ok {
		t.Fatal("common successor publication lineage missing")
	}
	original := DevelopmentExpansionNode{ID: source.Conflict.Node, Stage: DevelopmentPrepare, Round: 1, BranchID: publish.BranchID, State: NodeParked, RunID: source.Run, EffectState: "settled"}
	if !confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Nodes: []DevelopmentExpansionNode{original}}, publish, authority) {
		t.Fatal("valid common source proof rejected")
	}
	sibling := appendSameRoundIntegrationAttempt(&g, "stale", publish.Round)[DevelopmentPublish]
	if !confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Nodes: []DevelopmentExpansionNode{original}}, publish, authority) {
		t.Fatal("exact common source proof became ambiguous with same-round sibling")
	}
	if confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Nodes: []DevelopmentExpansionNode{original}}, sibling, authority) {
		t.Fatal("same-round sibling publication completed conflict source")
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
			if confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Nodes: []DevelopmentExpansionNode{n}}, publish, authority) {
				t.Fatal("unsafe history retired")
			}
		})
	}
	badAction := authority
	badAction.Action = ConflictOriginalImplementer
	if confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Nodes: []DevelopmentExpansionNode{original}}, publish, badAction) {
		t.Fatal("unproved conflict action retired source")
	}
	badTarget := authority
	conflict := *badTarget.Source.Conflict
	conflict.IntegrationGitTargetKey = "foreign-target"
	badTarget.Source.Conflict = &conflict
	if confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Nodes: []DevelopmentExpansionNode{original}}, publish, badTarget) {
		t.Fatal("foreign target retired source")
	}
}

func TestConfirmedCommonConflictFixActionsRequireTheirTriageLineage(t *testing.T) {
	for _, action := range []ConflictRepairAction{ConflictOriginalImplementer, ConflictIsolatedFixer} {
		t.Run(string(action), func(t *testing.T) {
			r, command, source, _ := acceptedCommonConflictInvestigation(t, action, []ConflictRepairAction{action})
			if decision, err := r.ApplyInvestigation(context.Background(), command); err != nil || !decision.Resumed {
				t.Fatal(decision, err)
			}
			assignment := claimCorrectionAssignment(t, r, source.Project, "conflict-triage", "conflict-assignment", "conflict-assignment")
			if _, err := r.SettleDevelopmentResult(t.Context(), assignment, ""); err != nil {
				t.Fatal("conflict triage assignment", err)
			}
			b := mustQueryBundle(t, r, source.Project, source.Goal)
			g := lineageTask(b, source.Task).Graph
			authority := commonConflictAuthorityForTest(t, r, g)
			publish, ok := commonConflictSuccessorPublishForTest(g, authority)
			if !ok {
				t.Fatal("accepted conflict Fix has no authenticated successor lineage", action)
			}
			original := DevelopmentExpansionNode{ID: source.Conflict.Node, Stage: DevelopmentPrepare, Round: 1, BranchID: publish.BranchID, State: NodeParked, RunID: source.Run, EffectState: "settled"}
			if !confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Nodes: []DevelopmentExpansionNode{original}}, publish, authority) {
				t.Fatal("accepted conflict Fix lineage rejected", action)
			}
			forged := authority
			if action == ConflictOriginalImplementer {
				forged.Action = ConflictIsolatedFixer
			} else {
				forged.Action = ConflictOriginalImplementer
			}
			if confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Nodes: []DevelopmentExpansionNode{original}}, publish, forged) {
				t.Fatal("different Fix action reused successor lineage", forged.Action)
			}
		})
	}
}

func TestConfirmedCommonConflictSourceKeepsParkedSourceWithPendingEffects(t *testing.T) {
	r, command, source, _ := acceptedCommonConflictInvestigation(t, ConflictReprepare, []ConflictRepairAction{ConflictReprepare})
	ctx := context.Background()
	if decision, err := r.ApplyInvestigation(ctx, command); err != nil || !decision.Resumed {
		t.Fatal(decision, err)
	}
	confirmation := finishCommonConflictBranchForConfirmation(t, r, source.Project, source.Goal)
	var epoch int64
	var token string
	if err := r.store.db.QueryRow(`SELECT epoch,claim_token FROM flow_runs WHERE project=? AND id=?`, source.Project, source.Run).Scan(&epoch, &token); err != nil {
		t.Fatal(err)
	}
	var slot int
	if err := r.store.db.QueryRow(`SELECT COALESCE(max(slot),0)+1 FROM flow_slots`).Scan(&slot); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.db.Exec(`INSERT INTO flow_slots(slot,project,run_id,epoch,claim_token,state,lease_duration_ns,lease_observed_utc) VALUES(?,?,?,?,?,'quarantined',1,'2026-09-18T00:00:00Z')`, slot, source.Project, source.Run, epoch, token); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmIntegration(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	current, err := r.QueryRuntime(ctx, source.Project, source.Goal)
	if err != nil {
		t.Fatal(err)
	}
	if current.Snapshot.Nodes[source.Conflict.Node].State != NodeParked {
		t.Fatal("pending source effect was retired", current.Snapshot.Nodes[source.Conflict.Node].State)
	}
}

func commonConflictAuthorityForTest(t *testing.T, r Root, g ExecutionGraph) commonConflictAuthority {
	t.Helper()
	var out commonConflictAuthority
	err := r.store.write(context.Background(), func(tx *sql.Tx) error {
		for _, node := range g.Nodes {
			if node.Investigation == nil || node.Investigation.Source.Conflict == nil {
				continue
			}
			var found bool
			var err error
			out, found, err = acceptedCommonConflictAuthority(context.Background(), tx, g, node.ID)
			if err != nil {
				return err
			}
			if found {
				return nil
			}
		}
		return ErrNotFound
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func commonConflictSuccessorPublishForTest(g ExecutionGraph, authority commonConflictAuthority) (DevelopmentNodeBinding, bool) {
	for _, candidate := range g.Development.Nodes {
		if !candidate.Retired && candidate.Stage == DevelopmentPublish && commonConflictPublishMatches(g, authority, candidate) {
			return candidate, true
		}
	}
	return DevelopmentNodeBinding{}, false
}
