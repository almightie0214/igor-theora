package studio

import (
	"strings"
	"testing"
)

func TestCheckpointCandidateIncludesPreexistingAndNewChanges(t *testing.T) {
	c, lease, first := candidateFixture(t, "fast-forward")
	origin := first.Worktree.Origin
	origin.WorkUnit, origin.RunID, origin.ClaimToken = "second-implement", "second-run", "second-claim"
	next, err := AllocateWorktree(t.Context(), WorktreeCommand{Origin: origin, GitRepository: first.Worktree.GitRepository, Root: candidateTempDir(t), BaseCommit: first.Commit}, lease)
	if err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, next.Path, "second.txt", "second Start change")
	candidateCommit(t, next.Path)
	final := ImplementationCommand{Worktree: next, Commit: strings.TrimSpace(worktreeGit(t, next.Path, "rev-parse", "HEAD")), SourceAgentRun: "second-agent", Finalization: ImplementationFinalization{WorkUnit: "second-finalize", RunID: "second-finalize-run", Epoch: 1}}
	c.Implementation, err = CaptureImplementation(t.Context(), final, lease)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := PrepareCandidate(t.Context(), c, lease)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := ReadCandidate(t.Context(), next.GitRepository, ref)
	if err != nil {
		t.Fatal(err)
	}
	if candidate.Head != c.Workspace.BaseCommit || candidate.Head == next.BaseCommit {
		t.Fatal("implementation base replaced publication head", candidate.Head, next.BaseCommit)
	}
	diff := worktreeGit(t, next.GitRepository, "diff", "--name-only", candidate.Head, candidate.Commit, "--")
	for _, path := range []string{"source.txt", "second.txt"} {
		if !strings.Contains(diff, path) {
			t.Fatal("publication delta omitted checkpoint changes", diff)
		}
	}
}
