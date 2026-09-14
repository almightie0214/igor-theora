//go:build theora_fixture && windows

package bridge

import (
	"context"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"testing"
)

func TestDevelopmentTwoTasksFollowTargetLineage(t *testing.T) {
	repo, base, target := developmentRepository(t)
	var previous studio.CandidateArtifact
	for round := 0; round < 2; round++ {
		rt, b := developmentRuntimeFixture(t)
		bundle := developmentBundle()
		if round > 0 {
			bundle.Tasks[0].ID = "task-2"
			bundle.Tasks[0].Key = "task-2"
			bundle.Tasks[0].Graph.Revision.ID = "task-2-graph"
		}
		publishDevelopmentBundleFixture(t, rt, target, bundle)
		d := &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
		b.Development = d
		q := developmentClaim(t, rt, "implement", developmentResources(bundle, d.WorktreeRoot, repo, target.RepositoryRefKey))
		executeDevelopmentFixture(t, rt, q, b)
		candidate := reviewDevelopmentFixture(t, rt, b, "first")
		implementation, err := studio.ReadImplementation(context.Background(), repo, candidate.Implementation)
		if err != nil {
			t.Fatal(err)
		}
		if round > 0 && (candidate.Head != previous.Commit || implementation.Base != previous.Commit) {
			t.Fatal("second task used stale source head", implementation, candidate, previous)
		}
		d.Stage = flow.DevelopmentPublish
		q = developmentClaim(t, rt, "publish", developmentResources(currentDevelopmentBundle(t, rt), d.WorktreeRoot, repo, target.RepositoryRefKey))
		executeDevelopmentFixture(t, rt, q, b)
		state, err := rt.root.flow.QueryRuntime(context.Background(), "project", "goal")
		if err != nil || state.Tasks[bundle.Tasks[0].ID] != flow.TaskSucceeded {
			t.Fatal(state, err)
		}
		if developmentGit(t, target.GitRepository, "rev-parse", target.BranchRef) != candidate.Commit || developmentGit(t, repo, "rev-parse", "HEAD") != base {
			t.Fatal("publication/source identity")
		}
		previous = candidate
	}
}
