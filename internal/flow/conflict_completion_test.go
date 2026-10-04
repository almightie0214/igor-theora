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
	if err := r.store.db.QueryRow(`SELECT state,result FROM flow_execution_records WHERE project=? AND id=?`, source.Project, source.Run).Scan(&stateBefore, &resultBefore); err != nil {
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
	if current.Tasks[source.Task] != TaskSucceeded || current.Snapshot.Units[source.Conflict.WorkUnit].State != WorkSkipped {
		t.Fatalf("confirmed common repair kept Task/source active: task=%s source=%s", current.Tasks[source.Task], current.Snapshot.Units[source.Conflict.WorkUnit].State)
	}
	var stateAfter string
	var resultAfter []byte
	if err = r.store.db.QueryRow(`SELECT state,result FROM flow_execution_records WHERE project=? AND id=?`, source.Project, source.Run).Scan(&stateAfter, &resultAfter); err != nil {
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
		joinExecutionFixture(t, r, result.Project, result.RunID)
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
	g := lineageTask(b, source.Task).Workflow
	authority := commonConflictAuthorityForTest(t, r, g)
	publish, ok := commonConflictSuccessorPublishForTest(g, authority)
	if !ok {
		t.Fatal("common successor publication lineage missing")
	}
	original := DevelopmentExpansionWork{ID: source.Conflict.WorkUnit, Stage: DevelopmentPrepare, Round: 1, BranchID: publish.BranchID, State: WorkParked, RunID: source.Run, EffectState: "settled"}
	if !confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Units: []DevelopmentExpansionWork{original}}, publish, authority) {
		t.Fatal("valid common source proof rejected")
	}
	sibling := appendSameRoundIntegrationAttempt(&g, "stale", publish.Round)[DevelopmentPublish]
	if !confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Units: []DevelopmentExpansionWork{original}}, publish, authority) {
		t.Fatal("exact common source proof became ambiguous with same-round sibling")
	}
	if confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Units: []DevelopmentExpansionWork{original}}, sibling, authority) {
		t.Fatal("same-round sibling publication completed conflict source")
	}
	for name, change := range map[string]func(*DevelopmentExpansionWork){
		"unknown effect": func(n *DevelopmentExpansionWork) { n.EffectState = "unknown" },
		"running":        func(n *DevelopmentExpansionWork) { n.State = WorkRunning },
		"other run":      func(n *DevelopmentExpansionWork) { n.RunID = "new-attempt" },
		"other branch":   func(n *DevelopmentExpansionWork) { n.BranchID = "independent" },
	} {
		t.Run(name, func(t *testing.T) {
			n := original
			change(&n)
			if confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Units: []DevelopmentExpansionWork{n}}, publish, authority) {
				t.Fatal("unsafe history retired")
			}
		})
	}
	badAction := authority
	badAction.Action = ConflictOriginalImplementer
	if confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Units: []DevelopmentExpansionWork{original}}, publish, badAction) {
		t.Fatal("unproved conflict action retired source")
	}
	badTarget := authority
	conflict := *badTarget.Source.Conflict
	conflict.IntegrationGitTargetKey = "foreign-target"
	badTarget.Source.Conflict = &conflict
	if confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Units: []DevelopmentExpansionWork{original}}, publish, badTarget) {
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
			g := lineageTask(b, source.Task).Workflow
			authority := commonConflictAuthorityForTest(t, r, g)
			publish, ok := commonConflictSuccessorPublishForTest(g, authority)
			if !ok {
				t.Fatal("accepted conflict Fix has no authenticated successor lineage", action)
			}
			original := DevelopmentExpansionWork{ID: source.Conflict.WorkUnit, Stage: DevelopmentPrepare, Round: 1, BranchID: publish.BranchID, State: WorkParked, RunID: source.Run, EffectState: "settled"}
			if !confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Units: []DevelopmentExpansionWork{original}}, publish, authority) {
				t.Fatal("accepted conflict Fix lineage rejected", action)
			}
			forged := authority
			if action == ConflictOriginalImplementer {
				forged.Action = ConflictIsolatedFixer
			} else {
				forged.Action = ConflictOriginalImplementer
			}
			if confirmedRepairSourceMatches(g, DevelopmentExpansionSnapshot{Units: []DevelopmentExpansionWork{original}}, publish, forged) {
				t.Fatal("different Fix action reused successor lineage", forged.Action)
			}
		})
	}
}

func TestConfirmedCommonConflictPreservesJoinedSourceResourceHistory(t *testing.T) {
	r, command, source, _ := acceptedCommonConflictInvestigation(t, ConflictReprepare, []ConflictRepairAction{ConflictReprepare})
	ctx := context.Background()
	if decision, err := r.ApplyInvestigation(ctx, command); err != nil || !decision.Resumed {
		t.Fatal(decision, err)
	}
	confirmation := finishCommonConflictBranchForConfirmation(t, r, source.Project, source.Goal)
	var before []byte
	if err := r.store.db.QueryRow(`SELECT resources FROM flow_execution_resources WHERE project=? AND run_id=?`, source.Project, source.Run).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmIntegration(ctx, confirmation); err != nil {
		t.Fatal(err)
	}
	current, err := r.QueryRuntime(ctx, source.Project, source.Goal)
	if err != nil {
		t.Fatal(err)
	}
	if current.Snapshot.Units[source.Conflict.WorkUnit].State != WorkSkipped {
		t.Fatal("joined source history blocked confirmed repair", current.Snapshot.Units[source.Conflict.WorkUnit].State)
	}
	var after []byte
	if err := r.store.db.QueryRow(`SELECT resources FROM flow_execution_resources WHERE project=? AND run_id=?`, source.Project, source.Run).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatal("source resource history changed", err)
	}
}

func commonConflictAuthorityForTest(t *testing.T, r Root, g WorkflowSpecification) commonConflictAuthority {
	t.Helper()
	var out commonConflictAuthority
	err := r.store.write(context.Background(), func(tx *sql.Tx) error {
		for _, node := range g.Units {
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

func commonConflictSuccessorPublishForTest(g WorkflowSpecification, authority commonConflictAuthority) (DevelopmentWorkBinding, bool) {
	for _, candidate := range g.Development.Units {
		if !candidate.Retired && candidate.Stage == DevelopmentPublish && commonConflictPublishMatches(g, authority, candidate) {
			return candidate, true
		}
	}
	return DevelopmentWorkBinding{}, false
}
