package studio

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func workspaceOperationCommand(r WorktreeReceipt) WorkspaceOperationCommand {
	return WorkspaceOperationCommand{Origin: r.Origin, Repository: r.GitRepository, Root: filepath.Dir(filepath.Dir(r.Path))}
}

func TestWorkspaceOperationResumesOriginalAllocation(t *testing.T) {
	for _, state := range []string{"intent", "branch", "registered"} {
		t.Run(state, func(t *testing.T) {
			ctx := context.Background()
			intent, lease := incompleteWorktree(t, state)
			command := workspaceOperationCommand(intent)
			intentPath := filepath.Join(filepath.Dir(intent.Path), "intent.json")
			before, err := os.ReadFile(intentPath)
			if err != nil {
				t.Fatal(err)
			}
			indexBefore := stageWorkspaceRecoveryFiles(t, intent.Path, state)
			observed := observeUnsealedWorkspaceOperation(t, command, intent.Path)
			checks := 0
			original := lease.Validate
			lease.Validate = func(ctx context.Context, origin WorktreeOrigin, path string) error {
				checks++
				return original(ctx, origin, path)
			}
			completed, err := ReconcileWorkspaceOperation(ctx, command, observed.Digest, lease)
			if err != nil || completed.State != WorkspaceOperationCompleted || completed.Receipt == nil || checks < 2 {
				t.Fatal(completed, checks, err)
			}
			if completed.Receipt.Origin != intent.Origin || completed.Receipt.Path != intent.Path {
				t.Fatal("original allocation changed", completed)
			}
			again, err := ReconcileWorkspaceOperation(ctx, command, observed.Digest, WorktreeLeasePort{})
			if err != nil || again.Digest != completed.Digest || *again.Receipt != *completed.Receipt {
				t.Fatal("lost-response replay required new mutation authority", again, err)
			}
			assertWorkspaceOperationFiles(t, *completed.Receipt, before, indexBefore, state)
		})
	}
}

