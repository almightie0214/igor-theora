package main

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleCompareReport(ctx context.Context, s *store.Store, id string, now time.Time) (consoleRow, error) {
	goal, err := s.Goal(ctx, id)
	if err != nil {
		return nil, err
	}
	if !goal.Compare {
		return nil, store.ErrGoalNotFound
	}
	created, err := s.GoalCreatedAt(ctx, goal.ID)
	if err != nil {
		return nil, err
	}
	tasks, err := s.Tasks(ctx, goal.ID)
	if err != nil {
		return nil, err
	}
	ledger, err := s.AttemptLedger(ctx, created, now)
	if err != nil {
		return nil, err
	}
	ledger = slices.DeleteFunc(ledger, func(row store.AttemptRow) bool { return row.Goal != goal.ID })
	current := map[string]int{}
	for _, task := range tasks {
		current[task.ID] = task.Attempt
	}
	latest := map[string]store.AttemptRow{}
	for _, row := range ledger {
		if row.Attempt == current[row.Task] && row.Execution > latest[row.Task].Execution {
			latest[row.Task] = row
		}
	}
	index, err := indexCompareTasks(tasks)
	if err != nil {
		return nil, err
	}
	pairs, err := compareReportTasks(ctx, s, index, latest)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(index.arms))
	for _, arm := range index.arms {
		names = append(names, arm["name"].(string))
	}
	summary := compareSummaries(names, ledger)
	return consoleRow{"id": goal.ID, "goal": goal.ID, "goal_seq": goal.Seq, "title": goal.Title, "created_at": created, "stopped": goal.Stopped, "arms": index.arms, "tasks": index.counts, "summary": summary, "grader": compareRoleRow(index.grader), "paired": comparePaired(index, latest), "pairs": pairs, "pairs_total": len(pairs)}, nil
}

func compareReportTasks(ctx context.Context, s *store.Store, index compareTaskIndex, latest map[string]store.AttemptRow) ([]consoleRow, error) {
	pairs := []consoleRow{}
	for _, group := range index.pairs {
		pair, err := compareSourceLabel(ctx, s, group)
		if err != nil {
			return nil, err
		}
		for _, entry := range group.tasks {
			pair["arms"].(consoleRow)[entry.meta.Arm] = compareCell(entry.task, latest[entry.task.ID])
		}
		pairs = append(pairs, pair)
	}
	return pairs, nil
}

func compareSourceLabel(ctx context.Context, s *store.Store, group comparePair) (consoleRow, error) {
	pair := consoleRow{"pair": group.number, "source": group.source, "source_title": group.source, "source_seq": nil, "arms": consoleRow{}}
	task, err := s.Task(ctx, group.ref)
	if errors.Is(err, store.ErrTaskNotFound) {
		return pair, nil
	}
	if err != nil {
		return nil, err
	}
	goal, err := s.Goal(ctx, group.ref.GoalID)
	if err != nil {
		return nil, err
	}
	pair["source_title"], pair["source_seq"] = task.Title, consoleRow{"goal": goal.Seq, "task": task.Seq}
	return pair, nil
}

func compareCell(task graph.Task, row store.AttemptRow) consoleRow {
	cell := consoleRow{"task": task.ID, "status": task.Status, "attempt": task.Attempt, "execution": row.Execution, "finished": row.Finished, "questions": row.Questions}
	if row.Finished {
		cell["outcome"], cell["rounds"], cell["findings"] = row.Outcome, row.Rounds, row.Findings
		cell["grade"], cell["grade_blocking"], cell["tokens"], cell["wall_min"] = row.GradeVerdict, row.GradeBlocking, compareTokens(row), row.WallMin
		cell["implement_uncached"], cell["implement_output"] = row.Implement.Input-row.Implement.CachedInput, row.Implement.Output
	}
	return cell
}
