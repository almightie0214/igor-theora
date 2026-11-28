package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Callers supply a validated graph; database constraints remain the final write gate.
func (s *Store) AddGoal(ctx context.Context, goal graph.Goal, tasks []graph.Task, edges []graph.Edge) error {
	_, _, err := s.RegisterGoal(ctx, goal, tasks, edges)
	return err
}

func (s *Store) RegisterGoal(ctx context.Context, goal graph.Goal, tasks []graph.Task, edges []graph.Edge) (created graph.Goal, assigned []graph.Task, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return graph.Goal{}, nil, fmt.Errorf("begin goal: %w", err)
	}
	defer rollback(tx, &err)
	created, assigned, err = addGoalTx(ctx, tx, goal, tasks, edges, true)
	if err != nil {
		return graph.Goal{}, nil, err
	}
	if err = tx.Commit(); err != nil {
		return graph.Goal{}, nil, fmt.Errorf("commit goal: %w", err)
	}
	return created, assigned, nil
}

// Caller-owned transaction, so one writer can join registration with its own effects.
func AddGoalTx(ctx context.Context, tx *sql.Tx, goal graph.Goal, tasks []graph.Task, edges []graph.Edge) error {
	_, _, err := addGoalTx(ctx, tx, goal, tasks, edges, true)
	return err
}

func addGoalTx(ctx context.Context, tx *sql.Tx, goal graph.Goal, tasks []graph.Task, edges []graph.Edge, autoSelect bool) (graph.Goal, []graph.Task, error) {
	if err := checkGoalDefectOf(ctx, tx, goal.DefectOf); err != nil {
		return graph.Goal{}, nil, err
	}
	related, err := checkGoalRelated(ctx, tx, goal)
	if err != nil {
		return graph.Goal{}, nil, err
	}
	if err := checkGoalDependencies(ctx, tx, tasks, edges); err != nil {
		return graph.Goal{}, nil, err
	}
	tasks, edges = graph.WithGoalReview(goal, tasks, edges, lang.Text(lang.Current(), "Goal 최종 검토"))
	var goalSeq, nextTaskSeq int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0)+1 FROM goals WHERE seq > 0`).Scan(&goalSeq); err != nil {
		return graph.Goal{}, nil, fmt.Errorf("allocate goal seq: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0)+1 FROM tasks WHERE seq > 0`).Scan(&nextTaskSeq); err != nil {
		return graph.Goal{}, nil, fmt.Errorf("allocate task seq: %w", err)
	}
	origGoalID := goal.ID
	if goal.ID == "" {
		goal.ID = graph.GoalID(goalSeq)
	}
	goal.Seq = goalSeq
	now := timestamp(time.Now())
	if _, err := tx.ExecContext(ctx, `INSERT INTO goals(id,title,spec,summary,defect_of,design,issue,related_goals,seq,created_at,stopped,compare) VALUES(?,?,?,?,?,?,?,?,?,?,CASE WHEN ? THEN 1 ELSE 0 END,CASE WHEN ? THEN 1 ELSE 0 END)`,
		goal.ID, goal.Title, goal.Spec, goal.Summary, goal.DefectOf, goal.Design, goal.Issue, related, goal.Seq, now, goal.Compare, goal.Compare); err != nil {
		return graph.Goal{}, nil, fmt.Errorf("insert goal: %w", err)
	}
	assignedTasks, assignedEdges, err := assignNewTasks(goal.ID, origGoalID, nextTaskSeq, tasks, edges)
	if err != nil {
		return graph.Goal{}, nil, err
	}
	if err := graph.Validate(assignedTasks, assignedEdges); err != nil {
		return graph.Goal{}, nil, err
	}
	for _, task := range assignedTasks {
		if err := insertTask(ctx, tx, task, now, autoSelect); err != nil {
			return graph.Goal{}, nil, err
		}
	}
	for _, edge := range assignedEdges {
		if err := insertEdge(ctx, tx, edge); err != nil {
			return graph.Goal{}, nil, err
		}
	}
	return goal, assignedTasks, nil
}

