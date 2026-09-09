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
	Identity     string
	Source       string
	Goal         flow.GoalID
	Task         flow.TaskID
	State        IncidentState
	AnalysisNode flow.NodeID
}

func (s *ConflictIncidents) QueryProject(ctx context.Context, project flow.ProjectKey) ([]Observation, error) {
	if project == "" {
		return nil, errors.New("incident Project required")
	}
	s.writer.Lock()
	defer s.writer.Unlock()
	rows, err := s.db.QueryContext(ctx, "SELECT evidence FROM maestro_conflict_incidents WHERE project=? ORDER BY identity", project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Observation{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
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
		out = append(out, observation)
	}
	return out, rows.Err()
}
