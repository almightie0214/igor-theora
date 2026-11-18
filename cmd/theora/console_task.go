package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleTaskRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/", method: http.MethodGet, shell: true},
		{path: "/tasks", method: http.MethodGet, shell: true},
		{match: taskAddress, method: http.MethodGet, shell: true},
		{match: consoleTaskAPIAddress, method: http.MethodGet, detail: true, api: func(r *http.Request, s *store.Store, _ string) (any, error, int) {
			return consoleRouteResult(consoleTask(r.Context(), s, strings.TrimPrefix(r.URL.Path, "/api/task/")))
		}},
	}
}

func consoleTaskAPIAddress(path string) bool {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	return len(parts) == 4 && parts[0] == "api" && parts[1] == "task"
}

func taskAddress(path string) bool {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) != 3 || parts[0] != "task" {
		return false
	}
	_, err := taskReference(parts[1] + "/" + parts[2])
	return err == nil
}

// Match a Task start's unfinished walk so a search-hidden ancestor still completes the detail.
func consoleExecutionBefore(task consoleRow, tasks []consoleRow) []consoleRow {
	byKey := map[string]consoleRow{}
	for _, row := range tasks {
		byKey[row["goal"].(string)+"/"+row["id"].(string)] = row
	}
	seen := map[string]bool{}
	visit := []consoleRow{task}
	for i := 0; i < len(visit); i++ {
		row := visit[i]
		for _, id := range row["before"].([]string) {
			if !strings.Contains(id, "/") {
				id = row["goal"].(string) + "/" + id
			}
			next := byKey[id]
			if seen[id] || next == nil || next["status"] == graph.Done || next["closed"] == true {
				continue
			}
			seen[id] = true
			visit = append(visit, next)
		}
	}
	rows := []consoleRow{}
	for _, row := range visit[1:] {
		rows = append(rows, consoleRow{"goal": row["goal"], "id": row["id"], "seq": row["seq"], "title": row["title"], "status": row["status"]})
	}
	return rows
}

func consoleTask(ctx context.Context, s *store.Store, name string) (consoleRow, error) {
	ref, err := taskReference(name)
	if err != nil {
		return nil, consoleInvalid(err.Error())
	}
	stored, err := s.Task(ctx, ref)
	if err != nil {
		return nil, err
	}
	view, err := consoleExecutionSnapshot(ctx, s, "")
	if err != nil {
		return nil, err
	}
	goalSummary := ""
	for _, goal := range view["goals"].([]consoleRow) {
		if goal["id"] == ref.GoalID {
			goalSummary = goal["summary"].(string)
			break
		}
	}
	tasks := view["tasks"].([]consoleRow)
	rows, err := consoleTaskRunRows(ctx, s, ref)
	if err != nil {
		return nil, err
	}
	for _, task := range tasks {
		if task["goal"] == ref.GoalID && task["id"] == ref.ID {
			task["spec"] = stored.Spec
			task["goal_summary"] = goalSummary
			task["brief"] = nil
			if stored.Brief != "" {
				task["brief"] = json.RawMessage(stored.Brief)
			}
			task["runs"] = rows
			task["execution_control"] = view["execution"]
			if task["execution"] != nil {
				task["execution_before"] = consoleExecutionBefore(task, tasks)
			}
			related, err := consoleRelated(ctx, s, ref)
			if err != nil {
				return nil, err
			}
			task["related"] = related
			if err := consoleQuestionLinks(ctx, s, []consoleRow{task}, false); err != nil {
				return nil, err
			}
			task["pending_inputs"], err = s.TaskPendingInputs(ctx, ref)
			return task, err
		}
	}
	return nil, store.ErrTaskNotFound
}

func consoleTaskRunRows(ctx context.Context, s *store.Store, ref graph.TaskRef) ([]consoleRow, error) {
	runs, err := s.Runs(ctx, ref, nil)
	if err != nil {
		return nil, err
	}
	tokens, err := s.RunTokens(ctx, ref)
	if err != nil {
		return nil, err
	}
	rows := []consoleRow{}
	for _, run := range runs {
		usage := tokens[run.ID]
		rows = append(rows, consoleRow{"id": run.ID, "attempt": run.Attempt, "round": run.Round, "stage": run.Stage, "status": run.Status, "failure": run.Failure, "started_at": run.StartedAt, "finished_at": run.FinishedAt, "uncached": usage.Input - usage.CachedInput, "input": usage.Input, "cached": usage.CachedInput, "output": usage.Output})
	}
	return rows, nil
}

func consoleTaskWriteRoutes() []consoleRoute {
	serve := func(w http.ResponseWriter, r *http.Request, target consoleTarget, c *consoleControl) {
		c.formWrite(w, r, target, c.taskForm)
	}
	return []consoleRoute{
		{path: "/task/tell", method: http.MethodPost, target: true, body: consoleRouteBody{media: "application/x-www-form-urlencoded", fields: []string{"task", "text"}}, serve: serve},
	}
}

func (c *consoleControl) taskForm(ctx context.Context, target consoleTarget, a arguments) (int, string, error) {
	code, err := taskCommand(ctx, target.Store, a)
	return code, "ok", err
}
