//go:build theora_fixture && windows

package bridge

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestDevelopmentHeadChangeRepreparesActualTarget(t *testing.T) {
	rt, b := developmentRuntimeFixture(t)
	repo, base, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	d := &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	b.Development = d
	q := developmentClaim(t, rt, "implement", developmentResources(bundle, d.WorktreeRoot, repo, target.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, q, b)
	first := reviewDevelopmentFixture(t, rt, b, "first")
	// External commit exists only in the separate target, not source HEAD.
	external := filepath.Join(t.TempDir(), "external")
	developmentGit(t, repo, "clone", target.GitRepository, external)
	if err := os.WriteFile(filepath.Join(external, "external.txt"), []byte("external\n"), 0600); err != nil {
		t.Fatal(err)
	}
	developmentGit(t, external, "add", "-A")
	developmentGit(t, external, "commit", "-qm", "external")
	developmentGit(t, external, "push", "origin", "HEAD:refs/heads/main")
	head := developmentGit(t, target.GitRepository, "rev-parse", target.BranchRef)
	d.Stage = flow.DevelopmentPublish
	q = developmentClaim(t, rt, "old-publish", developmentResources(currentDevelopmentBundle(t, rt), d.WorktreeRoot, repo, target.RepositoryRefKey))
	receipt := executeDevelopmentFixture(t, rt, q, b)
	if receipt.Expansion == nil || len(receipt.Expansion.AddNodes) != 4 {
		t.Fatal(receipt)
	}
	next := reviewDevelopmentFixture(t, rt, b, "reprepare")
	if next.Head != head || next.Head == first.Head || next.Implementation != first.Implementation {
		t.Fatal(first, next)
	}
	d.Stage = flow.DevelopmentPublish
	q = developmentClaim(t, rt, "new-publish", developmentResources(currentDevelopmentBundle(t, rt), d.WorktreeRoot, repo, target.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, q, b)
	assertDevelopmentPublished(t, rt, repo, base, target, next)
}

func TestDevelopmentLostPublishResponseReconcilesAfterReopen(t *testing.T) {
	rt, b := developmentRuntimeFixture(t)
	repo, base, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	d := &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	b.Development = d
	q := developmentClaim(t, rt, "implement", developmentResources(bundle, d.WorktreeRoot, repo, target.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, q, b)
	candidate := reviewDevelopmentFixture(t, rt, b, "first")
	d.Stage = flow.DevelopmentPublish
	q = developmentClaim(t, rt, "publish", developmentResources(currentDevelopmentBundle(t, rt), d.WorktreeRoot, repo, target.RepositoryRefKey))
	ctx := context.Background()
	material, err := rt.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := developmentCandidate(ctx, d, material)
	if err != nil {
		t.Fatal(err)
	}
	command := flow.AdmitIntegrationCommand{Request: q, CommandID: "lost-publish", Candidate: evidence}
	admission, err := rt.root.flow.AdmitIntegration(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = PublishAdmittedIntegration(ctx, &admission, repo, target); err != nil {
		t.Fatal(err)
	}
	if _, err = PublishAdmittedIntegration(ctx, &admission, repo, target); err == nil {
		t.Fatal("blind replay")
	}
	replay, err := rt.root.flow.AdmitIntegration(ctx, command)
	if err != nil || replay.MutationAllowed {
		t.Fatal(replay, err)
	}
	state, err := rt.root.flow.QueryRuntime(ctx, "project", "goal")
	if err != nil || state.Tasks["task"] == flow.TaskSucceeded {
		t.Fatal(state, err)
	}
	// Reopen owner runtime without mutation capability; only the durable identity
	// and operator target pin survive. No fixture SQL changes lifecycle state.
	directory := filepath.Dir(rt.lease.file.Name())
	if err = rt.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openRuntime(ctx, resolvedTestConfig(t, directory))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if _, err = reopened.agents.ReconcileDevelopment(ctx, "project", admission.Intent.Identity, target); err != nil {
		t.Fatal(err)
	}
	assertDevelopmentPublished(t, reopened, repo, base, target, candidate)
}
