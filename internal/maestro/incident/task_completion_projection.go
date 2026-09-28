package incident

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// A delivery belongs to its exact immutable Path, never merely to the same
// Task. New intent must not inherit an older command's owner wait or receipt.
func (s *ConflictIncidents) queryTaskCompletionObservations(ctx context.Context, project flow.ProjectKey) ([]Observation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT o.observation,c.command,c.outcome
 FROM maestro_task_completion o LEFT JOIN maestro_task_completion_commands c ON c.rowid=(
 SELECT rowid FROM maestro_task_completion_commands WHERE project=o.project
 AND json_extract(command,'$.PathReference')=json_extract(o.observation,'$.Observation.Path.Reference')
 ORDER BY rowid DESC LIMIT 1) WHERE o.project=? ORDER BY o.goal,o.task`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Observation
	for rows.Next() {
		var raw, command, outcome []byte
		if err = rows.Scan(&raw, &command, &outcome); err != nil {
			return nil, err
		}
		observation, err := decodeTaskCompletionObservation(raw, command, outcome)
		if err != nil {
			return nil, err
		}
		out = append(out, observation)
	}
	return out, rows.Err()
}

func decodeTaskCompletionObservation(raw, command, outcome []byte) (Observation, error) {
	var item flow.TaskCompletionRecoveryItem
	var sealed *flow.TaskCompletionRecoveryCommand
	var delivery *flow.TaskCompletionRecoveryDelivery
	if err := json.Unmarshal(raw, &item); err != nil {
		return Observation{}, err
	}
	if len(command) != 0 {
		if err := json.Unmarshal(command, &sealed); err != nil {
			return Observation{}, err
		}
	}
	if len(outcome) != 0 {
		if err := json.Unmarshal(outcome, &delivery); err != nil {
			return Observation{}, err
		}
	}
	return taskCompletionObservation(item, sealed, delivery), nil
}

func taskCompletionObservation(item flow.TaskCompletionRecoveryItem, sealed *flow.TaskCompletionRecoveryCommand, delivery *flow.TaskCompletionRecoveryDelivery) Observation {
	p := item.Observation.Path
	out := Observation{Kind: "task_completion", Identity: p.Reference, Goal: p.Ref.Goal, Task: p.Ref.Task, State: IncidentState("completion_" + item.Observation.Kind), NextOwner: item.Owner, DecisionState: "observed", DecisionReason: item.Reason, WakeCondition: item.WakeCondition}
	if sealed != nil {
		out.Source = sealed.SourceRun
	}
	if item.Command != nil {
		out.Source = item.Command.SourceRun
	}
	if delivery == nil {
		return out
	}
	if delivery.Receipt != nil {
		out.DecisionState, out.DecisionAction = "applied", flow.ConflictRepairAction(delivery.Receipt.Kind)
		if item.Observation.Kind == flow.CompletionRecovery && item.Command != nil && sealed != nil && item.Command.CommandID == sealed.CommandID {
			out.State, out.NextOwner = "recovery_applied", "flow"
			out.DecisionReason, out.WakeCondition = "Flow accepted completion recovery", "Flow scheduler admission and execution result"
		}
		return out
	}
	// A current Flow hold, active run or newer revision outranks delivery history.
	if sealed == nil || item.Observation.Kind != flow.CompletionRecovery || sealed.ExpectedRevision != item.Observation.Graph {
		return out
	}
	out.State, out.DecisionState = "waiting", "waiting"
	if delivery.Obsolete {
		out.State, out.DecisionState = "obsolete", "obsolete"
	}
	out.NextOwner, out.DecisionReason, out.WakeCondition = delivery.Owner, delivery.Reason, delivery.WakeCondition
	return out
}