func insertTask(ctx context.Context, tx *sql.Tx, task graph.Task, now string, autoSelect bool) error {
	if err := checkNewTask(task); err != nil {
		return fmt.Errorf("insert task %s: %w", task.ID, err)
	}
	data, err := encodeTaskPaths(task.Touches)
	if err != nil {
		return fmt.Errorf("encode touches: %w", err)
	}
	allowed, err := encodeTaskPaths(task.Allowed)
	if err != nil {
		return fmt.Errorf("encode allowed: %w", err)
	}
	checks, err := encodeTaskChecks(task)
	if err != nil {
		return err
	}
	seq := task.Seq
	if seq <= 0 {
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0)+1 FROM tasks WHERE seq > 0`).Scan(&seq); err != nil {
			return fmt.Errorf("allocate task seq: %w", err)
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO tasks(goal_id,id,title,spec,touches,allowed,status,attempt,blocked_reason,merged_commit,brief,compare,reverts,checks,goal_review,seq,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,NULLIF(?,''),NULLIF(?,''),?,?,?,?,?,?,?,?)`,
		task.GoalID, task.ID, task.Title, task.Spec, string(data), string(allowed), task.Status, task.Attempt, task.BlockedReason, task.MergedCommit, task.Brief, task.Compare, task.Reverts, checks, task.GoalReview, seq, now, now)
	if err != nil {
		return fmt.Errorf("insert task %s: %w", task.ID, err)
	}
	if autoSelect {
		return selectRegisteredTask(ctx, tx, task)
	}
	return nil
}

func insertEdge(ctx context.Context, tx *sql.Tx, edge graph.Edge) error {
	if _, err := tx.ExecContext(ctx, "INSERT INTO task_edges(goal_id,from_goal,from_task,to_task) VALUES(?,?,?,?)", edge.GoalID, edge.SourceGoal(), edge.From, edge.To); err != nil {
		return fmt.Errorf("insert edge: %w", err)
	}
	return nil
}

func checkGoalDependencies(ctx context.Context, tx *sql.Tx, tasks []graph.Task, edges []graph.Edge) error {
	indices := make(map[string]int, len(tasks))
	for i, task := range tasks {
		indices[task.ID] = i
	}
	positions := make(map[string]int)
	for _, edge := range edges {
		j := positions[edge.To]
		positions[edge.To]++
		if edge.SourceGoal() == edge.GoalID {
			continue
		}
		var exists bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM tasks t JOIN goals g ON g.id=t.goal_id
			WHERE t.goal_id=? AND t.id=? AND g.id NOT IN `+reservedGoals+`)`, edge.SourceGoal(), edge.From).Scan(&exists)
		if err != nil {
			return fmt.Errorf("check registered dependency: %w", err)
		}
		if !exists {
			return &graph.SpecError{Rule: "missing_dependency", Path: fmt.Sprintf("$.tasks[%d].deps[%d]", indices[edge.To], j), Detail: edge.SourceGoal() + "/" + edge.From + " is not registered"}
		}
	}
	return nil
}

func checkGoalDefectOf(ctx context.Context, tx *sql.Tx, target string) error {
	if target == "" {
		return nil
	}
	goal, task, _ := strings.Cut(target, "/")
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM tasks t JOIN goals g ON g.id=t.goal_id
		WHERE t.goal_id=? AND t.id=? AND t.status='done' AND g.id NOT IN `+reservedGoals+`)`, goal, task).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check defect target: %w", err)
	}
	if !exists {
		return &graph.SpecError{Rule: "defect_of_unknown", Path: "$.defect_of", Detail: target + " is not a registered non-reserved done Task"}
	}
	return nil
}

func checkNewTask(task graph.Task) error {
	if task.Status != graph.Pending && task.Status != graph.ReadyStatus {
		return fmt.Errorf("new task status must be pending or ready, got %q", task.Status)
	}
	if task.Attempt != 0 {
		return fmt.Errorf("new task attempt must be zero, got %d", task.Attempt)
	}
	if task.PauseReason != "" {
		return fmt.Errorf("new task must not have a pause reason")
	}
	if task.BlockedReason != "" {
		return fmt.Errorf("new task must not have a blocked reason")
	}
	if task.MergedCommit != "" {
		return fmt.Errorf("new task must not have a merged commit")
	}
	return nil
}

