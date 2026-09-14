package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"strings"
)

func candidateRef(ref CandidateReference) string {
	return fmt.Sprintf("refs/studio/candidates/%x", ref.Digest)
}

func candidateTag(a CandidateArtifact, raw []byte) string {
	return "object " + a.Commit + "\ntype commit\ntag studio-candidate\ntagger Studio <studio@localhost> 0 +0000\n\n" + string(raw)
}

func rejectSymbolicCandidatePin(ctx context.Context, repo string, ref CandidateReference) error {
	cmd := newWorktreeGitCommand(ctx, repo, "symbolic-ref", "--quiet", "--no-recurse", candidateRef(ref))
	out, err := runWorktreeGit(cmd)
	if err == nil {
		return errors.New("symbolic candidate retention ref rejected")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil
	}
	return fmt.Errorf("inspect candidate retention ref: %w: %s", err, out)
}

// Retention is create-only and indefinite, like implementation retention. M keeps
// H/C and their merge bases reachable; the implementation's own pin retains its
// provenance tag. No release API or published ref mutation is exposed.
func retainCandidate(ctx context.Context, repo string, a CandidateArtifact) (CandidateReference, error) {
	raw, err := json.Marshal(a)
	if err != nil {
		return CandidateReference{}, err
	}
	ref := CandidateReference{Digest: sha256.Sum256(raw)}
	cmd := newWorktreeGitCommand(ctx, repo, "-c", "core.fsync=loose-object,reference", "-c", "core.fsyncMethod=fsync", "mktag")
	cmd.Stdin = strings.NewReader(candidateTag(a, raw) + "\n")
	out, err := runWorktreeGit(cmd)
	if err != nil {
		return CandidateReference{}, fmt.Errorf("retain candidate tag: %w: %s", err, out)
	}
	ref.Object = strings.TrimSpace(string(out))
	if !exactGitOID(ref.Object) {
		return CandidateReference{}, errors.New("invalid candidate tag object")
	}
	if err = rejectSymbolicCandidatePin(ctx, repo, ref); err != nil {
		return CandidateReference{}, err
	}
	_, pinErr := worktreeCommand(ctx, repo, "-c", "core.fsync=loose-object,reference", "-c", "core.fsyncMethod=fsync", "update-ref", "--no-deref", candidateRef(ref), ref.Object, strings.Repeat("0", len(ref.Object)))
	if _, err = ReadCandidate(ctx, repo, ref); err != nil {
		return CandidateReference{}, errors.Join(pinErr, err)
	}
	return ref, nil
}

// ReadCandidate needs only the approved repository and content-addressed reference,
// not a live checkout or Store. It verifies canonical metadata and exact Git graph.
func ReadCandidate(ctx context.Context, repo string, ref CandidateReference) (CandidateArtifact, error) {
	var a CandidateArtifact
	if !exactGitOID(ref.Object) {
		return a, errors.New("invalid candidate reference")
	}
	if err := rejectSymbolicCandidatePin(ctx, repo, ref); err != nil {
		return a, err
	}
	pin, err := worktreeCommand(ctx, repo, "rev-parse", "--verify", candidateRef(ref))
	if err != nil || pin != ref.Object {
		return a, errors.New("candidate retention ref missing or changed")
	}
	tag, err := worktreeCommand(ctx, repo, "cat-file", "tag", ref.Object)
	if err != nil {
		return a, err
	}
	raw, err := implementationTagPayload(tag)
	if err != nil || sha256.Sum256(raw) != ref.Digest || json.Unmarshal(raw, &a) != nil {
		return CandidateArtifact{}, errors.New("candidate content digest mismatch")
	}
	canonical, err := json.Marshal(a)
	if err != nil || candidateTag(a, canonical) != tag {
		return CandidateArtifact{}, errors.New("noncanonical candidate evidence")
	}
	if err = validateCandidateArtifact(ctx, repo, a); err != nil {
		return CandidateArtifact{}, err
	}
	return a, nil
}

func validateCandidateIdentity(ctx context.Context, repo string, a CandidateArtifact) error {
	if !exactGitOID(a.Head) || !exactGitOID(a.Commit) || !exactGitOID(a.Tree) || a.Strategy != CandidateStrategy || a.GitVersion == "" || !strings.HasPrefix(a.IntegrationBranchRef, "refs/heads/") {
		return errors.New("invalid candidate identity")
	}
	if a.IntegrationGitTarget.Kind != "local" || a.IntegrationGitTarget.RepositoryRefKey == "" || a.IntegrationGitTarget.Identity == "" || a.IntegrationGitTarget.GitRepository == "" || a.IntegrationGitTarget.BranchRef != a.IntegrationBranchRef || a.SourceGitRepository == "" || a.SourceIdentity == "" {
		return errors.New("candidate physical repository binding required")
	}
	_, err := worktreeCommand(ctx, repo, "check-ref-format", a.IntegrationBranchRef)
	return err
}

func validateCandidateArtifact(ctx context.Context, repo string, a CandidateArtifact) error {
	if err := validateCandidateIdentity(ctx, repo, a); err != nil {
		return err
	}
	implementation, err := ReadImplementation(ctx, repo, a.Implementation)
	if err != nil {
		return err
	}
	p, source := a.Preparation, implementation.Provenance
	if p.Project != source.Project || p.Goal != source.Goal || p.Task != source.Task || p.RunID == source.RunID || p.Epoch <= 0 {
		return errors.New("invalid candidate preparation lineage")
	}
	for _, value := range []string{p.Node, p.RunID, p.WorktreeOwner} {
		if !validKey(value) {
			return errors.New("invalid candidate preparation identity")
		}
	}
	bases, kind, err := candidateAncestry(ctx, repo, a.Head, implementation.Commit)
	if err != nil || kind != a.Kind || !reflect.DeepEqual(bases, a.MergeBases) {
		return errors.New("candidate ancestry mismatch")
	}
	if err = validateCandidateCommit(ctx, repo, a, implementation.Commit); err != nil {
		return err
	}
	_, err = worktreeCommand(ctx, repo, "rev-list", "--objects", "--missing=error", a.Commit)
	return err
}

func validateCandidateCommit(ctx context.Context, repo string, a CandidateArtifact, implementation string) error {
	switch a.Kind {
	case "no_op":
		if a.Commit != a.Head {
			return errors.New("candidate no-op commit mismatch")
		}
	case "fast_forward":
		if a.Commit != implementation {
			return errors.New("candidate fast-forward commit mismatch")
		}
	case "merge":
		parents, err := worktreeCommand(ctx, repo, "show", "-s", "--format=%P", a.Commit)
		if err != nil || parents != a.Head+" "+implementation {
			return errors.New("candidate merge parents mismatch")
		}
	default:
		return errors.New("invalid candidate merge kind")
	}
	tree, err := worktreeCommand(ctx, repo, "rev-parse", "--verify", a.Commit+"^{tree}")
	if err != nil || tree != a.Tree {
		return errors.New("candidate tree mismatch")
	}
	return rejectImplementationGitlinks(ctx, repo, a.Commit)
}
