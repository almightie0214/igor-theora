package bridge

import (
	"context"
	"errors"
	"reflect"
	"slices"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// conflictInvestigationOwnerProof supplies only current observations owned
// outside Flow. Flow remains responsible for interpreting the conflict plan and
// rechecking source, graph, policy, scope, effects, budget and implementation.
func (s *LocalAPIServer) conflictInvestigationOwnerProof(ctx context.Context, item flow.InvestigationQuery, scope studio.ProcessDelegationScope, action flow.ConflictRepairAction) (*flow.InvestigationConflictOwnerProof, error) {
	if item.Source.Conflict == nil || item.Proposal == nil || item.Run == "" {
		return nil, flow.ErrConflictRepair
	}
	facts, err := s.runtime.root.flow.QueryConflictRepairFacts(ctx, item.Source.Project, item.Source.Conflict.Identity)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(facts.Source, *item.Source.Conflict) || scope.IntentDigest != facts.IntentDigest || facts.Policy == nil || !slices.Contains(facts.Policy.Allowed, action) {
		return nil, flow.ErrConflictRepair
	}
	ceiling := claimBudget(facts.ExecutionPolicy, studio.BudgetSnapshot{})
	source, ref, implementation, err := s.repairImplementationSource(ctx, facts, scope.GitRepository, ceiling)
	if err != nil {
		return nil, err
	}
	workspace, err := s.runtime.agents.store.WorkSessionWorkspace(ctx, source.Manifest)
	if err != nil {
		return nil, err
	}
	preparation, err := readRepairImplementation(ctx, facts, source.Manifest, workspace, ref, implementation)
	if err != nil {
		return nil, err
	}
	if !conflictPhysicalTargetMatches(scope, workspace, preparation) {
		return nil, flow.ErrConflictRepair
	}
	head, err := studio.ObserveIntegrationHead(ctx, scope.IntegrationGitTarget)
	if err != nil {
		return nil, err
	}
	proof := &flow.InvestigationConflictOwnerProof{CurrentHead: head}
	if action == flow.ConflictReprepare {
		return proof, nil
	}
	if action != flow.ConflictOriginalImplementer && action != flow.ConflictIsolatedFixer {
		return nil, flow.ErrConflictRepair
	}
	actions, err := s.currentRepairActions(ctx, source.Manifest, facts.Policy.Allowed)
	if err != nil || !slices.Contains(actions, action) {
		return nil, errors.Join(errRepairCrewUnavailable, err)
	}
	origin := source.Manifest.Admission.Origin.NodeRun
	if origin == nil {
		return nil, studio.ErrConflict
	}
	proof.Lineage = &flow.FixLineage{
		Project: string(facts.Source.Project), Goal: string(facts.Source.Goal), Task: string(facts.Source.Task),
		SourceRun: item.Run, PreviousRun: string(source.Manifest.ID), PreviousNodeRun: origin.RunID,
		FinalizationNodeRun: facts.Implementation.Binding.ProducerRun, ImplementationDigest: facts.Implementation.Digest,
	}
	return proof, nil
}

func conflictPhysicalTargetMatches(scope studio.ProcessDelegationScope, workspace studio.WorktreeReceipt, preparation studio.CandidateCommand) bool {
	return scope.GitRepository == workspace.GitRepository && scope.IntegrationGitTarget == preparation.IntegrationGitTarget
}