func observeUnsealedWorkspaceOperation(t *testing.T, command WorkspaceOperationCommand, path string) WorkspaceOperationObservation {
	t.Helper()
	observed, err := ObserveWorkspaceOperation(context.Background(), command)
	if err != nil || observed.State != WorkspaceOperationIncomplete || observed.Intent == nil || observed.Receipt != nil {
		t.Fatal(observed, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "receipt.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("observation wrote a receipt", err)
	}
	return observed
}

func stageWorkspaceRecoveryFiles(t *testing.T, path, state string) []byte {
	t.Helper()
	if state != "registered" {
		return nil
	}
	candidateWrite(t, path, "source.txt", "dirty")
	candidateWrite(t, path, "untracked", "keep")
	worktreeGit(t, path, "add", "source.txt")
	gitDir, err := gitPhysicalPath(context.Background(), path, "--absolute-git-dir")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(gitDir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func assertWorkspaceOperationFiles(t *testing.T, receipt WorktreeReceipt, before, indexBefore []byte, state string) {
	t.Helper()
	after, err := os.ReadFile(filepath.Join(filepath.Dir(receipt.Path), "intent.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("intent rewritten", err)
	}
	if state == "registered" {
		assertRecoveredDirtyFiles(t, receipt.Path)
		indexAfter, err := os.ReadFile(filepath.Join(receipt.GitDir, "index"))
		if err != nil || !bytes.Equal(indexBefore, indexAfter) {
			t.Fatal("recovery changed staged index bytes", err)
		}
	}
	if list := worktreeGit(t, receipt.GitRepository, "worktree", "list", "--porcelain"); strings.Count(list, "worktree ") != 2 {
		t.Fatal("duplicate allocation", list)
	}
}

func TestWorkspaceOperationUnknownDoesNotAllocate(t *testing.T) {
	c, _ := worktreeFixture(t)
	command := WorkspaceOperationCommand{Origin: c.Origin, Repository: c.GitRepository, Root: c.Root}
	observed, err := ObserveWorkspaceOperation(context.Background(), command)
	if err != nil || observed.State != WorkspaceOperationUnknown || observed.Intent != nil || observed.Receipt != nil {
		t.Fatal(observed, err)
	}
	called := false
	_, err = ReconcileWorkspaceOperation(context.Background(), command, observed.Digest, WorktreeLeasePort{Validate: func(context.Context, WorktreeOrigin, string) error {
		called = true
		return nil
	}})
	if err == nil || called {
		t.Fatal("missing intent became mutation authority", called, err)
	}
	entries, err := os.ReadDir(c.Root)
	if err != nil || len(entries) != 0 {
		t.Fatal("unknown operation created allocation", entries, err)
	}
}

func TestWorkspaceOperationRechecksAuthorityBeforeSeal(t *testing.T) {
	ctx := context.Background()
	intent, lease := incompleteWorktree(t, "branch")
	command := workspaceOperationCommand(intent)
	observed, err := ObserveWorkspaceOperation(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ReconcileWorkspaceOperation(ctx, command, observed.Digest, WorktreeLeasePort{}); err == nil {
		t.Fatal("source digest granted mutation authority")
	}
	checks := 0
	denied := WorktreeLeasePort{Validate: func(context.Context, WorktreeOrigin, string) error {
		checks++
		if checks == 3 {
			return ErrConflict
		}
		return nil
	}}
	if _, err = ReconcileWorkspaceOperation(ctx, command, observed.Digest, denied); err == nil || checks != 3 {
		t.Fatal("expired seal authority accepted", checks, err)
	}
	if _, err = os.Stat(filepath.Join(filepath.Dir(intent.Path), "receipt.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unauthorized receipt sealed", err)
	}
	completed, err := ReconcileWorkspaceOperation(ctx, command, observed.Digest, lease)
	if err != nil || completed.State != WorkspaceOperationCompleted {
		t.Fatal("retained registration could not finish", completed, err)
	}
}

func TestWorkspaceOperationRejectsChangedSourceBeforeMutation(t *testing.T) {
	ctx := context.Background()
	intent, lease := incompleteWorktree(t, "branch")
	command := workspaceOperationCommand(intent)
	observed, err := ObserveWorkspaceOperation(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	stale := observed.Digest
	stale[0] ^= 1
	if _, err = ReconcileWorkspaceOperation(ctx, command, stale, lease); err == nil {
		t.Fatal("stale observation authorized mutation")
	}
	path := filepath.Join(filepath.Dir(intent.Path), "intent.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lease.Validate = func(context.Context, WorktreeOrigin, string) error {
		return os.WriteFile(path, append(raw, '\n'), 0600)
	}
	if _, err = ReconcileWorkspaceOperation(ctx, command, observed.Digest, lease); err == nil {
		t.Fatal("source replaced during authority check")
	}
	if _, err = os.Stat(intent.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("changed source received Git effects", err)
	}
}

func TestWorkspaceOperationRetainedFixPreservesAllocationOrigin(t *testing.T) {
	ctx := context.Background()
	c, lease := worktreeFixture(t)
	retained, err := AllocateWorktree(ctx, c, lease)
	if err != nil {
		t.Fatal(err)
	}
	command := workspaceOperationCommand(retained)
	command.Origin.WorkUnit, command.Origin.RunID, command.Origin.ClaimToken = "fix", "fix-run", "fix-claim"
	command.Retained = &retained
	observed, err := ObserveWorkspaceOperation(ctx, command)
	if err != nil || observed.State != WorkspaceOperationCompleted || observed.Receipt == nil || *observed.Receipt != retained {
		t.Fatal(observed, err)
	}
	if _, err = ReconcileWorkspaceOperation(ctx, command, observed.Digest, WorktreeLeasePort{}); err != nil {
		t.Fatal("retained Fix lookup requested allocation permission", err)
	}
	stale := observed.Digest
	stale[0] ^= 1
	if _, err = ReconcileWorkspaceOperation(ctx, command, stale, WorktreeLeasePort{}); err == nil {
		t.Fatal("completed lookup accepted an unrelated observed source")
	}
	bad := command
	bad.Origin.Task = "foreign-task"
	if _, err = ObserveWorkspaceOperation(ctx, bad); err == nil {
		t.Fatal("foreign task adopted retained allocation")
	}
	if err = os.WriteFile(filepath.Join(retained.GitDir, "locked"), []byte("foreign-owner"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ObserveWorkspaceOperation(ctx, command); err == nil {
		t.Fatal("invalid retained registration confirmed")
	}
}

func TestWorkspaceOperationReceiptMustMatchOriginalIntent(t *testing.T) {
	ctx := context.Background()
	c, lease := worktreeFixture(t)
	w, err := AllocateWorktree(ctx, c, lease)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(filepath.Dir(w.Path), "receipt.json")
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	changed := w
	changed.Origin.Epoch++
	changed.Origin.ClaimToken = "changed-token"
	if err = writeWorktreeRecord(path, changed); err != nil {
		t.Fatal(err)
	}
	if _, err = ObserveWorkspaceOperation(ctx, workspaceOperationCommand(w)); err == nil {
		t.Fatal("receipt reattributed the original allocation intent")
	}
}

func TestWorkspaceOperationAdmissionBelongsToOriginalRun(t *testing.T) {
	ctx := context.Background()
	db, s := openJournal(t, filepath.Join(t.TempDir(), "admission.sqlite"))
	admission := manifestFixture(t, s)
	c, lease := worktreeFixture(t)
	q := admission.Origin.WorkExecution
	c.Origin = WorktreeOrigin{Project: q.Project, Goal: q.Goal, Task: q.Task, WorkUnit: q.WorkUnit, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	w, err := AllocateWorktree(ctx, c, lease)
	if err != nil {
		t.Fatal(err)
	}
	command := workspaceOperationCommand(w)
	before, err := s.ObserveWorkspaceOperation(ctx, command)
	if err != nil || before.AdmissionPresent || before.Receipt == nil {
		t.Fatal("absent admission", before, err)
	}
	if _, err = admitSessionFixture(s, ctx, admission); err != nil {
		t.Fatal(err)
	}
	after, err := s.ObserveWorkspaceOperation(ctx, command)
	if err != nil || !after.AdmissionPresent || after.Digest != before.Digest {
		t.Fatal("original admission not observed", after, err)
	}
	command.Origin.RunID = "next-run"
	command.Retained = &w
	retained, err := s.ObserveWorkspaceOperation(ctx, command)
	if err != nil || retained.AdmissionPresent || retained.Receipt == nil {
		t.Fatal("predecessor admission attributed to new Run", retained, err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ObserveWorkspaceOperation(ctx, command); err == nil {
		t.Fatal("database failure interpreted as no admission")
	}
}
