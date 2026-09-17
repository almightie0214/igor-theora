package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// This wire mirrors Maestro's assessment input without linking its process or
// database. Each fact is read from its authoritative owner; no model prose or
// caller-supplied boolean is accepted as authority.
type maestroRepairAssessment struct {
	Project                                                              flow.ProjectKey
	Goal                                                                 flow.GoalID
	Task                                                                 flow.TaskID
	Notification                                                         string
	Revision                                                             flow.GraphRevision
	Target, Head                                                         string
	EffectsSettled, BudgetAvailable                                      bool
	PolicyReference, ScopeReference, AuthorityReference, BudgetReference string
	RemainingRepairs                                                     uint32
	WithinScope                                                          bool
	GoalChange, AuthorityChange, IntegrationPolicyChange, GraphRedesign  bool
	Allowed                                                              []flow.ConflictRepairAction
	Lineage                                                              flow.FixLineage
}

func (s *LocalAPIServer) assessConflictRepair(ctx context.Context, q localQuery) (out maestroRepairAssessment, err error) {
	if s.development == nil {
		return out, studio.ErrUnavailable
	}
	facts, err := s.runtime.root.flow.QueryConflictRepairFacts(ctx, q.Project, q.Command)
	if err != nil {
		return out, err
	}
	analysis, err := s.runtime.root.flow.QueryConflictAnalysis(ctx, q.Project, q.Command)
	if err != nil {
		return out, err
	}
	if analysis.State != flow.NodeSucceeded || analysis.Proposal == nil || analysis.Receipt.Revision != facts.Revision {
		return out, flow.ErrConflictRepair
	}
	scope, err := s.development.taskProcessScope(ctx, facts.Source.Goal, facts.Source.Task)
	if err != nil {
		return out, err
	}
	if scope.IntentDigest != facts.IntentDigest {
		return out, flow.ErrRevisionConflict
	}
	ceiling := claimBudget(facts.ExecutionPolicy, studio.BudgetSnapshot{})
	source, implementationRef, implementation, err := s.repairImplementationSource(ctx, facts, scope.GitRepository, ceiling)
	if err != nil {
		return out, err
	}
	workspace, err := s.runtime.agents.store.WorkSessionWorkspace(ctx, source.Manifest)
	if err != nil {
		return out, err
	}
	preparation, err := readRepairImplementation(ctx, facts, source.Manifest, workspace, implementationRef, implementation)
	if err != nil {
		return out, err
	}
	out = repairAssessmentFacts(facts, analysis, source, scope, workspace, preparation.IntegrationGitTarget)
	if err = s.fillRepairAuthority(ctx, &out, facts, scope, source.Manifest); err != nil {
		return out, err
	}
	return out, nil
}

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

func repairAssessmentFacts(f flow.ConflictRepairFacts, a flow.ConflictAnalysisQuery, source studio.RepairSourceObservation, scope studio.ProcessDelegationScope, w studio.WorktreeReceipt, originalTarget studio.IntegrationGitTarget) maestroRepairAssessment {
	n := f.Source
	out := maestroRepairAssessment{Project: n.Project, Goal: n.Goal, Task: n.Task, Notification: n.Identity, Revision: f.Revision, Target: n.IntegrationGitTargetKey, EffectsSettled: f.EffectsSettled && source.EffectsSettled, BudgetAvailable: f.ExecutionPolicy.Revision != 0 && source.BudgetAvailable, WithinScope: f.WithinScope, RemainingRepairs: f.RemainingRepairs, Allowed: []flow.ConflictRepairAction{}, GoalChange: f.IntentDigest != f.SourceIntentDigest}
	out.IntegrationPolicyChange = scope.GitRepository != w.GitRepository || scope.IntegrationGitTarget.RepositoryRefKey != n.IntegrationGitTargetKey || scope.IntegrationGitTarget.BranchRef != n.Evidence.IntegrationBranchRef || scope.IntegrationGitTarget != originalTarget
	var previousNodeRun string
	if origin := source.Manifest.Admission.Origin.NodeRun; origin != nil {
		previousNodeRun = origin.RunID
	}
	out.Lineage = flow.FixLineage{Project: string(n.Project), Goal: string(n.Goal), Task: string(n.Task), SourceRun: a.AcceptedRun, PreviousRun: string(source.Manifest.ID), PreviousNodeRun: previousNodeRun, FinalizationNodeRun: f.Implementation.Binding.ProducerRun, ImplementationDigest: f.Implementation.Digest}
	if p := f.Policy; p != nil {
		out.PolicyReference, out.ScopeReference, out.AuthorityReference, out.BudgetReference = p.PolicyReference, p.ScopeReference, p.AuthorityReference, p.BudgetReference
	}
	return out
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
	q := m.Admission.Origin.NodeRun
	if q == nil {
		return false
	}
	p := a.Provenance
	actual := [6]string{p.Project, p.Goal, p.Task, p.Node, p.RunID, p.WorktreeOwner}
	want := [6]string{string(f.Source.Project), string(f.Source.Goal), string(f.Source.Task), q.Node, q.RunID, w.Owner}
	return actual == want && p.SourceAgentRun == m.ID && p.FinalizationRunID == f.Implementation.Binding.ProducerRun && a.Commit == f.Source.Evidence.ImplementationCommit
}