func encodeTaskPaths(paths []string) ([]byte, error) {
	if paths == nil {
		paths = []string{}
	}
	return json.Marshal(paths)
}

func encodeTaskChecks(task graph.Task) (string, error) {
	if task.ChecksRaw != "" {
		return task.ChecksRaw, nil
	}
	if len(task.Checks) == 0 {
		return "[]", nil
	}
	data, err := json.Marshal(task.Checks)
	if err != nil {
		return "", fmt.Errorf("encode checks: %w", err)
	}
	return string(data), nil
}

const goalColumns = "id,title,spec,summary,defect_of,seq,design,issue,stopped,priority,related_goals,compare"
const taskBaseColumns = "goal_id,id,title,spec,status,attempt,COALESCE(blocked_reason,''),COALESCE(merged_commit,''),touches,seq,brief,allowed,compare,reverts,checks,goal_review"
const goalListColumns = "id,title,'',summary,defect_of,seq,'',issue,stopped,priority,related_goals,compare"
const taskPauseColumn = ",CASE WHEN status='paused' THEN COALESCE(NULLIF(pause_reason,''),'user_stop') ELSE '' END"
const taskClaimColumns = `,(SELECT json_group_array(path) FROM task_claims c WHERE c.goal_id=tasks.goal_id AND c.task_id=tasks.id),
 CASE WHEN status='running' THEN EXISTS(SELECT 1 FROM task_claims c WHERE c.goal_id=tasks.goal_id AND c.task_id=tasks.id AND c.restart_attempt=tasks.attempt) ELSE 0 END`
const taskColumns = taskBaseColumns + taskPauseColumn + taskClaimColumns
const taskListPrefix = "goal_id,id,title,'',status,attempt,COALESCE(blocked_reason,''),COALESCE(merged_commit,''),touches,seq,'',"
const taskListSuffix = ",compare,reverts,'[]',goal_review" + taskPauseColumn + taskClaimColumns
const taskListColumns = taskListPrefix + "'[]'" + taskListSuffix
const taskUnfinishedColumns = taskListPrefix + "allowed" + taskListSuffix
const taskGraphSQL = " FROM tasks WHERE goal_id NOT IN " + reservedGoals + " ORDER BY seq"
const edgeGraphSQL = "SELECT goal_id,from_goal,from_task,to_task FROM task_edges WHERE goal_id NOT IN " + reservedGoals + " ORDER BY goal_id,from_goal,from_task,to_task"

func scanTask(row interface{ Scan(...any) error }) (graph.Task, error) {
	var task graph.Task
	var touches, allowed, claims string
	if err := row.Scan(&task.GoalID, &task.ID, &task.Title, &task.Spec, &task.Status, &task.Attempt, &task.BlockedReason, &task.MergedCommit, &touches, &task.Seq, &task.Brief, &allowed, &task.Compare, &task.Reverts, &task.ChecksRaw, &task.GoalReview, &task.PauseReason, &claims, &task.ClaimRestart); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return task, fmt.Errorf("read task: %w", ErrTaskNotFound)
		}
		return task, fmt.Errorf("read task: %w", err)
	}
	if err := json.Unmarshal([]byte(touches), &task.Touches); err != nil {
		return task, fmt.Errorf("decode touches: %w", err)
	}
	if err := json.Unmarshal([]byte(allowed), &task.Allowed); err != nil {
		return task, fmt.Errorf("decode allowed: %w", err)
	}
	if len(task.Allowed) == 0 {
		task.Allowed = nil
	}
	if err := json.Unmarshal([]byte(task.ChecksRaw), &task.Checks); err != nil {
		return task, fmt.Errorf("decode checks: %w", err)
	}
	if len(task.Checks) == 0 {
		task.Checks = nil
	}
	if err := json.Unmarshal([]byte(claims), &task.Claims); err != nil {
		return task, fmt.Errorf("decode claims: %w", err)
	}
	if len(task.Claims) == 0 {
		task.Claims = nil
	}
	return task, nil
}

func (s *Store) Task(ctx context.Context, ref graph.TaskRef) (graph.Task, error) {
	return scanTask(s.db.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID))
}

