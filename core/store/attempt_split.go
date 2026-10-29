package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// ApplyAttemptSplit consumes a stored choice after its decision Markdown is complete.
// The execution owner publishes under the Task decision lock before calling.
func (s *Store) ApplyAttemptSplit(ctx context.Context, ref graph.TaskRef, sourceID, decisionSeq int64, at time.Time) (err error) {
	if sourceID <= 0 || decisionSeq <= 0 || at.IsZero() {
		return fmt.Errorf("split requires source, decision and time")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	source, err := attemptAdviceSource(ctx, tx, ref, sourceID)
	if err != nil {
		return err
	}
	choice, err := attemptSplitChoice(ctx, tx, source, decisionSeq)
	if err != nil {
		return err
	}
	var applied int64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT payload->>'$.attempt_applied.decision_seq' FROM events
 WHERE run_id=? AND kind='note' AND json_type(payload,'$.attempt_applied')='object' ORDER BY seq LIMIT 1),0)`, sourceID).Scan(&applied)
	if err != nil {
		return err
	}
	if applied != 0 {
		if applied != decisionSeq {
			return fmt.Errorf("failure source already has another applied decision")
		}
		return nil
	}
	task, generation, err := attemptSplitExecution(ctx, tx, source, choice)
	if err != nil {
		return err
	}
	if err := writeAttemptSplit(ctx, tx, task, sourceID, choice, generation, at); err != nil {
		return err
	}
	return tx.Commit()
}

func attemptSplitExecution(ctx context.Context, tx *sql.Tx, source Run, choice Decision) (graph.Task, int64, error) {
	if err := currentAttemptAdvice(ctx, tx, source, choice.Situation); err != nil {
		return graph.Task{}, 0, err
	}
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE goal_id=? AND id=?", source.GoalID, source.TaskID))
	if err != nil {
		return task, 0, err
	}
	var selected bool
	var generation int64
	if err := tx.QueryRowContext(ctx, `SELECT t.execution_selected,c.command_generation FROM tasks t CROSS JOIN run_control c
 WHERE t.goal_id=? AND t.id=? AND c.id=1`, source.GoalID, source.TaskID).Scan(&selected, &generation); err != nil {
		return task, 0, err
	}
	if !selected || task.Attempt != source.Attempt || task.Compare != "" {
		return task, 0, fmt.Errorf("split requires its selected ordinary failed Task execution")
	}
	_, err = lockExecutionRequest(ctx, tx, generation)
	return task, generation, err
}

func attemptSplitChoice(ctx context.Context, tx *sql.Tx, source Run, seq int64) (Decision, error) {
	items, err := decisionRows(ctx, tx, " AND e.seq=?", seq)
	if err != nil {
		return Decision{}, err
	}
	if len(items) != 1 {
		return Decision{}, fmt.Errorf("split requires a recorded decision")
	}
	d := items[0]
	var parent int64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(parent_run,0) FROM runs WHERE id=?", d.RunID).Scan(&parent); err != nil {
		return d, err
	}
	if parent != source.ID || d.Goal != source.GoalID || d.Task != source.TaskID || d.Attempt != source.Attempt {
		return d, fmt.Errorf("split decision belongs to another failure")
	}
	if err := decisionOwner(ctx, tx, d); err != nil {
		return d, err
	}
	var value advisorValue
	if err := json.Unmarshal([]byte(d.Choice), &value); err != nil {
		return d, err
	}
	if value.Verdict != "split" {
		return d, fmt.Errorf("split requires a split verdict")
	}
	return d, nil
}

func attemptSplitPatch(task graph.Task, choice Decision) ([]byte, error) {
	var value struct {
		Split struct {
			Tasks       []json.RawMessage `json:"tasks"`
			Integration string            `json:"integration_spec"`
		} `json:"split"`
	}
	if err := json.Unmarshal([]byte(choice.Choice), &value); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(value.Split.Tasks))
	for _, raw := range value.Split.Tasks {
		var child struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &child); err != nil {
			return nil, err
		}
		if child.ID == "goal-review" {
			return nil, fmt.Errorf("split cannot supply the automatic Goal review")
		}
		ids = append(ids, child.ID)
	}
	if len(ids) == 0 || strings.TrimSpace(value.Split.Integration) == "" {
		return nil, fmt.Errorf("split requires prerequisites and integration obligation")
	}
	// Append rather than replace: the original outcome and completion conditions still bind.
	data, err := json.Marshal(map[string]any{"id": task.GoalID, "add": value.Split.Tasks,
		"update": []any{map[string]any{"id": task.ID, "spec": task.Spec + "\n\n" + value.Split.Integration, "add_deps": ids}}})
	if err != nil {
		return nil, err
	}
	if _, err := graph.ParseGoalPatch(data); err != nil {
		return nil, err
	}
	return data, nil
}

func writeAttemptSplit(ctx context.Context, tx *sql.Tx, task graph.Task, sourceID int64, choice Decision, generation int64, at time.Time) error {
	data, err := attemptSplitPatch(task, choice)
	if err != nil {
		return err
	}
	before, err := readGoalUpdateTasks(ctx, tx, task.GoalID)
	if err != nil {
		return err
	}
	tr, err := graph.Next(task, graph.Event{Kind: graph.AttemptSplit})
	if err != nil {
		return err
	}
	// Only this source-validated writer may move a running Task back to pending.
	if err := writeTaskTransition(ctx, tx, task, tr, at); err != nil {
		return err
	}
	if _, err := updateGoalTx(ctx, tx, data, "engine", false); err != nil {
		return err
	}
	after, err := readGoalUpdateTasks(ctx, tx, task.GoalID)
	if err != nil {
		return err
	}
	refs := []graph.TaskRef{{GoalID: task.GoalID, ID: task.ID}}
	for id := range after {
		if _, exists := before[id]; !exists {
			refs = append(refs, graph.TaskRef{GoalID: task.GoalID, ID: id})
		}
	}
	if err := writeExecutionSelection(ctx, tx, ExecutionRequest{Action: "start"}, refs, generation+1); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO events(run_id,at,kind,payload) VALUES(?,?,'note',
 json_object('attempt_applied',json_object('source_run',?,'decision_seq',?,'verdict','split','attempt',?)))`, sourceID, timestamp(at), sourceID, choice.Seq, task.Attempt)
	return err
}