func repairPreparationMatches(f flow.ConflictRepairFacts, c studio.CandidateCommand, ref studio.ImplementationReference) bool {
	o := c.Workspace.Origin
	actual := [5]string{o.Project, o.Goal, o.Task, o.Node, o.RunID}
	want := [5]string{string(f.Source.Project), string(f.Source.Goal), string(f.Source.Task), string(f.Source.Node), f.Source.RunID}
	return actual == want && c.Implementation == ref && c.Workspace.BaseCommit == f.Source.Evidence.Head && c.IntegrationBranchRef == f.Source.Evidence.IntegrationBranchRef && c.IntegrationGitTarget.RepositoryRefKey == f.Source.IntegrationGitTargetKey
}

func (s *LocalAPIServer) fillRepairAuthority(ctx context.Context, out *maestroRepairAssessment, f flow.ConflictRepairFacts, scope studio.ProcessDelegationScope, m studio.RunManifest) error {
	config := s.development.config.API
	out.AuthorityChange = f.Policy == nil || f.Policy.AuthorityReference != config.AuthorityRevision || f.ExecutionPolicy.AuthorityRevision != config.AuthorityRevision
	if out.GoalChange || out.IntegrationPolicyChange || out.AuthorityChange {
		return nil
	}
	grant, err := s.runtime.agents.store.ValidateTaskDelegation(ctx, string(out.Project), config.AuthorityRevision, scope)
	if err != nil {
		return err
	}
	if grant.Payload.Scope.Repair == nil || scope.Repair == nil {
		return studio.ErrDelegationUnavailable
	}
	if !slices.Contains(grant.Payload.Scope.Kinds, "gate") {
		return studio.ErrProcessAuthority
	}
	out.Head, err = studio.ObserveIntegrationHead(ctx, scope.IntegrationGitTarget)
	if err != nil {
		return err
	}
	out.Allowed, err = s.currentRepairActions(ctx, m, f.Policy.Allowed)
	return err
}

func (s *LocalAPIServer) applyMaestroRepair(ctx context.Context, c flow.ConflictRepairCommand) (flow.ConflictRepairReceipt, error) {
	owner := s.runtime.root.flow
	old, found, err := owner.ConflictRepairReceiptFor(ctx, c)
	if err != nil || found {
		return old, err
	}
	if c.Action == flow.ConflictPark || c.Action == flow.ConflictUserDecision {
		return owner.ApplyConflictRepair(ctx, c)
	}
	a, err := s.assessConflictRepair(ctx, localQuery{Project: c.Project, Command: c.Notification})
	if err != nil {
		return flow.ConflictRepairReceipt{}, err
	}
	if err = validateCurrentRepair(c, a); err != nil {
		return flow.ConflictRepairReceipt{}, err
	}
	if err = s.settleRepairReservation(ctx, c); err != nil {
		return flow.ConflictRepairReceipt{}, err
	}
	return owner.ApplyConflictRepair(ctx, c)
}

func validateCurrentRepair(c flow.ConflictRepairCommand, a maestroRepairAssessment) error {
	if !a.EffectsSettled || !a.BudgetAvailable || !a.WithinScope || a.RemainingRepairs == 0 || !slices.Contains(a.Allowed, c.Action) {
		return flow.ErrConflictRepair
	}
	if a.GoalChange || a.AuthorityChange || a.IntegrationPolicyChange || a.GraphRedesign {
		return flow.ErrConflictRepair
	}
	if !repairAssessmentMatches(c, a) {
		return flow.ErrConflictRepair
	}
	if !repairAssignmentMatches(c, a.Lineage) {
		return flow.ErrConflictRepair
	}
	return nil
}

func repairAssignmentMatches(c flow.ConflictRepairCommand, lineage flow.FixLineage) bool {
	if c.Action == flow.ConflictReprepare {
		return c.Assignment == nil
	}
	return c.Assignment != nil && c.Assignment.Mode == flow.FixMode(c.Action) && c.Assignment.Lineage == lineage
}

func repairAssessmentMatches(c flow.ConflictRepairCommand, a maestroRepairAssessment) bool {
	left := [10]string{string(c.Project), string(c.Goal), string(c.Task), c.Notification, c.Target, c.ExpectedHead, c.PolicyReference, c.ScopeReference, c.AuthorityReference, c.BudgetReference}
	right := [10]string{string(a.Project), string(a.Goal), string(a.Task), a.Notification, a.Target, a.Head, a.PolicyReference, a.ScopeReference, a.AuthorityReference, a.BudgetReference}
	return left == right && c.ExpectedRevision == a.Revision && c.AnalysisRun == a.Lineage.SourceRun
}

var errRepairCrewUnavailable = errors.New("repair Crew authority unavailable")
