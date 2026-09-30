//go:build theora_fixture && windows

package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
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
	if receipt.Expansion == nil || len(receipt.Expansion.AddUnits) != 4 {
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

func pendingPublicationFixture(t *testing.T) (*bridgeRuntime, AgentBinding, flow.IntegrationAdmission, studio.CandidateArtifact, string) {
	t.Helper()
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
	return rt, b, admission, candidate, base
}

func TestDevelopmentLostPublishResponseReconcilesAfterReopen(t *testing.T) {
	rt, b, admission, candidate, base := pendingPublicationFixture(t)
	ctx := t.Context()
	repo, target := b.Development.GitRepository, b.Development.IntegrationGitTarget
	q := admission.Intent.Request
	command := flow.AdmitIntegrationCommand{Request: q, CommandID: "lost-publish", Candidate: admission.Intent.Candidate}
	var err error
	if _, err = PublishAdmittedIntegration(ctx, &admission, repo, target, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err = PublishAdmittedIntegration(ctx, &admission, repo, target, func(context.Context) error { return nil }); err == nil {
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
	// Ordinary dispatch confirms publication before asking Flow for more work.
	// This completed Goal has no next claim, so ErrConflict is expected.
	_, err = reopened.agents.dispatchNextFixture(ctx, flow.ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "publication-after-reopen"}, b)
	if !errors.Is(err, studio.ErrConflict) {
		t.Fatal("ordinary dispatch failed before publication reconciliation", err)
	}
	assertDevelopmentPublished(t, reopened, repo, base, target, candidate)
	detail, err := reopened.root.flow.QueryRunDetail(ctx, q.Project, q.Goal, q.RunID)
	if err != nil || detail.Run.SlotState != "quarantined" {
		t.Fatal("ref confirmation discarded unproven private workspace protection", detail, err)
	}
}
