package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type designLogFixture struct {
	home, projectA, foreignID  string
	sa                         *store.Store
	h                          http.Handler
	taskRun, taskEventSeq      int64
	designRun, reviewRun       int64
	foreignRun                 int64
	designEvents, reviewEvents []store.Event
	at                         time.Time
}

func newDesignLogFixture(t *testing.T) designLogFixture {
	t.Helper()
	home := projectHome(t)
	a, sa := projectStore(t)
	b, sb := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: a, Name: "Alpha", Prefix: "AL"}, {Path: b, Name: "Beta", Prefix: "BE"}})
	ctx := contractContext(t)
	at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)

	seedTask(t, sa)
	taskRun := seedRun(t, sa, "implement", 1)
	designOK(t, sa.AppendEvent(ctx, taskRun, "note", `{"text":"task note"}`, at))
	taskEvents, err := sa.Events(ctx, taskRun)
	designOK(t, err)

	designRun, err := sa.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	designOK(t, err)
	designOK(t, sa.AppendEvent(ctx, designRun, "note", `{"text":"design first"}`, at))
	designOK(t, sa.AppendEvent(ctx, designRun, "note", `{"text":"design second"}`, at.Add(time.Second)))
	designEvents, err := sa.Events(ctx, designRun)
	designOK(t, err)

	reviewRun, err := sa.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design_review", StartedAt: at.Add(2 * time.Second)})
	designOK(t, err)
	designOK(t, sa.AppendEvent(ctx, reviewRun, "note", `{"text":"review note"}`, at.Add(2*time.Second)))
	reviewEvents, err := sa.Events(ctx, reviewRun)
	designOK(t, err)

	foreignRun, err := sb.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	designOK(t, err)
	designOK(t, sb.AppendEvent(ctx, foreignRun, "note", `{"text":"beta design"}`, at))

	return designLogFixture{
		home: home, projectA: a, foreignID: consoleProjectSources(a).Sources[1].ID,
		sa: sa, h: uiHandler(sa, a, "127.0.0.1:1234", ""),
		taskRun: taskRun, taskEventSeq: taskEvents[0].Seq,
		designRun: designRun, reviewRun: reviewRun, foreignRun: foreignRun,
		designEvents: designEvents, reviewEvents: reviewEvents, at: at,
	}
}

func TestDesignLogAPI(t *testing.T) {
	f := newDesignLogFixture(t)
	t.Run("ReservedGoal", checkReservedGoalPredicate)
	t.Run("ValidDesignAndReview", func(t *testing.T) { checkValidDesignLogReads(t, f) })
	t.Run("NotFoundAndInvalidQueries", func(t *testing.T) { checkDesignLogErrors(t, f) })
	t.Run("TaskLogRejectsReservedGoals", func(t *testing.T) { checkTaskLogRejectsReserved(t, f) })
	t.Run("SSEDesignLog", func(t *testing.T) { checkSSEDesignLog(t, f) })
	t.Run("UsageReservedLocalized", func(t *testing.T) { checkUsageReservedLocalized(t, f.home, f.projectA, f.sa) })
}

func checkReservedGoalPredicate(t *testing.T) {
	for _, id := range []string{store.DesignGoal, store.RetroGoal, store.LanesGoal, store.CheckGoal, store.WikiGoal} {
		if !store.ReservedGoal(id) {
			t.Fatalf("ReservedGoal(%q) = false; want true", id)
		}
	}
	for _, id := range []string{"g", "G-1", "", "theora-compare-1"} {
		if store.ReservedGoal(id) {
			t.Fatalf("ReservedGoal(%q) = true; want false", id)
		}
	}
}

func checkValidDesignLogReads(t *testing.T, f designLogFixture) {
	for _, tc := range []struct {
		path    string
		wantRun int64
		count   int
	}{
		{fmt.Sprintf("/api/design/log?run=%d", f.designRun), f.designRun, 2},
		{fmt.Sprintf("/api/design/log?run=%d&after=%d", f.designRun, f.designEvents[0].Seq), f.designRun, 1},
		{fmt.Sprintf("/api/design/log?run=%d", f.reviewRun), f.reviewRun, 1},
		{fmt.Sprintf("/api/design/log?run=%d&project=%s", f.foreignRun, f.foreignID), f.foreignRun, 1},
	} {
		out := consoleGetRequest(f.h, tc.path)
		if out.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", tc.path, out.Code, out.Body)
		}
		for _, leaked := range []string{store.DesignGoal, store.DesignTask} {
			if strings.Contains(out.Body.String(), fmt.Sprintf("%q", leaked)) {
				t.Fatalf("%s leaked reserved key %q: %s", tc.path, leaked, out.Body)
			}
		}
		var runs []struct {
			Run    int64
			Events []consoleRow
		}
		designOK(t, json.Unmarshal(out.Body.Bytes(), &runs))
		if len(runs) != 1 || runs[0].Run != tc.wantRun || len(runs[0].Events) != tc.count {
			t.Fatalf("%s: got %+v", tc.path, runs)
		}
	}
	for _, seq := range []int64{f.designEvents[0].Seq, f.reviewEvents[0].Seq} {
		path := fmt.Sprintf("/api/design/log?event=%d", seq)
		out := consoleGetRequest(f.h, path)
		if out.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, out.Code, out.Body)
		}
		var row map[string]any
		designOK(t, json.Unmarshal(out.Body.Bytes(), &row))
		if row["seq"] != float64(seq) {
			t.Fatalf("%s: got %v", path, row)
		}
	}
}

