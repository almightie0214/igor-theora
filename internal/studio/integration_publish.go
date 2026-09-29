package studio

import (
	"context"
	"errors"
	"fmt"
)

// IntegrationGitTarget is operator-pinned Studio configuration, not a model
// argument or a remote name resolved through mutable Git configuration. Bootstrap
// supports local bare repositories; unimplemented transports fail before mutation.
type IntegrationGitTarget struct {
	RepositoryRefKey string
	Kind             string
	GitRepository    string
	BranchRef        string
	Identity         string // Persistent physical directory identity from operator pinning.
}

// PublishIntegrationAdmission is normalized from Flow's fresh durable intent by
// trusted composition. It is one-shot authority, never reconstructed from a query
// or persisted receipt. Gate/verdict acceptance remains exclusively Flow-owned.
type PublishIntegrationAdmission struct {
	MutationAllowed                                      bool
	Intent, Reservation, IntegrationGitTargetKey         string
	Origin                                               WorktreeOrigin
	Candidate                                            CandidateReference
	Head, Commit, Tree, ImplementationCommit, PrepareRun string
}

type PublishIntegrationCommand struct {
	SourceGitRepository  string
	IntegrationGitTarget IntegrationGitTarget
	Admission            PublishIntegrationAdmission
	ValidateAuthority    func(context.Context) error
}

// IntegrationPublishEvidence records a ref update acknowledgement or read-only
// confirmation, not Task success. Once dispatched, failure is conservatively
// unknown; reconciliation needs a fresh owner authority check before a retry.
type IntegrationPublishEvidence struct {
	Intent, Reservation        string
	Origin                     WorktreeOrigin
	IntegrationGitTarget       IntegrationGitTarget
	ExpectedHead, Commit, Tree string
	Outcome, EffectState       string
	RefConfirmed               bool
	ObservedHead               string
	Diagnostic                 string
}

// PublishIntegration is an internal Git executor, not a Tool or scheduler. The
// caller consumes Flow's fresh admission exactly once and retains returned effect
// evidence even on error. It holds no DB transaction or lifecycle mutex here.
func PublishIntegration(ctx context.Context, c PublishIntegrationCommand) (IntegrationPublishEvidence, error) {
	a := c.Admission
	out := IntegrationPublishEvidence{Intent: a.Intent, Reservation: a.Reservation, Origin: a.Origin, IntegrationGitTarget: c.IntegrationGitTarget, ExpectedHead: a.Head, Commit: a.Commit, Tree: a.Tree, Outcome: "rejected", EffectState: "not_started"}
	if err := validatePublishIntegration(ctx, c); err != nil {
		return out, err
	}
	head, err := worktreeCommand(ctx, c.IntegrationGitTarget.GitRepository, "rev-parse", "--verify", c.IntegrationGitTarget.BranchRef)
	if err != nil {
		return out, err
	}
	if head != a.Head {
		out.Outcome, out.ObservedHead = "head_changed", head
		return out, errors.New("integration target head changed")
	}
	// The read above is diagnostic only. The old OID is checked again under Git's
	// ref transaction lock, including no-op M == H. Never merge or reset here.
	out.Outcome, out.EffectState = "unknown", "unknown"
	raw, err := updateIntegrationRef(ctx, c)
	out.Diagnostic = raw
	if err != nil {
		return out, fmt.Errorf("integration ref update requires reconciliation: %w: %s", err, raw)
	}
	out.Outcome = "update_acknowledged"
	return out, nil
}

func validatePublishIntegration(ctx context.Context, c PublishIntegrationCommand) error {
	a := c.Admission
	if !a.MutationAllowed || a.Intent == "" || a.Reservation == "" || a.IntegrationGitTargetKey != c.IntegrationGitTarget.RepositoryRefKey {
		return errors.New("fresh Flow integration admission and pinned target required")
	}
	if c.IntegrationGitTarget.Kind != "local" {
		return errors.New("Git transport lacks expected-old guarantee; publication disabled")
	}
	if err := validateIntegrationRepository(ctx, c.IntegrationGitTarget); err != nil {
		return err
	}
	candidate, err := ReadCandidate(ctx, c.SourceGitRepository, a.Candidate)
	if err != nil {
		return err
	}
	if err = validateIntegrationCandidateLocation(ctx, c.SourceGitRepository, c.IntegrationGitTarget, candidate); err != nil {
		return err
	}
	if err = validatePublishCandidate(ctx, c, candidate); err != nil {
		return err
	}
	// Objects must already be retained at the local target. Object transfer is a
	// separate Studio transport concern; no implicit fetch or credential fallback.
	for _, repo := range []string{c.SourceGitRepository, c.IntegrationGitTarget.GitRepository} {
		if err := validateIntegrationObjectStore(ctx, repo); err != nil {
			return err
		}
		tree, err := worktreeCommand(ctx, repo, "rev-parse", "--verify", a.Commit+"^{tree}")
		if err != nil || tree != a.Tree {
			return errors.New("integration exact tree unavailable or changed")
		}
		if _, err = worktreeCommand(ctx, repo, "merge-base", "--is-ancestor", a.Head, a.Commit); err != nil {
			return errors.New("integration must preserve H to M ancestry")
		}
	}
	_, err = worktreeCommand(ctx, c.IntegrationGitTarget.GitRepository, "rev-list", "--objects", "--missing=error", a.Commit)
	return err
}

func validatePublishCandidate(ctx context.Context, c PublishIntegrationCommand, candidate CandidateArtifact) error {
	a, p, o := c.Admission, candidate.Preparation, c.Admission.Origin
	if candidate.IntegrationBranchRef != c.IntegrationGitTarget.BranchRef || candidate.Head != a.Head || candidate.Commit != a.Commit || candidate.Tree != a.Tree {
		return errors.New("integration candidate binding mismatch")
	}
	if p.Project != o.Project || p.Goal != o.Goal || p.Task != o.Task || p.RunID != a.PrepareRun {
		return errors.New("integration candidate provenance mismatch")
	}
	if o.RunID == "" || o.RunID == p.RunID || o.ClaimToken == "" || o.Epoch == 0 {
		return errors.New("distinct claimed Publish Run required")
	}
	implementation, err := ReadImplementation(ctx, c.SourceGitRepository, candidate.Implementation)
	if err != nil {
		return err
	}
	if implementation.Commit != a.ImplementationCommit {
		return errors.New("integration implementation binding mismatch")
	}
	return nil
}
