package briefer

import (
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (b Actions) taskDeps(before []string, done map[string]bool) ([]string, error) {
	deps := []string{}
	for _, id := range before {
		finished := done[id]
		if goal, taskID, cross := strings.Cut(id, "/"); cross {
			source, err := b.Store.Task(b.Ctx, graph.TaskRef{GoalID: goal, ID: taskID})
			if err != nil {
				return nil, err
			}
			finished = source.Status == graph.Done
		}
		if !finished {
			deps = append(deps, id)
		}
	}
	return deps, nil
}

func briefExcerpt(text string, n int) string {
	r := []rune(text)
	return string(r[:min(n, len(r))])
}

func (b Actions) taskView(task graph.Task, before, after []string, runs []store.Run) (string, error) {
	s := b.Store
	tasks, err := s.Tasks(b.Ctx, task.GoalID)
	if err != nil {
		return "", err
	}
	times, err := s.TaskTimes(b.Ctx)
	if err != nil {
		return "", err
	}
	goals, err := s.Goals(b.Ctx)
	if err != nil {
		return "", err
	}
	title := ""
	for _, goal := range goals {
		if goal.ID == task.GoalID {
			title = goal.Title
		}
	}
	done := map[string]bool{}
	for _, t := range tasks {
		done[t.ID] = t.Status == graph.Done
	}
	deps, err := b.taskDeps(before, done)
	if err != nil {
		return "", err
	}
	stage, round := "", 0
	rows := []map[string]any{}
	for _, r := range runs {
		rows = append(rows, map[string]any{"id": r.ID, "attempt": r.Attempt, "round": r.Round, "stage": r.Stage, "status": r.Status, "failure": r.Failure, "started_at": r.StartedAt, "finished_at": r.FinishedAt, "input": r.Usage.Input, "cached": r.Usage.CachedInput, "uncached": r.Usage.Input - r.Usage.CachedInput, "output": r.Usage.Output})
		if task.Status == graph.Running && r.Status == "running" && r.Stage != "maestro" && r.Stage != "release" {
			stage, round = r.Stage, r.Round
		}
	}
	return briefJSON(map[string]any{"goal": task.GoalID, "goal_title": title, "id": task.ID, "title": task.Title, "spec": task.Spec, "status": task.Status, "attempt": task.Attempt, "blocked_reason": task.BlockedReason, "touches": task.Touches, "merged_commit": task.MergedCommit, "before": before, "after": after, "deps": deps, "stage": stage, "round": round, "closed": graph.GoalStatus(tasks) == "closed", "updated_at": times[task.GoalID+"/"+task.ID], "runs": rows}), nil
}