func checkDesignLogErrors(t *testing.T, f designLogFixture) {
	for _, path := range []string{
		fmt.Sprintf("/api/design/log?run=%d", f.taskRun),
		"/api/design/log?run=999999",
		fmt.Sprintf("/api/design/log?event=%d", f.taskEventSeq),
		"/api/design/log?event=999999",
	} {
		if out := consoleGetRequest(f.h, path); out.Code != http.StatusNotFound {
			t.Fatalf("%s: got %d %s; want 404", path, out.Code, out.Body)
		}
	}
	for _, path := range []string{
		"/api/design/log",
		"/api/design/log?run=0",
		"/api/design/log?run=-1",
		"/api/design/log?run=abc",
		fmt.Sprintf("/api/design/log?run=%d&after=-1", f.designRun),
		fmt.Sprintf("/api/design/log?run=%d&event=%d", f.designRun, f.designEvents[0].Seq),
		"/api/design/log?event=0",
		"/api/design/log?event=abc",
		fmt.Sprintf("/api/design/log?run=%d&extra=1", f.designRun),
		"/api/design/log?after=0",
		fmt.Sprintf("/api/design/log?run=%d&run=%d", f.designRun, f.reviewRun),
		fmt.Sprintf("/api/design/log?event=%d&event=%d", f.designEvents[0].Seq, f.reviewEvents[0].Seq),
	} {
		if out := consoleGetRequest(f.h, path); out.Code != http.StatusBadRequest {
			t.Fatalf("%s: got %d %s; want 400", path, out.Code, out.Body)
		}
	}
}

func checkTaskLogRejectsReserved(t *testing.T, f designLogFixture) {
	for _, pair := range [][2]string{
		{store.DesignGoal, store.DesignTask},
		{store.RetroGoal, store.RetroTask},
		{store.LanesGoal, store.LanesTask},
		{store.CheckGoal, store.CheckTask},
		{store.WikiGoal, store.WikiTask},
	} {
		for _, path := range []string{
			fmt.Sprintf("/api/log/%s/%s", pair[0], pair[1]),
			fmt.Sprintf("/api/log/%s/%s?event=%d", pair[0], pair[1], f.designEvents[0].Seq),
			fmt.Sprintf("/log/%s/%s", pair[0], pair[1]),
		} {
			if out := consoleGetRequest(f.h, path); out.Code != http.StatusBadRequest {
				t.Fatalf("%s: got %d %s; want 400", path, out.Code, out.Body)
			}
		}
	}
}

func checkSSEDesignLog(t *testing.T, f designLogFixture) {
	ctx := contractContext(t)
	retroRun, err := f.sa.StartRun(ctx, store.Run{GoalID: store.RetroGoal, TaskID: store.RetroTask, Stage: "retro", StartedAt: f.at.Add(3 * time.Second)})
	designOK(t, err)
	designOK(t, f.sa.AppendEvent(ctx, retroRun, "note", `{"text":"retro note"}`, f.at.Add(3*time.Second)))
	runs, err := f.sa.ScreenRuns(ctx, nil, 0)
	designOK(t, err)
	events, err := f.sa.ScreenEvents(ctx, 0)
	designOK(t, err)
	messages := screenLogs("proj-a", screenView{}, screenView{runs: runs, events: events, seq: events[len(events)-1].Seq})
	var designMsg, taskMsg consoleRow
	for _, msg := range messages {
		row := msg.data.(consoleRow)
		raw, err := json.Marshal(row)
		designOK(t, err)
		assertNoReservedKeys(t, string(raw))
		if row["design"] == true {
			designMsg = row
		} else if row["goal"] == "G-1" && row["task"] == "T-1" {
			taskMsg = row
		} else {
			t.Fatalf("unexpected SSE log message: %s", raw)
		}
	}
	if designMsg == nil || taskMsg == nil {
		t.Fatalf("missing SSE log message: design=%v task=%v", designMsg, taskMsg)
	}
	if _, hasGoal := designMsg["goal"]; hasGoal {
		t.Fatalf("design SSE log must not include goal: %v", designMsg)
	}
	if _, hasTask := designMsg["task"]; hasTask {
		t.Fatalf("design SSE log must not include task: %v", designMsg)
	}
	if len(designMsg["runs"].([]consoleRow)) != 2 {
		t.Fatalf("design SSE log runs = %v; want 2", designMsg["runs"])
	}
}

