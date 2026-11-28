package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func caseExecutionCommandScopes(t *testing.T) {
	testHome(t)
	log := consoleExecutionEvidence(t)
	a, sa, _, sb, _, _, _ := consoleExecutionFixture(t)
	wake := readyConsoleExecution(t, a)
	goal, err := sa.Goal(context.Background(), "G-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		keys []string
	}{
		{[]string{"start", "G-2"}, []string{"G-2/T-5"}},
		{[]string{"start", "G-1/T-2"}, []string{"G-1/T-1", "G-1/T-2", "G-2/T-5"}},
		{[]string{"stop", "G-1/T-2"}, []string{"G-1/T-1", "G-2/T-5"}},
		{[]string{"stop", "G-1"}, []string{"G-2/T-5"}},
		{[]string{"start", "G-1"}, []string{"G-1/T-1", "G-1/T-2", "G-2/T-5"}},
		{[]string{"stop"}, nil},
		{[]string{"start"}, []string{"G-1/T-1", "G-1/T-2", "G-2/T-5", "G-5/T-8"}},
		{[]string{"goal", "stop", "G-1"}, []string{"G-2/T-5", "G-5/T-8"}},
		{[]string{"goal", "start", fmt.Sprintf("%s-%d", consoleProjectSources(a).Sources[0].Prefix, goal.Seq)}, []string{"G-1/T-1", "G-1/T-2", "G-2/T-5", "G-5/T-8"}},
		{[]string{"stop"}, nil},
		{[]string{"start", "G-1/T-1"}, []string{"G-1/T-1"}},
	} {
		code, out, stderr := invoke(t, a, tc.args...)
		log("CLI %q: exit=%d stdout=%q stderr=%q", tc.args, code, out, stderr)
		if code != 0 || stderr != "" || !strings.Contains(out, "명령 세대") {
			t.Fatal(code, out, stderr)
		}
		selectedConsoleExecution(t, sa, tc.keys...)
		selectedConsoleExecution(t, sb)
		awaitSignal(t, wake)
	}
	before, err := sa.ExecutionControl(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"start", "G-1", "extra"}, {"stop", "G-1", "extra"}, {"start", "G-1/"}, {"stop", "G-1/T-1/x"}, {"stop", "G"}, {"stop", ""}, {"start", "missing"}, {"stop", "G-1/T-99"}, {"start", "G-1/T-3"}, {"stop", "G-3"}, {"start", "G-4"}} {
		code, out, stderr := invoke(t, a, args...)
		log("rejected CLI %q: exit=%d stdout=%q stderr=%q", args, code, out, stderr)
		if code == 0 || out != "" || stderr == "" {
			t.Fatal(args, code, out, stderr)
		}
		selectedConsoleExecution(t, sa, "G-1/T-1")
	}
	after, err := sa.ExecutionControl(context.Background())
	if err != nil || before != after {
		t.Fatal(before, after, err)
	}
	t.Run("done-goal-landing-check", caseExecutionDoneGoalLandingCheckStop)
}

func caseExecutionDoneGoalLandingCheckStop(t *testing.T) {
	testHome(t)
	a, sa, _, _, _, _, _ := consoleExecutionFixture(t)
	wake := readyConsoleExecution(t, a)
	doneCheck, donePlain := seedDoneCheckGoals(t, sa)
	assertCLIExecutionEnded(t, a, "stop", donePlain)
	assertCLIExecutionEnded(t, a, "start", doneCheck)
	code, out, stderr := invoke(t, a, "stop", doneCheck)
	if code != 0 || stderr != "" || !strings.Contains(out, "명령 세대") {
		t.Fatalf("CLI stop %s: exit=%d stdout=%q stderr=%q", doneCheck, code, out, stderr)
	}
	awaitSignal(t, wake)
	if pending, err := sa.PendingChecks(context.Background()); err != nil || len(pending) != 0 {
		t.Fatalf("pending checks after stop: %+v %v", pending, err)
	}
	assertCLIExecutionEnded(t, a, "stop", doneCheck)
}

