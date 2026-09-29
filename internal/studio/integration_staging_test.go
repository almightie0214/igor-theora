package studio

import (
	"context"
	"strings"
	"testing"
)

func TestCandidateUsesActualTargetAndStagesNewMerge(t *testing.T) {
	ctx := context.Background()
	c, port, _ := candidateFixture(t, "diverged")
	h0 := c.Workspace.BaseCommit
	// The target exists before M, and advances independently of source main.
	targetRepo := candidateTempDir(t)
	worktreeGit(t, targetRepo, "clone", "--bare", "--no-hardlinks", c.Workspace.GitRepository, ".")
	target, err := PinIntegrationGitTarget(ctx, "local-target", targetRepo, c.IntegrationBranchRef)
	if err != nil {
		t.Fatal(err)
	}
	tree := strings.TrimSpace(worktreeGit(t, targetRepo, "rev-parse", h0+"^{tree}"))
	external := strings.TrimSpace(worktreeGit(t, targetRepo, "-c", "user.name=fixture", "-c", "user.email=fixture@localhost", "commit-tree", tree, "-p", h0, "-m", "external head"))
	worktreeGit(t, targetRepo, "update-ref", target.BranchRef, external, h0)
	c.IntegrationGitTarget = target
	c.Workspace.BaseCommit = external
	ref, err := PrepareCandidate(ctx, c, port)
	if err != nil {
		t.Fatal("prepare must import actual target H absent from source", err)
	}
	a, err := ReadCandidate(ctx, c.Workspace.GitRepository, ref)
	if err != nil {
		t.Fatal(err)
	}
	if a.Head != external {
		t.Fatal("stale source head used")
	}
	if _, err = worktreeCommand(ctx, targetRepo, "cat-file", "-e", a.Commit); err == nil {
		t.Fatal("fixture already contains M")
	}
	stage := StageIntegrationCommand{SourceGitRepository: c.Workspace.GitRepository, IntegrationGitTarget: target, Candidate: ref}
	for range 2 {
		if err = StageIntegrationCandidate(ctx, stage); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(worktreeGit(t, targetRepo, "rev-parse", target.BranchRef)); got != external {
			t.Fatal("staging published ref")
		}
	}
	publishStagedCandidate(t, c, ref)
	prepareAndPublishSecondCandidate(t, c, port, h0, a.Commit)
	if got := strings.TrimSpace(worktreeGit(t, c.Workspace.GitRepository, "rev-parse", c.IntegrationBranchRef)); got != h0 {
		t.Fatal("source ref moved")
	}
}

func prepareAndPublishSecondCandidate(t *testing.T, c CandidateCommand, port WorktreeLeasePort, h0, m1 string) {
	t.Helper()
	ctx := context.Background()
	// A second independent implementation still starts from the stale source H0.
	origin := c.Workspace.Origin
	origin.WorkUnit, origin.RunID = "implement", "second-implementation"
	w, err := AllocateWorktree(ctx, WorktreeCommand{GitRepository: c.Workspace.GitRepository, Root: candidateTempDir(t), BaseCommit: h0, Origin: origin}, port)
	if err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, w.Path, "second.txt", "second task\n")
	candidateCommit(t, w.Path)
	c.Implementation, err = CaptureImplementation(ctx, ImplementationCommand{Worktree: w, Commit: strings.TrimSpace(worktreeGit(t, w.Path, "rev-parse", "HEAD")), SourceAgentRun: "agent-run", Finalization: ImplementationFinalization{WorkUnit: "finalize", RunID: "finalize-run", Epoch: 1}}, port)
	if err != nil {
		t.Fatal(err)
	}
	c.Workspace.Origin.RunID = "second-prepare"
	c.Workspace.Root = candidateTempDir(t)
	c.Workspace.BaseCommit, err = ObserveIntegrationHead(ctx, c.IntegrationGitTarget)
	if err != nil || c.Workspace.BaseCommit != m1 {
		t.Fatal("second H is not M1", err)
	}
	second, err := PrepareCandidate(ctx, c, port)
	if err != nil {
		t.Fatal(err)
	}
	if err = StageIntegrationCandidate(ctx, StageIntegrationCommand{SourceGitRepository: c.Workspace.GitRepository, IntegrationGitTarget: c.IntegrationGitTarget, Candidate: second}); err != nil {
		t.Fatal(err)
	}
	publishStagedCandidate(t, c, second)
	if got := strings.TrimSpace(worktreeGit(t, c.Workspace.GitRepository, "rev-parse", c.IntegrationBranchRef)); got != h0 {
		t.Fatal("source ref moved")
	}
}

func publishStagedCandidate(t *testing.T, c CandidateCommand, ref CandidateReference) {
	t.Helper()
	ctx := context.Background()
	a, err := ReadCandidate(ctx, c.Workspace.GitRepository, ref)
	if err != nil {
		t.Fatal(err)
	}
	implementation, err := ReadImplementation(ctx, c.Workspace.GitRepository, c.Implementation)
	if err != nil {
		t.Fatal(err)
	}
	origin := c.Workspace.Origin
	origin.RunID, origin.WorkUnit = "publish-"+origin.RunID, "publish"
	publish := PublishIntegrationCommand{SourceGitRepository: c.Workspace.GitRepository, IntegrationGitTarget: c.IntegrationGitTarget, Admission: PublishIntegrationAdmission{MutationAllowed: true, Intent: origin.RunID, Reservation: "reservation", Origin: origin, IntegrationGitTargetKey: c.IntegrationGitTarget.RepositoryRefKey, Candidate: ref, Head: a.Head, Commit: a.Commit, Tree: a.Tree, ImplementationCommit: implementation.Commit, PrepareRun: a.Preparation.RunID}}
	if _, err = PublishIntegration(ctx, publish); err != nil {
		t.Fatal(err)
	}
	result, err := ReconcileIntegration(ctx, reconciliationFixture(publish))
	if err != nil || !result.RefConfirmed {
		t.Fatal("exact ref not confirmed", err)
	}
}
