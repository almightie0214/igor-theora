//go:build theora_fixture && windows

package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestDevelopmentFindingsFixReview(t *testing.T) {
	for _, kind := range []string{"local", "structural"} {
		t.Run(kind, func(t *testing.T) { testDevelopmentFindingsFix(t, kind, false) })
	}
}

func testDevelopmentFindingsFix(t *testing.T, kind string, general bool) {
	calls := 0
	rt, b := developmentRuntimeWithReview(t, func() string {
		calls++
		if calls > 1 {
			return `{"contract":"findings_and_verdict","summary":"fixed","verdict":"pass","findings":[]}`
		}
		finding := flow.ReviewFinding{ID: "f", Severity: "P2", Path: "source.txt", StartLine: 1, EndLine: 1, Summary: "missing evidence", Detail: "add a repair record"}
		raw, _ := json.Marshal(finding)
		out, _ := json.Marshal(studio.LoopOutput{Contract: "findings_and_verdict", Summary: "changes needed", Verdict: "fail", Findings: []string{string(raw)}})
		return string(out)
	}, general)
	repo, base, target := developmentRepository(t)
	bundle := developmentBundle()
	addDevelopmentTriage(&bundle)
	publishDevelopmentBundleFixture(t, rt, target, bundle)
	d := &DevelopmentBinding{Repository: repo, Target: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement, Assignment: "triage"}
	b.Development = d
	if general {
		b.Execution.Scratch = d.WorktreeRoot
	}
	if kind == "structural" {
		b.Budget.MaxSteps = &studio.BudgetLimit{Value: 2, Source: "fixture", Principal: "fixture", Reason: "resume regression"}
	}
	q := developmentClaim(t, rt, "implement", developmentResources(bundle, d.WorktreeRoot, repo, target.Key))
	if general {
		b = generalProcessBinding(t, rt, q, b)
	}
	implemented := executeDevelopmentFixture(t, rt, q, b)
	if general && len(implemented.Artifacts) == 0 {
		diagnosticGeneralRun(t, rt, q.RunID)
	}
	workspace := readDevelopmentWorkspace(t, d.WorktreeRoot)
	first := reviewDevelopmentFixture(t, rt, b, "first")
	prior := developmentManifest(t, rt, q.RunID)
	settleDevelopmentTriage(t, rt, kind, prior, implemented)
	d.Stage, d.Workspace = flow.DevelopmentFix, &workspace
	b.FixPreviousLane = &prior.Admission.Lane
	b.Execution = prior.Admission.Execution
	fixRoot := filepath.Dir(workspace.Path)
	if general {
		b.Execution.Scratch = fixRoot
	}
	if kind == "structural" {
		d.WorktreeRoot = t.TempDir()
		fixRoot = d.WorktreeRoot
		b.Crew.Profile = crew.ProfileID(crew.RoleFixer)
	}
	resources := developmentResources(currentDevelopmentBundle(t, rt), fixRoot, repo, target.Key)
	q, b = claimDevelopmentFix(t, rt, kind, resources, b)
	if kind == "local" && !general {
		checkDevelopmentFixSafety(t, rt, q, b)
	}
	if general {
		b = generalProcessBinding(t, rt, q, b)
	}
	executeDevelopmentFixture(t, rt, q, b)
	fixed := developmentManifest(t, rt, q.RunID)
	if (fixed.Admission.Lane == prior.Admission.Lane) != (kind == "local") || fixed.Admission.Fix == nil {
		t.Fatal("Fix Lane isolation mismatch")
	}
	next := reviewDevelopmentFixture(t, rt, b, "second")
	if next.Implementation == first.Implementation || next.Tree == first.Tree {
		t.Fatal("Fix reused stale candidate")
	}
	d.Stage = flow.DevelopmentPublish
	q = developmentClaim(t, rt, "publish", developmentResources(currentDevelopmentBundle(t, rt), d.WorktreeRoot, repo, target.Key))
	executeDevelopmentFixture(t, rt, q, b)
	assertDevelopmentPublished(t, rt, repo, base, target, next)
}

