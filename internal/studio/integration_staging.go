package studio

import (
	"context"
	"errors"
)

// StageIntegrationCommand transports retained candidate objects only. It has no
// Flow admission/mutation capability and cannot publish or confirm a Task.
// Caller holds the target preparation reservation and approved source lease.
type StageIntegrationCommand struct {
	Repository string
	Target     IntegrationGitTarget
	Candidate  CandidateReference
}

func StageIntegrationCandidate(ctx context.Context, c StageIntegrationCommand) error {
	a, err := ReadCandidate(ctx, c.Repository, c.Candidate)
	if err != nil {
		return err
	}
	if err = validateIntegrationCandidateLocation(ctx, c.Repository, c.Target, a); err != nil {
		return err
	}
	before, err := ObserveIntegrationHead(ctx, c.Target)
	if err != nil {
		return err
	}
	if before != a.Head {
		return errors.New("integration target head changed; reprepare required")
	}
	if err = transportIntegrationObjects(ctx, c.Repository, c.Target.Repository, a.Commit); err != nil {
		return err
	}
	if err = validateIntegrationCandidateLocation(ctx, c.Repository, c.Target, a); err != nil {
		return err
	}
	after, err := ObserveIntegrationHead(ctx, c.Target)
	if err != nil {
		return err
	}
	if after != before {
		return errors.New("integration target changed during object staging; reprepare required")
	}
	return validateIntegrationClosure(ctx, c.Target.Repository, a.Commit, a.Tree)
}

func validateIntegrationCandidateLocation(ctx context.Context, repository string, target IntegrationGitTarget, a CandidateArtifact) error {
	if a.Target != target || a.TargetRef != target.Ref || a.SourceRepository != repository {
		return errors.New("candidate physical source/target binding mismatch")
	}
	if err := validateIntegrationRepository(ctx, target); err != nil {
		return err
	}
	identity, err := validateIntegrationSource(ctx, repository, target)
	if err != nil {
		return err
	}
	if identity != a.SourceIdentity {
		return errors.New("candidate source repository replaced")
	}
	return nil
}