func seedDoneCheckGoals(t *testing.T, s *store.Store) (string, string) {
	t.Helper()
	ctx := context.Background()
	var ids []string
	var firstTask string
	for i, title := range []string{"done-check", "done-plain"} {
		goal, tasks, err := s.RegisterGoal(ctx, graph.Goal{Title: title, Spec: "s"}, []graph.Task{{Title: "a", Spec: "s", Touches: []string{"a.txt"}, Status: graph.ReadyStatus}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		ref := graph.TaskRef{GoalID: goal.ID, ID: tasks[0].ID}
		consoleTransition(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
		consoleTransition(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "head"})
		ids = append(ids, goal.ID)
		if i == 0 {
			firstTask = tasks[0].ID
		}
	}
	at := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC)
	mergeRun, err := s.StartRun(ctx, store.Run{GoalID: ids[0], TaskID: firstTask, Attempt: 1, Round: 1, Stage: "merge", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RequestCheck(ctx, mergeRun, ids[0], at); err != nil {
		t.Fatal(err)
	}
	return ids[0], ids[1]
}

func assertCLIExecutionEnded(t *testing.T, project string, args ...string) {
	t.Helper()
	code, out, stderr := invoke(t, project, args...)
	if code == 0 || out != "" || !strings.Contains(stderr, store.ErrExecutionTargetEnded.Error()) {
		t.Fatalf("CLI %q: exit=%d stdout=%q stderr=%q", args, code, out, stderr)
	}
}

func caseExecutionComparisonCommands(t *testing.T) {
	testHome(t)
	a, sa, _, _, _, _, _ := consoleExecutionFixture(t)
	ctx := context.Background()
	for _, action := range []string{"start", "start", "stop", "stop"} {
		code, out, stderr := invoke(t, a, "goal", action, "G-4")
		if code != 0 || stderr != "" || !strings.Contains(out, "G-4") {
			t.Fatal(code, out, stderr)
		}
		state, err := sa.TaskExecution(ctx, graph.TaskRef{GoalID: "G-4", ID: "T-7"})
		if err != nil || state.Selected != (action == "start") {
			t.Fatal(state, err)
		}
	}
	selectedConsoleExecution(t, sa)
}

func caseComparisonStartOldDatabase(t *testing.T) {
	for _, mode := range []string{"cli", "http"} {
		t.Run(mode, func(t *testing.T) {
			h, _ := newHostFixture(t)
			ctx := contractContext(t)
			entry := hostEntry(t, "comparison")
			s, err := store.Open(filepath.Join(entry.Path, ".theora", "data", "core.sqlite3"))
			designOK(t, err)
			goal := "G-1"
			ref := graph.TaskRef{GoalID: goal, ID: "T-1"}
			designOK(t, s.AddGoal(ctx, graph.Goal{ID: goal, Compare: true}, []graph.Task{{GoalID: goal, ID: "T-1", Compare: `{"pair":1}`, Status: graph.ReadyStatus}}, nil))
			designOK(t, s.Close())
			projectionSQL(t, entry.Path, `ALTER TABLE run_control ADD COLUMN mode TEXT NOT NULL DEFAULT 'running';
ALTER TABLE run_control ADD COLUMN target TEXT NOT NULL DEFAULT '';
ALTER TABLE run_control ADD COLUMN execution_contract INTEGER NOT NULL DEFAULT 0;
UPDATE goals SET stopped=0 WHERE id='G-1';
UPDATE tasks SET execution_selected=0 WHERE goal_id='G-1'`)
			designOK(t, h.loadSettings(ctx))
			key := strings.ToLower(entry.Path)
			h.order = []string{key}
			h.include(ctx, key, entry)
			p := h.projects[key]
			if p == nil {
				t.Fatal("project did not enter", h.states)
			}
			h.startProjects(ctx, false)
			awaitSignal(t, h.notice)
			select {
			case err := <-p.runDone:
				p.runDone <- err
				t.Fatal("host engine exited", err)
			default:
			}
			state, err := p.deps.Store.TaskExecution(ctx, ref)
			designOK(t, err)
			task, err := p.deps.Store.Task(ctx, ref)
			designOK(t, err)
			saved, err := p.deps.Store.Goal(ctx, goal)
			designOK(t, err)
			if saved.Stopped || state.Selected || task.Attempt != 0 {
				t.Fatal("host changed old comparison before start", saved, state, task)
			}
			if mode == "cli" {
				code, out, stderr := invoke(t, entry.Path, "goal", "start", goal)
				if code != 0 || stderr != "" || !strings.Contains(out, goal) {
					t.Fatal(code, out, stderr)
				}
			} else {
				signals := newConsoleSignals(ctx)
				c := newConsoleControl(ctx, entry.Path, "", signals)
				c.wakeEngine = func(string, string) {}
				handler := uiHandlerControl(p.deps.Store, entry.Path, "127.0.0.1:1234", "", signals, c)
				out := consolePost(handler, "/run/goal", `{"goal":"G-1","action":"start"}`)
				if out.Code != 200 {
					t.Fatal(out.Code, out.Body)
				}
			}
			state, err = p.deps.Store.TaskExecution(ctx, ref)
			if err != nil || !state.Selected {
				t.Fatal("start did not persist arm selection", state, err)
			}
		})
	}
}

func caseStatusWithoutControlRow(t *testing.T) {
	testHome(t)
	project, s := projectStore(t)
	seedTask(t, s)
	projectionSQL(t, project, "DELETE FROM run_control")
	code, out, stderr := invoke(t, project, "status")
	line := strings.SplitN(out, "\n", 2)[0]
	want := "실행 선택: generation=0 auto_start=false · running 0 · paused 0 · waiting 0 · stopping 0 · unselected "
	if code != 0 || stderr != "" || !strings.HasPrefix(line, want) {
		t.Fatal(code, out, stderr)
	}
}

func caseExecutionPriorityRequests(t *testing.T) {
	testHome(t)
	a, sa, b, sb, id, _, h := consoleExecutionFixture(t)
	beforeA := projectDBImage(t, a)
	ctx := context.Background()
	for i, goals := range [][]string{{"G-2", "G-1"}, {"G-1", "G-2"}, {}} {
		body := priorityBody(id, goals, int64(i))
		out := consoleProjectPost(h, "/execution/priority?project="+id, body)
		t.Logf("stopped parent priority %s -> HTTP %d %s", body, out.Code, out.Body.String())
		var reply struct {
			Project    string         `json:"project"`
			Accepted   bool           `json:"accepted"`
			Generation int64          `json:"generation"`
			Control    map[string]any `json:"control"`
		}
		if err := json.Unmarshal(out.Body.Bytes(), &reply); err != nil || out.Code != 200 || !reply.Accepted || reply.Project != id || reply.Generation != int64(i+1) || reply.Control["generation"] != float64(i+1) {
			t.Fatal(reply, out.Code, out.Body, err)
		}
		rows, _, _, err := consoleTasks(ctx, sb, "")
		if err != nil {
			t.Fatal(err)
		}
		checkPriorityRows(t, rows, goals)
		if projectDBImage(t, a) != beforeA {
			t.Fatal("priority changed home project")
		}
		selectedConsoleExecution(t, sa)
		selectedConsoleExecution(t, sb)
	}
	wake := readyConsoleExecution(t, b)
	out := consoleProjectPost(h, "/execution/priority", priorityBody(id, []string{"G-2"}, 3))
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	awaitSignal(t, wake)
	checkPriorityRejections(t, h, a, b, id)
	currentID := consoleProjectSources(a).Sources[0].ID
	out = consoleProjectPost(h, "/execution/priority?project="+currentID, priorityBody(currentID, []string{"G-1"}, 0))
	if out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	goal, err := sa.Goal(ctx, "G-1")
	if err != nil || goal.Priority != 1 {
		t.Fatal(goal, err)
	}
}

func checkPriorityRows(t *testing.T, rows []consoleRow, goals []string) {
	want := map[string]int{}
	for position, goal := range goals {
		want[goal] = position + 1
	}
	for _, row := range rows {
		if row["priority"] != want[row["id"].(string)] {
			t.Fatal("snapshot priority", row, want)
		}
	}
}

func priorityBody(id string, goals []string, generation int64) string {
	data, _ := json.Marshal(map[string]any{"project": id, "goals": goals, "expected_generation": generation})
	return string(data)
}

func checkPriorityRejections(t *testing.T, h http.Handler, a, b, id string) {
	valid := priorityBody(id, []string{"G-1"}, 4)
	for _, body := range []string{
		`{}`, priorityBody("unknown", []string{"G-1"}, 4), priorityBody(b, []string{"G-1"}, 4),
		priorityBody(id, []string{"G-1", "G-1"}, 4), priorityBody(id, []string{""}, 4),
		priorityBody(id, []string{"G-99"}, 4), priorityBody(id, []string{"G-4"}, 4),
		strings.Replace(valid, `"goals":["G-1"]`, `"goals":null`, 1),
		strings.Replace(valid, `"goals":["G-1"]`, `"goals":{}`, 1),
		strings.Replace(valid, `"project"`, `"Project"`, 1),
		strings.Replace(valid, `"expected_generation":4`, `"expected_generation":null`, 1),
		strings.Replace(valid, `"expected_generation":4`, `"expected_generation":-1`, 1),
		strings.Replace(valid, `"expected_generation":4`, `"expected_generation":1.5`, 1),
		strings.TrimSuffix(valid, "}") + `,"expected_generation":4}`,
		strings.TrimSuffix(valid, "}") + `,"scope":"project"}`, valid + ` {}`,
	} {
		assertExecutionRejected(t, h, a, b, "/execution/priority", body, 400, t.Logf)
	}
	assertExecutionRejected(t, h, a, b, "/execution/priority", priorityBody(id, []string{"G-3"}, 4), 409, t.Logf)
	assertExecutionRejected(t, h, a, b, "/execution/priority", priorityBody(id, []string{"G-1"}, 0), 409, t.Logf)
	for _, query := range []string{"project=", "project=unknown", "project=" + id + "&project=" + id, "bad=x", "bad=%zz", "project=" + id + ";x=1"} {
		assertExecutionRejected(t, h, a, b, "/execution/priority?"+query, valid, 400, t.Logf)
	}
	checkPriorityHTTP(t, h, a, b, valid)
}

func checkPriorityHTTP(t *testing.T, h http.Handler, a, b, body string) {
	for _, tc := range []struct {
		method, host, key, value string
		code                     int
	}{
		{"POST", "evil:1234", "", "", 403},
		{"POST", "localhost:1234", "Origin", "http://evil:1234", 403},
		{"POST", "localhost:1234", "Sec-Fetch-Site", "cross-site", 403},
		{"POST", "localhost:1234", "Content-Type", "text/plain", 400},
		{"GET", "localhost:1234", "", "", 405},
	} {
		beforeA, beforeB := projectDBImage(t, a), projectDBImage(t, b)
		r := httptest.NewRequest(tc.method, "http://"+tc.host+"/execution/priority", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if tc.key != "" {
			r.Header.Set(tc.key, tc.value)
		}
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != tc.code || projectDBImage(t, a) != beforeA || projectDBImage(t, b) != beforeB {
			t.Fatal(tc, out.Code, out.Body)
		}
	}
	assertExecutionRejected(t, h, a, b, "/execution/priority", `{"padding":"`+strings.Repeat("x", 64*1024)+`"}`, 400, t.Logf)
}
