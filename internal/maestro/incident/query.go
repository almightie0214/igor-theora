package incident

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// Observation is presentation evidence, not supervisor health or repair authority.
// Commands/claim tokens remain in the private durable incident record.
type Observation struct {
	AnalysisRun, NextOwner string
	Identity               string
	Source                 string
	Goal                   flow.GoalID
	Task                   flow.TaskID
	State                  IncidentState
	AnalysisNode           flow.NodeID
	DecisionAction         flow.ConflictRepairAction `json:",omitempty"`
	DecisionState          string                    `json:",omitempty"`
	DecisionReason         string                    `json:",omitempty"`
}

func (s *ConflictIncidents) QueryProject(ctx context.Context, project flow.ProjectKey) ([]Observation, error) {
	if project == "" {
		return nil, errors.New("incident Project required")
	}
	s.writer.Lock()
	defer s.writer.Unlock()
	rows, err := s.db.QueryContext(ctx, `SELECT i.evidence,r.command,r.receipt FROM maestro_conflict_incidents i LEFT JOIN maestro_conflict_repairs r ON r.project=i.project AND r.source=i.source WHERE i.project=? ORDER BY i.identity`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Observation{}
	for rows.Next() {
		var raw, command, receipt []byte
		if err := rows.Scan(&raw, &command, &receipt); err != nil {
			return nil, err
		}
		var item ConflictIncident
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, err
		}
		observation := Observation{Identity: item.Identity, Source: item.Source.Identity, Goal: item.Source.Goal, Task: item.Source.Task, State: item.State}
		if item.Analysis != nil {
			observation.AnalysisNode = item.Analysis.Node
		}
		if command != nil {
			delivery, err := decodeRepairDelivery(project, item.Source.Identity, command, receipt)
			if err != nil {
				return nil, err
			}
			observation.DecisionAction, observation.DecisionReason, observation.DecisionState = delivery.Command.Action, delivery.Command.Reason, "pending_delivery"
			if delivery.Receipt != nil {
				observation.DecisionState = "applied"
			}
		}
		out = append(out, observation)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	investigations, err := s.queryInvestigationObservations(ctx, project)
	return append(out, investigations...), err
}

func (s *ConflictIncidents) queryInvestigationObservations(ctx context.Context, project flow.ProjectKey) ([]Observation, error) {
	var out []Observation
	investigations, err := s.db.QueryContext(ctx, `SELECT observation FROM maestro_investigations WHERE project=? ORDER BY source`, project)
	if err != nil {
		return nil, err
	}
	defer investigations.Close()
	for investigations.Next() {
		var raw []byte
		var observation Observation
		if err = investigations.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &observation); err != nil {
			return nil, err
		}
		out = append(out, observation)
	}
	return out, investigations.Err()
}
