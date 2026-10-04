package studio

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowStartUsesFullCheckpoint(t *testing.T) {
	old, lease, checkpoint, oldIndex := dirtyWorkflowPreservation(t)
	reference, err := ResolveWorkflowStartCommit(t.Context(), old.GitRepository, checkpoint.Reference)
	if err != nil || reference != checkpoint.Commit || reference == checkpoint.IndexCommit {
		t.Fatal(reference, checkpoint, err)
	}
	target := candidateTargetFixture(t, old.GitRepository, strings.TrimSpace(worktreeGit(t, old.GitRepository, "symbolic-ref", "HEAD")))
	request := WorkExecutionRequest{StartCommit: reference}
	command := WorkWorkspaceCommand{Request: request, GitRepository: old.GitRepository, WorktreeRoot: candidateTempDir(t)}
	base, err := (&Store{}).implementationWorkspaceBase(t.Context(), command, target, old.Origin, func(context.Context, []string) error { return nil })
	if err != nil || base != checkpoint.Commit {
		t.Fatal("checkpoint replaced by publication head", base, checkpoint.Commit, err)
	}
	origin := old.Origin
	origin.WorkUnit, origin.RunID, origin.ClaimToken = "new-implementation", "new-run", "new-token"
	fresh, err := AllocateWorktree(t.Context(), WorktreeCommand{Origin: origin, GitRepository: old.GitRepository, Root: command.WorktreeRoot, BaseCommit: base}, lease)
	if err != nil {
		t.Fatal(err)
	}
	if got := worktreeGit(t, fresh.Path, "show", ":source.txt"); got != "unstaged" {
		t.Fatal("old staging copied", got)
	}
	if got := worktreeGit(t, fresh.Path, "show", "HEAD:new.txt"); got != "untracked" {
		t.Fatal(got)
	}
	index, err := os.ReadFile(filepath.Join(old.GitDir, "index"))
	if err != nil || !bytes.Equal(index, oldIndex) {
		t.Fatal("old index modified", err)
	}
	if _, err = ResolveWorkflowStartCommit(t.Context(), old.GitRepository, "--upload-pack=bad"); err == nil {
		t.Fatal("accepted option as ref")
	}
}
