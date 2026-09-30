package studio

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// PreservedWorkSessionWorkspace selects only the source attempt's directly
// linked preservation. An incomplete newer snapshot never falls back to an
// older completed tree and silently discards dirty work.
func (s *Store) PreservedWorkSessionWorkspace(ctx context.Context, m RunManifest) (WorktreeReceipt, WorkPreservation, error) {
	stored, err := s.Manifest(ctx, m.Admission.Lane, m.ID)
	if err != nil || stored.Digest != m.Digest || m.Admission.Origin.WorkExecution == nil {
		return WorktreeReceipt{}, WorkPreservation{}, errors.Join(ErrConflict, err)
	}
	q := m.Admission.Origin.WorkExecution
	w, p, err := RetainedWorkflowWorkspace(ctx, m.Admission.Execution.Workspace, q.WorkflowRun, q.ContextKey, "snapshot-"+q.RunID)
	if errors.Is(err, os.ErrNotExist) {
		_, snapshotErr := os.Lstat(filepath.Join(workflowPreservationSlot(w, q.WorkflowRun, q.ContextKey, "snapshot-"+q.RunID), "intent.json"))
		if errors.Is(snapshotErr, os.ErrNotExist) {
			return RetainedWorkflowWorkspace(ctx, m.Admission.Execution.Workspace, q.WorkflowRun, q.ContextKey, q.RunID)
		}
	}
	return w, p, err
}

// RetainedWorkflowWorkspace reads the original allocation and checkpoint
// without treating a missing source directory as absence of preserved work.
// This read grants no mutation authority and does not replace a live checkout.
func RetainedWorkflowWorkspace(ctx context.Context, path, workflow, contextKey, command string) (WorktreeReceipt, WorkPreservation, error) {
	var w WorktreeReceipt
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), "receipt.json"))
	if err != nil || json.Unmarshal(raw, &w) != nil || w.Path != path {
		return w, WorkPreservation{}, errors.Join(ErrConflict, err)
	}
	if err = retainedWorkspaceRegistration(w); err != nil {
		return w, WorkPreservation{}, err
	}
	preserved, err := ReadWorkflowPreservation(ctx, w, workflow, contextKey, command)
	return w, preserved, err
}

// WorkSessionWorkspaceRestorePending also observes preparation that created the
// source directory but has not completed its restore. Directory existence alone
// cannot distinguish that state from a usable checkout.
func WorkSessionWorkspaceRestorePending(m RunManifest) (bool, error) {
	q := m.Admission.Origin.WorkExecution
	if q == nil {
		return false, ErrConflict
	}
	w := WorktreeReceipt{Path: m.Admission.Execution.Workspace}
	for _, command := range []string{"snapshot-" + q.RunID, q.RunID} {
		slot := filepath.Join(workflowPreservationSlot(w, q.WorkflowRun, q.ContextKey, command), "restore")
		if _, err := os.Lstat(slot); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return false, err
		}
		raw, err := os.ReadFile(filepath.Join(filepath.Dir(w.Path), "receipt.json"))
		if err != nil || json.Unmarshal(raw, &w) != nil || w.Path != m.Admission.Execution.Workspace {
			return false, errors.Join(ErrConflict, err)
		}
		if err = validateWorkflowRestoreIntent(w, slot); err != nil {
			return false, err
		}
		step, found, err := readGitOwnerStep(slot, "restore-index")
		if err != nil || !found {
			return !found, err
		}
		_, err = gitOwnerProcessResult(step.Step, step.Process)
		return false, err
	}
	return false, nil
}

// Planning can reserve the original allocation while its restore is pending;
// actual use still requires RestoreWorkflowWorkspace and current authority.
func (s *Store) recoverableWorkSessionWorkspace(ctx context.Context, m RunManifest) (WorktreeReceipt, error) {
	pending, err := WorkSessionWorkspaceRestorePending(m)
	if err != nil {
		return WorktreeReceipt{}, err
	}
	if pending {
		w, _, err := s.PreservedWorkSessionWorkspace(ctx, m)
		return w, err
	}
	w, err := s.WorkSessionWorkspace(ctx, m)
	if errors.Is(err, os.ErrNotExist) {
		w, _, err = s.PreservedWorkSessionWorkspace(ctx, m)
	}
	return w, err
}

// RestoreWorkflowWorkspace rehydrates an absent owned source directory, or
// completes preparation already bound to this allocation's restore intent.
// The original locked Git registration and HEAD are retained. The retained
// index restores staged versions independently from working/untracked content.
// A live or replaced directory is never overwritten. The caller must have a
// current explicit execution/recovery grant, not the original revoked lease.
func RestoreWorkflowWorkspace(ctx context.Context, w WorktreeReceipt, workflow, contextKey, command string, lease WorktreeLeasePort) error {
	if lease.Validate == nil {
		return ErrConflict
	}
	if err := lease.Validate(ctx, w.Origin, w.Path); err != nil {
		return err
	}
	actual, preserved, err := RetainedWorkflowWorkspace(ctx, w.Path, workflow, contextKey, command)
	if err != nil || actual != w {
		return errors.Join(ErrConflict, err)
	}
	slot := filepath.Join(workflowPreservationSlot(w, workflow, contextKey, command), "restore")
	if err = prepareWorkflowRestore(ctx, w, slot, lease); err != nil {
		return err
	}
	if err = validateOwnedWorktree(ctx, w); err != nil {
		return err
	}
	if err = validateUnstartedRestoreDirectory(w, slot); err != nil {
		return err
	}
	step := gitOwnerStep{Worktree: w, Slot: slot, Repository: w.Path, Name: "restore-work", Args: []string{"restore", "--source=" + preserved.Commit, "--worktree", "--", "."}}
	if _, err = gitOwnerCommand(ctx, step, lease); err != nil {
		return err
	}
	if err = validateRestoredWorkflowTree(ctx, w, preserved, slot, lease); err != nil {
		return err
	}
	step.Name, step.Args = "restore-index", []string{"read-tree", preserved.IndexTree}
	_, err = gitOwnerCommand(ctx, step, lease)
	return err
}

