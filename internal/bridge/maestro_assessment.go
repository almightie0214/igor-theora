package bridge

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// These helpers authenticate Studio-owned implementation/workspace provenance
// for common Investigation owner proof. They make no conflict-stage or workflow
// decision; Flow rechecks every domain fence when the Investigation is applied.
func (s *LocalAPIServer) repairImplementationSource(ctx context.Context, facts flow.ConflictRepairFacts, repository string, ceiling studio.BudgetSnapshot) (studio.RepairSourceObservation, studio.ImplementationReference, studio.ImplementationArtifact, error) {
	var ref studio.ImplementationReference
	if json.Unmarshal(facts.Implementation.Payload, &ref) != nil {
		return studio.RepairSourceObservation{}, ref, studio.ImplementationArtifact{}, studio.ErrConflict
	}
	implementation, err := studio.ReadImplementation(ctx, repository, ref)
	if err != nil || implementation.Provenance.FinalizationRunID != facts.Implementation.Binding.ProducerRun {
		return studio.RepairSourceObservation{}, ref, implementation, errors.Join(studio.ErrConflict, err)
	}
	source, err := s.runtime.agents.store.InspectRepairSource(ctx, string(facts.Source.Project), implementation.Provenance.RunID, ceiling)
	if err != nil || source.Manifest.ID != implementation.Provenance.SourceAgentRun {
		return studio.RepairSourceObservation{}, ref, implementation, errors.Join(studio.ErrConflict, err)
	}
	return source, ref, implementation, nil
}

func readRepairImplementation(ctx context.Context, f flow.ConflictRepairFacts, m studio.RunManifest, w studio.WorktreeReceipt, ref studio.ImplementationReference, a studio.ImplementationArtifact) (studio.CandidateCommand, error) {
	if !repairImplementationMatches(f, m, w, a) {
		return studio.CandidateCommand{}, studio.ErrConflict
	}
	var target string
	if json.Unmarshal(f.Target.Payload, &target) != nil || target != f.Source.IntegrationGitTargetKey {
		return studio.CandidateCommand{}, flow.ErrConflictRepair
	}
	command, err := studio.ReadPreparationFailureCommand(ctx, w.GitRepository, studio.PreparationFailureReference(f.Source.Evidence.Reference))
	if err != nil {
		return command, err
	}
	if !repairPreparationMatches(f, command, ref) {
		return command, flow.ErrConflictRepair
	}
	return command, nil
}

func repairImplementationMatches(f flow.ConflictRepairFacts, m studio.RunManifest, w studio.WorktreeReceipt, a studio.ImplementationArtifact) bool {
	q := m.Admission.Origin.WorkExecution
	if q == nil {
		return false
	}
	p := a.Provenance
	actual := [6]string{p.Project, p.Goal, p.Task, p.WorkUnit, p.RunID, p.WorktreeOwner}
	want := [6]string{string(f.Source.Project), string(f.Source.Goal), string(f.Source.Task), q.WorkUnit, q.RunID, w.Owner}
	return actual == want && p.SourceAgentRun == m.ID && p.FinalizationRunID == f.Implementation.Binding.ProducerRun && a.Commit == f.Source.Evidence.ImplementationCommit
}

func repairPreparationMatches(f flow.ConflictRepairFacts, c studio.CandidateCommand, ref studio.ImplementationReference) bool {
	o := c.Workspace.Origin
	actual := [5]string{o.Project, o.Goal, o.Task, o.WorkUnit, o.RunID}
	want := [5]string{string(f.Source.Project), string(f.Source.Goal), string(f.Source.Task), string(f.Source.WorkUnit), f.Source.RunID}
	return actual == want && c.Implementation == ref && c.Workspace.BaseCommit == f.Source.Evidence.Head && c.IntegrationBranchRef == f.Source.Evidence.IntegrationBranchRef && c.IntegrationGitTarget.RepositoryRefKey == f.Source.IntegrationGitTargetKey
}

var errRepairCrewUnavailable = errors.New("repair Crew authority unavailable")
