//go:build theora_fixture && windows

package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func fixDispatchBundle() flow.GoalBundle {
	b := fixSettlementBundle()
	g := &b.Tasks[0].Graph
	seed := g.Nodes[0]
	seed.ID, seed.Key = "context", "context"
	seed.Outputs = nil
	for _, p := range []flow.Port{{Name: "specification", Type: "flow.development.task_specification", Version: 1}, {Name: "target", Type: "flow.development.integration_target", Version: 1}, {Name: "preparation", Type: "flow.development.preparation_result", Version: 1}, {Name: "gate", Type: "flow.development.gate_report", Version: 1}} {
		seed.Outputs = append(seed.Outputs, p)
	}
	implement := g.Nodes[0]
	implement.Outputs = implement.Outputs[:1]
	g.Nodes = []flow.Node{seed, implement}
	g.Edges = nil
	g.Development.Nodes = nil
	for _, stage := range []flow.DevelopmentStage{flow.DevelopmentReview, flow.DevelopmentPublish} {
		contract, _ := flow.DevelopmentContract(stage)
		n := flow.Node{ID: flow.NodeID(stage), Key: flow.NodeKey(stage), ExecutorKey: seed.ExecutorKey, Policy: seed.Policy, Inputs: contract.Inputs, Outputs: contract.Outputs}
		for _, o := range contract.Outcomes {
			n.Outcomes = append(n.Outcomes, string(o))
		}
		g.Nodes = append(g.Nodes, n)
		g.Development.Nodes = append(g.Development.Nodes, flow.DevelopmentNodeBinding{ID: n.ID, Stage: stage, Round: 1, BranchID: "main"})
		for _, p := range n.Inputs {
			from := seed.ID
			switch p.Name {
			case "implementation":
				from = implement.ID
			case "review":
				from = flow.NodeID(flow.DevelopmentReview)
			case "gate":
				if stage == flow.DevelopmentPublish {
					from = "triage"
				}
			}
			g.Edges = append(g.Edges, flow.Edge{From: from, To: n.ID, Kind: flow.Consumes, Input: p.Name, Output: p.Name})
		}
	}
	triage := seed
	triage.ID, triage.Key = "triage", "triage"
	triage.Inputs = []flow.Port{{Name: "review", Type: "flow.development.review_result", Version: 1}}
	triage.Outputs = []flow.Port{{Name: "assignment", Type: "flow.development.fix_assignment", Version: 1}, {Name: "gate", Type: "flow.development.gate_report", Version: 1}}
	g.Nodes = append(g.Nodes, triage)
	g.Edges = append(g.Edges, flow.Edge{From: flow.NodeID(flow.DevelopmentReview), To: "triage", Kind: flow.Consumes, Input: "review", Output: "review"}, flow.Edge{From: flow.NodeID(flow.DevelopmentReview), To: flow.NodeID(flow.DevelopmentPublish), Kind: flow.OnOutcome, Outcome: "pass"}, flow.Edge{From: "context", To: implement.ID, Kind: flow.RequiresSuccess})
	return b
}

func dispatchReviewBinding() flow.ReviewBinding {
	return flow.ReviewBinding{Candidate: flow.ReviewCandidateReference{Object: "candidate.json", Digest: sha256.Sum256([]byte("candidate"))}, Gate: flow.ReviewGateReference{Path: "gate.json", Digest: sha256.Sum256([]byte("gate"))}, Head: strings.Repeat("a", 40), Commit: strings.Repeat("b", 40), Tree: strings.Repeat("c", 40)}
}

func settleDispatchContext(t *testing.T, rt *bridgeRuntime, b flow.GoalBundle) {
	t.Helper()
	q := harnessClaim(t, rt.root.flow, "context")
	c := fakeResult(q)
	for _, p := range b.Tasks[0].Graph.Nodes[0].Outputs {
		var value any = p.Name
		switch p.Name {
		case "preparation":
			value = struct{ Candidate flow.ReviewCandidateReference }{dispatchReviewBinding().Candidate}
		case "gate":
			value = flow.ReviewGateEvidence{Binding: dispatchReviewBinding(), Outcome: "pass"}
		}
		raw, _ := json.Marshal(value)
		c.Outputs = append(c.Outputs, flow.ArtifactOutput{Port: p.Name, Type: p.Type, Version: p.Version, Payload: raw, Digest: sha256.Sum256(raw)})
	}
	if _, err := rt.root.flow.Settle(context.Background(), c); err != nil {
		t.Fatal(err)
	}
}

