package main

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"modernc.org/sqlite"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func boardReadFixture(t *testing.T) (string, *store.Store) {
	project, s := executionTestProject(t)
	ctx := context.Background()
	for _, goal := range []string{"a", "b", "c"} {
		tasks := []graph.Task{{GoalID: goal, ID: "x", Title: goal + " task", Spec: "work", Status: graph.ReadyStatus, Touches: []string{"file"}}}
		var edges []graph.Edge
		if goal == "a" {
			tasks = append(tasks, graph.Task{GoalID: goal, ID: "y", Title: "second", Status: graph.Pending})
			edges = append(edges, graph.Edge{GoalID: goal, From: "x", To: "y"})
		}
		if goal == "b" {
			edges = append(edges, graph.Edge{GoalID: goal, FromGoal: "a", From: "y", To: "x"})
		}
		if goal == "c" {
			tasks[0].ID = "goal-review"
		}
		if err := s.AddGoal(ctx, graph.Goal{ID: goal, Title: goal + " goal", Summary: "summary", Issue: 10}, tasks, edges); err != nil {
			t.Fatal(err)
		}
	}
	projectionSQL(t, project, `UPDATE tasks SET updated_at='2026-10-17T00:00:00Z'; UPDATE run_control SET command_generation=8; UPDATE tasks SET execution_selected=1,command_generation=7 WHERE goal_id='a' AND id='x'; UPDATE goals SET first_request_order=2 WHERE id='a'`)
	at := time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)
	for _, task := range []string{"x", "y"} {
		id, err := s.StartRun(ctx, store.Run{GoalID: "a", TaskID: task, Attempt: 1, Stage: "merge", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		for _, number := range []int{11, 12} {
			if task == "y" {
				number += 10
			}
			note := fmt.Sprintf(`{"issue_close_failed":%d}`, number)
			if err := s.AppendEvent(ctx, id, "note", note, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The earlier Task's last note wins even when another Task has a later note.
	projectionSQL(t, project, `UPDATE tasks SET execution_selected=1 WHERE goal_id='c'`)
	if id, _, err := s.StartGoalReviewRun(ctx, "c", "goal-review", store.DesignHash(""), at); err != nil || id == 0 {
		t.Fatalf("review: %d %v", id, err)
	}
	return project, s
}

// A view invokes this SQL function only when execution generation is read.
// Its second observation commits a real concurrent command via another WAL
// connection. No timing, sleeps or production injection hooks are involved.
func boardReadRace(t *testing.T, project string, every bool) (*store.Store, *int) {
	calls := 0
	name := strings.ReplaceAll(filepath.Base(project), "-", "_")
	err := sqlite.RegisterScalarFunction(name, 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		calls++
		generation := args[0].(int64)
		if calls == 2 || every && calls%2 == 0 {
			if err := projectionWrite(project, `UPDATE board_control SET command_generation=command_generation+1`); err != nil {
				return nil, err
			}
			generation++
		}
		return generation, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	projectionSQL(t, project, fmt.Sprintf(`ALTER TABLE run_control RENAME TO board_control;
 CREATE VIEW run_control AS SELECT id,mode,target,execution_contract,auto_start,%s(command_generation) AS command_generation FROM board_control`, name))
	reader, err := consoleProjectRead(project)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reader.Close(); err != nil {
			t.Error(err)
		}
	})
	return reader, &calls
}

func TestConsoleReadRetriesGeneration(t *testing.T) {
	for _, path := range []string{"/api/snapshot", "/api/task/a/x", "/api/goal/a", "/api/project-board", "/api/projects"} {
		for _, every := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/every=%t", path, every), func(t *testing.T) {
				project, _ := boardReadFixture(t)
				home := t.TempDir()
				t.Setenv("HOME", home)
				t.Setenv("USERPROFILE", home)
				reader, calls := boardReadRace(t, project, every)
				req := httptest.NewRequest("GET", "http://localhost:1234"+path, nil)
				out := httptest.NewRecorder()
				if !consoleRead(out, req, reader, project) {
					t.Fatal("unhandled read")
				}
				var body map[string]any
				if err := json.Unmarshal(out.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				wantCode := 200
				multi := path == "/api/project-board" || path == "/api/projects"
				if every && !multi {
					wantCode = 409
				}
				if out.Code != wantCode {
					t.Fatalf("HTTP %d: %s", out.Code, out.Body)
				}
				if every {
					if *calls != 12 {
						t.Fatalf("read observations=%d, want 3 complete attempts (12)", *calls)
					}
					if multi && body["partial"] != true {
						t.Fatalf("missing exhausted source: %s", out.Body)
					}
					if !strings.Contains(out.Body.String(), store.ErrExecutionGeneration.Error()) {
						t.Fatal(out.Body)
					}
					return
				}
				if *calls != 8 {
					t.Fatalf("read observations=%d, want two complete attempts (8)", *calls)
				}
				checkBoardReadGeneration(t, body, project, path, multi)
			})
		}
	}
}

func checkBoardReadGeneration(t *testing.T, body map[string]any, project, path string, multi bool) {
	key := "execution"
	if path == "/api/task/a/x" {
		key = "execution_control"
	}
	execution := body[key].(map[string]any)
	if multi {
		if body["partial"] != false {
			t.Fatal(body)
		}
		sources := consoleProjectSources(project)
		execution = execution[sources.Sources[0].ID].(map[string]any)
	}
	if execution["generation"] != float64(9) {
		t.Fatal(execution)
	}
}

func TestConsoleTasksSameRows(t *testing.T) {
	_, s := boardReadFixture(t)
	goals, tasks, _, err := consoleTasks(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(consoleRow{"goals": goals, "tasks": tasks})
	if err != nil {
		t.Fatal(err)
	}
	// Frozen from consoleTasks on base 0e8ade5, before the batched reader.
	const want = `{"goals":[{"closed":false,"done":0,"id":"c","issue":10,"issue_close_failed":"","issue_wait":false,"seq":6,"status":"open","stopped":false,"summary":"summary","title":"c goal","total":1},{"closed":false,"done":0,"id":"b","issue":10,"issue_close_failed":"","issue_wait":false,"seq":5,"status":"open","stopped":false,"summary":"summary","title":"b goal","total":1},{"closed":false,"done":0,"id":"a","issue":10,"issue_close_failed":"⚠️ G-4 | a: main 병합됨, issue #12을 닫지 못함 — 직접 닫아 주세요","issue_wait":false,"seq":4,"status":"open","stopped":false,"summary":"summary","title":"a goal","total":3}],"tasks":[{"after":[],"attempt":0,"before":["x","y"],"blocked_reason":"","closed":false,"deps":["y"],"execution":{"active":false,"active_run_id":0,"command_generation":0,"first_request_order":2,"generation":8,"goal_review_run_id":0,"paused":false,"selected":false,"state":"unselected","stopping":false},"goal":"a","goal_seq":4,"goal_stopped":false,"goal_title":"a goal","id":"goal-review","links":["y"],"merged_commit":"","round":0,"seq":6,"spec":"이 Goal이 main에 넣은 변경 전체를 Goal의 목적·설계와 대조한 Goal 리뷰의 지적을 고친다.","stage":"","status":"pending","title":"Goal 전체 리뷰","touches":["file"],"updated_at":"2026-10-17T00:00:00Z"},{"after":["goal-review","y"],"attempt":0,"before":[],"blocked_reason":"","closed":false,"deps":[],"execution":{"active":false,"active_run_id":0,"command_generation":7,"first_request_order":2,"generation":8,"goal_review_run_id":0,"paused":false,"selected":true,"state":"waiting","stopping":false},"goal":"a","goal_seq":4,"goal_stopped":false,"goal_title":"a goal","id":"x","links":[],"merged_commit":"","round":0,"seq":4,"spec":"work","stage":"","status":"ready","title":"a task","touches":["file"],"updated_at":"2026-10-17T00:00:00Z"},{"after":["goal-review","b/x"],"attempt":0,"before":["x"],"blocked_reason":"","closed":false,"deps":["x"],"execution":{"active":false,"active_run_id":0,"command_generation":0,"first_request_order":2,"generation":8,"goal_review_run_id":0,"paused":false,"selected":false,"state":"unselected","stopping":false},"goal":"a","goal_seq":4,"goal_stopped":false,"goal_title":"a goal","id":"y","links":["x"],"merged_commit":"","round":0,"seq":5,"spec":"","stage":"","status":"pending","title":"second","touches":[],"updated_at":"2026-10-17T00:00:00Z"},{"after":[],"attempt":0,"before":["a/y"],"blocked_reason":"","closed":false,"deps":["a/y"],"execution":{"active":false,"active_run_id":0,"command_generation":0,"first_request_order":0,"generation":8,"goal_review_run_id":0,"paused":false,"selected":false,"state":"unselected","stopping":false},"goal":"b","goal_seq":5,"goal_stopped":false,"goal_title":"b goal","id":"x","links":["a/y"],"merged_commit":"","round":0,"seq":7,"spec":"work","stage":"","status":"ready","title":"b task","touches":["file"],"updated_at":"2026-10-17T00:00:00Z"},{"after":[],"attempt":0,"before":[],"blocked_reason":"","closed":false,"deps":[],"execution":{"active":true,"active_run_id":3,"command_generation":0,"first_request_order":0,"generation":8,"goal_review_run_id":3,"paused":false,"selected":true,"state":"active","stopping":false},"goal":"c","goal_seq":6,"goal_stopped":false,"goal_title":"c goal","id":"goal-review","links":[],"merged_commit":"","round":0,"seq":8,"spec":"work","stage":"goal_review","status":"ready","title":"c task","touches":["file"],"updated_at":"2026-10-17T00:00:00Z"}]}`
	if string(got) != want {
		t.Fatalf("rows: %s", got)
	}
}
