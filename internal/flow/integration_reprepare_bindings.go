package flow

import (
	"context"
	"database/sql"
	"reflect"
)

// Reprepare preserves the original immutable implementation and target inputs,
// but never carries preparation/gate/verdict Artifacts into the new round.
// Studio resolves latest H when executing the new Prepare against this target.
func integrationReprepareBindings(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, a *DevelopmentExpansionApplication) error {
	var prepare, review NodeID
	for _, producer := range []struct {
		port string
		node *NodeID
	}{{"preparation", &prepare}, {"review", &review}} {
		if err := tx.QueryRowContext(ctx, "SELECT node_id FROM flow_runs WHERE project=? AND id=?", q.Project, q.Inputs[producer.port].ProducerRun).Scan(producer.node); err != nil {
			return err
		}
	}
	ids := make(map[DevelopmentStage]NodeID)
	for _, n := range a.Plan.AddNodes {
		ids[n.Stage] = n.ID
	}
	var edges []Edge
	for _, n := range a.Plan.AddNodes {
		contract, _ := DevelopmentContract(n.Stage)
		for _, port := range contract.Inputs {
			edge, err := integrationReprepareInput(g, ids, prepare, review, port.Name)
			if err != nil {
				return err
			}
			edge.To, edge.Input, edge.Kind = n.ID, port.Name, Consumes
			edges = append(edges, edge)
		}
	}
	if len(a.Bindings) != 0 && !reflect.DeepEqual(sortValues(a.Bindings), sortValues(edges)) {
		return ErrDevelopmentExpansion
	}
	a.Bindings = edges
	return nil
}

func integrationReprepareInput(g ExecutionGraph, ids map[DevelopmentStage]NodeID, prepare, review NodeID, port string) (Edge, error) {
	switch port {
	case "preparation":
		return Edge{From: ids[DevelopmentPrepare], Output: port}, nil
	case "gate":
		return Edge{From: ids[DevelopmentGate], Output: port}, nil
	case "review":
		return Edge{From: ids[DevelopmentReview], Output: port}, nil
	}
	source := prepare
	if port == "specification" {
		source = review
	}
	for _, edge := range g.Edges {
		if edge.To == source && edge.Kind == Consumes && edge.Input == port {
			return edge, nil
		}
	}
	return Edge{}, ErrDevelopmentExpansion
}
