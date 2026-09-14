package studio

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCandidateRejectsOwnTargetCaseAlias(t *testing.T) {
	c, port, _ := candidateFixture(t, "diverged")
	ctx := context.Background()
	r, err := AllocateWorktree(ctx, c.Workspace, port)
	if err != nil {
		t.Fatal(err)
	}
	c.IntegrationBranchRef = "refs/heads/studio/" + strings.ToUpper(strings.TrimPrefix(r.WorktreeBranchRef, "refs/heads/studio/"))
	before, err := worktreeCommand(ctx, r.GitRepository, "rev-parse", "--verify", c.IntegrationBranchRef)
	if err != nil && runtime.GOOS != "windows" {
		t.Skip("filesystem does not resolve case aliases")
	}
	if err != nil || before != c.Workspace.BaseCommit {
		t.Fatal("case alias fixture did not resolve H", before, err)
	}
	if _, err = PrepareCandidate(ctx, c, port); err == nil {
		t.Error("own-target case alias accepted")
	}
	if after := strings.TrimSpace(worktreeGit(t, r.GitRepository, "rev-parse", c.IntegrationBranchRef)); after != before {
		t.Error("published case alias moved", after)
	}
	assertCandidateFailureRefs(t, r.GitRepository, before)
}

func TestCandidateAmbientAttributesCannotResolveConflict(t *testing.T) {
	for _, kind := range []string{"configured", "global", "info"} {
		t.Run(kind, func(t *testing.T) {
			c, port, implementation := candidateFixture(t, "conflict")
			candidateAmbientAttributes(t, c, implementation, kind)
			if _, err := PrepareCandidate(context.Background(), c, port); err == nil {
				t.Error("unrecorded ambient attributes resolved conflict")
			}
			assertCandidateFailureRefs(t, c.Workspace.GitRepository, c.Workspace.BaseCommit)
		})
	}
}

func TestCandidateTrackedAttributesRemainMergeInput(t *testing.T) {
	c, port, _ := candidateFixture(t, "conflict")
	candidateWrite(t, c.Workspace.GitRepository, ".gitattributes", "source.txt merge=union\n")
	candidateCommit(t, c.Workspace.GitRepository)
	c.Workspace.BaseCommit = strings.TrimSpace(worktreeGit(t, c.Workspace.GitRepository, "rev-parse", "HEAD"))
	c.IntegrationGitTarget = candidateTargetFixture(t, c.Workspace.GitRepository, c.IntegrationBranchRef)
	ref, err := PrepareCandidate(context.Background(), c, port)
	if err != nil {
		t.Fatal("tracked merge policy rejected", err)
	}
	a, err := ReadCandidate(context.Background(), c.Workspace.GitRepository, ref)
	if err != nil {
		t.Fatal(err)
	}
	if got := worktreeGit(t, c.Workspace.GitRepository, "show", a.Commit+":.gitattributes"); got != "source.txt merge=union\n" {
		t.Fatal("tracked policy not retained", got)
	}
	content := worktreeGit(t, c.Workspace.GitRepository, "show", a.Commit+":source.txt")
	if !strings.Contains(content, "target conflict") || !strings.Contains(content, "implementation") {
		t.Fatal("tracked union semantics lost", content)
	}
}

func candidateAmbientAttributes(t *testing.T, c CandidateCommand, implementation ImplementationCommand, kind string) {
	t.Helper()
	root := candidateTempDir(t)
	path := filepath.Join(root, "attributes")
	switch kind {
	case "configured":
		worktreeGit(t, c.Workspace.GitRepository, "config", "core.attributesFile", path)
	case "global":
		// Both defaults are isolated; never touch the user's actual attributes.
		t.Setenv("HOME", root)
		t.Setenv("XDG_CONFIG_HOME", root)
		path = filepath.Join(root, "git", "attributes")
	case "info":
		path = filepath.Join(implementation.Worktree.CommonDir, "info", "attributes")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("source.txt merge=union\n"), 0600); err != nil {
		t.Fatal(err)
	}
}
