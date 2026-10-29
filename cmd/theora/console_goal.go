package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleGoalRoutes() []consoleRoute {
	return []consoleRoute{{match: consoleGoalAPIAddress, method: http.MethodGet, detail: true, api: func(r *http.Request, s *store.Store, _ string) (any, error, int) {
		return consoleRouteResult(consoleGoal(r.Context(), s, strings.TrimPrefix(r.URL.Path, "/api/goal/")))
	}}}
}

func consoleGoalAPIAddress(path string) bool {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	return len(parts) == 3 && parts[0] == "api" && parts[1] == "goal" && parts[2] != ""
}

func consoleGoal(ctx context.Context, s *store.Store, id string) (consoleRow, error) {
	goal, err := s.Goal(ctx, id)
	if err != nil {
		return nil, err
	}
	tasks, err := s.Tasks(ctx, id)
	if err != nil {
		return nil, err
	}
	view, err := consoleExecutionSnapshot(ctx, s, "")
	if err != nil {
		return nil, err
	}
	rows := []consoleRow{}
	if view["execution"].(consoleRow)["available"] == true {
		for _, task := range view["tasks"].([]consoleRow) {
			if task["goal"] == id {
				task["execution_control"] = view["execution"]
				rows = append(rows, task)
			}
		}
	} else {
		for _, task := range tasks {
			rows = append(rows, consoleRow{"id": task.ID, "title": task.Title, "status": task.Status, "seq": task.Seq})
		}
	}
	return consoleRow{"id": goal.ID, "title": goal.Title, "summary": goal.Summary, "spec": goal.Spec, "design": goal.Design, "issue": goal.Issue, "seq": goal.Seq, "status": graph.GoalStatus(tasks), "execution": view["execution"], "tasks": rows}, nil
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
		c.wakeEngine(target.Path, target.Wake)
	}
	return code, fmt.Sprintf(lang.Text(lang.Current(), "closed %d tasks"), count), err
}
