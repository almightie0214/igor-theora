package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

func preparationFailureRef(ref PreparationFailureReference) string {
	return fmt.Sprintf("refs/studio/preparation-failures/%x", ref.Digest)
}

// The diagnostic graph is never checked out or retained as a valid candidate.
// It keeps H/C and merge-generated blobs reachable even after target changes.
func retainPreparationFailure(ctx context.Context, repo, slot string, e PreparationFailureEvidence) (PreparationFailureReference, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	var ref PreparationFailureReference
	commit, err := retainFailureGraph(ctx, repo, e)
	if err != nil {
		return ref, err
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return ref, err
	}
	ref.Digest = sha256.Sum256(raw)
	cmd := newWorktreeGitCommand(ctx, repo, "-c", "core.fsync=loose-object,reference", "-c", "core.fsyncMethod=fsync", "mktag")
	cmd.Stdin = strings.NewReader(candidateTag(CandidateArtifact{Commit: commit}, raw) + "\n")
	out, err := runWorktreeGit(cmd)
	if err != nil {
		return ref, fmt.Errorf("retain diagnostic tag: %w: %s", err, out)
	}
	ref.Object = strings.TrimSpace(string(out))
	if !exactGitOID(ref.Object) {
		return ref, errors.New("invalid failure tag")
	}
	if _, err = worktreeCommand(ctx, repo, "-c", "core.fsync=loose-object,reference", "-c", "core.fsyncMethod=fsync", "update-ref", "--no-deref", preparationFailureRef(ref), ref.Object, strings.Repeat("0", len(ref.Object))); err != nil {
		return ref, err
	}
	return ref, writeCandidateRecord(filepath.Join(slot, "failure.json"), ref)
}

