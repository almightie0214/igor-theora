package studio

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func candidateFixture(t *testing.T, kind string) (CandidateCommand, WorktreeLeasePort, ImplementationCommand) {
	t.Helper()
	implementation, port := candidateImplementationFixture(t)
	r := implementation.Worktree
	if kind == "rename" {
		worktreeGit(t, r.GitRepository, "mv", "source.txt", "renamed.txt")
		candidateCommit(t, r.GitRepository)
	} else if kind == "diverged" {
		candidateWrite(t, r.GitRepository, "target.txt", "target-only\n")
		candidateCommit(t, r.GitRepository)
	} else if kind == "conflict" {
		candidateWrite(t, r.GitRepository, "source.txt", "target conflict\n")
		candidateCommit(t, r.GitRepository)
	} else if kind == "no-op" {
		worktreeGit(t, r.GitRepository, "merge", "--ff-only", implementation.Commit)
		candidateWrite(t, r.GitRepository, "target.txt", "later target\n")
		candidateCommit(t, r.GitRepository)
	}
	ref, err := CaptureImplementation(context.Background(), implementation, port)
	if err != nil {
		t.Fatal(err)
	}
	origin := r.Origin
	origin.WorkUnit, origin.RunID, origin.ClaimToken = "prepare", "prepare-run", "prepare-token"
	c := CandidateCommand{Workspace: WorktreeCommand{Origin: origin, GitRepository: r.GitRepository, Root: candidateTempDir(t), BaseCommit: strings.TrimSpace(worktreeGit(t, r.GitRepository, "rev-parse", "HEAD"))}, IntegrationBranchRef: strings.TrimSpace(worktreeGit(t, r.GitRepository, "symbolic-ref", "HEAD")), Implementation: ref, Strategy: CandidateStrategy}
	c.IntegrationGitTarget = candidateTargetFixture(t, r.GitRepository, c.IntegrationBranchRef)
	return c, port, implementation
}

func candidateTargetFixture(t *testing.T, repo, ref string) IntegrationGitTarget {
	t.Helper()
	target := candidateTempDir(t)
	worktreeGit(t, target, "clone", "--bare", "--no-hardlinks", repo, ".")
	pin, err := PinIntegrationGitTarget(context.Background(), "local-target", target, ref)
	if err != nil {
		t.Fatal(err)
	}
	return pin
}

// Keep fixture paths short under the relay-provided tmp: Git for Windows also
// bounds the linked-worktree gitdir path, independently of Go's long-path support.
func candidateTempDir(t *testing.T) string {
	t.Helper()
	path, err := os.MkdirTemp("", "c-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(path); err != nil {
			t.Error(err)
		}
	})
	return path
}

func candidateImplementationFixture(t *testing.T) (ImplementationCommand, WorktreeLeasePort) {
	t.Helper()
	repo := candidateTempDir(t)
	worktreeGit(t, repo, "init", "-q")
	candidateWrite(t, repo, "source.txt", "base")
	candidateCommit(t, repo)
	c := WorktreeCommand{GitRepository: repo, Root: candidateTempDir(t), BaseCommit: strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD")), Origin: WorktreeOrigin{Project: "p", Goal: "g", Task: "a", WorkUnit: "implement", RunID: "run-a", Epoch: 1, ClaimToken: "token-a"}}
	port := WorktreeLeasePort{Validate: func(context.Context, WorktreeOrigin, string) error { return nil }}
	r, err := AllocateWorktree(context.Background(), c, port)
	if err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, r.Path, "source.txt", "implementation")
	candidateCommit(t, r.Path)
	return ImplementationCommand{Worktree: r, Commit: strings.TrimSpace(worktreeGit(t, r.Path, "rev-parse", "HEAD")), SourceAgentRun: "agent-run", Finalization: ImplementationFinalization{WorkUnit: "finalize", RunID: "finalize-run", Epoch: 1}}, port
}

func candidateWrite(t *testing.T, repo, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func candidateCommit(t *testing.T, repo string) {
	t.Helper()
	worktreeGit(t, repo, "add", "-A")
	worktreeGit(t, repo, "-c", "user.name=fixture", "-c", "user.email=fixture@localhost", "-c", "core.hooksPath=", "commit", "-qm", "target change")
}

func TestCandidateGitMergeSemantics(t *testing.T) {
	for _, kind := range []string{"diverged", "rename", "fast-forward", "no-op"} {
		t.Run(kind, func(t *testing.T) {
			c, port, implementation := candidateFixture(t, kind)
			ctx := context.Background()
			ref, err := PrepareCandidate(ctx, c, port)
			if err != nil {
				t.Fatal(err)
			}
			a, err := ReadCandidate(ctx, c.Workspace.GitRepository, ref)
			if err != nil {
				t.Fatal(err)
			}
			assertCandidateSemantics(t, c, implementation, a, kind)
			again, err := PrepareCandidate(ctx, c, port)
			if err != nil || again != ref {
				t.Fatal("prepare replay changed candidate", err)
			}
			if got := strings.TrimSpace(worktreeGit(t, c.Workspace.GitRepository, "rev-parse", c.IntegrationBranchRef)); got != c.Workspace.BaseCommit {
				t.Fatal("published ref moved", got)
			}
			if got := strings.TrimSpace(worktreeGit(t, implementation.Worktree.Path, "rev-parse", "HEAD")); got != implementation.Commit {
				t.Fatal("implementation moved", got)
			}
		})
	}
}

func assertCandidateBinding(t *testing.T, c CandidateCommand, a CandidateArtifact) {
	t.Helper()
	if a.Head != c.Workspace.BaseCommit || a.Implementation != c.Implementation || a.Commit == "" || a.Tree != strings.TrimSpace(worktreeGit(t, c.Workspace.GitRepository, "rev-parse", a.Commit+"^{tree}")) || a.Strategy != CandidateStrategy || a.GitVersion == "" || a.Preparation.RunID != c.Workspace.Origin.RunID {
		t.Fatalf("candidate binding mismatch: %+v", a)
	}
}

func assertCandidateSemantics(t *testing.T, c CandidateCommand, implementation ImplementationCommand, a CandidateArtifact, kind string) {
	t.Helper()
	repo := c.Workspace.GitRepository
	assertCandidateBinding(t, c, a)
	base := implementation.Worktree.BaseCommit
	switch kind {
	case "fast-forward":
		if a.Kind != "fast_forward" || a.Commit != implementation.Commit {
			t.Fatal("unnecessary FF commit", a)
		}
	case "no-op":
		base = implementation.Commit
		if a.Kind != "no_op" || a.Commit != c.Workspace.BaseCommit {
			t.Fatal("unnecessary no-op commit", a)
		}
	default:
		parents := strings.Fields(worktreeGit(t, repo, "show", "-s", "--format=%P", a.Commit))
		if a.Kind != "merge" || !reflect.DeepEqual(parents, []string{c.Workspace.BaseCommit, implementation.Commit}) {
			t.Fatal("wrong merge parents", parents)
		}
	}
	if !reflect.DeepEqual(a.MergeBases, []string{base}) {
		t.Fatal("wrong merge-base lineage", a.MergeBases)
	}
	name := "source.txt"
	if kind == "rename" {
		name = "renamed.txt"
	}
	if got := worktreeGit(t, repo, "show", a.Commit+":"+name); got != "implementation" {
		t.Fatal("Git merge lost implementation/rename", got)
	}
	if kind == "diverged" && worktreeGit(t, repo, "show", a.Commit+":target.txt") != "target-only\n" {
		t.Fatal("Git merge lost target change")
	}
}
