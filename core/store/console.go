package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

// TaskTimes returns work Task timestamps, excluding reserved Goals.
func (s *Store) TaskTimes(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT goal_id,id,updated_at FROM tasks WHERE goal_id NOT IN "+reservedGoals+" ORDER BY goal_id,id")
	if err != nil {
		return nil, fmt.Errorf("query task times: %w", err)
	}
	defer rows.Close()
	times := make(map[string]string)
	for rows.Next() {
		var ref graph.TaskRef
		var at string
		if err := rows.Scan(&ref.GoalID, &ref.ID, &at); err != nil {
			return nil, err
		}
		times[ref.GoalID+"/"+ref.ID] = at
	}
	return times, rows.Err()
}

// LatestTaskRuns returns the latest open task-stage run per Task. Maestro and
// release are independent work and must not replace a Task's current stage.
func (s *Store) LatestTaskRuns(ctx context.Context) ([]Run, error) {
	return s.runs(ctx, `id IN (SELECT MAX(id) FROM runs WHERE status='running'
 AND goal_id NOT IN `+reservedGoals+` AND stage NOT IN ('maestro','release','brief','watch','design','retro') GROUP BY goal_id,task_id)`)
}

// ConsoleTask pairs the stored lifecycle row with execution intent.
type ConsoleTask struct {
	graph.Task
	Execution TaskExecution
}

// ConsoleTasks reads all work Tasks in the same order as Tasks. execution must
// reflect the caller's ExecutionControl snapshot; false also supports old DBs.
func (s *Store) ConsoleTasks(ctx context.Context, execution bool) ([]ConsoleTask, error) {
	columns := ",0,0,0,0"
	if execution {
		columns = `,execution_selected,command_generation,
 (SELECT first_request_order FROM goals WHERE id=tasks.goal_id),
 COALESCE((SELECT MAX(r.id) FROM runs r WHERE r.goal_id=tasks.goal_id AND r.task_id=tasks.id
 AND tasks.id='goal-review' AND r.stage='goal_review' AND r.attempt=0 AND r.status='running'),0)`
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+taskColumns+columns+" FROM tasks WHERE goal_id NOT IN "+reservedGoals+" ORDER BY goal_id,id")
	if err != nil {
		return nil, fmt.Errorf("query console tasks: %w", err)
	}
	defer rows.Close()
	var tasks []ConsoleTask
	for rows.Next() {
		var task ConsoleTask
		task.Task, err = scanTask(consoleTaskScan{rows, &task.Execution})
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

// Reuse the Task decoder while scanning the extra execution columns.
type consoleTaskScan struct {
	rows  *sql.Rows
	state *TaskExecution
}

func (r consoleTaskScan) Scan(dest ...any) error {
	return r.rows.Scan(append(dest, &r.state.Selected, &r.state.Generation, &r.state.FirstRequestOrder, &r.state.GoalReviewRunID)...)
}

// ConsoleEdges returns work Goal relations, including cross-Goal sources.
func (s *Store) ConsoleEdges(ctx context.Context) ([]graph.Edge, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT goal_id,from_goal,from_task,to_task FROM task_edges WHERE goal_id NOT IN "+reservedGoals+" ORDER BY goal_id,from_goal,from_task,to_task")
	if err != nil {
		return nil, fmt.Errorf("query console edges: %w", err)
	}
	defer rows.Close()
	var edges []graph.Edge
	for rows.Next() {
		var edge graph.Edge
		if err := rows.Scan(&edge.GoalID, &edge.FromGoal, &edge.From, &edge.To); err != nil {
			return nil, fmt.Errorf("read console edge: %w", err)
		}
		edges = append(edges, edge)
	}
	return edges, rows.Err()
}

// IssueCloseNotes returns each Task's last valid failure number. Run id then
// event seq matches Runs/Events traversal even for late events on older runs.
func (s *Store) IssueCloseNotes(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.goal_id,r.task_id,e.payload FROM runs r JOIN events e ON e.run_id=r.id
 WHERE r.goal_id NOT IN `+reservedGoals+` AND r.stage IN ('merge','goal_review')
 AND e.kind='note' ORDER BY r.id,e.seq`)
	if err != nil {
		return nil, fmt.Errorf("query issue close notes: %w", err)
	}
	defer rows.Close()
	notes := map[string]int{}
	for rows.Next() {
		var goal, task, payload string
		if err := rows.Scan(&goal, &task, &payload); err != nil {
			return nil, fmt.Errorf("read issue close note: %w", err)
		}
		var note struct {
			Number int `json:"issue_close_failed"`
		}
		if json.Unmarshal([]byte(payload), &note) == nil && note.Number > 0 {
			notes[goal+"/"+task] = note.Number
		}
	}
	return notes, rows.Err()
}

func (s *Store) StageUsage(ctx context.Context) ([]UsageRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT stage,COUNT(*),SUM(status='failed'),
 SUM(input_tokens),SUM(cached_input_tokens),SUM(output_tokens) FROM runs GROUP BY stage ORDER BY stage`)
	if err != nil {
		return nil, fmt.Errorf("query stage usage: %w", err)
	}
	defer rows.Close()
	result := []UsageRow{}
	for rows.Next() {
		var row UsageRow
		if err := rows.Scan(&row.ID, &row.Runs, &row.Failed, &row.Input, &row.Cached, &row.Output); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}
