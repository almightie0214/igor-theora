package flow

import (
	"context"
	"database/sql"
)

// ReconcileIntegrationConflict accepts an exact foreign-ref observation made
// while Studio excluded publication writers. It records conflict, not absence
// of the old effect, and starts a fresh candidate/review chain. The original Run
// result and every unrelated usage/effect obligation remain unchanged.
func (r Root) ReconcileIntegrationConflict(ctx context.Context, c ConfirmIntegrationCommand) (out SettleReceipt, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	if err := validateCommandIdentity(c.Project, c.CommandID); err != nil {
		return out, err
	}
	e := c.Evidence
	if !reviewObjectID(e.ObservedHead) || e.ObservedHead == e.Binding.Head || e.ObservedHead == e.Binding.Commit {
		return out, ErrInvalidResult
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	digest := commandDigest("integration_ref_conflict", c)
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		found, err := loadCommandReceipt(ctx, tx, c.Project, c.CommandID, digest, &out)
		if err != nil || found {
			return err
		}
		i, err := integrationObservationIntent(ctx, tx, c)
		if err != nil {
			return err
		}
		if err = r.store.validateIntegrationRetry(ctx, tx, i); err != nil {
			return err
		}
		out, err = persistReconciledIntegrationConflict(ctx, tx, i, e)
		if err != nil {
			return err
		}
		return persistCommand(ctx, tx, c.Project, c.CommandID, i.Identity, i.Request.RunID, digest, out)
	})
	return out, err
}

func persistReconciledIntegrationConflict(ctx context.Context, tx *sql.Tx, i IntegrationIntent, e IntegrationConfirmationEvidence) (SettleReceipt, error) {
	q, err := confirmationProjection(ctx, tx, i)
	if err != nil {
		return SettleReceipt{}, err
	}
	evidence := IntegrationHeadChangeEvidence{Intent: i.Identity, Reservation: i.Reservation, Binding: e.Binding, IntegrationGitTargetKey: e.IntegrationGitTargetKey, IntegrationBranchRef: e.IntegrationBranchRef, ObservedHead: e.ObservedHead}
	c, err := completeDevelopmentResult(SettleCommand{Project: q.Project, CommandID: i.Identity + "-conflict", RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken, ResultID: i.Identity + "-conflict", ReplayClass: ReplayUnknown}, q, DevelopmentPublish, DevelopmentHeadChanged, evidence)
	if err != nil {
		return SettleReceipt{}, err
	}
	next, application, err := planReconciledIntegrationConflict(ctx, tx, q, c)
	if err != nil {
		return SettleReceipt{}, err
	}
	out := SettleReceipt{RunID: q.RunID, ResultID: c.ResultID, Artifacts: make(map[string]ArtifactBinding), Expansion: &application.Plan}
	if err := persistArtifacts(ctx, tx, c, &out); err != nil {
		return out, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE flow_nodes SET state='succeeded',accepted_run_id=?,reason=? WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, q.RunID, canonicalJSON([]DecisionReason{{Code: "publication_ref_conflict"}}), q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Node); err != nil {
		return out, err
	}
	if err := persistDevelopmentRevision(ctx, tx, q, next, application.Plan); err != nil {
		return out, err
	}
	if err := persistIntegrationHeadChange(ctx, tx, q, c, next, application.Plan); err != nil {
		return out, err
	}
	if err := settleJoinedPublication(ctx, tx, i); err != nil {
		return out, err
	}
	if err := settleConfirmationResources(ctx, tx, i); err != nil {
		return out, err
	}
	return out, settleProjections(ctx, tx, q)
}

func planReconciledIntegrationConflict(ctx context.Context, tx *sql.Tx, q ExecutionRequest, c SettleCommand) (GoalBundle, DevelopmentExpansionApplication, error) {
	bundle, graph, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q)
	if err != nil {
		return bundle, DevelopmentExpansionApplication{}, err
	}
	for index := range snapshot.Nodes {
		if snapshot.Nodes[index].ID == q.Node {
			snapshot.Nodes[index].State = NodeRunning
		}
	}
	plan, err := PlanDevelopmentExpansion(DevelopmentExpansionRequest{Graph: snapshot, Source: q.Node, Result: c})
	a := DevelopmentExpansionApplication{Plan: plan}
	if err == nil {
		err = integrationReprepareBindings(ctx, tx, q, graph, &a)
	}
	if err != nil {
		return bundle, a, err
	}
	next, err := buildDevelopmentRevision(bundle, graph, q.Task, a, nil)
	return next, a, err
}
