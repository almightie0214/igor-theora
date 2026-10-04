package flow

import (
	"context"
	"testing"
)

func TestIntegrationConflictIgnoresOrdinaryNodeOutcome(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "unknown_effect"}[unknown], func(t *testing.T) {
			ctx := context.Background()
			r := integrationRoot(t)
			b := validBundle()
			b.Tasks[0].Workflow.Units[0].Outcomes = append(b.Tasks[0].Workflow.Units[0].Outcomes, "conflict")
			if _, err := r.Publish(ctx, PublishCommand{Project: b.Project, CommandID: "publish", Bundle: b}); err != nil {
				t.Fatal(err)
			}
			approveClaimFixture(t, r, b.Project)
			claim, err := r.Claim(ctx, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "claim"})
			if err != nil || claim.Request == nil {
				t.Fatal(claim, err)
			}
			q := *claim.Request
			c := successResult(q)
			c.Outcome = "conflict"
			if unknown {
				c.Class, c.EffectState = "effect_unknown", "unknown"
			}
			joinExecutionFixture(t, r, q.Project, q.RunID)
			receipt, err := r.Settle(ctx, c)
			if err != nil {
				t.Fatal("ordinary outcome rejected", err)
			}
			if receipt.Expansion != nil {
				t.Fatal("ordinary outcome expanded development graph")
			}
			notifications, err := r.QueryIntegrationConflicts(ctx, b.Project, false)
			if err != nil || len(notifications) != 0 {
				t.Fatal(notifications, err)
			}
			assertOrdinaryConflictSettlement(t, r, q, unknown)
		})
	}
}

func assertOrdinaryConflictSettlement(t *testing.T, r Root, q ExecutionRequest, unknown bool) {
	t.Helper()
	var node, run string
	err := r.store.db.QueryRow(`SELECT n.state,r.state FROM flow_work_progress n JOIN flow_execution_records r ON r.project=n.project AND r.workflow_id=n.workflow_id AND r.work_unit=n.id WHERE r.project=? AND r.id=?`, q.Project, q.RunID).Scan(&node, &run)
	if err != nil {
		t.Fatal(err)
	}
	wantNode, wantRun := "succeeded", "succeeded"
	if unknown {
		wantNode, wantRun = "parked", "suspended"
	}
	if node != wantNode || run != wantRun {
		t.Fatal(node, run)
	}
	if runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: q.Project, RunID: q.RunID}) {
		t.Fatal("joined ordinary outcome retained occupancy")
	}
}
