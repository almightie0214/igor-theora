package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/almightie0214/igor-theora/core/graph"
)

type LineMeasure struct {
	Commit, Package string
	Lines           map[string]int
	Task            graph.TaskRef
	EventSeq        int64
}

type LineStep struct {
	Key, Package, Commit string
	Lines, From, To      int
	At                   string
	Task                 graph.TaskRef
	TaskSeq              int
	EventSeq             int64
}

func (s *Store) UnpublishedLineMeasures(ctx context.Context) ([]LineMeasure, error) {
	rows, err := s.db.QueryContext(ctx, `WITH validations AS MATERIALIZED (
 SELECT e.seq, json_extract(e.payload,'$.merge_validated.commit') AS commit_id,
 json_extract(e.payload,'$.merge_validated.measure') AS measure, r.goal_id,r.task_id
 FROM events e JOIN runs r ON r.id=e.run_id JOIN tasks t ON t.goal_id=r.goal_id AND t.id=r.task_id
 WHERE e.kind='note' AND json_valid(e.payload) AND t.status!='done' AND json_extract(e.payload,'$.merge_validated.measure') IS NOT NULL),
 steps AS MATERIALIZED (SELECT json_extract(payload,'$.line_step.commit') AS commit_id,
 json_extract(payload,'$.line_step.validation_seq') AS validation_seq,
 EXISTS (SELECT 1 FROM json_each(payload,'$.line_step.keys')) AS keyed
 FROM events WHERE kind='note' AND json_valid(payload) AND json_extract(payload,'$.line_step') IS NOT NULL)
 SELECT MIN(v.seq),v.commit_id,v.measure,v.goal_id,v.task_id FROM validations v
 WHERE NOT EXISTS (SELECT 1 FROM steps s WHERE s.keyed AND s.commit_id=v.commit_id)
 AND NOT EXISTS (SELECT 1 FROM steps s WHERE NOT s.keyed AND s.validation_seq=v.seq) GROUP BY v.commit_id ORDER BY MIN(v.seq)`)
	if err != nil {
		return nil, fmt.Errorf("query line measures: %w", err)
	}
	defer rows.Close()
	var result []LineMeasure
	for rows.Next() {
		var m LineMeasure
		var data string
		if err := rows.Scan(&m.EventSeq, &m.Commit, &data, &m.Task.GoalID, &m.Task.ID); err != nil {
			return nil, err
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(data), &fields); err != nil {
			return nil, err
		}
		m.Lines = map[string]int{}
		for key, raw := range fields {
			if key == "package" {
				if err := json.Unmarshal(raw, &m.Package); err != nil {
					return nil, err
				}
				continue
			}
			var lines int
			if err := json.Unmarshal(raw, &lines); err != nil {
				return nil, err
			}
			m.Lines[key] = lines
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

func (s *Store) LineSteps(ctx context.Context) ([]LineStep, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.seq,e.at,k.key,
 COALESCE(json_extract(e.payload,'$.line_step.package'),''),json_extract(e.payload,'$.line_step.commit'),
 json_extract(k.value,'$.lines'),json_extract(k.value,'$.from'),json_extract(k.value,'$.to'),
 t.goal_id,t.id,t.seq
 FROM (SELECT id FROM runs WHERE stage='merge') r
 CROSS JOIN events e ON e.run_id=r.id AND e.kind='note'
 JOIN json_each(e.payload,'$.line_step.keys') k
 JOIN tasks t ON t.goal_id=json_extract(e.payload,'$.line_step.task.goal') AND t.id=json_extract(e.payload,'$.line_step.task.id')
 WHERE json_valid(e.payload) AND json_extract(e.payload,'$.line_step') IS NOT NULL
 ORDER BY e.seq,k.key`)
	if err != nil {
		return nil, fmt.Errorf("query line steps: %w", err)
	}
	defer rows.Close()
	var result []LineStep
	for rows.Next() {
		var step LineStep
		if err := rows.Scan(&step.EventSeq, &step.At, &step.Key, &step.Package, &step.Commit, &step.Lines, &step.From, &step.To, &step.Task.GoalID, &step.Task.ID, &step.TaskSeq); err != nil {
			return nil, err
		}
		result = append(result, step)
	}
	return result, rows.Err()
}

// ActiveLineSteps keeps the last transition per key; same-band landings do not dismiss a card.
func ActiveLineSteps(steps []LineStep) []LineStep {
	latest := map[string]LineStep{}
	for _, step := range steps {
		if step.To != step.From {
			latest[step.Key] = step
		}
	}
	var result []LineStep
	for _, step := range latest {
		if step.To > step.From {
			result = append(result, step)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].EventSeq == result[j].EventSeq {
			return result[i].Key < result[j].Key
		}
		return result[i].EventSeq < result[j].EventSeq
	})
	return result
}

func (s LineStep) Text() string {
	name := s.Key
	if s.Key == "core_package_lines" && s.Package != "" {
		name = s.Package
	}
	return fmt.Sprintf("%s %d줄 — %d 단계를 넘음", name, s.Lines, s.To)
}
