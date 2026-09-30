package studio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func stageInterruptedRestoreGitFile(t *testing.T, slot string, w WorktreeReceipt, phase string) bool {
	t.Helper()
	want := "gitdir: " + filepath.ToSlash(w.GitDir) + "\n"
	contents, ok := map[string]string{"staging-empty": "", "staging-partial": "gitdir: ", "staging-synced": want}[phase]
	if !ok {
		return false
	}
	f, err := os.CreateTemp(slot, "git-file-*")
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(contents)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(filepath.Join(w.Path, ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("staging exposed an incomplete final registration", err)
	}
	return true
}

func TestWorkflowRestoreRegistrationPublishRechecksAuthority(t *testing.T) {
	w, lease, _ := interruptedWorkflowRestore(t, "directory")
	slot := filepath.Join(workflowPreservationSlot(w, "workflow", "context", "unit-one"), "restore")
	interrupted := errors.New("stop after sync before registration publication")
	port := lease
	port.Validate = func(ctx context.Context, origin WorktreeOrigin, path string) error {
		files, err := filepath.Glob(filepath.Join(slot, "git-file-*"))
		if err != nil {
			return err
		}
		if len(files) > 0 {
			return interrupted
		}
		return lease.Validate(ctx, origin, path)
	}
	if err := RestoreWorkflowWorkspace(t.Context(), w, "workflow", "context", "unit-one", port); !errors.Is(err, interrupted) {
		t.Fatal("publication ignored current authority", err)
	}
	if _, err := os.Lstat(filepath.Join(w.Path, ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unpublished registration was visible", err)
	}
	if err := RestoreWorkflowWorkspace(t.Context(), w, "workflow", "context", "unit-one", lease); err != nil {
		t.Fatal("authorized retry could not complete", err)
	}
}

func TestWorkflowRestoreRegistrationPublishCannotReplaceUserFile(t *testing.T) {
	for _, data := range []string{"", "gitdir: ", "user registration\n"} {
		t.Run(data, func(t *testing.T) {
			w, lease, _ := interruptedWorkflowRestore(t, "directory")
			slot := filepath.Join(workflowPreservationSlot(w, "workflow", "context", "unit-one"), "restore")
			path := filepath.Join(w.Path, ".git")
			port := lease
			port.Validate = func(ctx context.Context, origin WorktreeOrigin, workspace string) error {
				files, err := filepath.Glob(filepath.Join(slot, "git-file-*"))
				if err != nil {
					return err
				}
				if len(files) > 0 {
					return os.WriteFile(path, []byte(data), 0600)
				}
				return lease.Validate(ctx, origin, workspace)
			}
			if err := RestoreWorkflowWorkspace(t.Context(), w, "workflow", "context", "unit-one", port); !errors.Is(err, ErrConflict) {
				t.Fatal("publication replaced user registration", err)
			}
			if raw, err := os.ReadFile(path); err != nil || string(raw) != data {
				t.Fatal("user registration bytes changed", string(raw), err)
			}
		})
	}
}
