//go:build theora_fixture && windows

package bridge

import (
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"testing"
)

func TestDevelopmentOriginalProjectIntegration(t *testing.T) {
	rt, b := developmentRuntimeFixture(t)
	repo, _, old := developmentRepository(t)
	target, err := studio.PinIntegrationGitTarget(t.Context(), old.RepositoryRefKey, repo, old.BranchRef)
	if err != nil {
		t.Fatal(err)
	}
	bundle := publishDevelopmentFixture(t, rt, target)
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	q := developmentClaim(t, rt, "implement", developmentResources(bundle, b.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, q, b)
	candidate := reviewDevelopmentFixture(t, rt, b, "original")
	b.Development.Stage = flow.DevelopmentPublish
	bundle = currentDevelopmentBundle(t, rt)
	q = developmentClaim(t, rt, "publish", developmentResources(bundle, b.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, q, b)
	for range 2 {
		if err := rt.agents.reconcilePublications(t.Context(), q.Project, func(flow.GoalID, flow.TaskID) (studio.IntegrationGitTarget, bool) { return target, true }); err != nil {
			t.Fatal(err)
		}
		assertDevelopmentPublished(t, rt, repo, candidate.Commit, target, candidate)
	}
	if got := developmentGit(t, repo, "status", "--porcelain", "--untracked-files=no"); got != "" {
		t.Fatal("stale original checkout", got)
	}
}
