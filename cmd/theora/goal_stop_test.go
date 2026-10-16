package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestGoalStopCLI(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ref := seedTask(t, s)
	g, err := s.Goal(context.Background(), ref.GoalID)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"stop", "stop", "start", "start"} {
		code, out, stderr := invoke(t, dir, "goal", action, fmt.Sprintf("G-%d", g.Seq))
		state := "started"
		if action == "stop" {
			state = "stopped"
		}
		if code != 0 || stderr != "" || out != fmt.Sprintf("G-%d %s %s\n", g.Seq, g.ID, state) {
			t.Fatal(code, out, stderr)
		}
	}
	for _, id := range []string{"missing", "G-9999", "theora-internal"} {
		code, _, stderr := invoke(t, dir, "goal", "stop", id)
		if code != 2 || stderr == "" {
			t.Fatal(id, code, stderr)
		}
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
	for _, action := range []string{"stop", "start"} {
		code, _, stderr := invoke(t, dir, "goal", action, g.ID)
		if code != 2 || stderr == "" {
			t.Fatal(code, stderr)
		}
	}
}

func TestConsoleGoalStop(t *testing.T) {
	t.Parallel()
	dir, s, c, h := writeConsole(t)
	ref := seedTask(t, s)
	c.start = func(string, []string, string, string) (int, func() error, error) {
		t.Error("Goal control launched engine")
		return 0, nil, nil
	}
	for _, action := range []string{"stop", "stop", "start", "start"} {
		r := consolePost(h, "/run/goal", fmt.Sprintf(`{"goal":"g","action":%q}`, action))
		var result struct {
			Goal    string
			Stopped bool
		}
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil || result.Goal != "g" || result.Stopped != (action == "stop") {
			t.Fatal(r.Code, r.Body)
		}
		d, err := consoleSnapshot(context.Background(), s, dir)
		if err != nil || len(d.Goals) != 1 || d.Goals[0]["stopped"] != (action == "stop") {
			t.Fatal(d.Goals, err)
		}
	}
	for _, body := range []string{`{}`, `{"goal":"g"}`, `{"goal":"g","action":"bad"}`, `{"goal":"g","action":"stop","extra":true}`, `{"goal":null,"action":"stop"}`} {
		if r := consolePost(h, "/run/goal", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
	}
	if r := consolePost(h, "/run/goal", `{"goal":"missing","action":"stop"}`); r.Code != 404 {
		t.Fatal(r.Code, r.Body)
	}
	checkConsoleGoalStopSite(t, s, h)
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
	if r := consolePost(h, "/run/goal", `{"goal":"g","action":"stop"}`); r.Code != 409 {
		t.Fatal(r.Code, r.Body)
	}
	t.Run("scope", testConsoleStoppedScope)
}

func TestExecutionGoalEndpoint(t *testing.T) {
	ctx := context.Background()
	dir, s := executionTestProject(t)
	ref := seedTask(t, s)
	control := newConsoleControl(ctx, dir, "127.0.0.1:1", newConsoleSignals())
	control.start = func(string, []string, string, string) (int, func() error, error) {
		t.Error("old Goal endpoint launched engine")
		return 0, func() error { return nil }, nil
	}
	h := uiHandlerControl(s, dir, "127.0.0.1:1234", control.wake, nil, control)
	for _, state := range []string{"unselected", "running"} {
		if state == "running" {
			ctl, err := s.ExecutionControl(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.SelectExecution(ctx, store.ExecutionRequest{Scope: "goal", Target: ref.GoalID, Action: "start", ExpectedGeneration: ctl.Generation}); err != nil {
				t.Fatal(err)
			}
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			if _, err := s.StartRun(ctx, store.Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "implement", StartedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}
		for _, action := range []string{"stop", "start"} {
			before := projectDBImage(t, dir)
			selection, err := s.TaskExecution(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			out := projectRequest(h, "POST", "/run/goal", "application/json", fmt.Sprintf(`{"goal":%q,"action":%q}`, ref.GoalID, action))
			after, err := s.TaskExecution(ctx, ref)
			if out.Code != 409 || !strings.Contains(out.Body.String(), "/execution") || err != nil || !reflect.DeepEqual(selection, after) || before != projectDBImage(t, dir) {
				t.Fatal(state, action, out.Code, out.Body, selection, after, err)
			}
			if _, err := os.Stat(runtimePath(dir, "halt")); !os.IsNotExist(err) {
				t.Fatal("old Goal endpoint produced halt", err)
			}
			t.Logf("%s Goal %s: HTTP %d, /execution guidance, DB including run and selection unchanged; no halt", state, action, out.Code)
		}
	}
	checkActivationComparison(t, s, h)
}

func checkConsoleGoalStopSite(t *testing.T, s *store.Store, h http.Handler) {
	for _, foreign := range []string{"host", "origin", "fetch"} {
		req := httptest.NewRequest("POST", "http://localhost:1234/run/goal", strings.NewReader(`{"goal":"g","action":"stop"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://localhost:1234")
		switch foreign {
		case "host":
			req.Host = "outside.test"
		case "origin":
			req.Header.Set("Origin", "https://outside.test")
		case "fetch":
			req.Header.Set("Sec-Fetch-Site", "cross-site")
		}
		r := httptest.NewRecorder()
		h.ServeHTTP(r, req)
		g, err := s.Goal(context.Background(), "g")
		if r.Code != 403 || err != nil || g.Stopped {
			t.Fatal(foreign, r.Code, g, err)
		}
	}
}

func testConsoleStoppedScope(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	ctx := context.Background()
	addSeqGoal(t, s, `{"id":"a","title":"A","spec":"s","tasks":[{"id":"one","title":"One","spec":"s","touches":["one"]},{"id":"two","title":"Two","spec":"s","touches":["two"]}]}`)
	addSeqGoal(t, s, `{"id":"b","title":"B","spec":"s","tasks":[{"id":"one","title":"One","spec":"s","touches":["one"]}]}`)
	checkConsoleStoppedReady(t, s, dir)
	for _, id := range []string{"one", "two"} {
		transitionTask(t, s, graph.TaskRef{GoalID: "a", ID: id}, graph.Event{Kind: graph.AttemptStarted})
		transitionTask(t, s, graph.TaskRef{GoalID: "a", ID: id}, graph.Event{Kind: graph.AttemptMerged, Commit: "abc"})
	}
	transitionTask(t, s, graph.TaskRef{GoalID: "a", ID: "goal-review"}, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	if _, err := s.SetGoalStopped(ctx, "a", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetRunControl(ctx, store.RunControl{Mode: store.ControlUntil, Target: "b"}, nil); err != nil {
		t.Fatal(err)
	}
	checkConsoleStoppedScope(t, s, dir, false)
	if id, _, err := s.StartGoalReviewRun(ctx, "a", "goal-review", store.DesignHash(""), time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)); err != nil || id == 0 {
		t.Fatal(id, err)
	}
	checkConsoleStoppedScope(t, s, dir, true)
}

func checkConsoleStoppedReady(t *testing.T, s *store.Store, dir string) {
	ctx := context.Background()
	if _, err := s.SetGoalStopped(ctx, "a", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetRunControl(ctx, store.RunControl{Mode: store.ControlUntil, Target: "b"}, nil); err != nil {
		t.Fatal(err)
	}
	d, err := consoleSnapshot(ctx, s, dir)
	if err != nil {
		t.Fatal(err)
	}
	scope := d.Control["scope"].([]string)
	if len(scope) != 1 || scope[0] != "b/one" {
		t.Fatal(d.Control)
	}
	for _, row := range d.Tasks {
		if row["goal"] == "a" && row["id"] == "one" {
			if row["status"] != graph.ReadyStatus || row["goal_stopped"] != true {
				t.Fatal(row)
			}
			return
		}
	}
	t.Fatal("missing stopped ready Task")
}

func checkConsoleStoppedScope(t *testing.T, s *store.Store, dir string, review bool) {
	d, err := consoleSnapshot(context.Background(), s, dir)
	if err != nil {
		t.Fatal(err)
	}
	scope := d.Control["scope"].([]string)
	if len(scope) != 1 || scope[0] != "b/one" || d.Control["mode"] != store.ControlUntil {
		t.Fatal(d.Control)
	}
	for _, row := range d.Tasks {
		if row["goal"] == "a" && row["id"] == "goal-review" {
			want := graph.ReadyStatus
			if review {
				want = graph.Running
			}
			if row["status"] != want {
				t.Fatal(row)
			}
			task, err := s.Task(context.Background(), graph.TaskRef{GoalID: "a", ID: "goal-review"})
			if err != nil || task.Status != graph.ReadyStatus {
				t.Fatal(task, err)
			}
			return
		}
	}
	t.Fatal("missing Goal review row")
}