func assertNoReservedKeys(t *testing.T, raw string) {
	t.Helper()
	for _, reserved := range []string{store.DesignGoal, store.RetroGoal, store.LanesGoal, store.CheckGoal, store.WikiGoal} {
		if strings.Contains(raw, fmt.Sprintf("%q", reserved)) {
			t.Fatalf("SSE log leaked reserved goal %q: %s", reserved, raw)
		}
	}
}

type reservedUsageCase struct {
	goal, task, stage, ko, en string
}

func checkUsageReservedLocalized(t *testing.T, home, project string, s *store.Store) {
	at, err := time.Parse(time.RFC3339, analysisAt)
	designOK(t, err)
	cases := []reservedUsageCase{
		{store.DesignGoal, store.DesignTask, "design", "설계 대화", "Design chat"},
		{store.RetroGoal, store.RetroTask, "retro", "회고", "Retrospective"},
		{store.LanesGoal, store.LanesTask, "implement", "보조 실행", "Helper runs"},
		{store.CheckGoal, store.CheckTask, "check", "착륙 점검", "Landing check"},
		{store.WikiGoal, store.WikiTask, "wiki", "위키", "Wiki"},
	}
	seedReservedUsageRuns(t, s, cases, at)
	sourceID := consoleProjectSources(project).Sources[0].ID
	for _, locale := range []string{"ko", "en"} {
		checkReservedUsageLocale(t, home, project, sourceID, s, cases, locale)
	}
	designOK(t, lang.Save(home, "ko"))
}

func seedReservedUsageRuns(t *testing.T, s *store.Store, cases []reservedUsageCase, at time.Time) {
	t.Helper()
	ctx := contractContext(t)
	const payload = `{"Provider":"codex","Model":"m","Usage":{"Input":10,"Output":5,"Known":{"Input":true,"Output":true}}}`
	for _, tc := range cases {
		var runID int64
		var err error
		switch tc.goal {
		case store.CheckGoal:
			runID, err = s.StartCheckRun(ctx, store.Run{StartedAt: at})
		case store.WikiGoal:
			runID, err = s.StartWikiRun(ctx, store.Run{StartedAt: at})
		default:
			attempt := 0
			if tc.stage == "implement" {
				attempt = 1
			}
			runID, err = s.StartRun(ctx, store.Run{GoalID: tc.goal, TaskID: tc.task, Attempt: attempt, Stage: tc.stage, StartedAt: at})
		}
		designOK(t, err)
		designOK(t, s.AppendEvent(ctx, runID, "model_response", payload, at))
	}
}

func checkReservedUsageLocale(t *testing.T, home, project, sourceID string, s *store.Store, cases []reservedUsageCase, locale string) {
	t.Helper()
	ctx := contractContext(t)
	designOK(t, lang.Save(home, locale))
	page := analysisRead(t, s, project, analysisPath+"&by=goal")
	var cli bytes.Buffer
	designOK(t, usageOutput(ctx, s, nil, &cli, project))
	for _, tc := range cases {
		want := tc.ko
		if locale == "en" {
			want = tc.en
		}
		gotGoal := page.Goals[sourceID+"/"+tc.goal]
		if !gotGoal.Reserved || gotGoal.Seq != 0 || gotGoal.Title != want {
			t.Fatalf("%s goal %s = %+v; want reserved %q", locale, tc.goal, gotGoal, want)
		}
		gotTask := page.Tasks[sourceID+"/"+tc.goal+"/"+tc.task]
		if !gotTask.Reserved || gotTask.Seq != 0 || gotTask.Title != want {
			t.Fatalf("%s task %s = %+v; want reserved %q", locale, tc.goal, gotTask, want)
		}
		if !strings.Contains(cli.String(), want) || slices.Contains(strings.Fields(cli.String()), tc.goal) {
			t.Fatalf("%s CLI usage output = %q; want %q without %q", locale, cli.String(), want, tc.goal)
		}
	}
	var taskDetail bytes.Buffer
	designOK(t, usageOutput(ctx, s, []string{store.DesignGoal}, &taskDetail, project))
	want := map[string]string{"ko": "설계 대화", "en": "Design chat"}[locale]
	if !strings.Contains(taskDetail.String(), want) || slices.Contains(strings.Fields(taskDetail.String()), store.DesignTask) {
		t.Fatalf("%s CLI reserved goal usage = %q; want %q without %q", locale, taskDetail.String(), want, store.DesignTask)
	}
}
