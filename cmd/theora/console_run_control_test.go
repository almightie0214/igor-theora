package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleRunControl(t *testing.T) {
	t.Parallel()
	dir, s, c, h := writeConsole(t)
	seedTask(t, s)
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.lock"), fmt.Sprint(os.Getpid()))
	wake, accepted := quotaListener(t)
	c.wake = wake
	for _, tc := range []struct {
		path, body string
		want       store.RunControl
		child      int
	}{
		{"/run/control", `{"action":"start"}`, store.RunControl{Mode: store.ControlRunning}, 0},
		{"/run/control", `{"action":"until","target":"g/t"}`, store.RunControl{Mode: store.ControlUntil, Target: "g/t"}, 0},
		{"/run/control", `{"action":"stop"}`, store.RunControl{Mode: store.ControlDraining}, 0},
		{"/run/control", `{"action":"halt"}`, store.RunControl{Mode: store.ControlStopped}, os.Getpid()},
		{"/engine/start", `{}`, store.RunControl{Mode: store.ControlRunning}, 0},
	} {
		r := consolePost(h, tc.path, tc.body)
		var result controlResult
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil || result.Control != tc.want || result.Child != tc.child {
			t.Fatal(tc.body, r.Code, r.Body)
		}
		got, err := s.RunControl(context.Background())
		if err != nil || got != tc.want {
			t.Fatal(got, err)
		}
		awaitSignal(t, accepted)
		if tc.child > 0 {
			if _, err := os.Stat(runtimePath(dir, "halt")); err != nil {
				t.Fatal(err)
			}
		}
	}
	checkConsoleControlErrors(t, s, h)
}

