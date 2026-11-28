package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Ancillary runs must not replace a Task's current stage.
func (s *Store) LatestTaskRuns(ctx context.Context) ([]Run, error) {
	return s.runs(ctx, `id IN (SELECT MAX(id) FROM runs WHERE status='running'
 AND goal_id NOT IN `+reservedGoals+` AND stage NOT IN ('design','retro','check','wiki','grade') GROUP BY goal_id,task_id)`)
}

type GoalTitle struct {
	Seq      int    `json:"seq"`
	Title    string `json:"title"`
	Reserved bool   `json:"reserved,omitempty"`
}

func (s *Store) GoalTitles(ctx context.Context, ids []string) (map[string]GoalTitle, error) {
	data, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,seq,title FROM goals
 WHERE id IN (SELECT value FROM json_each(?))`, string(data))
	if err != nil {
		return nil, fmt.Errorf("query goal titles: %w", err)
	}
	defer rows.Close()
	titles := map[string]GoalTitle{}
	for rows.Next() {
		var id string
		var title GoalTitle
		if err := rows.Scan(&id, &title.Seq, &title.Title); err != nil {
			return nil, fmt.Errorf("read goal title: %w", err)
		}
		titles[id] = title
	}
	return titles, rows.Err()
}

type TaskTitle struct {
	Seq      int    `json:"seq"`
	Title    string `json:"title"`
	Reserved bool   `json:"reserved,omitempty"`
}

func (s *Store) TaskTitles(ctx context.Context, refs []graph.TaskRef) (map[string]TaskTitle, error) {
	data, err := json.Marshal(refs)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT goal_id,id,seq,title FROM tasks
 WHERE (goal_id,id) IN (SELECT json_extract(value,'$.GoalID'),json_extract(value,'$.ID') FROM json_each(?))`, string(data))
	if err != nil {
		return nil, fmt.Errorf("query task titles: %w", err)
	}
	defer rows.Close()
	titles := map[string]TaskTitle{}
	for rows.Next() {
		var goal, task string
		var title TaskTitle
		if err := rows.Scan(&goal, &task, &title.Seq, &title.Title); err != nil {
			return nil, fmt.Errorf("read task title: %w", err)
		}
		titles[goal+"/"+task] = title
	}
	return titles, rows.Err()
}

type ConsoleTask struct {
	graph.Task
	Execution TaskExecution
	UpdatedAt string
}

func (s *Store) ConsoleTasks(ctx context.Context, goal string) ([]ConsoleTask, error) {
	columns := `,execution_selected,command_generation,
 (SELECT first_request_order FROM goals WHERE id=tasks.goal_id),
 COALESCE((SELECT MAX(r.id) FROM runs r WHERE r.goal_id=tasks.goal_id AND r.task_id=tasks.id
 AND tasks.id='goal-review' AND r.stage='goal_review' AND r.attempt=0 AND r.status='running'),0)`
	query := taskGraphSQL
	var args []any
	if goal != "" {
		query = ` FROM tasks WHERE goal_id NOT IN ` + reservedGoals + ` AND
	 (goal_id=? OR (goal_id,id) IN (SELECT from_goal,from_task FROM task_edges WHERE goal_id=?)) ORDER BY goal_id,id`
		args = []any{goal, goal}
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+taskListColumns+",updated_at"+columns+query, args...)
	if err != nil {
		return nil, fmt.Errorf("query console tasks: %w", err)
	}
	defer rows.Close()
	var tasks []ConsoleTask
	for rows.Next() {
		var task ConsoleTask
		task.Task, err = scanTask(consoleTaskScan{rows, &task.Execution, &task.UpdatedAt})
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

type consoleTaskScan struct {
	rows  *sql.Rows
	state *TaskExecution
	at    *string
}

func (r consoleTaskScan) Scan(dest ...any) error {
	return r.rows.Scan(append(dest, r.at, &r.state.Selected, &r.state.Generation, &r.state.FirstRequestOrder, &r.state.GoalReviewRunID)...)
}

func (s *Store) ConsoleEdges(ctx context.Context, goal string) ([]graph.Edge, error) {
	query := edgeGraphSQL
	var args []any
	if goal != "" {
		query = `SELECT goal_id,from_goal,from_task,to_task FROM task_edges WHERE goal_id NOT IN ` + reservedGoals +
			` AND (goal_id=? OR from_goal=?) ORDER BY goal_id,from_goal,from_task,to_task`
		args = []any{goal, goal}
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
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

func (s *Store) IssueCloseFailures(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,issue FROM goals WHERE issue_closed=-1 AND id NOT IN "+reservedGoals)
	if err != nil {
		return nil, fmt.Errorf("query issue close failures: %w", err)
	}
	defer rows.Close()
	failures := map[string]int{}
	for rows.Next() {
		var goal string
		var number int
		if err := rows.Scan(&goal, &number); err != nil {
			return nil, fmt.Errorf("read issue close failure: %w", err)
		}
		failures[goal] = number
	}
	return failures, rows.Err()
}
