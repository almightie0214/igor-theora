package main

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"modernc.org/sqlite"
)

func TestLogAttemptEnd(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	results := []string{
		`{"attempt_end":{"loop":"review","evidence":[{"finding":3,"previous_finding":2,"original_finding":1,"summary":"missing validation"}]}}`,
		`{"attempt_end":{"loop":"gate","evidence":[{"kind":"go_test","key":"hash","package":"m/pkg","test":"TestA/sub"}]}}`,
		`{"attempt_end":{"loop":"conflict","evidence":["a.go"]}}`,
		`{"output":"--- FAIL: TestNotEvidence (0.1s)"}`,
	}
	for i, result := range results {
		id := seedRun(t, s, "review", i+1)
		if i < 2 {
			for _, delta := range []time.Duration{time.Duration(i) * time.Second, time.Duration(i+2) * time.Second} {
				designOK(t, s.AppendEvent(t.Context(), id, "note", `{"phase":"recorded"}`, at.Add(delta)))
			}
		}
		designOK(t, s.FinishRun(t.Context(), id, "failed", graph.ReviewRejected, result, at.Add(5*time.Second)))
	}
	for _, tc := range []struct {
		args []string
		ends int
	}{{nil, 3}, {[]string{"--run", "2", "--attempt", "1"}, 1}, {[]string{"--raw"}, 0}, {[]string{"--run", "4"}, 0}} {
		code, text, stderr := invoke(t, dir, append([]string{"log", "G-1/T-1"}, tc.args...)...)
		if code != 0 || stderr != "" || strings.Count(text, "attempt_end loop=") != tc.ends {
			t.Fatalf("log %v: %d %q %s", tc.args, code, text, stderr)
		}
		if tc.ends == 3 {
			for _, want := range []string{"loop=review", `"finding":3`, "missing validation", "loop=gate", "m/pkg", "TestA/sub", "loop=conflict", "a.go"} {
				if !strings.Contains(text, want) {
					t.Fatalf("missing %q: %s", want, text)
				}
			}
		}
	}
}

func caseLogAssemblesRequestRefs(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	ctx := context.Background()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	payloads := []string{
		`{"Model":"model","Effort":"high","Instructions":"contract","Tools":[],"Keep":0,"Append":[{"item":{"type":"message","role":"user","content":[{"type":"input_text","text":"packet"}]}}]}`,
		`{"Items":[{"type":"function_call","call_id":"a","name":"read_file","arguments":"{}"}]}`,
		`{"type":"function_call_output","call_id":"a","output":"full output"}`,
		`{"Model":"model","Effort":"high","Keep":1,"Append":[{"response":0,"index":0},{"tool_result":"a"}]}`,
	}
	kinds := []string{"model_request", "model_response", "tool_result", "model_request"}
	for i, payload := range payloads {
		if err := s.AppendEvent(ctx, id, kinds[i], payload, at); err != nil {
			t.Fatal(err)
		}
	}
	code, text, stderr := invoke(t, dir, "log", "G-1/T-1")
	if code != 0 || stderr != "" || strings.Contains(text, `"Append"`) || strings.Contains(text, `"Keep"`) {
		t.Fatalf("assembled log: %d %q %s", code, text, stderr)
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	marker := "2026-01-02T03:04:05Z model_request instructions: same as first request (8 chars) "
	want := []codex.Item{
		{Kind: "function_call", CallID: "a", Name: "read_file", Arguments: `{}`},
		{Kind: "function_call_output", CallID: "a", Output: "full output"},
	}
	if len(lines) != 5 || !strings.Contains(lines[1], `"Instructions":"contract"`) || !strings.Contains(lines[1], `"text":"packet"`) {
		t.Fatalf("first request: %q", text)
	}
	assertRequestDeltas(t, lines[4:], marker, [][]codex.Item{want})
	assertRawRequests(t, dir, s, id, payloads)
}

func caseLogInterleavesMergeAndGateEvents(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	mergeID := seedRun(t, s, "merge", 0)
	gateID := seedRun(t, s, "gate", 1)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, event := range []store.Event{
		{RunID: gateID, At: at.Add(time.Second), Kind: "tool_result", Payload: `{"gate":"passed"}`},
		{RunID: mergeID, At: at, Kind: "note", Payload: `{ "phase": "start" }`},
		{RunID: mergeID, At: at.Add(time.Second), Kind: "note", Payload: `{"phase":"complete"}`},
	} {
		if err := s.AppendEvent(context.Background(), event.RunID, event.Kind, event.Payload, event.At); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"chronological", nil, "run 1 G-1/T-1/a1/merge [running]\n2026-01-02T03:04:05Z note { \"phase\": \"start\" }\nrun 2 G-1/T-1/a1/gate-r1 [running]\n2026-01-02T03:04:06Z tool_result {\"gate\":\"passed\"}\nrun 1 G-1/T-1/a1/merge [running]\n2026-01-02T03:04:06Z note {\"phase\":\"complete\"}\n"},
		{"raw", []string{"--raw"}, "run 1 G-1/T-1/a1/merge [running]\n{ \"phase\": \"start\" }\nrun 2 G-1/T-1/a1/gate-r1 [running]\n{\"gate\":\"passed\"}\nrun 1 G-1/T-1/a1/merge [running]\n{\"phase\":\"complete\"}\n"},
		{"selected", []string{"--run", "1", "--attempt", "1"}, "run 1 G-1/T-1/a1/merge [running]\n2026-01-02T03:04:05Z note { \"phase\": \"start\" }\n2026-01-02T03:04:06Z note {\"phase\":\"complete\"}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, stderr := invoke(t, dir, append([]string{"log", "G-1/T-1"}, tc.args...)...)
			if code != 0 || out != tc.want || stderr != "" {
				t.Fatalf("log: %d %q %s; want %q", code, out, stderr, tc.want)
			}
		})
	}
}

