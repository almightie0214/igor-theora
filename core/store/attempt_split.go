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
	applied, appliedDecision, err := attemptChoiceApplied(ctx, tx, source)
	if err != nil {
		return err
	}
	if applied == "" {
		if _, err := attemptChoiceTask(ctx, tx, source); err != nil {
			return err
		}
	}
	choice, err := attemptChoiceDecision(ctx, tx, source, decisionSeq, "split")
	if err != nil {
		return err
	}
	if applied != "" {
		if applied != string(graph.ChoiceSplit) || appliedDecision != choice.Seq {
			return fmt.Errorf("failure source already has another applied choice")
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
	task, generation, err := attemptChoiceExecution(ctx, tx, source, choice.Situation)
	if err != nil {
		return task, 0, err
	}
	if task.Compare != "" {
		return task, 0, &graph.SpecError{Rule: "split_compare", Path: "$.split", Detail: "split requires an ordinary failed Task execution"}
	}
	_, err = lockExecutionRequest(ctx, tx, generation)
	return task, generation, err
}

func attemptChoiceDecision(ctx context.Context, tx *sql.Tx, source Run, seq int64, verdict string) (Decision, error) {
	items, err := decisionRows(ctx, tx, " AND d.id=?", seq)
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
	if value.Verdict != verdict {
		return d, fmt.Errorf("choice requires a %s verdict", verdict)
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
		return nil, &graph.SpecError{Rule: "split_content", Path: "$.split", Detail: err.Error()}
	}
	ids := make([]string, 0, len(value.Split.Tasks))
	for _, raw := range value.Split.Tasks {
		var child struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &child); err != nil {
			return nil, &graph.SpecError{Rule: "split_content", Path: "$.split.tasks", Detail: err.Error()}
		}
		if child.ID == "goal-review" {
			return nil, &graph.SpecError{Rule: "split_review", Path: "$.split.tasks", Detail: "split cannot supply the automatic Goal review"}
		}
		ids = append(ids, child.ID)
	}
	if len(ids) == 0 || strings.TrimSpace(value.Split.Integration) == "" {
		return nil, &graph.SpecError{Rule: "split_content", Path: "$.split", Detail: "split requires prerequisites and integration obligation"}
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
	var split struct {
		Split struct {
			Tasks []json.RawMessage `json:"tasks"`
		} `json:"split"`
	}
	if err := json.Unmarshal([]byte(choice.Choice), &split); err != nil {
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
	if err := writeFailureChoice(ctx, tx, sourceID, string(graph.ChoiceSplit), len(split.Split.Tasks), false, at); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE attempt_advice SET applied_decision=?,applied_verdict='split',applied_at=? WHERE run_id=?`, choice.Seq, timestamp(at), sourceID)
	return err
}
