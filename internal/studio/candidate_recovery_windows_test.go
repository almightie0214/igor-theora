//go:build windows && amd64

package studio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func interruptedPreparationFixture(t *testing.T, point string) (CandidateCommand, WorktreeReceipt, WorktreeLeasePort, string) {
	t.Helper()
	c, lease, _ := candidateFixture(t, "diverged")
	r, allocation, err := planWorktree(t.Context(), c.Workspace)
	if err != nil {
		t.Fatal(err)
	}
	slot := filepath.Join(allocation, "candidate")
	boundary := filepath.Join(slot, "artifact.json")
	if point == "receipt" {
		boundary = gitOwnerStepPath(slot, "prepare-pin", "receipt")
	}
	injected := false
	failing := WorktreeLeasePort{Validate: func(ctx context.Context, origin WorktreeOrigin, path string) error {
		if err := lease.Validate(ctx, origin, path); err != nil {
			return err
		}
		if _, err := os.Stat(boundary); err == nil {
			injected = true
			return ErrConflict
		}
		return nil
	}}
	if _, err = PrepareCandidate(t.Context(), c, failing); err == nil || !injected {
		t.Fatal("fixture missed actual preparation boundary", point, err)
	}
	r, _, err = readPreparationOwner(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(slot, "receipt.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("fixture unexpectedly has parent receipt", err)
	}
	for _, name := range []string{"prepare-merge-tree", "prepare-commit", "prepare-materialize"} {
		e, found, err := readGitOwnerStep(slot, name)
		if err != nil || !found || !e.Process.Activated || !e.Process.Exited || !e.Process.DescendantsCleared || !e.Process.DrainComplete {
			t.Fatal("fixture lacks exact native process evidence", name, e, err)
		}
	}
	return c, r, lease, slot
}

func TestCandidatePreparationRecoveryDoesNotRepeatMerge(t *testing.T) {
	for _, point := range []string{"materialized", "receipt"} {
		t.Run(point, func(t *testing.T) {
			c, r, lease, slot := interruptedPreparationFixture(t, point)
			before := snapshotCaptureGit(t, ImplementationCommand{Worktree: r}, slot)
			original, found, err := ReadCandidatePreparationCommand(t.Context(), c.Workspace.Origin, c.Workspace.GitRepository, c.Workspace.Root)
			if err != nil || !found || !reflect.DeepEqual(original, c) {
				t.Fatal("original H/command not recovered", original, err)
			}
			if observed, err := ObserveCandidatePreparation(t.Context(), original); err != nil || observed.EffectsSettled {
				t.Fatal("observation completed an unsealed preparation", observed, err)
			}
			ref, err := CompleteCandidatePreparation(t.Context(), original, lease)
			if err != nil {
				t.Fatal("bounded retention remainder failed", err)
			}
			observed, err := ObserveCandidatePreparation(t.Context(), original)
			if err != nil || !observed.EffectsSettled || observed.Reference != ref || observed.Failure != nil {
				t.Fatal("original candidate receipt not completed", observed, err)
			}
			after := snapshotCaptureGit(t, ImplementationCommand{Worktree: r}, slot)
			assertPreparationNativeUnchanged(t, before, after, point)
		})
	}
}

func assertPreparationNativeUnchanged(t *testing.T, before, after captureGitSnapshot, point string) {
	t.Helper()
	if before.Head != after.Head || before.Index != after.Index {
		t.Fatal("recovery repeated materialization or changed M")
	}
	for name, digest := range before.Native {
		if after.Native[name] != digest {
			t.Fatal("completed native operation changed", name)
		}
	}
	if point == "receipt" && !reflect.DeepEqual(before, after) {
		t.Fatal("lost parent receipt repeated Git/ref mutation")
	}
}

func TestCandidatePreparationUnknownChildPreservesRemainder(t *testing.T) {
	c, r, lease, slot := interruptedPreparationFixture(t, "materialized")
	path := gitOwnerStepPath(slot, "prepare-materialize", "receipt")
	if err := os.Rename(path, path+".lost"); err != nil {
		t.Fatal(err)
	}
	before := snapshotCaptureGit(t, ImplementationCommand{Worktree: r}, slot)
	observed, err := ObserveCandidatePreparation(t.Context(), c)
	if err != nil || observed.EffectsSettled || observed.Remaining != "native_git_unknown" {
		t.Fatal("missing native receipt treated as no child", observed, err)
	}
	if _, err = CompleteCandidatePreparation(t.Context(), c, lease); !errors.Is(err, ErrGitOwnerUnknown) {
		t.Fatal("unproven Git completion was dispatched", err)
	}
	if after := snapshotCaptureGit(t, ImplementationCommand{Worktree: r}, slot); !reflect.DeepEqual(before, after) {
		t.Fatal("unknown child altered Git or its original records")
	}
}

func TestCandidatePreparationObservationDoesNotRefreshTargetHead(t *testing.T) {
	c, lease, implementation := candidateFixture(t, "diverged")
	ref, err := PrepareCandidate(t.Context(), c, lease)
	if err != nil {
		t.Fatal(err)
	}
	// Move only this disposable target after a completed owner receipt.
	worktreeGit(t, c.IntegrationGitTarget.GitRepository, "update-ref", c.IntegrationBranchRef, implementation.Worktree.BaseCommit, c.Workspace.BaseCommit)
	before := worktreeGit(t, c.IntegrationGitTarget.GitRepository, "rev-parse", c.IntegrationBranchRef)
	if strings.TrimSpace(before) == c.Workspace.BaseCommit {
		t.Fatal("fixture did not move the physical target")
	}
	stored, found, err := ReadCandidatePreparationCommand(t.Context(), c.Workspace.Origin, c.Workspace.GitRepository, c.Workspace.Root)
	if err != nil || !found || stored.Workspace.BaseCommit != c.Workspace.BaseCommit {
		t.Fatal("read replaced the original expected H", stored, err)
	}
	observed, err := ObserveCandidatePreparation(t.Context(), stored)
	if err != nil || !observed.EffectsSettled || observed.Reference != ref {
		t.Fatal("immutable receipt observation required current H", observed, err)
	}
	again, err := CompleteCandidatePreparation(t.Context(), stored, WorktreeLeasePort{})
	if err != nil || again != ref {
		t.Fatal("receipt-only replay performed a new effect", err)
	}
	if after := worktreeGit(t, c.IntegrationGitTarget.GitRepository, "rev-parse", c.IntegrationBranchRef); before != after {
		t.Fatal("observation mutated the target")
	}
}

func TestCandidateFailureForeignLockRemainsUnsettled(t *testing.T) {
	c, lease, _ := candidateFixture(t, "fast-forward")
	r, err := AllocateWorktree(t.Context(), c.Workspace, lease)
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(r.GitDir, "index.lock")
	if err = os.WriteFile(lock, []byte("foreign Git writer"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = PrepareCandidate(t.Context(), c, lease)
	var failure *PreparationFailure
	if !errors.As(err, &failure) {
		t.Fatal(err)
	}
	observed, err := ObserveCandidatePreparation(t.Context(), c)
	if err != nil || observed.Failure == nil || observed.EffectsSettled || observed.Reference != (CandidateReference{}) {
		t.Fatal("foreign lock promoted to settled candidate", observed, err)
	}
	if _, err = CompleteCandidatePreparation(t.Context(), c, lease); !errors.As(err, &failure) {
		t.Fatal("failed preparation became candidate success", err)
	}
	raw, err := os.ReadFile(lock)
	if err != nil || string(raw) != "foreign Git writer" {
		t.Fatal("owner recovery touched foreign lock", err)
	}
}
