//go:build theora_fixture && windows

package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestDevelopmentFullTask(t *testing.T) {
	rt, b := developmentRuntimeFixture(t)
	repo, base, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	q := developmentClaim(t, rt, "implement", developmentResources(bundle, b.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	if receipt := executeDevelopmentFixture(t, rt, q, b); len(receipt.Artifacts) != 1 {
		t.Fatal(receipt)
	}
	candidate := reviewDevelopmentFixture(t, rt, b, "first")
	b.Development.Stage = flow.DevelopmentPublish
	bundle = currentDevelopmentBundle(t, rt)
	q = developmentClaim(t, rt, "publish", developmentResources(bundle, b.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, q, b)
	assertDevelopmentPublished(t, rt, repo, base, target, candidate)
}

func publishDevelopmentFixture(t *testing.T, rt *bridgeRuntime, target studio.IntegrationGitTarget) flow.GoalBundle {
	t.Helper()
	bundle := developmentBundle()
	publishDevelopmentBundleFixture(t, rt, target, bundle)
	return bundle
}

func publishDevelopmentBundleFixture(t *testing.T, rt *bridgeRuntime, target studio.IntegrationGitTarget, bundle flow.GoalBundle) {
	t.Helper()
	ctx := context.Background()
	if _, err := rt.root.flow.Publish(ctx, flow.PublishCommand{Project: bundle.Project, CommandID: "publish", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, bundle.Project)
	q := developmentClaim(t, rt, "input", nil)
	c := fakeResult(q)
	for _, p := range bundle.Tasks[0].Graph.Nodes[0].Outputs {
		value := p.Name
		if p.Name == "target" {
			value = target.RepositoryRefKey
		}
		raw, _ := json.Marshal(value)
		c.Outputs = append(c.Outputs, flow.ArtifactOutput{Port: p.Name, Type: p.Type, Version: p.Version, Payload: raw, Digest: sha256.Sum256(raw)})
	}
	if _, err := rt.root.flow.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
}

func currentDevelopmentBundle(t *testing.T, rt *bridgeRuntime) flow.GoalBundle {
	t.Helper()
	b, err := rt.root.flow.QueryBundle(context.Background(), "project", "goal", 0)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func reviewDevelopmentFixture(t *testing.T, rt *bridgeRuntime, b AgentBinding, id string) studio.CandidateArtifact {
	t.Helper()
	d := b.Development
	d.Stage, d.WorktreeRoot = flow.DevelopmentPrepare, t.TempDir()
	bundle := currentDevelopmentBundle(t, rt)
	q := developmentClaim(t, rt, id+"-prepare", developmentResources(bundle, d.WorktreeRoot, d.GitRepository, d.IntegrationGitTarget.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, q, b)
	d.Stage = flow.DevelopmentGate
	q = developmentClaim(t, rt, id+"-gate", developmentResources(bundle, d.WorktreeRoot, d.GitRepository, d.IntegrationGitTarget.RepositoryRefKey))
	material, err := rt.root.flow.ReadClaimMaterial(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	var envelope PreparationArtifact
	if err = developmentInput(material, "preparation", &envelope); err != nil {
		t.Fatal(err)
	}
	candidate, err := studio.ReadCandidate(context.Background(), d.GitRepository, *envelope.Candidate)
	if err != nil {
		t.Fatal(err)
	}
	workspace := readDevelopmentWorkspace(t, d.WorktreeRoot)
	if workspace.Origin.RunID != candidate.Preparation.RunID {
		t.Fatal("wrong prepare allocation")
	}
	scratch := makeDevelopmentScratch(t, d.WorktreeRoot)
	d.Gate = developmentGateApproval(t, rt, *envelope.Candidate, workspace, scratch)
	d.GateCurrent = func(ctx context.Context, p studio.ProcessApproval) error {
		return rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{workspace.Path, scratch}})
	}
	executeDevelopmentFixture(t, rt, q, b)
	d.Stage = flow.DevelopmentReview
	b.Crew.Agent, b.Crew.Tools = crew.AgentID(crew.RoleReviewer), []crew.ToolID{"workspace.read"}
	b.Execution.Scratch = t.TempDir()
	q = developmentClaim(t, rt, id+"-review", nil)
	executeDevelopmentFixture(t, rt, q, b)
	return candidate
}

func assertDevelopmentPublished(t *testing.T, rt *bridgeRuntime, repo, base string, target studio.IntegrationGitTarget, candidate studio.CandidateArtifact) {
	t.Helper()
	state, err := rt.root.flow.QueryRuntime(context.Background(), "project", "goal")
	if err != nil || state.Tasks["task"] != flow.TaskSucceeded {
		t.Fatal(state, err)
	}
	if developmentGit(t, target.GitRepository, "rev-parse", target.BranchRef) != candidate.Commit || developmentGit(t, repo, "rev-parse", "HEAD") != base {
		t.Fatal("publication/source identity")
	}
	t.Logf("C/H/M lineage H=%s M=%s tree=%s prepare=%s", candidate.Head, candidate.Commit, candidate.Tree, candidate.Preparation.RunID)
}

func developmentClaim(t *testing.T, rt *bridgeRuntime, id string, resources map[flow.NodeID]flow.ExecutionResources) flow.ExecutionRequest {
	t.Helper()
	receipt, err := rt.root.flow.Claim(context.Background(), flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "claim-" + id, Resources: resources, ReplayClass: flow.ReplayUnknown})
	if err != nil || receipt.Request == nil {
		t.Fatalf("claim %s: %+v %v", id, receipt, err)
	}
	return *receipt.Request
}
func developmentResources(bundle flow.GoalBundle, root, repo, target string) map[flow.NodeID]flow.ExecutionResources {
	resources := map[flow.NodeID]flow.ExecutionResources{}
	for _, task := range bundle.Tasks {
		for _, node := range task.Graph.Nodes {
			resources[node.ID] = flow.ExecutionResources{WritePaths: []string{root}, EffectKeys: []string{repo, target}}
		}
	}
	return resources
}
func executeDevelopmentFixture(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, b AgentBinding) flow.SettleReceipt {
	t.Helper()
	receipt, err := withAgentClaimLease(context.Background(), q, flowClaimLeaseDuration/3, rt.root.flow.RenewLease, func(ctx context.Context, s *claimSettlement) (flow.SettleReceipt, error) {
		return rt.agents.executeClaim(ctx, q, b, s)
	})
	if err != nil {
		t.Fatal(q.Node, err)
	}
	return receipt
}
func developmentGateApproval(t *testing.T, rt *bridgeRuntime, candidate studio.CandidateReference, workspace studio.WorktreeReceipt, scratch string) studio.StructuralGateCommand {
	t.Helper()
	executable, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	command := studio.StructuralGateCommand{Candidate: candidate, Workspace: workspace, GoExecutable: executable, Execution: studio.ExecutionScope{Workspace: workspace.Path, Scratch: scratch, Profile: "trusted-local-" + runtime.GOOS, Platform: runtime.GOOS + "/" + runtime.GOARCH, Revision: 1}}
	command.Execution.ScopeDigest = studio.StructuralGateScopeDigest(command)
	var profile studio.ProcessProfile
	for _, p := range studio.ProcessProfiles() {
		if p.ID == command.Execution.Profile {
			profile = p
		}
	}
	approval, err := rt.agents.store.ApproveProcess(context.Background(), studio.ProcessCaller{Project: "project", Principal: "fixture", PolicyRevision: "fixture", Operator: true}, studio.ApprovalCommand{Project: "project", Command: "gate-" + scratch, Approver: "fixture", PolicyRevision: "fixture", Profile: profile.ID, ProfileRevision: profile.Revision, Platform: profile.Platform, ScopeDigest: command.Execution.ScopeDigest, RiskRevision: profile.RiskRevision, RiskDigest: profile.RiskDigest, ApprovedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(5 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	command.Execution.ApprovalID = approval.ID
	return command
}

func TestDevelopmentNestedParents(t *testing.T) {
	rt, b := developmentRuntimeFixture(t)
	repo, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	q := developmentClaim(t, rt, "nested-implement", developmentResources(bundle, b.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	if receipt := executeDevelopmentFixture(t, rt, q, b); len(receipt.Artifacts) != 1 {
		t.Fatal(receipt)
	}
	m := developmentManifest(t, rt, q.RunID)
	files, err := filepath.Glob(filepath.Join(m.Admission.Execution.Workspace, "nested", "parents", "*.txt"))
	if err != nil || len(files) != 1 {
		t.Fatal("nested file missing", files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil || string(data) != "implemented\n" {
		t.Fatalf("nested file content: %q %v", data, err)
	}
	t.Log("normal Implement fixture created the nested file with exact expected bytes")
}
