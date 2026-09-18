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
	if err := validateConflictInvestigationItem(item); err != nil {
		return nil, err
	}
	facts, err := s.runtime.root.flow.QueryConflictRepairFacts(ctx, item.Source.Project, item.Source.Conflict.Identity)
	if err != nil {
		return nil, err
	}
	if err = validateConflictInvestigationFacts(item, scope, action, facts); err != nil {
		return nil, err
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
	proof.Lineage, err = s.conflictInvestigationFixLineage(ctx, item, action, source, facts)
	if err != nil {
		return nil, err
	}
	return proof, nil
}

func validateConflictInvestigationItem(item flow.InvestigationQuery) error {
	if item.Source.Conflict == nil {
		return flow.ErrConflictRepair
	}
	if item.Proposal == nil || item.Run == "" {
		return flow.ErrConflictRepair
	}
	return nil
}

func validateConflictInvestigationFacts(item flow.InvestigationQuery, scope studio.ProcessDelegationScope, action flow.ConflictRepairAction, facts flow.ConflictRepairFacts) error {
	if !reflect.DeepEqual(facts.Source, *item.Source.Conflict) {
		return flow.ErrConflictRepair
	}
	if scope.IntentDigest != facts.IntentDigest || facts.Policy == nil {
		return flow.ErrConflictRepair
	}
	if !slices.Contains(facts.Policy.Allowed, action) {
		return flow.ErrConflictRepair
	}
	return nil
}

func (s *LocalAPIServer) conflictInvestigationFixLineage(ctx context.Context, item flow.InvestigationQuery, action flow.ConflictRepairAction, source studio.RepairSourceObservation, facts flow.ConflictRepairFacts) (*flow.FixLineage, error) {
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
	return &flow.FixLineage{
		Project: string(facts.Source.Project), Goal: string(facts.Source.Goal), Task: string(facts.Source.Task),
		SourceRun: item.Run, PreviousRun: string(source.Manifest.ID), PreviousNodeRun: origin.RunID,
		FinalizationNodeRun: facts.Implementation.Binding.ProducerRun, ImplementationDigest: facts.Implementation.Digest,
	}, nil
}

func conflictPhysicalTargetMatches(scope studio.ProcessDelegationScope, workspace studio.WorktreeReceipt, preparation studio.CandidateCommand) bool {
	return scope.GitRepository == workspace.GitRepository && scope.IntegrationGitTarget == preparation.IntegrationGitTarget
}