func retainFailureGraph(ctx context.Context, repo string, e PreparationFailureEvidence) (string, error) {
	tree := e.ConflictTree
	if tree == "" {
		var err error
		tree, err = worktreeCommand(ctx, repo, "rev-parse", e.Head+"^{tree}")
		if err != nil {
			return "", err
		}
	}
	if len(e.Conflicts) > 0 {
		var objects strings.Builder
		fmt.Fprintf(&objects, "040000 tree %s\tresult\x00", tree)
		for i, entry := range e.Conflicts {
			// Gitlinks are retained by H/C as links, not local blob objects.
			if entry.Mode != "160000" {
				fmt.Fprintf(&objects, "100644 blob %s\tstage-%d\x00", entry.Object, i)
			}
		}
		cmd := newWorktreeGitCommand(ctx, repo, "mktree", "-z")
		cmd.Stdin = strings.NewReader(objects.String())
		out, err := runWorktreeGit(cmd)
		if err != nil {
			return "", fmt.Errorf("retain conflict stages: %w: %s", err, out)
		}
		tree = strings.TrimSpace(string(out))
	}
	cmd := newWorktreeGitCommand(ctx, repo, "-c", "core.fsync=loose-object", "-c", "core.fsyncMethod=fsync", "commit-tree", tree, "-p", e.Head, "-p", e.ImplementationCommit)
	cmd.Env = append(cmd.Env, "GIT_AUTHOR_NAME=Studio", "GIT_AUTHOR_EMAIL=studio@localhost", "GIT_COMMITTER_NAME=Studio", "GIT_COMMITTER_EMAIL=studio@localhost", "GIT_AUTHOR_DATE=@0 +0000", "GIT_COMMITTER_DATE=@0 +0000")
	cmd.Stdin = strings.NewReader("Studio quarantined preparation evidence\n")
	out, err := runWorktreeGit(cmd)
	if err != nil {
		return "", fmt.Errorf("retain diagnostic graph: %w: %s", err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

// ReadPreparationFailure reads a sealed receipt without replaying effects or
// requiring an unchanged checkout/target. It grants no workspace lease.
func ReadPreparationFailure(ctx context.Context, c CandidateCommand) (PreparationFailureEvidence, error) {
	var e PreparationFailureEvidence
	r, _, err := planWorktree(ctx, c.Workspace)
	if err != nil {
		return e, err
	}
	slot := filepath.Join(filepath.Dir(r.Path), "candidate")
	physical, err := physicalDirectory(slot)
	if err != nil || physical != slot {
		return e, errors.New("candidate failure directory replaced")
	}
	var intent CandidateCommand
	raw, err := os.ReadFile(filepath.Join(slot, "intent.json"))
	if err != nil || json.Unmarshal(raw, &intent) != nil || !reflect.DeepEqual(c, intent) {
		return e, errors.New("failure intent mismatch")
	}
	var ref PreparationFailureReference
	raw, err = os.ReadFile(filepath.Join(slot, "failure.json"))
	if err != nil || json.Unmarshal(raw, &ref) != nil {
		return e, errors.New("failure receipt incomplete; reconciliation required")
	}
	e, err = ReadPreparationFailureReference(ctx, r.GitRepository, ref)
	if err != nil {
		return e, err
	}
	if err = validateFailureCommand(e, c, r); err != nil {
		return PreparationFailureEvidence{}, err
	}
	return e, nil
}

func validateFailureCommand(e PreparationFailureEvidence, c CandidateCommand, r WorktreeReceipt) error {
	if e.Head != c.Workspace.BaseCommit || e.IntegrationBranchRef != c.IntegrationBranchRef || e.Implementation != c.Implementation || e.Strategy != c.Strategy || e.Workspace.Origin != c.Workspace.Origin || e.Workspace.Path != r.Path {
		return ErrConflict
	}
	return nil
}

// ReadPreparationFailureReference consumes the immutable executor reference from
// an approved repository, independently of mutable local allocation receipts.
func ReadPreparationFailureReference(ctx context.Context, repo string, ref PreparationFailureReference) (PreparationFailureEvidence, error) {
	var e PreparationFailureEvidence
	if !exactGitOID(ref.Object) {
		return e, errors.New("invalid failure reference")
	}
	pin, err := worktreeCommand(ctx, repo, "rev-parse", "--verify", preparationFailureRef(ref))
	if err != nil || pin != ref.Object {
		return e, errors.New("failure retention ref mismatch")
	}
	sym := newWorktreeGitCommand(ctx, repo, "symbolic-ref", "--quiet", "--no-recurse", preparationFailureRef(ref))
	status, _ := runPreparationGit(sym, "symbolic-ref")
	if status.ExitCode != 1 {
		return e, errors.New("failure retention ref is not direct")
	}
	tag, err := worktreeCommand(ctx, repo, "cat-file", "tag", ref.Object)
	if err != nil {
		return e, err
	}
	raw, err := implementationTagPayload(tag)
	if err != nil || sha256.Sum256(raw) != ref.Digest || json.Unmarshal(raw, &e) != nil {
		return PreparationFailureEvidence{}, errors.New("failure evidence digest mismatch")
	}
	if err = validatePreparationFailure(ctx, repo, ref, tag, raw, e); err != nil {
		return PreparationFailureEvidence{}, err
	}
	return e, nil
}

func validatePreparationFailure(ctx context.Context, repo string, ref PreparationFailureReference, tag string, raw []byte, e PreparationFailureEvidence) error {
	canonical, err := json.Marshal(e)
	if err != nil || string(canonical) != string(raw) || e.Preparation != candidateProvenance(e.Workspace) || e.Effect != "quarantined" {
		return errors.New("invalid failure evidence")
	}
	implementation, err := ReadImplementation(ctx, repo, e.Implementation)
	if err != nil || implementation.Commit != e.ImplementationCommit {
		return errors.New("invalid failure implementation")
	}
	commit, err := worktreeCommand(ctx, repo, "rev-parse", ref.Object+"^{commit}")
	if err != nil || candidateTag(CandidateArtifact{Commit: commit}, raw) != tag {
		return errors.New("invalid failure tag graph")
	}
	parents, err := worktreeCommand(ctx, repo, "show", "-s", "--format=%P", commit)
	wantParents := e.Head + " " + e.ImplementationCommit
	if e.Head == e.ImplementationCommit {
		wantParents = e.Head
	}
	if err != nil || parents != wantParents {
		return errors.New("invalid failure parents")
	}
	if err = validateFailureKind(e); err != nil {
		return err
	}
	_, err = worktreeCommand(ctx, repo, "rev-list", "--objects", "--missing=error", ref.Object)
	return err
}

func validateFailureKind(e PreparationFailureEvidence) error {
	if e.Kind == "integration_conflict" {
		_, parsed := parseCandidateMerge(e.Git, errors.New("exit 1"), false)
		var conflict *preparationGitError
		if !errors.As(parsed, &conflict) || conflict.conflictTree == "" || conflict.conflictTree != e.ConflictTree || !reflect.DeepEqual(conflict.conflicts, e.Conflicts) || !reflect.DeepEqual(conflict.messages, e.Messages) {
			return errors.New("invalid conflict evidence")
		}
	} else if e.Kind != "operational_failure" {
		return errors.New("invalid failure kind")
	}
	return nil
}
