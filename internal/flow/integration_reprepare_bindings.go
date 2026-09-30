package flow

import (
	"context"
	"database/sql"
	"reflect"
)

// Reprepare preserves the original immutable implementation and target inputs,
// but never carries preparation/gate/verdict Artifacts into the new round.
// Studio resolves latest H when executing the new Prepare against this target.
func integrationReprepareBindings(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g WorkflowSpecification, a *DevelopmentExpansionApplication) error {
	var prepare, review WorkID
	for _, producer := range []struct {
		port string
		node *WorkID
	}{{"preparation", &prepare}, {"review", &review}} {
		if err := tx.QueryRowContext(ctx, "SELECT work_unit FROM flow_execution_records WHERE project=? AND id=?", q.Project, q.Inputs[producer.port].ProducerRun).Scan(producer.node); err != nil {
			return err
		}
	}
	ids := make(map[DevelopmentStage]WorkID)
	for _, n := range a.Plan.AddUnits {
		ids[n.Stage] = n.ID
	}
	var edges []WorkDependency
	for _, n := range a.Plan.AddUnits {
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

func integrationReprepareInput(g WorkflowSpecification, ids map[DevelopmentStage]WorkID, prepare, review WorkID, port string) (WorkDependency, error) {
	switch port {
	case "preparation":
		return WorkDependency{From: ids[DevelopmentPrepare], Output: port}, nil
	case "gate":
		return WorkDependency{From: ids[DevelopmentGate], Output: port}, nil
	case "review":
		return WorkDependency{From: ids[DevelopmentReview], Output: port}, nil
	}
	source := prepare
	if port == "specification" {
		source = review
	}
	for _, edge := range g.Requirements {
		if edge.To == source && edge.Kind == Consumes && edge.Input == port {
			return edge, nil
		}
	}
	return WorkDependency{}, ErrDevelopmentExpansion
}