func validateRestoredWorkflowTree(ctx context.Context, w WorktreeReceipt, p WorkPreservation, slot string, lease WorktreeLeasePort) error {
	_, finished, err := readGitOwnerStep(slot, "restore-index")
	if err != nil || finished {
		return err
	}
	// A completed restore-work is replayed, never dispatched again. Before the
	// remaining index step, reject any new files/edits instead of adopting them.
	_, tree, err := prospectiveImplementationTree(ctx, w, lease)
	if err != nil || tree != p.Tree {
		return errors.Join(ErrConflict, err)
	}
	index, err := worktreeCommand(ctx, w.Path, "write-tree")
	if err != nil || index != p.IndexTree {
		return errors.Join(ErrConflict, err)
	}
	return nil
}

func validateUnstartedRestoreDirectory(w WorktreeReceipt, slot string) error {
	_, started, err := readGitOwnerStep(slot, "restore-work")
	if err != nil || started {
		return err
	}
	entries, err := os.ReadDir(w.Path)
	if err != nil {
		return err
	}
	if len(entries) != 1 || entries[0].Name() != ".git" {
		return ErrConflict
	}
	return nil
}

func retainedWorkspaceRegistration(w WorktreeReceipt) error {
	for _, path := range []string{filepath.Dir(w.Path), w.GitDir, w.CommonDir, w.GitRepository} {
		actual, err := physicalDirectory(path)
		if err != nil || actual != path {
			return errors.Join(ErrConflict, err)
		}
	}
	back, err := os.ReadFile(filepath.Join(w.GitDir, "gitdir"))
	if err != nil || filepath.Clean(strings.TrimSpace(string(back))) != filepath.Join(w.Path, ".git") {
		return errors.Join(ErrConflict, err)
	}
	lock, err := os.ReadFile(filepath.Join(w.GitDir, "locked"))
	if err != nil || strings.TrimSpace(string(lock)) != w.Owner {
		return errors.Join(ErrConflict, err)
	}
	return nil
}

func prepareWorkflowRestore(ctx context.Context, w WorktreeReceipt, slot string, lease WorktreeLeasePort) error {
	if _, err := os.Lstat(slot); err == nil {
		if err = validateWorkflowRestoreIntent(w, slot); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	} else {
		if _, err := os.Lstat(w.Path); !errors.Is(err, os.ErrNotExist) {
			return errors.Join(ErrConflict, err)
		}
		if err := os.Mkdir(slot, 0700); err != nil {
			return err
		}
		if err := writeCandidateRecord(filepath.Join(slot, "intent.json"), w); err != nil {
			return err
		}
	}
	return prepareWorkflowRestoreDirectory(ctx, w, slot, lease)
}

func validateWorkflowRestoreIntent(w WorktreeReceipt, slot string) error {
	actual, err := physicalDirectory(slot)
	if err != nil || actual != slot {
		return errors.Join(ErrConflict, err)
	}
	var prior WorktreeReceipt
	raw, err := os.ReadFile(filepath.Join(slot, "intent.json"))
	if err != nil || json.Unmarshal(raw, &prior) != nil || prior != w {
		return errors.Join(ErrConflict, err)
	}
	return retainedWorkspaceRegistration(w)
}

func prepareWorkflowRestoreDirectory(ctx context.Context, w WorktreeReceipt, slot string, lease WorktreeLeasePort) error {
	if err := os.Mkdir(w.Path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	actual, err := physicalDirectory(w.Path)
	if err != nil || actual != w.Path {
		return errors.Join(ErrConflict, err)
	}
	path := filepath.Join(w.Path, ".git")
	want := "gitdir: " + filepath.ToSlash(w.GitDir) + "\n"
	if info, err := os.Lstat(path); err == nil {
		raw, err := os.ReadFile(path)
		if err != nil || !info.Mode().IsRegular() || string(raw) != want {
			return errors.Join(ErrConflict, err)
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	entries, err := os.ReadDir(w.Path)
	if err != nil || len(entries) != 0 {
		return errors.Join(ErrConflict, err)
	}
	return publishWorkflowRestoreGitFile(ctx, w, slot, want, lease)
}

// Link publishes complete, synced contents without replacing an existing .git.
// A process exit during staging leaves only an unused file in the owner's slot;
// retries create their own staging file and never adopt or rewrite orphan bytes.
func publishWorkflowRestoreGitFile(ctx context.Context, w WorktreeReceipt, slot, want string, lease WorktreeLeasePort) error {
	f, err := os.CreateTemp(slot, "git-file-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(want)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err = lease.Validate(ctx, w.Origin, w.Path); err != nil {
		return err
	}
	if err = os.Link(f.Name(), filepath.Join(w.Path, ".git")); err != nil {
		return errors.Join(ErrConflict, err)
	}
	return nil
}
