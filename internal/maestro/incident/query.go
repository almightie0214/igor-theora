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
	Kind                   string `json:",omitempty"`
	WakeCondition          string `json:",omitempty"`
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
	out, err := s.queryInvestigationObservations(ctx, project)
	if err != nil {
		return nil, err
	}
	completion, err := s.queryTaskCompletionObservations(ctx, project)
	if err != nil {
		return nil, err
	}
	return append(out, completion...), nil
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
