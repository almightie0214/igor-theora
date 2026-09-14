package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func conflictResultManifest(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest) studio.RunManifest {
	t.Helper()
	ctx := context.Background()
	publish := crewRuntimeFixture(t)
	revision, err := rt.root.crew.Publish(ctx, publish)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := rt.root.crew.Resolve(ctx, crew.ResolveRequest{Project: "project", Revision: revision.Revision, ConfigDigest: revision.Digest, Agent: crew.AgentID(publish.Registry.Roles[0].ID)})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(snapshot.Material())
	if err != nil {
		t.Fatal(err)
	}
	m := studio.RunManifest{ID: "repair-studio", Digest: [32]byte{1}}
	m.Admission.Crew, m.Admission.CrewDigest = raw, snapshot.Digest()
	material, err := rt.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(q)
	var request studio.NodeRunRequest
	if err = json.Unmarshal(raw, &request); err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(material)
	request.Material = &studio.TaskMaterial{}
	if err = json.Unmarshal(raw, request.Material); err != nil {
		t.Fatal(err)
	}
	m.Admission.Origin = studio.ExecutionOrigin{Kind: studio.OriginNodeRun, NodeRun: &request}
	m.Admission.Fix = &studio.FixAdmission{}
	return m
}

func conflictResultWorkspace(t *testing.T, mode flow.ConflictRepairAction, q flow.ExecutionRequest, w studio.WorktreeReceipt) studio.WorktreeReceipt {
	t.Helper()
	if mode != flow.ConflictIsolatedFixer {
		return w
	}
	origin := studio.WorktreeOrigin{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), Node: string(q.Node), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
	if err := os.Mkdir(w.GitRepository+"/repair", 0700); err != nil {
		t.Fatal(err)
	}
	// Allocate below the leased repository for this isolated test checkout.
	isolated, err := studio.AllocateWorktree(context.Background(), studio.WorktreeCommand{Origin: origin, GitRepository: w.GitRepository, Root: w.GitRepository + "/repair", BaseCommit: w.BaseCommit}, studio.WorktreeLeasePort{Validate: func(context.Context, studio.WorktreeOrigin, string) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	return isolated
}

func TestConflictResultNormalizedEnvelope(t *testing.T) {
	for _, mode := range []flow.ConflictRepairAction{flow.ConflictOriginalImplementer, flow.ConflictIsolatedFixer} {
		t.Run(string(mode), func(t *testing.T) { testConflictResultEnvelope(t, mode) })
	}
}

func testConflictResultEnvelope(t *testing.T, mode flow.ConflictRepairAction) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	ref, w := conflictResultSeed(t, rt.root.flow)
	receipt := conflictResultAssignment(t, rt.root.flow, mode, ref, w.Origin.RunID)
	claim, err := rt.root.flow.Claim(ctx, flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "repair", ReplayClass: flow.ReplaySideEffectFree, Resources: map[flow.NodeID]flow.ExecutionResources{receipt.Nodes[0]: {WritePaths: []string{w.GitRepository, w.Path}}}})
	if err != nil || claim.Request == nil {
		t.Fatal(claim, err)
	}
	q := *claim.Request
	w = conflictResultWorkspace(t, mode, q, w)
	m := conflictResultManifest(t, rt, q)
	b := AgentBinding{RepairWorkspace: &w, FixPreviousLane: &studio.LaneRef{}, Execution: studio.ExecutionScope{Workspace: w.Path}, Output: flow.Port{Name: "implementation", Type: "flow.development.implementation", Version: 1}, Outcome: "fixed"}
	raw, _ := json.Marshal(ref)
	r := studio.LoopResult{Run: m.ID, ManifestDigest: m.Digest, Outcome: "completed", Budget: &studio.BudgetSummary{}, Output: &studio.LoopOutput{Contract: "revised_artifact", Summary: "resolved", Reference: string(raw)}}
	raw, _ = json.Marshal(r.Output)
	r.OutputDigest = sha256.Sum256(raw)
	c, err := normalizeAgentResult(q, m, r, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	captured, err := rt.agents.captureConflictResult(ctx, q, b, m, c)
	if err != nil {
		t.Fatal("normalized conflict result rejected", err)
	}
	var fixed studio.ImplementationReference
	if err = json.Unmarshal(captured.Outputs[0].Payload, &fixed); err != nil {
		t.Fatal(err)
	}
	artifact, err := studio.ReadImplementation(ctx, w.GitRepository, fixed)
	if err != nil || artifact.Provenance.RunID != q.RunID || artifact.Provenance.WorktreeOwner != w.Owner {
		t.Fatal("repair provenance", artifact, err)
	}
	if captured.Class != "success" || captured.Outputs[0].Digest != sha256.Sum256(captured.Outputs[0].Payload) {
		t.Fatal("invalid captured output")
	}
	settlement := &claimSettlement{}
	accepted, err := settlement.settleFix(ctx, rt.root.flow, captured)
	if err != nil || accepted.Artifacts["implementation"].ProducerRun != q.RunID {
		t.Fatal("repaired Artifact settlement", accepted, err)
	}
}
