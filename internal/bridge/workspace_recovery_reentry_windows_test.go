//go:build theora_fixture && windows

package bridge

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestDevelopmentWorkspaceRecoveryAllowsIntegrationReentry(t *testing.T) {
	s, b, original, intent := workspaceRecoveryFixture(t)
	ctx := context.Background()
	if err := s.rt.agents.reconcileExecutionOperations(ctx, original.Project, s.operationBinding); err != nil {
		t.Fatal(err)
	}
	assertRecoveredImplementation(t, s, b, original, intent)
	b.Development.Stage = flow.DevelopmentFinalize
	finalize := developmentClaim(t, s.rt, "finalize-after-recovery", map[flow.NodeID]flow.ExecutionResources{flow.NodeID(flow.DevelopmentFinalize): sessionResources(b)})
	executeDevelopmentFixture(t, s.rt, finalize, b)
	b.Development.Stage = flow.DevelopmentPrepare
	b.Development.WorktreeRoot = t.TempDir()
	bundle := currentDevelopmentBundle(t, s.rt)
	resources := developmentResources(bundle, b.Development.WorktreeRoot, b.Development.GitRepository, b.Development.IntegrationGitTarget.RepositoryRefKey)
	prepare := developmentClaim(t, s.rt, "prepare-after-recovery", resources)
	executeDevelopmentFixture(t, s.rt, prepare, b)
	gate := developmentClaim(t, s.rt, "gate-after-recovery", resources)
	result := agentResultCommand(gate)
	result.Class, result.EffectState = "parked", "settled"
	result.Checkpoint = []byte(`{"reason":"gate_approval"}`)
	if _, err := s.rt.root.flow.Settle(ctx, result); err != nil {
		t.Fatal(err)
	}
	release := flow.SettleIntegrationReservationCommand{Project: gate.Project, CommandID: "release-after-recovery", Reservation: gate.Integration.Identity, SourceRun: gate.RunID, ExpectedRevision: gate.ExecutionGraph}
	settled, err := s.rt.root.flow.SettleIntegrationReservation(ctx, release)
	if err != nil || !settled.Released || len(settled.Quarantined) != 0 {
		t.Fatal("confirmed workspace resurrected as unknown", settled, err)
	}
	_, err = s.rt.root.flow.ReenterIntegration(ctx, flow.ReenterIntegrationCommand{Project: gate.Project, CommandID: "reenter-after-recovery", Reservation: release.Reservation, SourceRun: gate.RunID, ExpectedRevision: gate.ExecutionGraph, BudgetReference: "fixture-fresh-round", MaxRounds: 3})
	if err != nil {
		t.Fatal("confirmed workspace blocked fresh round", err)
	}
}