func caseLogRejectsInvalidRequestRefs(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	id := seedRun(t, s, "implement", 1)
	if err := s.AppendEvent(context.Background(), id, "model_request", `{"Keep":20,"Append":[]}`, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := invoke(t, dir, "log", "G-1/T-1")
	if code == 0 || !strings.Contains(stderr, "Keep 20") {
		t.Fatalf("invalid references accepted: %d %s", code, stderr)
	}
	code, text, stderr := invoke(t, dir, "log", "G-1/T-1", "--raw")
	if code != 0 || stderr != "" || !strings.Contains(text, `{"Keep":20,"Append":[]}`) {
		t.Fatalf("raw should not assemble: %d %q %s", code, text, stderr)
	}
}

func caseStatusHidesFinishedGoals(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ctx := context.Background()
	for _, title := range []string{"finished", "closed", "active"} {
		addSeqGoal(t, s, `{"title":"`+title+`","spec":"spec","tasks":[{"title":"Task","spec":"spec","touches":["t.txt"]}]}`)
	}
	finishWaitsTask(t, s, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
	if _, err := s.CloseGoal(ctx, "G-2", "stop", "human"); err != nil {
		t.Fatal(err)
	}
	for _, all := range []bool{false, true} {
		checkStatusGoalView(t, dir, all)
	}
	checkStatusFinishedSelection(t, dir)
	checkStatusAllDone(t, s)
}

func caseUsageOutput(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	ctx := context.Background()
	for _, spec := range []string{
		`{"title":"goal","spec":"spec","tasks":[{"title":"task","spec":"spec","touches":["t.txt"]},{"title":"task","spec":"spec","touches":["z.txt"]}]}`,
		`{"title":"goal","spec":"spec","tasks":[{"title":"task","spec":"spec","touches":["u.txt"]}]}`,
	} {
		goal, tasks, edges, err := graph.ParseNewGoalSpec([]byte(spec))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.RegisterGoal(ctx, goal, tasks, edges); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, run := range []struct {
		goal, task, status string
		usage              store.Usage
	}{
		{"G-1", "T-1", "succeeded", store.Usage{Input: 10, CachedInput: 6, Output: 3}},
		{"G-1", "T-2", "failed", store.Usage{Input: 20, CachedInput: 8, Output: 4}},
		{"G-1", "T-2", "running", store.Usage{}},
		{"G-2", "T-4", "succeeded", store.Usage{Input: 5, CachedInput: 2, Output: 1}},
	} {
		id, err := s.StartRun(ctx, store.Run{GoalID: run.goal, TaskID: run.task, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if run.status != "running" {
			var failure graph.Failure
			if run.status == "failed" {
				failure = graph.GateFailed
			}
			if err := s.FinishRun(ctx, id, run.status, failure, `{}`, at); err != nil {
				t.Fatal(err)
			}
			appendUsageRow(t, s, id, at, run.usage)
		}
	}
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"goals", nil, []string{"ID RUNS FAILED INPUT CACHED OUTPUT", "G-1 3 1 30 14 7", "G-2 1 0 5 2 1", "TOTAL 4 1 35 16 8"}},
		{"tasks", []string{"G-1"}, []string{"ID RUNS FAILED INPUT CACHED OUTPUT", "T-1 1 0 10 6 3", "T-2 2 1 20 8 4", "T-3 0 0 0 0 0", "TOTAL 3 1 30 14 7"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, text, stderr := invoke(t, t.TempDir(), append([]string{"usage", "--project", dir}, tc.args...)...)
			if code != 0 || stderr != "" {
				t.Fatalf("usage command: %d %q %s", code, text, stderr)
			}
			lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
			if len(lines) != len(tc.want) || strings.Contains(text, "\t") {
				t.Fatalf("invalid table: %q", text)
			}
			for i, want := range tc.want {
				if got := strings.Join(strings.Fields(lines[i]), " "); got != want {
					t.Errorf("row %d: %q; want %q", i, got, want)
				}
			}
		})
	}
}

// A model call is one usage row, so a fixture that reports tokens records them there.
func appendUsageRow(t *testing.T, s *store.Store, runID int64, at time.Time, usage store.Usage) {
	t.Helper()
	payload := fmt.Sprintf(`{"Provider":"codex","Model":"m","Usage":{"Input":%d,"CachedInput":%d,"Output":%d,"Known":{"Input":true,"CachedInput":true,"Output":true}}}`,
		usage.Input, usage.CachedInput, usage.Output)
	if err := s.AppendEvent(context.Background(), runID, "model_response", payload, at); err != nil {
		t.Fatal(err)
	}
}

func assertRawRequests(t *testing.T, dir string, s *store.Store, id int64, payloads []string) {
	code, out, stderr := invoke(t, dir, "log", "G-1/T-1", "--raw")
	wantRaw := "run 1 G-1/T-1/a1/implement-r1 [running]\n" + strings.Join(payloads, "\n") + "\n"
	if code != 0 || out != wantRaw || stderr != "" {
		t.Fatalf("raw requests changed: %d %q %s", code, out, stderr)
	}
	events, err := s.Events(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	for i, event := range events {
		if event.Payload != payloads[i] {
			t.Fatalf("stored request changed: %q", event.Payload)
		}
	}
}

func assertRequestDeltas(t *testing.T, lines []string, prefix string, deltas [][]codex.Item) {
	for i, wantItems := range deltas {
		if !strings.HasPrefix(lines[i], prefix) {
			t.Fatalf("missing marker: %q", lines[i])
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(strings.TrimPrefix(lines[i], prefix)), &fields); err != nil {
			t.Fatal(err)
		}
		want, err := json.Marshal(wantItems)
		if err != nil {
			t.Fatal(err)
		}
		if string(fields["Items"]) != string(want) || fields["Instructions"] != nil || string(fields["Model"]) != `"model"` || string(fields["Effort"]) != `"high"` || fields["Tools"] == nil {
			t.Fatalf("incorrect request delta: %s", lines[i])
		}
	}
}

func checkStatusAllDone(t *testing.T, s *store.Store) {
	ctx := context.Background()
	if err := s.Reopen(ctx, graph.TaskRef{GoalID: "G-2", ID: "T-2"}, "human"); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []graph.TaskRef{{GoalID: "G-2", ID: "T-2"}, {GoalID: "G-3", ID: "T-3"}} {
		finishWaitsTask(t, s, ref)
	}
	var out bytes.Buffer
	if err := statusOutput(ctx, s, nil, &out); err != nil || !strings.Contains(out.String(), "진행 중인 Goal 없음\n숨긴 Goal: done 3 (--all)") || strings.Contains(out.String(), "MERGED_COMMIT") {
		t.Fatalf("all done: %s %v", &out, err)
	}
}

func checkStatusFinishedSelection(t *testing.T, dir string) {
	code, text, stderr := invoke(t, dir, "status", "G-1")
	if code != 0 || stderr != "" || !strings.Contains(text, "T-1") || !strings.Contains(text, "finished") || strings.Contains(text, "숨긴 Goal:") {
		t.Fatal(code, text, stderr)
	}
}

func checkStatusGoalRows(t *testing.T, text, goalID, title, taskID string, visible bool) {
	if strings.Contains(text, taskID) != visible {
		t.Fatalf("visible=%v task=%s: %s", visible, taskID, text)
	}
	found := false
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && fields[0] == goalID && fields[1] == title {
			found = true
		}
	}
	if found != visible {
		t.Fatalf("Goal visible=%v id=%s: %s", visible, goalID, text)
	}
}

func checkStatusGoalView(t *testing.T, dir string, all bool) {
	args := []string{"status"}
	if all {
		args = append(args, "--all")
	}
	code, text, stderr := invoke(t, dir, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("CLI all=%v: %d %q %s", all, code, text, stderr)
	}
	for _, row := range []struct{ goalID, title, taskID string }{
		{"G-1", "finished", "T-1"},
		{"G-2", "closed", "T-2"},
		{"G-3", "active", "T-3"},
	} {
		checkStatusGoalRows(t, text, row.goalID, row.title, row.taskID, all || row.title == "active")
	}
	if all && strings.Contains(text, "숨긴 Goal:") || !all && !strings.Contains(text, "숨긴 Goal: done 1 · closed 1 (--all)") {
		t.Fatal(text)
	}
}

type listReadFixture struct {
	project  string
	s        *store.Store
	counters map[string]*atomic.Int64
}

func newListReadFixture(t *testing.T) listReadFixture {
	t.Helper()
	f := listReadFixture{project: t.TempDir(), counters: map[string]*atomic.Int64{}}
	// Functions must be registered before Store opens its SQLite connection.
	for _, table := range []string{"goals", "tasks", "task_edges", "runs"} {
		count := &atomic.Int64{}
		f.counters[table] = count
		name := "list_count_" + historyBarrierName(f.project+"/"+table)
		designOK(t, sqlite.RegisterScalarFunction(name, 0, func(_ *sqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
			count.Add(1)
			return int64(1), nil
		}))
	}
	configProject(t, f.project)
	var err error
	f.s, err = store.Open(filepath.Join(f.project, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	t.Cleanup(func() { designOK(t, f.s.Close()) })
	return f
}

// Uncorrelated scalar subqueries run once per statement, not once per row.
// These views keep the production Store connection and SQL path intact.
func (f listReadFixture) install(t *testing.T) {
	t.Helper()
	db, err := openProjectionSQL(f.project)
	designOK(t, err)
	defer db.Close()
	for _, table := range []string{"goals", "tasks", "task_edges", "runs"} {
		name := "list_count_" + historyBarrierName(f.project+"/"+table)
		_, err := db.Exec("ALTER TABLE " + table + " RENAME TO x_" + table)
		designOK(t, err)
		_, err = db.Exec("CREATE VIEW " + table + " AS SELECT * FROM x_" + table + " WHERE (SELECT " + name + "())=1")
		designOK(t, err)
	}
}

func (f listReadFixture) counts() map[string]int64 {
	result := map[string]int64{}
	for table, count := range f.counters {
		result[table] = count.Swap(0)
	}
	return result
}

func caseConsoleSearchDefinitions(t *testing.T) {
	testHome(t)
	f := newListReadFixture(t)
	_, _, err := f.s.RegisterGoal(t.Context(), graph.Goal{Title: "source", Spec: "s"}, []graph.Task{
		{Title: "First", Spec: "body-only-needle", Touches: []string{"a.txt"}, Status: graph.ReadyStatus},
	}, nil)
	designOK(t, err)
	compareRun(t, f.s, "T-1", "implement", 1, 1, strings.Repeat("a", 40), "succeeded")
	compareRun(t, f.s, "T-1", "merge", 1, 1, strings.Repeat("b", 40), "succeeded")
	finishWaitsTask(t, f.s, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
	f.install(t)
	for _, path := range []string{"/api/project-done", "/api/project-done?view=tasks", "/api/done", "/api/compare/candidates"} {
		t.Run(path, func(t *testing.T) {
			consoleGet(t, f.s, f.project, path)
			plain := f.counts()
			separator := "?"
			if strings.Contains(path, "?") {
				separator = "&"
			}
			var found map[string]any
			decodeProjectJSON(t, consoleGet(t, f.s, f.project, path+separator+"q=body-only-needle"), &found)
			searched := f.counts()
			compareEqual(t, found["total"], float64(1))
			compareEqual(t, searched["tasks"], plain["tasks"]+1)
		})
	}
	consoleGet(t, f.s, f.project, "/api/project-done")
	plain := f.counts()
	var found map[string]any
	decodeProjectJSON(t, consoleGet(t, f.s, f.project, "/api/project-search?q=body-only-needle"), &found)
	searched := f.counts()
	compareEqual(t, len(found["matches"].([]any)), 1)
	compareEqual(t, searched["tasks"], plain["tasks"]+1)
}

func caseStatusReads(t *testing.T) {
	testHome(t)
	var want map[bool]map[string]int64
	for _, n := range []int{1, 10} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			f := newListReadFixture(t)
			seedStatusReadGoals(t, f.s, n)
			f.install(t)
			got := map[bool]map[string]int64{}
			for _, all := range []bool{false, true} {
				var out bytes.Buffer
				designOK(t, statusTable(t.Context(), f.s, goalNumbers(f.project), nil, all, &out))
				got[all] = f.counts()
				t.Logf("goals=%d all=%t reads=%v", n, all, got[all])
				checkStatusRunningStage(t, out.String())
				if !strings.Contains(out.String(), "waits T-1") || strings.Contains(out.String(), "finished") != all {
					t.Fatal("fixture did not exercise waiting, stage, and hidden Goal", out.String())
				}
				for table, count := range got[all] {
					if count == 0 {
						t.Fatalf("%s was not observed", table)
					}
				}
			}
			if want == nil {
				want = got
			} else {
				compareEqual(t, got, want)
			}
		})
	}
}

func checkStatusRunningStage(t *testing.T, text string) {
	t.Helper()
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 3 && fields[0] == "T-1" && fields[1] == "Running" {
			compareEqual(t, fields[len(fields)-3:], []string{"review", "-", "-"})
			return
		}
	}
	t.Fatal("running Task is missing", text)
}

func seedStatusReadGoals(t *testing.T, s *store.Store, n int) {
	t.Helper()
	ctx := t.Context()
	for i := range n {
		tasks := []graph.Task{
			{ID: "1", Title: "Running", Spec: "s", Touches: []string{"a.txt"}, Status: graph.ReadyStatus},
			{ID: "2", Title: "Waiting", Spec: "s", Touches: []string{"b.txt"}, Status: graph.Pending},
			{ID: "3", Title: "Done", Spec: "s", Touches: []string{"z.txt"}, Status: graph.ReadyStatus},
		}
		goal, created, err := s.RegisterGoal(ctx, graph.Goal{Title: fmt.Sprintf("g%d", i), Spec: "s"}, tasks, []graph.Edge{{From: "1", To: "2"}})
		designOK(t, err)
		consoleTransition(t, s, graph.TaskRef{GoalID: goal.ID, ID: created[0].ID}, graph.Event{Kind: graph.AttemptStarted})
		finishWaitsTask(t, s, graph.TaskRef{GoalID: goal.ID, ID: created[2].ID})
		for _, stage := range []string{"implement", "review", "capture"} {
			run, err := s.StartRun(ctx, store.Run{GoalID: goal.ID, TaskID: created[0].ID, Attempt: 1, Stage: stage, StartedAt: compareAt(1)})
			designOK(t, err)
			if stage == "capture" {
				designOK(t, s.FinishRun(ctx, run, "succeeded", "", "finished", compareAt(2)))
			}
		}
	}
	fin, created, err := s.RegisterGoal(ctx, graph.Goal{Title: "finished", Spec: "s"}, []graph.Task{{Title: "DoneTask", Spec: "s", Touches: []string{"t.txt"}, Status: graph.ReadyStatus}}, nil)
	designOK(t, err)
	finishWaitsTask(t, s, graph.TaskRef{GoalID: fin.ID, ID: created[0].ID})
}

func caseStatusObservations(t *testing.T) {
	testHome(t)
	dir, s := projectStore(t)
	seedTask(t, s)
	root, err := engineRoot()
	designOK(t, err)
	homeState := filepath.Join(root, ".theora", "data", "run.state")
	localState := filepath.Join(dir, ".theora", "data", "run.state")
	writeTestFile(t, homeState, `{"auth_paused":{"provider":"codex"},"setup_needed":["reviewer"],"judge_unauthorized":true,"binary_revision":"","parent":{},"rebuild":{},"writer_pid":0,"empty":[],"absent":null}`)
	writeTestFile(t, localState, `{"push_failed":{"error":"publish failed"},"switch_held":["G-1/T-1"]}`)
	for _, args := range [][]string{nil, {"--all"}, {"G-1"}} {
		code, text, stderr := invoke(t, dir, append([]string{"status"}, args...)...)
		want := "auth_paused: {\"provider\":\"codex\"}\njudge_unauthorized: true\npush_failed: {\"error\":\"publish failed\"}\nsetup_needed: [\"reviewer\"]\nswitch_held: [\"G-1/T-1\"]\nNO"
		if code != 0 || stderr != "" || !strings.Contains(text, want) || !strings.Contains(text, "T-1") {
			t.Fatal(code, text, stderr)
		}
		lines := strings.Split(text, "\n")
		if len(lines) < 3 || !strings.HasPrefix(lines[1], "엔진:") || !strings.HasPrefix(lines[2], "auth_paused:") {
			t.Fatal("observations must directly follow engine state", text)
		}
	}
	for _, path := range []string{homeState, localState} {
		original := readFileString(t, path)
		writeTestFile(t, path, "{")
		code, _, stderr := invoke(t, dir, "status")
		if code != 1 || !strings.Contains(stderr, "unexpected end of JSON input") {
			t.Fatal(code, stderr)
		}
		writeTestFile(t, path, original)
	}
}

func TestStatusGoalReviewStopped(t *testing.T) {
	testHome(t)
	ctx := t.Context()
	dir, s := projectStore(t)
	designOK(t, s.AddGoal(ctx, graph.Goal{ID: "G-1", Title: "Goal", Spec: "s"}, []graph.Task{
		{GoalID: "G-1", ID: "T-1", Title: "T1", Spec: "s", Status: graph.ReadyStatus},
		{GoalID: "G-1", ID: "T-2", Title: "Goal 최종 검토", Spec: "s", Status: graph.Pending, GoalReview: true},
	}, []graph.Edge{{GoalID: "G-1", From: "T-1", To: "T-2"}}))
	finishWaitsTask(t, s, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
	consoleTransition(t, s, graph.TaskRef{GoalID: "G-1", ID: "T-2"}, graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	ctrl, err := s.ExecutionControl(ctx)
	designOK(t, err)
	_, err = s.SelectExecution(ctx, store.ExecutionRequest{Scope: "task", Action: "start", Target: "G-1/T-2", ExpectedGeneration: ctrl.Generation})
	designOK(t, err)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	run1, _, err := s.StartGoalReviewRun(ctx, "G-1", "T-2", store.DesignHash(""), at)
	designOK(t, err)
	designOK(t, s.FinishRun(ctx, run1, "failed", graph.CompactionFailed, `{}`, at.Add(time.Second)))
	designOK(t, s.RecordGoalReviewStopNotice(ctx, run1, at.Add(2*time.Second)))

	var out bytes.Buffer
	designOK(t, statusOutput(ctx, s, nil, &out, dir))
	want1 := fmt.Sprintf("goal_review stopped: compaction_failed run %d", run1)
	if !strings.Contains(out.String(), want1) {
		t.Fatalf("status missing stopped reason %q:\n%s", want1, out.String())
	}

	// Starting a new goal_review run clears the stale stopped reason while running and after completion without a new notice.
	run2, _, err := s.StartGoalReviewRun(ctx, "G-1", "T-2", store.DesignHash(""), at.Add(3*time.Second))
	designOK(t, err)
	out.Reset()
	designOK(t, statusOutput(ctx, s, nil, &out, dir))
	if strings.Contains(out.String(), "goal_review stopped:") {
		t.Fatalf("running goal_review still shows stale stopped reason:\n%s", out.String())
	}
	designOK(t, s.FinishRun(ctx, run2, "failed", graph.NoSubmit, `{}`, at.Add(4*time.Second)))
	out.Reset()
	designOK(t, statusOutput(ctx, s, nil, &out, dir))
	if strings.Contains(out.String(), "goal_review stopped:") {
		t.Fatalf("unnoticed newer run still shows stale stopped reason:\n%s", out.String())
	}

	// Recording a stop notice on the latest run surfaces it, and completing the Task hides it.
	designOK(t, s.RecordGoalReviewStopNotice(ctx, run2, at.Add(5*time.Second)))
	out.Reset()
	designOK(t, statusOutput(ctx, s, nil, &out, dir))
	want2 := fmt.Sprintf("goal_review stopped: no_submit run %d", run2)
	if !strings.Contains(out.String(), want2) {
		t.Fatalf("status missing latest stopped reason %q:\n%s", want2, out.String())
	}
	designOK(t, s.CompleteReviewedTask(ctx, "G-1", "T-2", "abc123456789", at.Add(6*time.Second)))
	out.Reset()
	designOK(t, statusOutputAll(ctx, s, nil, true, &out, dir))
	if strings.Contains(out.String(), "goal_review stopped:") {
		t.Fatalf("done goal_review still shows stopped reason:\n%s", out.String())
	}
	t.Run("MergeLock", func(t *testing.T) { checkStatusMergeLock(t, s, dir) })
}

func checkStatusMergeLock(t *testing.T, s *store.Store, dir string) {
	ctx := t.Context()
	since := time.Now().Add(-75 * time.Second).UTC().Format(time.RFC3339)
	for _, tc := range []struct {
		name, state, want string
	}{
		{"task holder", fmt.Sprintf(`{"merge_lock":{"holder":"G-1/T-1","run":42,"since":%q}}`, since), "병합 잠금: G-1/T-1 run 42 1분"},
		{"wiki holder", fmt.Sprintf(`{"merge_lock":{"holder":"wiki","run":7,"since":%q}}`, since), "병합 잠금: wiki run 7 1분"},
		{"lessons holder", fmt.Sprintf(`{"merge_lock":{"holder":"lessons","since":%q}}`, since), "병합 잠금: lessons 1분"},
	} {
		writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.state"), tc.state)
		var out bytes.Buffer
		designOK(t, statusOutput(ctx, s, nil, &out, dir))
		if !strings.Contains(out.String(), tc.want) {
			t.Fatalf("%s: status missing %q:\n%s", tc.name, tc.want, out.String())
		}
	}
	writeTestFile(t, filepath.Join(dir, ".theora", "data", "run.state"), `{"merge_lock":null}`)
	var cleared bytes.Buffer
	designOK(t, statusOutput(ctx, s, nil, &cleared, dir))
	if strings.Contains(cleared.String(), "병합 잠금:") {
		t.Fatalf("cleared merge lock still shown:\n%s", cleared.String())
	}
}
