package studio

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkflowRestoreResumesInterruptedPreparation(t *testing.T) {
	for _, phase := range []string{"intent", "directory", "staging-empty", "staging-partial", "staging-synced", "git-file", "restore-work"} {
		t.Run(phase, func(t *testing.T) {
			w, lease, preservation := interruptedWorkflowRestore(t, phase)
			m := restoreSourceManifest(w)
			if pending, err := WorkSessionWorkspaceRestorePending(m); err != nil || !pending {
				t.Fatal("interrupted restore was hidden by directory existence", pending, err)
			}
			before := worktreeGit(t, w.GitRepository, "for-each-ref", "refs/theora/checkpoints/")
			for range 2 {
				if err := RestoreWorkflowWorkspace(t.Context(), w, "workflow", "context", "unit-one", lease); err != nil {
					t.Fatal(err)
				}
			}
			for name, want := range map[string]string{"source.txt": "unstaged", "new.txt": "untracked"} {
				raw, err := os.ReadFile(filepath.Join(w.Path, name))
				if err != nil || string(raw) != want {
					t.Fatal(name, string(raw), err)
				}
			}
			if got := worktreeGit(t, w.Path, "show", ":source.txt"); got != "staged" {
				t.Fatal("staged content changed", got)
			}
			if pending, err := WorkSessionWorkspaceRestorePending(m); err != nil || pending {
				t.Fatal("completed restore remains pending", pending, err)
			}
			after := worktreeGit(t, w.GitRepository, "for-each-ref", "refs/theora/checkpoints/")
			replay, err := ReadWorkflowPreservation(t.Context(), w, "workflow", "context", "unit-one")
			if err != nil || replay != preservation || before != after {
				t.Fatal("restore changed preservation checkpoint", replay, preservation, err)
			}
		})
	}
}

func TestWorkflowRestoreInterruptedPreparationRejectsNewFiles(t *testing.T) {
	for _, phase := range []string{"intent", "directory", "staging-empty", "staging-partial", "staging-synced", "git-file", "restore-work"} {
		t.Run(phase, func(t *testing.T) {
			w, lease, _ := interruptedWorkflowRestore(t, phase)
			if err := os.MkdirAll(w.Path, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(w.Path, "user.txt")
			if err := os.WriteFile(path, []byte("user data"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := RestoreWorkflowWorkspace(t.Context(), w, "workflow", "context", "unit-one", lease); !errors.Is(err, ErrConflict) {
				t.Fatal("new file was adopted by interrupted restore", err)
			}
			raw, err := os.ReadFile(path)
			if err != nil || string(raw) != "user data" {
				t.Fatal("new file changed", string(raw), err)
			}
		})
	}
}

func TestWorkflowRestoreInterruptedIndexRejectsNewStaging(t *testing.T) {
	w, lease, _ := interruptedWorkflowRestore(t, "restore-work")
	worktreeGit(t, w.Path, "add", "source.txt")
	if err := RestoreWorkflowWorkspace(t.Context(), w, "workflow", "context", "unit-one", lease); !errors.Is(err, ErrConflict) {
		t.Fatal("new staging was overwritten", err)
	}
	if got := worktreeGit(t, w.Path, "show", ":source.txt"); got != "unstaged" {
		t.Fatal("user staged content changed", got)
	}
}

func TestWorkflowRestoreRejectsReplacedGitFile(t *testing.T) {
	w, lease, _ := interruptedWorkflowRestore(t, "git-file")
	path := filepath.Join(w.Path, ".git")
	if err := os.WriteFile(path, []byte("user-owned git registration\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RestoreWorkflowWorkspace(t.Context(), w, "workflow", "context", "unit-one", lease); !errors.Is(err, ErrConflict) {
		t.Fatal("replacement registration adopted", err)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "user-owned git registration\n" {
		t.Fatal("replacement registration changed", string(raw), err)
	}
}

func TestWorkflowRestoreRejectsSymlinkDirectory(t *testing.T) {
	w, lease, _ := interruptedWorkflowRestore(t, "intent")
	foreign := candidateTempDir(t)
	if err := os.WriteFile(filepath.Join(foreign, "user.txt"), []byte("foreign data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreign, w.Path); err != nil {
		t.Skip("directory symlink unavailable", err)
	}
	if err := RestoreWorkflowWorkspace(t.Context(), w, "workflow", "context", "unit-one", lease); !errors.Is(err, ErrConflict) {
		t.Fatal("symlink adopted", err)
	}
	if raw, err := os.ReadFile(filepath.Join(foreign, "user.txt")); err != nil || string(raw) != "foreign data" {
		t.Fatal("foreign file changed", string(raw), err)
	}
	if _, err := os.Lstat(filepath.Join(foreign, ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("restore wrote through directory symlink", err)
	}
}

func interruptedWorkflowRestore(t *testing.T, phase string) (WorktreeReceipt, WorktreeLeasePort, WorkPreservation) {
	t.Helper()
	w, lease, p, _ := dirtyWorkflowPreservation(t)
	if err := os.RemoveAll(w.Path); err != nil {
		t.Fatal(err)
	}
	slot := filepath.Join(workflowPreservationSlot(w, "workflow", "context", "unit-one"), "restore")
	if err := os.Mkdir(slot, 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeCandidateRecord(filepath.Join(slot, "intent.json"), w); err != nil {
		t.Fatal(err)
	}
	if phase == "intent" {
		return w, lease, p
	}
	if err := os.Mkdir(w.Path, 0700); err != nil {
		t.Fatal(err)
	}
	if phase == "directory" {
		return w, lease, p
	}
	if stageInterruptedRestoreGitFile(t, slot, w, phase) {
		return w, lease, p
	}
	if err := prepareWorkflowRestore(t.Context(), w, slot, lease); err != nil {
		t.Fatal(err)
	}
	if phase == "restore-work" {
		step := gitOwnerStep{Worktree: w, Slot: slot, Repository: w.Path, Name: "restore-work", Args: []string{"restore", "--source=" + p.Commit, "--worktree", "--", "."}}
		if _, err := gitOwnerCommand(t.Context(), step, lease); err != nil {
			t.Fatal(err)
		}
	}
	return w, lease, p
}

func restoreSourceManifest(w WorktreeReceipt) RunManifest {
	return RunManifest{Admission: AdmissionSnapshot{
		Origin:    ExecutionOrigin{WorkExecution: &WorkExecutionRequest{RunID: "unit-one", WorkflowRun: "workflow",ContextKey:"context"}},
		Execution: ExecutionScope{Workspace: w.Path},
	}}
}