func (s *Store) Tasks(ctx context.Context, goalID string) ([]graph.Task, error) {
	return s.tasks(ctx, "goal_id=?", goalID)
}

func (s *Store) RunningTasks(ctx context.Context) ([]graph.Task, error) {
	return s.tasks(ctx, "status=?", graph.Running)
}

func (s *Store) tasks(ctx context.Context, where string, arg any) ([]graph.Task, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE "+where+" ORDER BY seq", arg)
	if err != nil {
		return nil, fmt.Errorf("query tasks: %w", err)
	}
	defer rows.Close()
	return readTasks(rows)
}

func readTasks(rows *sql.Rows) ([]graph.Task, error) {
	var tasks []graph.Task
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

// Graph uses two statements regardless of Goal or Task count, preserving per-Goal order.
// Rows omit definitions (spec, brief, allowed, checks); use Task, Tasks or TaskSpecs for definitions.
func (s *Store) Graph(ctx context.Context) ([]graph.Task, []graph.Edge, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+taskListColumns+taskGraphSQL)
	if err != nil {
		return nil, nil, fmt.Errorf("query graph tasks: %w", err)
	}
	tasks, err := readTasks(rows)
	if err = errors.Join(err, rows.Close()); err != nil {
		return nil, nil, err
	}
	edges, err := s.GraphEdges(ctx)
	if err != nil {
		return nil, nil, err
	}
	return tasks, edges, nil
}

func (s *Store) GraphEdges(ctx context.Context) ([]graph.Edge, error) {
	rows, err := s.db.QueryContext(ctx, edgeGraphSQL)
	if err != nil {
		return nil, fmt.Errorf("query graph edges: %w", err)
	}
	defer rows.Close()
	return readEdges(rows)
}

