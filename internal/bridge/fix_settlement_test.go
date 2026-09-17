package bridge

import (
	"context"
	"crypto/sha256"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func fixSettlementBundle() flow.GoalBundle {
	b := harnessBundle()
	b.Tasks = b.Tasks[:1]
	b.Edges = nil
	g := &b.Tasks[0].Graph
	seed := g.Nodes[0]
	seed.Outputs = []flow.Port{{Name: "implementation", Type: "flow.development.implementation"}, {Name: "assignment", Type: "flow.development.fix_assignment"}, {Name: "target", Type: "flow.development.integration_target"}}
	seed.Outputs = append(seed.Outputs, flow.Port{Name: "specification", Type: "flow.development.task_specification"})
	g.Nodes = []flow.Node{seed}
	g.Edges = nil
	g.Development = &flow.DevelopmentGraphTemplate{Policy: flow.DevelopmentTemplatePolicy{MaxRounds: 3}, IntegrationGitTargetKey: "target"}
	for _, stage := range []flow.DevelopmentStage{flow.DevelopmentFix, flow.DevelopmentFinalize, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentPublish} {
		contract, _ := flow.DevelopmentContract(stage)
		n := flow.Node{ID: flow.NodeID(stage), Key: flow.NodeKey(stage), ExecutorKey: seed.ExecutorKey, Policy: seed.Policy, Inputs: contract.Inputs, Outputs: contract.Outputs}
		for _, outcome := range contract.Outcomes {
			n.Outcomes = append(n.Outcomes, string(outcome))
		}
		g.Nodes = append(g.Nodes, n)
		g.Development.Nodes = append(g.Development.Nodes, flow.DevelopmentNodeBinding{ID: n.ID, Stage: stage, Round: 1, BranchID: "main"})
		for _, port := range n.Inputs {
			from := seed.ID
			switch port.Name {
			case "implementation":
				if stage != flow.DevelopmentFix {
					from = flow.NodeID(flow.DevelopmentFinalize)
				}
			case "submission":
				from = flow.NodeID(flow.DevelopmentFix)
			case "preparation":
				from = flow.NodeID(flow.DevelopmentPrepare)
			case "gate":
				from = flow.NodeID(flow.DevelopmentGate)
			case "review":
				from = flow.NodeID(flow.DevelopmentReview)
			}
			g.Edges = append(g.Edges, flow.Edge{From: from, To: n.ID, Kind: flow.Consumes, Input: port.Name, Output: port.Name})
		}
	}
	for _, stage := range []flow.DevelopmentStage{flow.DevelopmentFix, flow.DevelopmentFinalize, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentPublish} {
		g.Development.Executors = append(g.Development.Executors, flow.DevelopmentExecutor{Stage: stage, ExecutorKey: seed.ExecutorKey, Policy: *seed.Policy})
	}
	g.Edges = append(g.Edges,
		flow.Edge{From: flow.NodeID(flow.DevelopmentFix), To: flow.NodeID(flow.DevelopmentFinalize), Kind: flow.OnOutcome, Outcome: "submitted"},
		flow.Edge{From: flow.NodeID(flow.DevelopmentFinalize), To: flow.NodeID(flow.DevelopmentPrepare), Kind: flow.OnOutcome, Outcome: "finalized"},
	)
	stages := []flow.DevelopmentStage{flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentPublish}
	outcomes := []string{"clean", "gate_passed", "pass"}
	for i := 0; i < 3; i++ {
		g.Edges = append(g.Edges, flow.Edge{From: flow.NodeID(stages[i]), To: flow.NodeID(stages[i+1]), Kind: flow.OnOutcome, Outcome: outcomes[i]})
	}
	g.CompletionNodes = []flow.NodeID{flow.NodeID(flow.DevelopmentPublish)}
	return b
}

func TestFixSettlementActivatesPrepare(t *testing.T) {
	ctx := context.Background()
	rt, err := openRuntime(ctx, resolvedTestConfig(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	r := rt.root.flow
	b := fixSettlementBundle()
	if _, err = r.Publish(ctx, flow.PublishCommand{Project: b.Project, CommandID: "fix-publish", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, r, b.Project)
	seed := harnessClaim(t, r, "seed")
	c := fakeResult(seed)
	c.Outputs = nil
	for _, port := range b.Tasks[0].Graph.Nodes[0].Outputs {
		raw := []byte(port.Name)
		c.Outputs = append(c.Outputs, flow.ArtifactOutput{Port: port.Name, Type: port.Type, Payload: raw, Digest: sha256.Sum256(raw)})
	}
	if _, err = r.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
	q := harnessClaim(t, r, "fix")
	c = fakeResult(q)
	c.Outcome = "submitted"
	raw := []byte("sealed submission")
	c.Outputs = []flow.ArtifactOutput{{Port: "submission", Type: "flow.development.implementation_submission", Payload: raw, Digest: sha256.Sum256(raw)}}
	settlement := &claimSettlement{}
	receipt, err := settlement.settleFix(ctx, r, c)
	if err != nil {
		t.Fatal(err)
	}
	if !settlement.completed || receipt.Artifacts["submission"].ProducerRun != q.RunID {
		t.Fatal("Fix result not accepted")
	}
	finalize := harnessClaim(t, r, "finalize")
	final := fakeResult(finalize)
	final.Outcome = "finalized"
	raw = []byte("new implementation")
	final.Outputs = []flow.ArtifactOutput{{Port: "implementation", Type: "flow.development.implementation", Payload: raw, Digest: sha256.Sum256(raw)}}
	if _, err = r.SettleDevelopmentResult(ctx, final, ""); err != nil {
		t.Fatal(err)
	}
	next := harnessClaim(t, r, "prepare")
	if next.Node != flow.NodeID(flow.DevelopmentPrepare) || next.Inputs["implementation"].ProducerRun != finalize.RunID {
		t.Fatal("Prepare did not consume fixed artifact")
	}
}