func dispatchFixReview(t *testing.T, rt *bridgeRuntime, previous studio.RunManifest, implementation flow.ArtifactBinding) {
	t.Helper()
	ctx := context.Background()
	r := rt.root.flow
	q := harnessClaim(t, r, "review")
	v := flow.ReviewVerdict{Version: 1, Binding: dispatchReviewBinding(), Verdict: flow.DevelopmentChangesRequested, Findings: []flow.ReviewFinding{{ID: "f", Severity: "P2", Path: "x", StartLine: 1, EndLine: 1, Summary: "local", Detail: "repair"}}}
	raw, _ := json.Marshal(v)
	c := fakeResult(q)
	c.Outcome = "changes_requested"
	c.Outputs = []flow.ArtifactOutput{{Port: "review", Type: "flow.development.review_result", Version: 1, Payload: raw, Digest: sha256.Sum256(raw)}}
	plan, err := r.PlanDevelopment(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	app := flow.DevelopmentExpansionApplication{Plan: plan}
	ids := map[flow.DevelopmentStage]flow.NodeID{}
	for _, n := range plan.AddNodes {
		ids[n.Stage] = n.ID
	}
	for _, n := range plan.AddNodes {
		contract, _ := flow.DevelopmentContract(n.Stage)
		for _, p := range contract.Inputs {
			from := flow.NodeID("context")
			switch p.Name {
			case "assignment":
				from = "triage"
			case "implementation":
				from = ids[flow.DevelopmentFix]
				if n.Stage == flow.DevelopmentFix {
					from = "produce"
				}
			case "preparation":
				from = ids[flow.DevelopmentPrepare]
			case "gate":
				from = ids[flow.DevelopmentGate]
			case "review":
				from = ids[flow.DevelopmentReview]
			}
			app.Bindings = append(app.Bindings, flow.Edge{From: from, To: n.ID, Kind: flow.Consumes, Input: p.Name, Output: p.Name})
		}
	}
	material, err := r.ReadClaimMaterial(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	a, err := flow.NewFixAssignment(v, []flow.ConfirmedFinding{{ID: "f", Kind: "local"}}, flow.FixLineage{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), SourceRun: q.RunID, PreviousRun: string(previous.ID), PreviousNodeRun: implementation.ProducerRun, ImplementationDigest: material.Inputs["implementation"].Digest}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.SettleDevelopment(ctx, c, app); err != nil {
		t.Fatal(err)
	}
	triage := harnessClaim(t, r, "triage")
	c = fakeResult(triage)
	raw, _ = json.Marshal(a)
	c.Outputs = []flow.ArtifactOutput{{Port: "assignment", Type: "flow.development.fix_assignment", Version: 1, Payload: raw, Digest: sha256.Sum256(raw)}}
	raw, _ = json.Marshal(flow.ReviewGateEvidence{Binding: dispatchReviewBinding(), Outcome: "pass"})
	c.Outputs = append(c.Outputs, flow.ArtifactOutput{Port: "gate", Type: "flow.development.gate_report", Version: 1, Payload: raw, Digest: sha256.Sum256(raw)})
	if _, err = r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
}

func TestFixDispatchAcceptsImplementationAndActivatesPrepare(t *testing.T) {
	for _, resumed := range []bool{false, true} {
		t.Run(map[bool]string{false: "initial", true: "resumed"}[resumed], func(t *testing.T) { testFixDispatchReplacement(t, resumed) })
	}
}

func testFixDispatchReplacement(t *testing.T, resumed bool) {
	ctx := context.Background()
	config := resolvedTestConfig(t, t.TempDir())
	rt, err := openRuntime(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: implementWireFixture{wire}})
	account, catalog := fixtureOperatorAccount(t, rt, "fix")
	binding := fixtureProductionBinding(t, rt, []studio.AccountSnapshot{account}, []studio.CodexObservations{catalog})
	binding.Crew.Profile = crew.ProfileID(crew.RoleImplementer)
	binding.Output = flow.Port{Name: "implementation", Type: "flow.development.implementation", Version: 1}
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	b := fixDispatchBundle()
	if _, err = rt.root.flow.Publish(ctx, flow.PublishCommand{Project: b.Project, CommandID: "publish-fix", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, b.Project)
	settleDispatchContext(t, rt, b)
	original, err := rt.agents.DispatchNext(ctx, flow.ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "implement", ReplayClass: flow.ReplaySideEffectFree}, binding)
	if err != nil {
		t.Fatal(err)
	}
	var previous studio.RunManifest
	var raw []byte
	if err = rt.database.QueryRow(`SELECT run_id,admission FROM studio_runs WHERE node_run=?`, original.RunID).Scan(&previous.ID, &raw); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &previous.Admission); err != nil {
		t.Fatal(err)
	}
	dispatchFixReview(t, rt, previous, original.Artifacts["implementation"])
	binding.FixPreviousLane = &previous.Admission.Lane
	binding.Outcome = "fixed"
	if resumed {
		binding = parkAndResumeFix(t, rt, b, binding)
	}
	rt = crashFixBeforeFlowSettlement(t, rt, config, b, binding)
	defer rt.Close()
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: implementWireFixture{wire}})
	rt.agents = newAgentRuntime(rt.root, rt.agents.store)
	fixed, err := rt.agents.DispatchNext(ctx, flow.ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "fix-dispatch", ReplayClass: flow.ReplaySideEffectFree}, binding)
	if err != nil {
		t.Fatal(err)
	}
	if fixed.Expansion == nil || len(fixed.Artifacts) != 1 {
		var diagnostic []byte
		_ = rt.database.QueryRow(`SELECT result FROM flow_runs WHERE id=?`, fixed.RunID).Scan(&diagnostic)
		t.Fatalf("Fix not accepted: %+v %s", fixed, diagnostic)
	}
	next := harnessClaim(t, rt.root.flow, "prepare")
	if next.Inputs["implementation"].ProducerRun != fixed.RunID {
		t.Fatal("stale implementation")
	}
}
