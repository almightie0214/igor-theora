package studio

import (
	"context"
	"errors"
)

// PinIntegrationGitTarget is called only for operator-approved configuration.
// Reopening must reuse this pin, never silently re-pin a replacement directory.
func PinIntegrationGitTarget(ctx context.Context, key, repository, ref string) (IntegrationGitTarget, error) {
	target := IntegrationGitTarget{Key: key, Kind: "local", Repository: repository, Ref: ref}
	if key == "" {
		return target, errors.New("physical target key required")
	}
	identity, err := integrationDirectoryIdentity(repository)
	if err != nil {
		return target, err
	}
	target.Identity = identity
	return target, validateIntegrationRepository(ctx, target)
}

// ObserveIntegrationHead reads the direct publication ref, not a source alias.
// The expected H must be revalidated by Prepare after this read-only observation.
func ObserveIntegrationHead(ctx context.Context, target IntegrationGitTarget) (string, error) {
	if err := validateIntegrationRepository(ctx, target); err != nil {
		return "", err
	}
	return observeIntegrationRef(ctx, target)
}

func validateIntegrationSource(ctx context.Context, repository string, target IntegrationGitTarget) (string, error) {
	path, err := physicalDirectory(repository)
	if err != nil || path != repository {
		return "", errors.New("pinned physical source required")
	}
	top, err := gitPhysicalPath(ctx, repository, "--show-toplevel")
	if err != nil || top != repository {
		return "", errors.New("physical source checkout required")
	}
	common, err := gitPhysicalPath(ctx, repository, "--git-common-dir")
	if err != nil {
		return "", err
	}
	gitdir, err := gitPhysicalPath(ctx, repository, "--absolute-git-dir")
	if err != nil || gitdir != common {
		return "", errors.New("source must not be a linked worktree")
	}
	identity, err := integrationDirectoryIdentity(common)
	if err != nil {
		return "", err
	}
	if common == target.Repository || identity == target.Identity {
		return "", errors.New("source and target must be separate physical repositories")
	}
	return identity, nil
}

// Object imports precede checkout allocation, but never precede its lease check.
func prepareIntegrationHead(ctx context.Context, c CandidateCommand, a ImplementationArtifact, port WorktreeLeasePort) error {
	workspace := c.Workspace
	workspace.Base = a.Commit
	planned, _, err := planWorktree(ctx, workspace)
	if err != nil {
		return err
	}
	if port.Validate == nil {
		return errors.New("Flow workspace lease required")
	}
	if err = port.Validate(ctx, c.Workspace.Origin, planned.Path); err != nil {
		return err
	}
	before, err := validateIntegrationSource(ctx, c.Workspace.Repository, c.Target)
	if err != nil {
		return err
	}
	if err = transportIntegrationObjects(ctx, c.Target.Repository, c.Workspace.Repository, c.Workspace.Base); err != nil {
		return err
	}
	after, err := validateIntegrationSource(ctx, c.Workspace.Repository, c.Target)
	if err != nil {
		return err
	}
	if before != after {
		return errors.New("source replaced during head import")
	}
	return validateCandidateTarget(ctx, c)
}

func validatePreparedCandidateTarget(ctx context.Context, c CandidateCommand, a CandidateArtifact) error {
	if err := validateIntegrationCandidateLocation(ctx, c.Workspace.Repository, c.Target, a); err != nil {
		return err
	}
	return validateCandidateTarget(ctx, c)
}

func validateCandidateTarget(ctx context.Context, c CandidateCommand) error {
	if c.TargetRef != c.Target.Ref {
		return errors.New("candidate target ref mismatch")
	}
	head, err := ObserveIntegrationHead(ctx, c.Target)
	if err != nil {
		return err
	}
	if head != c.Workspace.Base {
		return errors.New("candidate target head changed; reprepare required")
	}
	return nil
}
