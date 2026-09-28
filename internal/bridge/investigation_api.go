package bridge

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *LocalAPIServer) investigationRoutes(peer *LocalAPI) {
	s.taskCompletionRoutes(peer)
	owner := s.runtime.root.flow
	peer.routes["/internal/maestro/investigation/replan"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.ReplanInvestigationCommand) (any, error) {
		return owner.ReplanInvestigation(ctx, c)
	})}
	peer.routes["/internal/maestro/investigation/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localQuery) (any, error) {
		return owner.QueryInvestigationNotifications(ctx, q.Project)
	})}
	peer.routes["/internal/maestro/investigation/request"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.InvestigationRequest) (any, error) {
		return owner.RequestInvestigation(ctx, c)
	})}
	peer.routes["/internal/maestro/investigation/apply"] = localRoute{mutation: true, execute: localCommand(func(ctx context.Context, c flow.InvestigationCommand) (any, error) {
		return s.applyInvestigation(ctx, c)
	})}
}

func (s *LocalAPIServer) applyInvestigation(ctx context.Context, c flow.InvestigationCommand) (flow.InvestigationDecision, error) {
	owner := s.runtime.root.flow
	prior, found, err := owner.InvestigationReceiptFor(ctx, c)
	if err != nil || found {
		return prior, err
	}
	if s.development == nil {
		return prior, studio.ErrUnavailable
	}
	items, err := owner.QueryInvestigations(ctx, c.Project)
	if err != nil {
		return prior, err
	}
	for _, item := range items {
		if item.Source.Run != c.Source {
			continue
		}
		return s.applyInvestigationItem(ctx, c, item)
	}
	return prior, flow.ErrNotFound
}

func (s *LocalAPIServer) applyInvestigationItem(ctx context.Context, c flow.InvestigationCommand, item flow.InvestigationQuery) (flow.InvestigationDecision, error) {
	var prior flow.InvestigationDecision
	owner := s.runtime.root.flow
	proposal, err := decodeInvestigationApplyProposal(item)
	if err != nil {
		return prior, flow.ErrInvestigation
	}
	if proposal.Action != "continue_work" {
		return owner.ApplyInvestigation(ctx, c)
	}
	scope, decision, handled, err := s.investigationContinuationScope(ctx, c, item)
	if handled || err != nil {
		return decision, err
	}
	if proposal.Investigation.Conflict != nil {
		return s.applyConflictInvestigation(ctx, c, item, scope, proposal.Investigation.Conflict.Action)
	}
	return s.applyPrerequisiteInvestigation(ctx, c, item, scope)
}

type investigationApplyProposal struct {
	Action        string
	Investigation struct {
		Prerequisite *flow.InvestigationPrerequisite
		Conflict     *flow.InvestigationConflict
	}
}

func decodeInvestigationApplyProposal(item flow.InvestigationQuery) (investigationApplyProposal, error) {
	var proposal investigationApplyProposal
	if item.Proposal == nil {
		return proposal, flow.ErrInvestigation
	}
	if err := json.Unmarshal(item.Proposal.Payload, &proposal); err != nil {
		return proposal, flow.ErrInvestigation
	}
	return proposal, nil
}

func (s *LocalAPIServer) investigationContinuationScope(ctx context.Context, c flow.InvestigationCommand, item flow.InvestigationQuery) (studio.ProcessDelegationScope, flow.InvestigationDecision, bool, error) {
	var prior flow.InvestigationDecision
	scope, err := s.development.taskProcessScope(ctx, item.Source.Goal, item.Source.Task)
	if err != nil {
		return scope, prior, false, err
	}
	if scope.IntentDigest != item.Source.Intent {
		decision, rejectErr := s.runtime.root.flow.RejectInvestigation(ctx, c, "Current Task intent no longer matches the investigation source")
		return scope, decision, true, rejectErr
	}
	if _, err = s.runtime.agents.store.ValidateTaskDelegation(ctx, string(c.Project), s.development.config.API.AuthorityRevision, scope); err != nil {
		decision, rejectErr := s.rejectInvestigationAuthority(ctx, c, err)
		return scope, decision, true, rejectErr
	}
	return scope, prior, false, nil
}

func (s *LocalAPIServer) applyConflictInvestigation(ctx context.Context, c flow.InvestigationCommand, item flow.InvestigationQuery, scope studio.ProcessDelegationScope, action flow.ConflictRepairAction) (flow.InvestigationDecision, error) {
	proof, err := s.conflictInvestigationOwnerProof(ctx, item, scope, action)
	if err != nil {
		return s.rejectInvestigationAuthority(ctx, c, err)
	}
	c.Conflict = proof
	return s.runtime.root.flow.ApplyInvestigation(ctx, c)
}

func (s *LocalAPIServer) applyPrerequisiteInvestigation(ctx context.Context, c flow.InvestigationCommand, item flow.InvestigationQuery, scope studio.ProcessDelegationScope) (flow.InvestigationDecision, error) {
	owner := s.runtime.root.flow
	// Same current Crew, budget, effect and actual owned workspace checks as
	// the existing continuation path; model advice cannot replace them.
	n := flow.PrerequisiteSource{Project: c.Project, Goal: item.Source.Goal, Task: item.Source.Task, Run: c.Source}
	if item.Source.Stop != nil && item.Source.Stop.MissingPrerequisite != nil {
		current, found, err := currentInvestigationPrerequisite(ctx, owner, c.Project, c.Source)
		if err != nil {
			return flow.InvestigationDecision{}, err
		}
		if !found {
			return owner.RejectInvestigation(ctx, c, "Current prerequisite owner record is unavailable")
		}
		n = current
	}
	if err := s.validatePrerequisiteSource(ctx, n, scope); err != nil {
		return s.rejectInvestigationAuthority(ctx, c, err)
	}
	return owner.ApplyInvestigation(ctx, c)
}

func currentInvestigationPrerequisite(ctx context.Context, owner flow.Root, project flow.ProjectKey, source string) (flow.PrerequisiteSource, bool, error) {
	prerequisites, err := owner.QueryPrerequisites(ctx, project)
	if err != nil {
		return flow.PrerequisiteSource{}, false, err
	}
	for _, prerequisite := range prerequisites {
		if prerequisite.Source.Run == source {
			return prerequisite.Source, true, nil
		}
	}
	return flow.PrerequisiteSource{}, false, nil
}

func (s *LocalAPIServer) rejectInvestigationAuthority(ctx context.Context, c flow.InvestigationCommand, err error) (flow.InvestigationDecision, error) {
	for _, denied := range []error{studio.ErrConflict, studio.ErrProcessAuthority, studio.ErrDelegationUnavailable, flow.ErrPrerequisite, errRepairCrewUnavailable} {
		if errors.Is(err, denied) {
			return s.runtime.root.flow.RejectInvestigation(ctx, c, "Current continuation owner rejected the plan: "+err.Error())
		}
	}
	return flow.InvestigationDecision{}, err
}
