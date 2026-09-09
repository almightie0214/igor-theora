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
		worktreeGit(t, r.Repository, "mv", "source.txt", "renamed.txt")
		candidateCommit(t, r.Repository)
	} else if kind == "diverged" {
		candidateWrite(t, r.Repository, "target.txt", "target-only\n")
		candidateCommit(t, r.Repository)
	} else if kind == "conflict" {
		candidateWrite(t, r.Repository, "source.txt", "target conflict\n")
		candidateCommit(t, r.Repository)
	} else if kind == "no-op" {
		worktreeGit(t, r.Repository, "merge", "--ff-only", implementation.Commit)
		candidateWrite(t, r.Repository, "target.txt", "later target\n")
		candidateCommit(t, r.Repository)
	}
	ref, err := CaptureImplementation(context.Background(), implementation, port)
	if err != nil {
		t.Fatal(err)
	}
	origin := r.Origin
	origin.Node, origin.RunID, origin.ClaimToken = "prepare", "prepare-run", "prepare-token"
	c := CandidateCommand{Workspace: WorktreeCommand{Origin: origin, Repository: r.Repository, Root: candidateTempDir(t), Base: strings.TrimSpace(worktreeGit(t, r.Repository, "rev-parse", "HEAD"))}, TargetRef: strings.TrimSpace(worktreeGit(t, r.Repository, "symbolic-ref", "HEAD")), Implementation: ref, Strategy: CandidateStrategy}
	c.Target = candidateTargetFixture(t, r.Repository, c.TargetRef)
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
	c := WorktreeCommand{Repository: repo, Root: candidateTempDir(t), Base: strings.TrimSpace(worktreeGit(t, repo, "rev-parse", "HEAD")), Origin: WorktreeOrigin{Project: "p", Goal: "g", Task: "a", Node: "implement", RunID: "run-a", Epoch: 1, ClaimToken: "token-a"}}
	port := WorktreeLeasePort{Validate: func(context.Context, WorktreeOrigin, string) error { return nil }}
	r, err := AllocateWorktree(context.Background(), c, port)
	if err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, r.Path, "source.txt", "implementation")
	candidateCommit(t, r.Path)
	return ImplementationCommand{Worktree: r, Commit: strings.TrimSpace(worktreeGit(t, r.Path, "rev-parse", "HEAD"))}, port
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
			a, err := ReadCandidate(ctx, c.Workspace.Repository, ref)
			if err != nil {
				t.Fatal(err)
			}
			assertCandidateSemantics(t, c, implementation, a, kind)
			again, err := PrepareCandidate(ctx, c, port)
			if err != nil || again != ref {
				t.Fatal("prepare replay changed candidate", err)
			}
			if got := strings.TrimSpace(worktreeGit(t, c.Workspace.Repository, "rev-parse", c.TargetRef)); got != c.Workspace.Base {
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
	if a.Head != c.Workspace.Base || a.Implementation != c.Implementation || a.Commit == "" || a.Tree != strings.TrimSpace(worktreeGit(t, c.Workspace.Repository, "rev-parse", a.Commit+"^{tree}")) || a.Strategy != CandidateStrategy || a.GitVersion == "" || a.Preparation.RunID != c.Workspace.Origin.RunID {
		t.Fatalf("candidate binding mismatch: %+v", a)
	}
}

func assertCandidateSemantics(t *testing.T, c CandidateCommand, implementation ImplementationCommand, a CandidateArtifact, kind string) {
	t.Helper()
	repo := c.Workspace.Repository
	assertCandidateBinding(t, c, a)
	base := implementation.Worktree.Base
	switch kind {
	case "fast-forward":
		if a.Kind != "fast_forward" || a.Commit != implementation.Commit {
			t.Fatal("unnecessary FF commit", a)
		}
	case "no-op":
		base = implementation.Commit
		if a.Kind != "no_op" || a.Commit != c.Workspace.Base {
			t.Fatal("unnecessary no-op commit", a)
		}
	default:
		parents := strings.Fields(worktreeGit(t, repo, "show", "-s", "--format=%P", a.Commit))
		if a.Kind != "merge" || !reflect.DeepEqual(parents, []string{c.Workspace.Base, implementation.Commit}) {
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