func settleDevelopmentTriage(t *testing.T, rt *bridgeRuntime, kind string, prior studio.RunManifest, implemented flow.SettleReceipt) {
	t.Helper()
	triage := developmentClaim(t, rt, "triage", nil)
	material, err := rt.root.flow.ReadClaimMaterial(context.Background(), triage)
	if err != nil {
		t.Fatal(err)
	}
	var verdict flow.ReviewVerdict
	if err = developmentInput(material, "review", &verdict); err != nil {
		t.Fatal(err)
	}
	implementation := implemented.Artifacts["implementation"]
	// The operator-confirmed producer supplies classification; the Reviewer does
	// not grant its own write authority or fabricate assignment lineage.
	assignment, err := flow.NewFixAssignment(verdict, []flow.ConfirmedFinding{{ID: "f", Kind: kind}}, flow.FixLineage{Project: "project", Goal: "goal", Task: "task", SourceRun: material.Inputs["review"].Binding.ProducerRun, PreviousRun: string(prior.ID), PreviousNodeRun: implementation.ProducerRun, ImplementationDigest: material.Inputs["implementation"].Digest}, 2)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(assignment)
	c := fakeResult(triage)
	c.Outputs = []flow.ArtifactOutput{{Port: "assignment", Type: "flow.development.fix_assignment", Version: 1, Payload: raw, Digest: sha256.Sum256(raw)}}
	raw, _ = json.Marshal(flow.ReviewGateEvidence{Binding: verdict.Binding, Outcome: "pass"})
	c.Outputs = append(c.Outputs, flow.ArtifactOutput{Port: "gate", Type: "flow.development.gate_report", Version: 1, Payload: raw, Digest: sha256.Sum256(raw)})
	if _, err = rt.root.flow.Settle(context.Background(), c); err != nil {
		t.Fatal(err)
	}
}

func addDevelopmentTriage(b *flow.GoalBundle) {
	g := &b.Tasks[0].Graph
	g.Nodes = append(g.Nodes, flow.Node{ID: "triage", Key: "triage", ExecutorKey: "operator-triage", Policy: g.Nodes[0].Policy, Outcomes: []string{"done"}, Inputs: []flow.Port{{Name: "review", Type: "flow.development.review_result", Version: 1}, {Name: "implementation", Type: "flow.development.implementation", Version: 1}}, Outputs: []flow.Port{{Name: "assignment", Type: "flow.development.fix_assignment", Version: 1}, {Name: "gate", Type: "flow.development.gate_report", Version: 1}}})
	for i := range g.Edges {
		if g.Edges[i].To == flow.NodeID(flow.DevelopmentPublish) && g.Edges[i].Input == "gate" {
			g.Edges[i].From = "triage"
		}
	}
	g.Edges = append(g.Edges, flow.Edge{From: flow.NodeID(flow.DevelopmentReview), To: "triage", Kind: flow.Consumes, Input: "review", Output: "review"}, flow.Edge{From: flow.NodeID(flow.DevelopmentImplement), To: "triage", Kind: flow.Consumes, Input: "implementation", Output: "implementation"})
}

func developmentManifest(t *testing.T, rt *bridgeRuntime, nodeRun string) studio.RunManifest {
	t.Helper()
	// Read-only diagnostic lookup; production admission owns every row written.
	var id studio.AgentRunID
	var raw []byte
	if err := rt.database.QueryRow("SELECT run_id,admission FROM studio_runs WHERE node_run=?", nodeRun).Scan(&id, &raw); err != nil {
		t.Fatal(err)
	}
	var admission studio.AdmissionSnapshot
	if err := json.Unmarshal(raw, &admission); err != nil {
		t.Fatal(err)
	}
	manifest, err := rt.agents.store.Manifest(context.Background(), admission.Lane, id)
	if err != nil {
		t.Fatal(err)
	}
	return manifest
}

func claimDevelopmentFix(t *testing.T, rt *bridgeRuntime, kind string, resources map[flow.NodeID]flow.ExecutionResources, b AgentBinding) (flow.ExecutionRequest, AgentBinding) {
	t.Helper()
	var q flow.ExecutionRequest
	if kind == "structural" {
		// This first Fix is deliberately budget-fenced before any model Tool.
		r, err := rt.root.flow.Claim(context.Background(), flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "claim-fix", Resources: resources, ReplayClass: flow.ReplaySideEffectFree})
		if err != nil || r.Request == nil {
			t.Fatal(r, err)
		}
		q, b = resumeDevelopmentFixFixture(t, rt, *r.Request, b)
	} else {
		q = developmentClaim(t, rt, "fix", resources)
	}
	return q, b
}
