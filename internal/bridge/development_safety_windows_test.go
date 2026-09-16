//go:build theora_fixture && windows

package bridge

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestDevelopmentGateRejectsChangedTreeAndMissingScratchLease(t *testing.T) {
	rt, b := developmentRuntimeFixture(t)
	repo, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	d := &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	b.Development = d
	q := developmentClaim(t, rt, "implement", developmentResources(bundle, d.WorktreeRoot, repo, target.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, q, b)
	d.Stage, d.WorktreeRoot = flow.DevelopmentPrepare, t.TempDir()
	q = developmentClaim(t, rt, "prepare", developmentResources(bundle, d.WorktreeRoot, repo, target.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, q, b)
	d.Stage = flow.DevelopmentGate
	q = developmentClaim(t, rt, "gate", developmentResources(bundle, d.WorktreeRoot, repo, target.RepositoryRefKey))
	ctx := context.Background()
	material, err := rt.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	var prepared PreparationArtifact
	if err = developmentInput(material, "preparation", &prepared); err != nil {
		t.Fatal(err)
	}
	workspace := readDevelopmentWorkspace(t, d.WorktreeRoot)
	d.Gate = developmentGateApproval(t, rt, studio.CandidateReference(*prepared.Candidate), workspace, t.TempDir())
	d.GateCurrent = func(context.Context, studio.ProcessApproval) error { return nil }
	if _, err = rt.agents.developmentGate(ctx, q, b, material); err == nil {
		t.Fatal("unclaimed scratch authorized")
	}
	scratch := makeDevelopmentScratch(t, d.WorktreeRoot)
	d.Gate = developmentGateApproval(t, rt, studio.CandidateReference(*prepared.Candidate), workspace, scratch)
	if err = os.WriteFile(filepath.Join(workspace.Path, "source.txt"), []byte("tampered\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = rt.agents.developmentGate(ctx, q, b, material); err == nil {
		t.Fatal("changed candidate checkout authorized")
	}
	if _, err = os.Stat(filepath.Join(scratch, "structural-gate")); !os.IsNotExist(err) {
		t.Fatal("gate process intent created before validation", err)
	}
}
