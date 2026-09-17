package flow

import (
	"context"
	"crypto/sha256"
	"reflect"
	"strings"
	"testing"
)

func conflictFixture(t *testing.T, unknown bool) (Root, SettleCommand) {
	t.Helper()
	r := integrationRoot(t)
	integrationReady(t, r, "p", "repo:refs/heads/main", 0)
	claim, err := r.Claim(context.Background(), ClaimCommand{Project: "p", Goal: "goal-id", CommandID: "prepare"})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	c := developmentStageResult(q, DevelopmentPrepare, DevelopmentConflict, "conflict-result")
	e := IntegrationConflictEvidence{PreparationRun: q.RunID, IntegrationBranchRef: "refs/heads/main", Head: strings.Repeat("a", 40), ImplementationCommit: strings.Repeat("b", 40), MergeBases: []string{strings.Repeat("c", 40)}, Strategy: "git-merge-tree-v1", Effect: "quarantined", Reference: ConflictReference{Object: "retained-conflict", Digest: sha256.Sum256([]byte("evidence"))}}
	c.Outputs[0].Payload = canonicalJSON(struct {
		Conflict         ConflictReference
		ConflictEvidence IntegrationConflictEvidence
	}{e.Reference, e})
	c.Outputs[0].Digest = sha256.Sum256(c.Outputs[0].Payload)
	c.Outputs[0].Sources = []string{q.Inputs["implementation"].ID, q.Inputs["target"].ID}
	if unknown {
		c.Class, c.EffectState = "effect_unknown", "unknown"
	}
	return r, c
}

func settleConflict(t *testing.T, r Root, c SettleCommand) SettleReceipt {
	t.Helper()
	if c.EffectState == "unknown" {
		out, err := r.Settle(context.Background(), c)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	p, err := r.PlanDevelopment(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.SettleDevelopment(context.Background(), c, DevelopmentExpansionApplication{Plan: p})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestIntegrationConflictDurableNotification(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		t.Run(map[bool]string{false: "settled", true: "unknown"}[unknown], func(t *testing.T) {
			r, c := conflictFixture(t, unknown)
			receipt := settleConflict(t, r, c)
			generic, err := r.QueryInvestigations(t.Context(), "p")
			if err != nil || len(generic) != 0 {
				t.Fatal("conflict consumed by generic investigation", generic, err)
			}
			pending, err := r.QueryIntegrationConflicts(context.Background(), "p", true)
			if err != nil || len(pending) != 1 {
				t.Fatal(pending, err)
			}
			n := pending[0]
			if n.RunID != c.RunID || n.Evidence.Head != strings.Repeat("a", 40) || n.Revision.Revision == 0 || n.IntegrationGitTargetKey != "repo:refs/heads/main" {
				t.Fatal(n)
			}
			assertConflictPark(t, r, c, unknown)
			r = reopenDevelopmentDatabase(t, r)
			replay, err := r.SettleDevelopment(context.Background(), c, DevelopmentExpansionApplication{})
			if err != nil || !reflect.DeepEqual(receipt, replay) {
				t.Fatal(replay, err)
			}
			c.CommandID = "resend"
			if _, err = r.Settle(context.Background(), c); err != nil {
				t.Fatal(err)
			}
			again, err := r.QueryIntegrationConflicts(context.Background(), "p", true)
			if err != nil || !reflect.DeepEqual(pending, again) {
				t.Fatal(again, err)
			}
			r = assertConflictAcknowledgmentReplay(t, r, n)
			assertConflictPark(t, r, c, unknown)
		})
	}
}

func assertConflictAcknowledgmentReplay(t *testing.T, r Root, n IntegrationConflictNotification) Root {
	t.Helper()
	ctx := context.Background()
	ack := AcknowledgeIntegrationConflictCommand{Project: "p", CommandID: "ack", Identity: n.Identity, Revision: n.Revision, Incident: "maestro-incident"}
	first, err := r.AcknowledgeIntegrationConflict(ctx, ack)
	if err != nil {
		t.Fatal(err)
	}
	r = reopenDevelopmentDatabase(t, r)
	ack.CommandID = "ack-resend"
	got, err := r.AcknowledgeIntegrationConflict(ctx, ack)
	if err != nil || !reflect.DeepEqual(first, got) {
		t.Fatal(got, err)
	}
	again, err := r.QueryIntegrationConflicts(ctx, "p", true)
	if err != nil || len(again) != 0 {
		t.Fatal(again, err)
	}
	all, err := r.QueryIntegrationConflicts(ctx, "p", false)
	if err != nil || len(all) != 1 || all[0].Receipt == nil {
		t.Fatal(all, err)
	}
	return r
}

func assertConflictPark(t *testing.T, r Root, c SettleCommand, unknown bool) {
	t.Helper()
	var node, task, run string
	err := r.store.db.QueryRow(`SELECT n.state,t.state,r.state FROM flow_tasks t JOIN flow_nodes n ON n.project=t.project AND n.graph_id=t.graph_id AND n.graph_revision=t.graph_revision JOIN flow_runs r ON r.project=n.project AND r.node_id=n.id WHERE r.id=?`, c.RunID).Scan(&node, &task, &run)
	if err != nil || node != "parked" || task != "parked" || run == "succeeded" {
		t.Fatal(node, task, run, err)
	}
	queue, err := r.QueryIntegrationQueue(context.Background(), "repo:refs/heads/main")
	if err != nil || len(queue) != 1 || !queue[0].Reserved {
		t.Fatal(queue, err)
	}
	var slots int
	if err = r.store.db.QueryRow("SELECT count(*) FROM flow_slots WHERE run_id=? AND state='quarantined'", c.RunID).Scan(&slots); err != nil {
		t.Fatal(err)
	}
	if unknown && slots != 1 || !unknown && slots != 0 {
		t.Fatal("effect ownership", slots)
	}
}
