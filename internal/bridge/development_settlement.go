package bridge

import (
	"context"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func (s *claimSettlement) settleDevelopment(ctx context.Context, root flow.Root, q flow.ExecutionRequest, c flow.SettleCommand, assignment flow.NodeID) (flow.SettleReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	plan, err := root.PlanDevelopment(ctx, c)
	if err != nil {
		return flow.SettleReceipt{}, err
	}
	app := flow.DevelopmentExpansionApplication{Plan: plan}
	if len(plan.AddNodes) != 0 {
		bundle, err := root.QueryBundle(ctx, q.Project, q.Goal, 0)
		if err != nil {
			return flow.SettleReceipt{}, err
		}
		for _, task := range bundle.Tasks {
			if task.ID == q.Task {
				app.Bindings, err = developmentBindings(task.Graph, q.Node, plan, assignment)
				if err != nil {
					return flow.SettleReceipt{}, err
				}
			}
		}
	}
	receipt, err := root.SettleDevelopment(ctx, c, app)
	if err == nil {
		s.completed = true
	}
	return receipt, err
}

func developmentBindings(g flow.ExecutionGraph, source flow.NodeID, plan flow.DevelopmentExpansionPlan, assignment flow.NodeID) ([]flow.Edge, error) {
	producers := map[string]flow.NodeID{"assignment": assignment}
	if plan.Triage != "" {
		producers["assignment"] = plan.Triage
	}
	for _, name := range []string{"specification", "target", "implementation"} {
		producers[name] = developmentProducer(g, source, name, map[flow.NodeID]bool{})
	}
	var edges []flow.Edge
	for _, node := range plan.AddNodes {
		contract, err := flow.DevelopmentContract(node.Stage)
		if err != nil {
			return nil, err
		}
		for _, p := range contract.Inputs {
			from := producers[p.Name]
			if from == "" {
				return nil, flow.ErrDevelopmentExpansion
			}
			edges = append(edges, flow.Edge{From: from, To: node.ID, Kind: flow.Consumes, Input: p.Name, Output: p.Name})
		}
		for _, p := range contract.Outputs {
			producers[p.Name] = node.ID
		}
	}
	return edges, nil
}

// Follow immutable Consumes edges, not node names or the current source ref.
func developmentProducer(g flow.ExecutionGraph, node flow.NodeID, input string, seen map[flow.NodeID]bool) flow.NodeID {
	if seen[node] {
		return ""
	}
	seen[node] = true
	for _, edge := range g.Edges {
		if edge.To == node && edge.Kind == flow.Consumes && edge.Input == input {
			return edge.From
		}
	}
	for _, edge := range g.Edges {
		if edge.To != node || edge.Kind != flow.Consumes {
			continue
		}
		if producer := developmentProducer(g, edge.From, input, seen); producer != "" {
			return producer
		}
	}
	return ""
}