func checkConsoleControlErrors(t *testing.T, s *store.Store, h http.Handler) {
	before, err := s.RunControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{}`, `{"action":"bad"}`, `{"action":"until"}`, `{"action":"until","target":"g/missing"}`, `{"action":"until","target":"missing"}`, `{"action":"until","target":"g/"}`, `{"action":"start","target":"g"}`, `{"action":"stop","extra":1}`} {
		if r := consolePost(h, "/run/control", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
	}
	got, err := s.RunControl(context.Background())
	if err != nil || got != before {
		t.Fatal(got, err)
	}
	if _, err := s.CloseGoal(context.Background(), "g", "finished", "human"); err != nil {
		t.Fatal(err)
	}
	if r := consolePost(h, "/run/control", `{"action":"until","target":"g/t"}`); r.Code != 409 {
		t.Fatal(r.Code, r.Body)
	}
	got, err = s.RunControl(context.Background())
	if err != nil || got != before {
		t.Fatal(got, err)
	}
}

func TestConsoleRunControlEngineOff(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"start", "until", "alias", "stop", "halt", "failed"} {
		t.Run(action, func(t *testing.T) {
			dir, s, c, h := writeConsole(t)
			seedTask(t, s)
			calls := 0
			c.executable = func() (string, error) { return "current.exe", nil }
			waited := make(chan struct{})
			defer close(waited)
			c.start = func(binary string, args []string, project, log string) (int, func() error, error) {
				command := args[0]
				calls++
				if binary != "current.exe" || command != "run" || project != dir || log != "run.log" {
					t.Error(binary, command, project, log)
				}
				got, err := s.RunControl(context.Background())
				mode, target := store.ControlRunning, ""
				if action == "until" {
					mode, target = store.ControlUntil, "g/t"
				}
				if err != nil || got != (store.RunControl{Mode: mode, Target: target}) {
					t.Error("launch before control saved", got, err)
				}
				if action == "failed" {
					return 0, nil, errors.New("launch failed")
				}
				return os.Getpid(), func() error { <-waited; return nil }, nil
			}
			path, body, want := "/run/control", fmt.Sprintf(`{"action":%q}`, action), 200
			if action == "until" {
				body = `{"action":"until","target":"g/t"}`
			}
			if action == "alias" {
				path, body = "/engine/start", `{}`
			}
			if action == "failed" {
				body = `{"action":"start"}`
				want = 500
			}
			if action == "stop" || action == "halt" {
				want = 409
			}
			r := consolePost(h, path, body)
			if r.Code != want {
				t.Fatal(action, r.Code, r.Body)
			}
			wantCalls := 1
			if want == 409 {
				wantCalls = 0
			}
			if calls != wantCalls {
				t.Fatal("launch count", calls, wantCalls)
			}
			if _, err := os.Stat(runtimePath(dir, "halt")); !os.IsNotExist(err) {
				t.Fatal(err)
			}
		})
	}
}

func newConsoleScope(t *testing.T) (string, *store.Store, int) {
	dir, s := projectStore(t)
	ctx := context.Background()
	addSeqGoal(t, s, `{"id":"q","title":"Closed","spec":"s","tasks":[{"id":"old","title":"Old","spec":"s","touches":["q"]}]}`)
	if _, err := s.CloseGoal(ctx, "q", "ended", "human"); err != nil {
		t.Fatal(err)
	}
	text := `{"id":"z","title":"Z","spec":"s","tasks":[{"id":"done","title":"Done","spec":"s","touches":["d"]},{"id":"a","title":"A","spec":"s","touches":["a"]},{"id":"b","title":"B","spec":"s","touches":["b"]},{"id":"later","title":"Later","spec":"s","touches":["l"]},{"id":"goal-review","title":"Review","spec":"s","touches":["review"],"deps":["done","a","b","later"]}]}`
	addSeqGoal(t, s, text)
	addSeqGoal(t, s, `{"id":"a","title":"Other","spec":"s","tasks":[{"id":"x","title":"Prerequisite","spec":"s","touches":["x"]},{"id":"y","title":"Outside","spec":"s","touches":["y"]}]}`)
	// Imported graph fixture: a prerequisite registered after the target boundary.
	db, err := sql.Open("sqlite", filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO task_edges(goal_id,from_goal,from_task,to_task) VALUES ('z','a','x','b')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "z", ID: "done"}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
	target, err := s.Task(ctx, graph.TaskRef{GoalID: "z", ID: "b"})
	if err != nil {
		t.Fatal(err)
	}
	return dir, s, target.Seq
}

func TestConsoleSnapshotRunControl(t *testing.T) {
	t.Parallel()
	dir, s, seq := newConsoleScope(t)
	ctx := context.Background()
	for _, ctl := range []store.RunControl{{Mode: store.ControlStopped}, {Mode: store.ControlRunning}, {Mode: store.ControlDraining}, {Mode: store.ControlUntil, Target: "z/b"}, {Mode: store.ControlUntil, Target: "z"}} {
		if _, err := s.SetRunControl(ctx, ctl, nil); err != nil {
			t.Fatal(err)
		}
		var d struct {
			Control struct {
				Mode, Target string
				Boundary     int
				Scope        []string
			}
			Tasks []struct {
				Goal, ID string
				Seq      int
			}
		}
		if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &d); err != nil {
			t.Fatal(err)
		}
		if d.Control.Mode != ctl.Mode || d.Control.Target != ctl.Target {
			t.Fatal(d.Control, ctl)
		}
		for i := 1; i < len(d.Tasks); i++ {
			if d.Tasks[i-1].Seq >= d.Tasks[i].Seq {
				t.Fatal("not seq ordered", d.Tasks)
			}
		}
		boundary := 0
		scope := []string{}
		if ctl.Mode == store.ControlUntil {
			boundary = seq
			scope = []string{"a/x", "z/a", "z/b"}
			if ctl.Target == "z" {
				boundary += 2
				scope = append(scope, "z/goal-review", "z/later")
			}
		}
		if d.Control.Boundary != boundary || !reflect.DeepEqual(d.Control.Scope, scope) {
			t.Fatal(d.Control, boundary, scope)
		}
	}
}

func TestConsoleRunControlOutsideScopeStage(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	addSeqGoal(t, s, `{"id":"g","title":"Goal","spec":"s","tasks":[{"id":"a","title":"A","spec":"s","touches":["a"]},{"id":"b","title":"B","spec":"s","touches":["b"]},{"id":"c","title":"C","spec":"s","touches":["c"]}]}`)
	ctx := context.Background()
	for _, id := range []string{"a", "c"} {
		transitionTask(t, s, graph.TaskRef{GoalID: "g", ID: id}, graph.Event{Kind: graph.AttemptStarted})
	}
	if _, err := s.SetRunControl(ctx, store.RunControl{Mode: store.ControlUntil, Target: "g/b"}, nil); err != nil {
		t.Fatal(err)
	}
	check := func(stage string, round int) {
		var d struct {
			Control struct {
				Mode  string
				Scope []string
			}
			Tasks []struct {
				Goal, ID, Status, Stage string
				Attempt, Round          int
			}
		}
		if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/snapshot")), &d); err != nil {
			t.Fatal(err)
		}
		if d.Control.Mode != store.ControlUntil || !reflect.DeepEqual(d.Control.Scope, []string{"g/a", "g/b"}) {
			t.Fatal("range must exclude active C", d.Control)
		}
		for _, row := range d.Tasks {
			if row.Goal == "g" && row.ID == "c" {
				if row.Status != "running" || row.Attempt != 1 || row.Stage != stage || row.Round != round {
					t.Fatalf("C stage: %+v, want %q r%d in same running attempt", row, stage, round)
				}
				return
			}
		}
		t.Fatal("C missing from snapshot")
	}
	for _, stage := range []string{"implement", "gate", "merge"} {
		id, err := s.StartRun(ctx, store.Run{GoalID: "g", TaskID: "c", Attempt: 1, Round: 2, Stage: stage, StartedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		check(stage, 2)
		// A child replacement closes its open run without changing the Task's
		// running status or attempt. This is now suspended, not active outside scope.
		if err := s.FinishRun(ctx, id, "interrupted", graph.Interrupted, `{}`, store.Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		check("", 0)
	}
}

func TestConsoleRunControlScript(t *testing.T) {
	t.Parallel()
	if strings.Contains(mustConsoleAsset(t, "console.js"), "confirm(") {
		t.Fatal("confirmation dialog remains")
	}
}
