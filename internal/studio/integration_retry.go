package studio

import (
	"context"
	"errors"
)

// RetryIntegration re-observes the original intent, then checks current owner
// authority before attempting its same expected-old transaction. Neither a
// stored admission nor observation alone is sufficient. All returned evidence
// still belongs to the original effect, so preflight rejection is not NotStarted.
func RetryIntegration(ctx context.Context, c PublishIntegrationCommand) (IntegrationPublishEvidence, error) {
	a := c.Admission
	q := ReconcileIntegrationCommand{IntegrationGitTarget: c.IntegrationGitTarget, Intent: IntegrationRefIntent{
		Identity: a.Intent, Reservation: a.Reservation, Origin: a.Origin,
		IntegrationGitTargetKey: a.IntegrationGitTargetKey, IntegrationBranchRef: c.IntegrationGitTarget.BranchRef,
		Head: a.Head, Commit: a.Commit, Tree: a.Tree,
	}}
	out, err := ReconcileIntegration(ctx, q)
	if err != nil || out.Outcome != "expected_head" {
		return out, err
	}
	if c.ValidateAuthority == nil {
		return out, errors.New("current publication recovery authority required")
	}
	if err := c.ValidateAuthority(ctx); err != nil {
		return out, err
	}
	c.Admission.MutationAllowed = true
	out, err = ExecuteIntegration(ctx, c)
	// The original dispatch remains unknown even if this retry never dispatched.
	out.EffectState = "unknown"
	if out.Outcome == "head_changed" {
		out.Outcome = "ref_conflict"
	}
	return out, err
}

// ResolveIntegrationConflict excludes cooperating publication writers while the
// exact observation is accepted. A crash fence is never removed or adopted.
func ResolveIntegrationConflict(ctx context.Context, c PublishIntegrationCommand, resolve func(IntegrationPublishEvidence) error) (out IntegrationPublishEvidence, err error) {
	if c.ValidateAuthority == nil || resolve == nil {
		return out, errors.New("current conflict reconciliation authority required")
	}
	if err = validateIntegrationRepository(ctx, c.IntegrationGitTarget); err != nil {
		return out, err
	}
	release, err := acquireIntegrationCheckoutFence(c)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, release()) }()
	if err = c.ValidateAuthority(ctx); err != nil {
		return out, err
	}
	a := c.Admission
	out, err = ReconcileIntegration(ctx, ReconcileIntegrationCommand{IntegrationGitTarget: c.IntegrationGitTarget, Intent: IntegrationRefIntent{
		Identity: a.Intent, Reservation: a.Reservation, Origin: a.Origin,
		IntegrationGitTargetKey: a.IntegrationGitTargetKey, IntegrationBranchRef: c.IntegrationGitTarget.BranchRef,
		Head: a.Head, Commit: a.Commit, Tree: a.Tree,
	}})
	if err == nil && out.Outcome == "ref_conflict" {
		err = resolve(out)
	}
	return out, err
}
