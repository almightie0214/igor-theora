package studio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIntegrationStagingRejectsBindingsAndFences(t *testing.T) {
	c := publishFixture(t, "diverged")
	base := StageIntegrationCommand{SourceGitRepository: c.SourceGitRepository, IntegrationGitTarget: c.IntegrationGitTarget, Candidate: c.Admission.Candidate}
	for name, mutate := range map[string]func(*StageIntegrationCommand){
		"key":             func(s *StageIntegrationCommand) { s.IntegrationGitTarget.RepositoryRefKey = "foreign" },
		"ref":             func(s *StageIntegrationCommand) { s.IntegrationGitTarget.BranchRef = "refs/heads/other" },
		"identity":        func(s *StageIntegrationCommand) { s.IntegrationGitTarget.Identity = "replacement" },
		"same-repository": func(s *StageIntegrationCommand) { s.IntegrationGitTarget.GitRepository = s.SourceGitRepository },
		"other-target": func(s *StageIntegrationCommand) {
			s.IntegrationGitTarget = candidateTargetFixture(t, s.SourceGitRepository, s.IntegrationGitTarget.BranchRef)
		},
		"candidate": func(s *StageIntegrationCommand) { s.Candidate.Digest[0] ^= 1 },
	} {
		t.Run(name, func(t *testing.T) {
			s := base
			mutate(&s)
			if err := StageIntegrationCandidate(context.Background(), s); err == nil {
				t.Fatal("unsafe staging accepted")
			}
		})
	}
	fence := filepath.Join(c.IntegrationGitTarget.GitRepository, "worktrees")
	if err := os.WriteFile(fence, []byte("unknown publish"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := StageIntegrationCandidate(context.Background(), base); err == nil {
		t.Fatal("unknown fence bypassed")
	}
	if data, err := os.ReadFile(fence); err != nil || string(data) != "unknown publish" {
		t.Fatal("fence changed", err)
	}
}

func TestIntegrationStagingCancellationAndHeadChange(t *testing.T) {
	c, port, _ := candidateFixture(t, "diverged")
	ctx := context.Background()
	ref, err := PrepareCandidate(ctx, c, port)
	if err != nil {
		t.Fatal(err)
	}
	s := StageIntegrationCommand{SourceGitRepository: c.Workspace.GitRepository, IntegrationGitTarget: c.IntegrationGitTarget, Candidate: ref}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err = StageIntegrationCandidate(cancelled, s); err == nil {
		t.Fatal("cancel accepted")
	}
	if err = StageIntegrationCandidate(ctx, s); err != nil {
		t.Fatal("object-only retry failed", err)
	}
	a, err := ReadCandidate(ctx, s.SourceGitRepository, ref)
	if err != nil {
		t.Fatal(err)
	}
	worktreeGit(t, s.IntegrationGitTarget.GitRepository, "update-ref", s.IntegrationGitTarget.BranchRef, a.Commit, a.Head)
	if err = StageIntegrationCandidate(ctx, s); err == nil {
		t.Fatal("changed H accepted")
	}
	if _, err = PrepareCandidate(ctx, c, port); err == nil {
		t.Fatal("old H reused")
	}
	worktreeGit(t, s.IntegrationGitTarget.GitRepository, "symbolic-ref", s.IntegrationGitTarget.BranchRef, "refs/heads/alias")
	if err = StageIntegrationCandidate(ctx, s); err == nil {
		t.Fatal("symbolic target accepted")
	}
}

func TestIntegrationGitTargetReplacementAndSourceAlias(t *testing.T) {
	c, port, _ := candidateFixture(t, "diverged")
	ctx := context.Background()
	old := c.IntegrationGitTarget.GitRepository + "-old"
	if err := os.Rename(c.IntegrationGitTarget.GitRepository, old); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(old); err != nil {
			t.Error(err)
		}
	})
	if err := os.Mkdir(c.IntegrationGitTarget.GitRepository, 0700); err != nil {
		t.Fatal(err)
	}
	worktreeGit(t, c.IntegrationGitTarget.GitRepository, "clone", "--bare", "--no-hardlinks", old, ".")
	if _, err := PrepareCandidate(ctx, c, port); err == nil {
		t.Fatal("replacement accepted")
	}
	c.IntegrationGitTarget = candidateTargetFixture(t, c.Workspace.GitRepository, c.IntegrationBranchRef)
	linked, err := AllocateWorktree(ctx, c.Workspace, port)
	if err != nil {
		t.Fatal(err)
	}
	c.Workspace.GitRepository = linked.Path
	if _, err = PrepareCandidate(ctx, c, port); err == nil {
		t.Fatal("linked source accepted")
	}
}

