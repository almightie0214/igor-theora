package main

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseConsoleExecutionActivity(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		status               graph.Status
		live, open, selected bool
		background           int64
		phase                string
		active               bool
		runID                int64
	}{
		{"merge finished", graph.Running, true, false, true, 0, "active", true, 0},
		{"running", graph.Running, true, true, true, 0, "active", true, 7},
		{"between stages stopping", graph.Running, true, false, false, 0, "stopping", true, 0},
		{"running stopping", graph.Running, true, true, false, 0, "stopping", true, 7},
		{"engine stopped", graph.Running, false, false, true, 0, "waiting", false, 0},
		{"stale run", graph.Running, false, true, true, 0, "waiting", false, 0},
		{"stopped unselected", graph.Running, false, false, false, 0, "stopping", false, 0},
		{"stale unselected", graph.Running, false, true, false, 0, "stopping", false, 0},
		{"ready selected", graph.ReadyStatus, true, true, true, 0, "waiting", false, 0},
		{"ready unselected", graph.ReadyStatus, true, true, false, 0, "unselected", false, 0},
		{"paused", graph.Paused, true, true, false, 0, "paused", false, 0},
		{"paused selected", graph.Paused, true, true, true, 0, "waiting", false, 0},
		{"done", graph.Done, true, true, true, 0, "done", false, 0},
		{"done unselected", graph.Done, true, true, false, 0, "done", false, 0},
		{"blocked", graph.Blocked, true, true, true, 0, "blocked", false, 0},
		{"pending", graph.Pending, true, true, false, 0, "unselected", false, 0},
		{"review ready", graph.ReadyStatus, false, false, true, 9, "active", true, 9},
		{"review running", graph.Running, false, true, true, 9, "active", true, 9},
		{"review stopping", graph.ReadyStatus, false, true, false, 9, "stopping", true, 9},
		{"review paused", graph.Paused, true, true, false, 9, "paused", false, 0},
		{"review done", graph.Done, true, true, true, 9, "done", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := consoleRow{}
			consoleExecutionRow(store.ExecutionControl{Generation: 3}, row, graph.Task{Status: tc.status},
				store.TaskExecution{Selected: tc.selected, GoalReviewRunID: tc.background}, store.Run{ID: 7}, tc.open, tc.live)
			execution := row["execution"].(consoleRow)
			got := []any{execution["state"], execution["active"], execution["active_run_id"], execution["stopping"], execution["paused"], row["status"]}
			want := []any{tc.phase, tc.active, tc.runID, tc.phase == "stopping", tc.status == graph.Paused, tc.status}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("execution = %v, want %v", got, want)
			}
			if tc.active && tc.background != 0 && (row["stage"] != "goal_review" || row["round"] != 0) {
				t.Fatal("background review lost stage", row)
			}
		})
	}
}

func caseConsoleMergeActivity(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	ref := seedTask(t, s)
	ctx := t.Context()
	_, err := s.SelectExecution(ctx, store.ExecutionRequest{Scope: "task", Action: "start", Target: "G-1/T-1"})
	designOK(t, err)
	consoleTransition(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	runID := seedRun(t, s, "merge", 1)
	for _, phase := range []string{"open", "merged", "done"} {
		if phase == "merged" {
			designOK(t, s.FinishRun(ctx, runID, "succeeded", "", "", time.Now()))
		}
		if phase == "done" {
			consoleTransition(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "merged"})
		}
		for _, mode := range []string{"child", "parent", "stopped", "stale"} {
			t.Run(phase+"/"+mode, func(t *testing.T) {
				setConsoleActivityEngine(t, mode)
				d, err := consoleSnapshot(ctx, s, project)
				designOK(t, err)
				row, err := consoleTask(ctx, s, "G-1/T-1")
				designOK(t, err)
				execution := row["execution"].(consoleRow)
				active := phase != "done" && (mode == "child" || mode == "parent")
				wantPhase, count, id := "waiting", 0, int64(0)
				if active {
					wantPhase, count = "active", 1
					if phase == "open" {
						id = runID
					}
				}
				if phase == "done" {
					wantPhase = "done"
				}
				if !reflect.DeepEqual([]any{execution["state"], execution["active"], execution["active_run_id"], d.Counts["running"]}, []any{wantPhase, active, id, count}) {
					t.Fatal("merge execution mismatch", phase, mode, row, d.Counts)
				}
				data, err := readStatusTasks(ctx, s)
				designOK(t, err)
				task := data.tasks["G-1/T-1"]
				label := taskExecutionLabel(data.control, task.Task, task.Execution, data.runs["G-1/T-1"], data.engineLive)
				if !strings.Contains(label, fmt.Sprintf(" · %s (selected=true active=%t", wantPhase, active)) {
					t.Fatal("CLI Task label disagrees", label)
				}
				var out bytes.Buffer
				designOK(t, statusExecution(ctx, s, []string{"G-1"}, &out))
				if !strings.Contains(out.String(), fmt.Sprintf(" · running %d ·", count)) {
					t.Fatal("CLI summary disagrees", out.String())
				}
				engineLive := mode == "child" || mode == "parent"
				if (d.Engine["state"] == "running") != engineLive || (d.Engine["restarting"] == true) != (mode == "parent") {
					t.Fatal("engine view disagrees", d.Engine)
				}
			})
		}
	}
}

func setConsoleActivityEngine(t *testing.T, mode string) {
	root, err := engineRoot()
	designOK(t, err)
	pid := 0
	if mode == "parent" {
		pid = os.Getpid()
	}
	designOK(t, writeParentState(parentState{PID: pid}))
	writer := 0
	if mode == "child" {
		writer = os.Getpid()
	}
	writeTestFile(t, filepath.Join(root, ".theora", "data", "run.state"), fmt.Sprintf(`{"writer_pid":%d}`, writer))
	path := runtimePath(root, "execution.json")
	writeTestFile(t, path, fmt.Sprintf(`{"pid":%d,"address":"127.0.0.1:12345"}`, os.Getpid()))
	if mode == "stopped" {
		designOK(t, os.Remove(path))
	}
}

func execProjectionSQL(db *sql.DB, text string) error {
	_, err := db.Exec(text)
	return errors.Join(err, db.Close())
}

func openProjectionSQL(project string) (*sql.DB, error) {
	path, err := filepath.Abs(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), OmitHost: true}
	u.RawQuery = url.Values{"_pragma": {"busy_timeout(5000)"}}.Encode()
	return sql.Open("sqlite", u.String())
}

func projectionSQL(t *testing.T, project, text string) {
	if err := projectionWrite(project, text); err != nil {
		t.Fatal(err)
	}
}

func projectionWrite(project, text string) error {
	db, err := openProjectionSQL(project)
	if err != nil {
		return err
	}
	return execProjectionSQL(db, text)
}
