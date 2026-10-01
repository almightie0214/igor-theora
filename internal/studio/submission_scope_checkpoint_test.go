package studio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckpointRejectsIgnoredRenameBeforeRetention(t *testing.T) {
	w, lease, _ := submissionScopeFixture(t)
	worktreeGit(t, w.Path, "config", "diff.renames", "true")
	if err := os.Rename(filepath.Join(w.Path, "source.txt"), filepath.Join(w.Path, "private-cache/renamed.txt")); err != nil {
		t.Fatal(err)
	}
	worktreeGit(t, w.Path, "add", "-u", "--", "source.txt")
	worktreeGit(t, w.Path, "add", "-f", "--", "private-cache/renamed.txt")
	if status := worktreeGit(t, w.Path, "diff", "--cached", "--name-status"); !strings.Contains(status, "R100") {
		t.Fatal("fixture did not exercise Git rename detection")
	}
	if _, err := PreserveWorkflowWork(t.Context(), w, "workflow", "context", "ignored-rename", lease); err == nil {
		t.Fatal("ignored rename gained checkpoint retention")
	}
	if refs := worktreeGit(t, w.GitRepository, "for-each-ref", "--format=%(refname)", "refs/theora/checkpoints/"); refs != "" {
		t.Fatal("rejected rename gained checkpoint reachability")
	}
	if _, err := os.Stat(filepath.Join(w.Path, "private-cache/renamed.txt")); err != nil {
		t.Fatal("rejection changed excluded material", err)
	}
}

func TestCheckpointRejectsIgnoredSavedIndexBeforeRetry(t *testing.T) {
	w, lease, _ := submissionScopeFixture(t)
	worktreeGit(t, w.Path, "add", "-f", "--", "private-cache/secret.log")
	raw, err := os.ReadFile(filepath.Join(w.GitDir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	slot := workflowPreservationSlot(w, "workflow", "context", "saved-index")
	if err := os.MkdirAll(slot, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(slot, "staged-index"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	worktreeGit(t, w.Path, "rm", "--cached", "--", "private-cache/secret.log")
	if err := validateSubmissionIndex(t.Context(), w.Path, ""); err != nil {
		t.Fatal("current index was not corrected", err)
	}
	if _, err := PreserveWorkflowWork(t.Context(), w, "workflow", "context", "saved-index", lease); err == nil {
		t.Fatal("retry retained ignored bytes from saved index")
	}
	if refs := worktreeGit(t, w.GitRepository, "for-each-ref", "--format=%(refname)", "refs/theora/checkpoints/"); refs != "" {
		t.Fatal("saved ignored index gained checkpoint reachability")
	}
	if content, err := os.ReadFile(filepath.Join(w.Path, "private-cache/secret.log")); err != nil || string(content) != "PRIVATE_IGNORED_BYTES" {
		t.Fatal("rejected saved-index bytes changed", err)
	}
}