func (s *Store) GoalTasks(ctx context.Context, goals []string) ([]graph.Task, error) {
	data, err := json.Marshal(goals)
	if err != nil {
		return nil, fmt.Errorf("encode goal list: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+taskListColumns+" FROM tasks WHERE goal_id IN (SELECT value FROM json_each(?)) AND goal_id NOT IN "+reservedGoals+" ORDER BY seq", string(data))
	if err != nil {
		return nil, fmt.Errorf("query goal tasks: %w", err)
	}
	defer rows.Close()
	return readTasks(rows)
}

func (s *Store) UnfinishedTasks(ctx context.Context) ([]graph.Task, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+taskUnfinishedColumns+` FROM tasks WHERE goal_id NOT IN `+reservedGoals+` AND status<>'done'
	 AND NOT (status='blocked' AND substr(COALESCE(blocked_reason,''),1,8)='closed: ') ORDER BY seq`)
	if err != nil {
		return nil, fmt.Errorf("query unfinished tasks: %w", err)
	}
	defer rows.Close()
	return readTasks(rows)
}

func (s *Store) TaskSpecs(ctx context.Context, refs []graph.TaskRef) (map[string]string, error) {
	data, err := json.Marshal(refs)
	if err != nil {
		return nil, fmt.Errorf("encode task refs: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT t.goal_id,t.id,t.spec FROM json_each(?) r
	 CROSS JOIN tasks t ON t.goal_id=json_extract(r.value,'$.GoalID') AND t.id=json_extract(r.value,'$.ID')
	 WHERE t.goal_id NOT IN `+reservedGoals, string(data))
	if err != nil {
		return nil, fmt.Errorf("query task specs: %w", err)
	}
	defer rows.Close()
	specs := map[string]string{}
	for rows.Next() {
		var goal, id, spec string
		if err := rows.Scan(&goal, &id, &spec); err != nil {
			return nil, fmt.Errorf("read task spec: %w", err)
		}
		specs[goal+"/"+id] = spec
	}
	return specs, rows.Err()
}

func (s *Store) ApplyTransition(ctx context.Context, ref graph.TaskRef, tr graph.Transition, now time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transition: %w", err)
	}
	defer rollback(tx, &err)
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", ref.GoalID, ref.ID))
	if err != nil {
		return err
	}
	if err = applyTransition(ctx, tx, task, tr, now); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit transition: %w", err)
	}
	return nil
}

func applyTransition(ctx context.Context, tx *sql.Tx, task graph.Task, tr graph.Transition, now time.Time, by ...string) error {
	if err := checkTransition(ctx, tx, task, tr); err != nil {
		return err
	}
	return writeTaskTransition(ctx, tx, task, tr, now, by...)
}

// Source-bound events are validated by their transaction owner before this write.
func writeTaskTransition(ctx context.Context, tx *sql.Tx, task graph.Task, tr graph.Transition, now time.Time, by ...string) error {
	if task.Status == graph.Blocked && strings.HasPrefix(task.BlockedReason, "closed: ") && (tr.To == graph.ReadyStatus || tr.To == graph.Pending) {
		if err := clearReopenedSelection(ctx, tx, task); err != nil {
			return err
		}
		actor := "engine"
		if len(by) > 0 {
			actor = by[0]
		}
		if err := appendAction(ctx, tx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID}, map[string]any{"by": actor, "action": "reopen"}, now); err != nil {
			return err
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE tasks SET status=?,attempt=?,pause_reason=?,blocked_reason=NULLIF(?,''),merged_commit=NULLIF(?,''),updated_at=? WHERE goal_id=? AND id=?`, tr.To, tr.Attempt, tr.PauseReason, tr.Reason, tr.MergedCommit, timestamp(now), task.GoalID, task.ID)
	if err := affected(result, err, "apply transition"); err != nil {
		return err
	}
	if tr.To == graph.Done || tr.To == graph.Blocked {
		if _, err := tx.ExecContext(ctx, "DELETE FROM task_claims WHERE goal_id=? AND task_id=?", task.GoalID, task.ID); err != nil {
			return fmt.Errorf("clear task claims: %w", err)
		}
	}
	return clearEndedPriority(ctx, tx, task.GoalID)
}

type rowReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func dependenciesMissing(ctx context.Context, db rowReader, goal, id string) (bool, error) {
	var missing bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM task_edges e JOIN tasks t ON t.goal_id=e.from_goal AND t.id=e.from_task
		WHERE e.goal_id=? AND e.to_task=? AND t.status<>?)`, goal, id, graph.Done).Scan(&missing)
	if err != nil {
		return false, fmt.Errorf("read dependencies: %w", err)
	}
	return missing, nil
}

func checkTransition(ctx context.Context, tx *sql.Tx, task graph.Task, tr graph.Transition) error {
	if err := checkAttemptTransition(ctx, tx, task, tr); err != nil {
		return err
	}
	if err := checkPauseSelection(ctx, tx, task, tr); err != nil {
		return err
	}
	var missing bool
	if task.Status == graph.Pending || task.Status == graph.Blocked || task.Status == graph.Paused || task.Status == graph.ReadyStatus {
		var err error
		if missing, err = dependenciesMissing(ctx, tx, task.GoalID, task.ID); err != nil {
			return err
		}
	}
	// A transition does not carry its source event, so ask graph.Next whether any applicable event produces this result and keep policy in graph.
	events := []graph.Event{
		{Kind: graph.DependenciesDone, AllDependenciesDone: !missing},
		{Kind: graph.DependenciesAdded, AllDependenciesDone: !missing},
		{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: tr.MergedCommit},
		{Kind: graph.ReviewPassed, Commit: tr.MergedCommit},
		{Kind: graph.Reopen, AllDependenciesDone: !missing},
		{Kind: graph.AnswerWaitExpired},
		{Kind: graph.Close, Reason: strings.TrimPrefix(tr.Reason, "closed: ")},
	}
	execution, err := executionEvents(ctx, tx, task, tr, !missing)
	if err != nil {
		return err
	}
	events = append(events, execution...)
	events = append(events, graph.Event{Kind: graph.AttemptFailed, Failure: tr.Failure})
	for _, event := range events {
		if expected, err := graph.Next(task, event); err == nil && expected == tr {
			return nil
		}
	}
	return fmt.Errorf("apply transition to %s/%s: %w", task.GoalID, task.ID, graph.ErrTransitionNotAllowed)
}

// Ordinary failure or answer-wait completion must not discard a claim restart.
// Failure-choice ownership applies only to ready resets.
func checkAttemptTransition(ctx context.Context, tx *sql.Tx, task graph.Task, tr graph.Transition) error {
	if task.Status != graph.Running {
		return nil
	}
	if task.ClaimRestart && (tr.To == graph.ReadyStatus || tr.To == graph.Paused && tr.PauseReason == graph.AnswerWait) {
		return ErrClaimRestart
	}
	if tr.To != graph.ReadyStatus {
		return nil
	}
	owned, err := attemptTransitionOwned(ctx, tx, task)
	if err != nil {
		return err
	}
	if owned {
		return fmt.Errorf("failed attempt requires its source-bound choice before reset")
	}
	return nil
}

func attemptTransitionOwned(ctx context.Context, tx *sql.Tx, task graph.Task) (bool, error) {
	var pending bool
	if err := tx.QueryRowContext(ctx, humanExecutionSQL(humanTaskSQL)+`SELECT EXISTS(SELECT 1 FROM execution_runs r JOIN attempt_advice a ON a.run_id=r.id
 WHERE r.parent_run IS NULL AND a.applied_verdict IS NULL)`, task.GoalID, task.ID).Scan(&pending); err != nil {
		return false, err
	}
	if pending {
		return true, nil
	}
	return terminalAttemptFailure(ctx, tx, task)
}

func terminalAttemptFailure(ctx context.Context, tx *sql.Tx, task graph.Task) (bool, error) {
	rows, err := tx.QueryContext(ctx, humanExecutionSQL(humanTaskSQL)+"SELECT "+runColumns+" FROM runs WHERE id IN (SELECT id FROM execution_runs WHERE parent_run IS NULL) ORDER BY id DESC", task.GoalID, task.ID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return false, err
		}
		if !AttemptExecutionRoot(run) {
			continue
		}
		if err := rows.Close(); err != nil {
			return false, err
		}
		return attemptResetOwned(ctx, tx, run)
	}
	return false, rows.Err()
}

func attemptResetOwned(ctx context.Context, tx *sql.Tx, run Run) (bool, error) {
	exhausted, err := ExhaustedFailure(run)
	if err != nil || !exhausted {
		return false, err
	}
	applied, _, err := attemptChoiceApplied(ctx, tx, run)
	if err != nil || applied != "" {
		return false, err
	}
	// A continuation stays in the running attempt; Reset must not erase its source.
	return true, nil
}

// Goals omits spec and design; use Goal(id) or GoalCard for one Goal's definition.
func (s *Store) Goals(ctx context.Context) ([]graph.Goal, error) {
	return s.goalList(ctx, "1")
}

func (s *Store) DefectGoals(ctx context.Context) ([]graph.Goal, error) {
	return s.goalList(ctx, "defect_of<>''")
}

func (s *Store) goalList(ctx context.Context, where string) ([]graph.Goal, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+goalListColumns+" FROM goals WHERE id NOT IN "+reservedGoals+" AND "+where+" ORDER BY seq")
	if err != nil {
		return nil, fmt.Errorf("query goals: %w", err)
	}
	defer rows.Close()
	var goals []graph.Goal
	for rows.Next() {
		goal, err := scanGoal(rows)
		if err != nil {
			return nil, err
		}
		goals = append(goals, goal)
	}
	return goals, rows.Err()
}

func (s *Store) Edges(ctx context.Context, goalID string) ([]graph.Edge, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT goal_id,from_goal,from_task,to_task FROM task_edges WHERE goal_id=? OR from_goal=? ORDER BY goal_id,from_goal,from_task,to_task", goalID, goalID)
	if err != nil {
		return nil, fmt.Errorf("query edges: %w", err)
	}
	defer rows.Close()
	return readEdges(rows)
}

func readEdges(rows *sql.Rows) ([]graph.Edge, error) {
	var edges []graph.Edge
	for rows.Next() {
		var edge graph.Edge
		if err := rows.Scan(&edge.GoalID, &edge.FromGoal, &edge.From, &edge.To); err != nil {
			return nil, fmt.Errorf("read edge: %w", err)
		}
		edges = append(edges, edge)
	}
	return edges, rows.Err()
}
