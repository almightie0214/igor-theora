package bridge

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func mainIntegrationBinding(b AgentBinding, main bool) AgentBinding {
	if main && b.Development != nil {
		d := *b.Development
		d.IntegrationGitTarget.BranchRef = "refs/heads/main"
		b.Development = &d
	}
	return b
}

// Restore before intent admission. An unchanged, protected switch refusal may
// request a fresh main attempt; an ordinary error may have partial checkout
// effects and stays unknown. The Project pin and old candidate never change.
func (a *agentRuntime) restoreDevelopmentBranch(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, candidate flow.IntegrationCandidateEvidence) (flow.SettleCommand, bool, error) {
	d := b.Development
	var refusal *studio.IntegrationBranchSwitchError
	switchErr := a.withDevelopmentEffect(ctx, q, d.GitRepository, "restore_branch", func() (bool, error) {
		err := studio.EnsureIntegrationBranch(ctx, d.IntegrationGitTarget, func(ctx context.Context) error {
			return a.root.flow.ValidateExecutionOperation(ctx, q, "restore_branch", d.GitRepository)
		})
		if errors.As(err, &refusal) {
			return true, nil
		}
		return err == nil, err
	})
	if switchErr != nil {
		c := agentResultCommand(q)
		c.Class, c.EffectState, c.Reason = "effect_unknown", "unknown", "branch_restore_unresolved"
		c.RemainingWork = "preserve checkout and reconcile branch restoration: " + switchErr.Error()
		return c, true, switchErr
	}
	if refusal == nil {
		return flow.SettleCommand{}, false, nil
	}
	if refusal.Target != d.IntegrationGitTarget || d.IntegrationGitTarget.BranchRef == "refs/heads/main" {
		c := agentResultCommand(q)
		c.Class, c.EffectState, c.Reason = "parked", "settled", "branch_restore_unavailable"
		c.RemainingWork = refusal.Error()
		return c, true, nil
	}
	target := d.IntegrationGitTarget
	target.BranchRef = "refs/heads/main"
	head, err := studio.ObserveIntegrationHead(ctx, target)
	if err != nil {
		c := agentResultCommand(q)
		c.Class, c.EffectState, c.Reason = "parked", "settled", "main_target_unavailable"
		c.RemainingWork = err.Error()
		return c, true, err
	}
	result, err := flow.CompleteDevelopmentMainFallbackResult(agentResultCommand(q), q, flow.IntegrationMainFallbackEvidence{IntegrationCandidateEvidence: candidate, Reservation: q.Integration.Identity, MainHead: head, Diagnostic: refusal.Error(), NotStarted: true})
	return result, true, err
}

// Reconcile an intent against its own owner-installed attempt, including after
// restart. Never choose a ref merely because the currently observed HEAD changed.
func (a *agentRuntime) publicationIntentTarget(ctx context.Context, intent flow.IntegrationIntent, configured studio.IntegrationGitTarget) (studio.IntegrationGitTarget, error) {
	if intent.Candidate.IntegrationBranchRef == configured.BranchRef {
		return configured, nil
	}
	if intent.Candidate.IntegrationBranchRef != "refs/heads/main" {
		return configured, studio.ErrConflict
	}
	q := intent.Request
	bundle, err := a.root.flow.QueryBundle(ctx, q.Project, q.Goal, 0)
	if err != nil {
		return configured, err
	}
	for _, task := range bundle.Tasks {
		if task.ID == q.Task && flow.WorkUsesMainIntegration(task.Workflow, q.WorkUnit) {
			configured.BranchRef = "refs/heads/main"
			return configured, nil
		}
	}
	return configured, studio.ErrConflict
}

// investigationDelegation preserves the current saved-target grant when the
// first main Prepare conflicts before its Gate can issue main access. Only the
// Flow-selected scope's ref may differ; revocation and policy checks still pass
// through Studio before a replacement grant is installed.
func (s *developmentSession) investigationDelegation(ctx context.Context, scope studio.ProcessDelegationScope) (studio.ProcessDelegation, error) {
	project, policy := string(s.config.API.Project), s.config.API.AuthorityRevision
	store := s.rt.agents.store
	current, err := store.ValidateTaskDelegation(ctx, project, policy, scope)
	if err == nil || !errors.Is(err, studio.ErrDelegationUnavailable) || scope.IntegrationGitTarget.BranchRef != "refs/heads/main" {
		return current, err
	}
	original, lookupErr := s.taskProcessScope(ctx, flow.GoalID(scope.Goal), flow.TaskID(scope.Task), "")
	if lookupErr != nil {
		return current, lookupErr
	}
	if original.IntegrationGitTarget.BranchRef == "refs/heads/main" {
		return current, err
	}
	main := original
	main.IntegrationGitTarget.BranchRef = "refs/heads/main"
	if studio.ProcessDelegationScopeDigest(main) != studio.ProcessDelegationScopeDigest(scope) {
		return current, err
	}
	if _, err = store.ValidateTaskDelegation(ctx, project, policy, original); err != nil {
		return current, err
	}
	caller := studio.ProcessCaller{Project: project, Principal: s.config.API.Principal, PolicyRevision: policy, Operator: true}
	if _, err = store.DevelopmentAccess(ctx, caller, scope); err != nil {
		return current, err
	}
	return store.ValidateTaskDelegation(ctx, project, policy, scope)
}
