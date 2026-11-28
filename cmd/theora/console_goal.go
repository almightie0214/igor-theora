package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleGoalRoutes() []consoleRoute {
	return []consoleRoute{{match: consoleGoalAPIAddress, method: http.MethodGet, detail: true, api: func(r *http.Request, s *store.Store, _ string) (any, error, int) {
		if strings.HasPrefix(r.URL.Path, "/api/goal-tasks/") {
			return consoleRouteResult(consoleGoalTasks(r.Context(), s, strings.TrimPrefix(r.URL.Path, "/api/goal-tasks/")))
		}
		return consoleRouteResult(consoleGoal(r.Context(), s, strings.TrimPrefix(r.URL.Path, "/api/goal/")))
	}}}
}

func consoleGoalAPIAddress(path string) bool {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	return len(parts) == 3 && parts[0] == "api" && (parts[1] == "goal" || parts[1] == "goal-tasks") && parts[2] != ""
}

func consoleGoal(ctx context.Context, s *store.Store, id string) (consoleRow, error) {
	goal, err := s.Goal(ctx, id)
	if err != nil {
		return nil, err
	}
	rows, tasks, control, err := consoleTaskRows(ctx, s, id)
	if err != nil {
		return nil, err
	}
	consoleGoalRows(goal, rows, tasks, 0)
	execution := consoleExecutionControl(control)
	for _, row := range rows {
		row["project"], row["execution_control"] = "", execution
	}
	return consoleRow{"id": goal.ID, "title": goal.Title, "summary": goal.Summary, "spec": goal.Spec, "design": goal.Design, "issue": goal.Issue, "seq": goal.Seq, "compare": goal.Compare, "status": graph.GoalStatus(tasks), "execution": execution, "tasks": rows}, nil
}

// Expansion reads Task rows only; the board already owns the Goal header.
func consoleGoalTasks(ctx context.Context, s *store.Store, id string) (consoleRow, error) {
	rows, tasks, control, err := consoleTaskRows(ctx, s, id)
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		if _, err := s.GoalCreatedAt(ctx, id); err != nil {
			return nil, err
		}
	}
	status, execution := graph.GoalStatus(tasks), consoleExecutionControl(control)
	for _, row := range rows {
		row["closed"], row["execution_control"] = status == "closed", execution
	}
	return consoleRow{"id": id, "status": status, "execution": execution, "tasks": rows}, nil
}

func consoleGoalRows(g graph.Goal, rows []consoleRow, tasks []graph.Task, issueFailure int) consoleRow {
	status, done, first := graph.GoalStatus(tasks), 0, ""
	if len(tasks) > 0 {
		first = tasks[0].ID
	}
	for _, task := range tasks {
		if task.Status == graph.Done {
			done++
		}
	}
	for _, row := range rows {
		row["goal_title"], row["goal_seq"], row["closed"], row["goal_stopped"], row["compare"] = g.Title, g.Seq, status == "closed", g.Stopped, g.Compare || row["compare"] == true
	}
	return consoleRow{"id": g.ID, "title": g.Title, "seq": g.Seq, "priority": g.Priority, "summary": g.Summary, "compare": g.Compare, "status": status, "closed": status == "closed", "stopped": g.Stopped, "done": done, "total": len(tasks), "first_task": first, "issue": g.Issue, "issue_close_failed": issueFailure}
}

func consoleGoalWriteRoutes() []consoleRoute {
	serve := func(w http.ResponseWriter, r *http.Request, target consoleTarget, c *consoleControl) {
		c.formWrite(w, r, target, c.goalForm)
	}
	return []consoleRoute{
		{path: "/goal/close", method: http.MethodPost, target: true, body: consoleRouteBody{media: "application/x-www-form-urlencoded", fields: []string{"goal", "reason"}}, serve: serve},
		{path: "/goal/revert", method: http.MethodPost, target: true, body: consoleRouteBody{media: "application/x-www-form-urlencoded", fields: []string{"goal"}}, serve: serve},
	}
}

func (c *consoleControl) goalForm(ctx context.Context, target consoleTarget, a arguments) (int, string, error) {
	if a.command == "goal revert" {
		var output bytes.Buffer
		code, err := c.goalRevert(ctx, target, a.values[0], &output, openRevertRepository)
		return code, output.String(), err
	}
	count, err := target.Store.CloseGoal(ctx, a.values[0], a.values[1], "human")
	code := resultCode(err)
	if err == nil {
		// Close is already committed; Reset retries any failed cache cleanup.
		_ = engine.RemoveGoalWebCache(target.Path, a.values[0])
		c.wakeEngine(target.Path, target.Wake)
	}
	return code, fmt.Sprintf(lang.Text(lang.Current(), "closed %d tasks"), count), err
}
