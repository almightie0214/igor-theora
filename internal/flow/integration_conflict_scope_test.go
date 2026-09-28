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
			b.Tasks[0].Graph.Nodes[0].Outcomes = append(b.Tasks[0].Graph.Nodes[0].Outcomes, "conflict")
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
	err := r.store.db.QueryRow(`SELECT n.state,r.state FROM flow_nodes n JOIN flow_runs r ON r.project=n.project AND r.graph_id=n.graph_id AND r.graph_revision=n.graph_revision AND r.node_id=n.id WHERE r.project=? AND r.id=?`, q.Project, q.RunID).Scan(&node, &run)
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
	var slots int
	if err = r.store.db.QueryRow("SELECT count(*) FROM flow_claims WHERE project=? AND run_id=? AND state='quarantined'", q.Project, q.RunID).Scan(&slots); err != nil {
		t.Fatal(err)
	}
	wantSlots := 0
	if unknown {
		wantSlots = 1
	}
	if slots != wantSlots {
		t.Fatal("quarantine not preserved", slots)
	}
}