func TestIntegrationStagingRejectsCopiedSource(t *testing.T) {
	c := publishFixture(t, "diverged")
	ctx := context.Background()
	// A new checkout at the same pathname has the same objects, not the same identity.
	old := c.SourceGitRepository + "-old"
	if err := os.Rename(c.SourceGitRepository, old); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(old); err != nil {
			t.Error(err)
		}
	})
	if err := os.CopyFS(c.SourceGitRepository, os.DirFS(old)); err != nil {
		t.Fatal(err)
	}
	stage := StageIntegrationCommand{SourceGitRepository: c.SourceGitRepository, IntegrationGitTarget: c.IntegrationGitTarget, Candidate: c.Admission.Candidate}
	if err := StageIntegrationCandidate(ctx, stage); err == nil {
		t.Fatal("copied source adopted")
	}
	if result, err := PublishIntegration(ctx, c); err == nil || result.EffectState != "not_started" {
		t.Fatal("copied source published", err)
	}
}

func TestCandidateHeadChangesAfterObservation(t *testing.T) {
	c, port, _ := candidateFixture(t, "diverged")
	ctx := context.Background()
	observed, err := ObserveIntegrationHead(ctx, c.IntegrationGitTarget)
	if err != nil {
		t.Fatal(err)
	}
	tree := strings.TrimSpace(worktreeGit(t, c.IntegrationGitTarget.GitRepository, "rev-parse", observed+"^{tree}"))
	next := strings.TrimSpace(worktreeGit(t, c.IntegrationGitTarget.GitRepository, "-c", "user.name=test", "-c", "user.email=test@localhost", "commit-tree", tree, "-p", observed, "-m", "raced"))
	original := port.Validate
	changed := false
	port.Validate = func(ctx context.Context, origin WorktreeOrigin, path string) error {
		if !changed {
			changed = true
			worktreeGit(t, c.IntegrationGitTarget.GitRepository, "update-ref", c.IntegrationGitTarget.BranchRef, next, observed)
		}
		return original(ctx, origin, path)
	}
	if _, err = PrepareCandidate(ctx, c, port); err == nil {
		t.Fatal("head race accepted")
	}
	c.Workspace.BaseCommit = next
	c.Workspace.Origin.RunID = "fresh-prepare"
	if _, err = PrepareCandidate(ctx, c, port); err != nil {
		t.Fatal("fresh observed H could not prepare", err)
	}
}

func TestIntegrationTransportMissingObjectsAndPartialPack(t *testing.T) {
	c, _, _ := candidateFixture(t, "diverged")
	ctx := context.Background()
	// A truncated incoming pack is not a publication or successful transport.
	cmd := newWorktreeGitCommand(ctx, c.IntegrationGitTarget.GitRepository, "index-pack", "--stdin", "--strict")
	cmd.Stdin = strings.NewReader("PACK\x00")
	if raw, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("partial pack accepted: %s", raw)
	}
	if err := transportIntegrationObjects(ctx, c.Workspace.GitRepository, c.IntegrationGitTarget.GitRepository, strings.Repeat("f", 40)); err == nil {
		t.Fatal("missing commit accepted")
	}
	blob := strings.TrimSpace(worktreeGit(t, c.Workspace.GitRepository, "rev-parse", c.Workspace.BaseCommit+":target.txt"))
	common, err := gitPhysicalPath(ctx, c.Workspace.GitRepository, "--git-common-dir")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(common, "objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	if err = transportIntegrationObjects(ctx, c.Workspace.GitRepository, c.IntegrationGitTarget.GitRepository, c.Workspace.BaseCommit); err == nil {
		t.Fatal("incomplete closure accepted")
	}
	if got := strings.TrimSpace(worktreeGit(t, c.IntegrationGitTarget.GitRepository, "rev-parse", c.IntegrationGitTarget.BranchRef)); got != c.Workspace.BaseCommit {
		t.Fatal("failed transport moved ref")
	}
}
