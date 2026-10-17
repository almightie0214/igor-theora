package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleExecutionControl(c store.ExecutionControl) consoleRow {
	return consoleRow{"supported": c.Supported, "contract": c.Contract, "available": c.Supported && c.Contract == 1, "auto_start": c.AutoStart, "generation": c.Generation}
}

// Status remains the stored lifecycle state in contract 1. Activity is an open
// Task-stage run, not selection, a paused restart, or a Maestro invocation.
func consoleExecutionTask(ctx context.Context, s *store.Store, c store.ExecutionControl, row consoleRow, task graph.Task, run store.Run, open bool) error {
	if c.Contract != 1 {
		return nil
	}
	state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: task.GoalID, ID: task.ID})
	if err != nil {
		return err
	}
	consoleExecutionRow(c, row, task, state, run, open)
	return nil
}

func consoleExecutionRow(c store.ExecutionControl, row consoleRow, task graph.Task, state store.TaskExecution, run store.Run, open bool) {
	if c.Contract != 1 {
		return
	}
	active := open && task.Status == graph.Running
	background := state.GoalReviewRunID != 0 && (task.Status == graph.ReadyStatus || task.Status == graph.Running)
	active = active || background
	stopping := (active || task.Status == graph.Running) && !state.Selected && task.Compare == ""
	phase := consoleExecutionPhase(task.Status, state.Selected, active, stopping)
	row["status"] = task.Status
	if background {
		row["stage"], row["round"] = "goal_review", 0
	}
	runID := int64(0)
	if active {
		runID = run.ID
	}
	if background {
		runID = state.GoalReviewRunID
	}
	row["execution"] = consoleRow{"active_run_id": runID, "selected": state.Selected, "active": active, "paused": task.Status == graph.Paused,
		"stopping": phase == "stopping", "state": phase, "generation": c.Generation, "command_generation": state.Generation,
		"first_request_order": state.FirstRequestOrder, "goal_review_run_id": state.GoalReviewRunID}
}

func consoleExecutionPhase(status graph.Status, selected, active, stopping bool) string {
	switch {
	case status == graph.Done:
		return "done"
	case stopping:
		return "stopping"
	case active:
		return "active"
	case status == graph.Blocked:
		return "blocked"
	case selected:
		return "waiting"
	case status == graph.Paused:
		return "paused"
	default:
		return "unselected"
	}
}

func taskExecutionLabel(ctx context.Context, s *store.Store, task graph.Task, runs []store.Run) (string, error) {
	c, err := s.ExecutionControl(ctx)
	if err != nil || c.Contract != 1 {
		return string(task.Status), err
	}
	row := consoleRow{}
	var active store.Run
	for _, run := range runs {
		switch run.Stage {
		case "maestro", "release", "brief", "watch", "design", "retro":
			continue
		}
		active = run
	}
	if err := consoleExecutionTask(ctx, s, c, row, task, active, active.ID != 0); err != nil {
		return "", err
	}
	state := row["execution"].(consoleRow)
	return fmt.Sprintf("%s · %s (selected=%t active=%t gen=%d/%d)", task.Status, state["state"], state["selected"], state["active"], state["command_generation"], c.Generation), nil
}

func statusExecution(ctx context.Context, s *store.Store, args []string, out io.Writer) error {
	c, err := s.ExecutionControl(ctx)
	if err != nil {
		return err
	}
	if c.Contract != 1 {
		ctl, err := s.RunControl(ctx)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, controlLine(ctl))
		return err
	}
	_, rows, _, err := consoleTasks(ctx, s)
	if err != nil {
		return err
	}
	counts := map[string]int{}
	for _, row := range rows {
		if row["closed"] == true || len(args) > 0 && row["goal"] != args[0] {
			continue
		}
		state := row["execution"].(consoleRow)
		counts[fmt.Sprint(state["state"])]++
		if state["active"] == true {
			counts["running"]++
		}
		if state["paused"] == true {
			counts["paused_tasks"]++
		}
	}
	if err := consoleExecutionUnchanged(ctx, s, c); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "실행 선택: generation=%d auto_start=%t · running %d · paused %d · waiting %d · stopping %d · unselected %d\n", c.Generation, c.AutoStart, counts["running"], counts["paused_tasks"], counts["waiting"], counts["stopping"], counts["unselected"])
	return err
}

func consoleExecutionUnchanged(ctx context.Context, s *store.Store, before store.ExecutionControl) error {
	after, err := s.ExecutionControl(ctx)
	if err != nil {
		return err
	}
	if before != after {
		return store.ErrExecutionGeneration
	}
	return nil
}

func consoleCountStatus(row consoleRow) string {
	if state, ok := row["execution"].(consoleRow); ok {
		if state["active"] == true {
			return "running"
		}
		if row["status"] == graph.Running {
			return "waiting"
		}
	}
	return string(row["status"].(graph.Status))
}

// Execution replies are enriched at the shared HTTP boundary, after the serial
// command has returned. Never replace intent/acceptance with a generic error or
// read the console's own store when the command addressed an external source.
type consoleExecutionReply struct {
	header http.Header
	code   int
	bytes.Buffer
}

func (w *consoleExecutionReply) Header() http.Header  { return w.header }
func (w *consoleExecutionReply) WriteHeader(code int) { w.code = code }

func consoleExecutionWriteView(w http.ResponseWriter, r *http.Request, c *consoleControl) {
	reply := &consoleExecutionReply{header: make(http.Header), code: 200}
	c.executionWrite(reply, r)
	var value consoleRow
	if err := json.Unmarshal(reply.Bytes(), &value); err != nil {
		consoleJSON(w, nil, err, 500)
		return
	}
	id, _ := value["project"].(string)
	if id != "" {
		view, err := consoleExecutionSource(r.Context(), c.project, id)
		if err != nil {
			value["state_error"] = err.Error()
		} else {
			value["snapshot"] = view
		}
	}
	consoleJSON(w, value, nil, reply.code)
}

func consoleExecutionSource(ctx context.Context, project, id string) (consoleRow, error) {
	sources := consoleProjectSources(project)
	source, err := sources.resolve(id)
	if err != nil {
		return nil, err
	}
	s, err := sources.open(id)
	if err != nil {
		return nil, err
	}
	view, err := consoleExecutionSnapshot(ctx, s, source.ID)
	return view, errors.Join(err, s.Close())
}

func consoleExecutionSnapshot(ctx context.Context, s *store.Store, id string) (consoleRow, error) {
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return nil, err
	}
	goals, tasks, _, err := consoleTasks(ctx, s)
	if err != nil {
		return nil, err
	}
	for _, rows := range [][]consoleRow{goals, tasks} {
		for _, row := range rows {
			row["project"] = id
		}
	}
	if err := consoleExecutionUnchanged(ctx, s, control); err != nil {
		return nil, fmt.Errorf("read execution snapshot: %w", err)
	}
	return consoleRow{"project": id, "execution": consoleExecutionControl(control), "goals": goals, "tasks": tasks}, nil
}
