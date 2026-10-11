package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleGoalOrder(t *testing.T) {
	t.Parallel()
	_, s, _, h := writeConsole(t)
	ctx := context.Background()
	seedConsoleOrder(t, s)
	before, err := s.Goals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, tasks, err := consoleTasks(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot consoleData
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/snapshot")), &snapshot); err != nil {
		t.Fatal(err)
	}
	want := []string{"b-open", "a-open", "c-closed", "z-done"}
	if ids := consoleRowIDs(snapshot.Goals); !reflect.DeepEqual(ids, want) {
		t.Fatal(ids, want)
	}
	if len(snapshot.Tasks) != 2 || snapshot.Tasks[0]["goal"] != "a-open" || snapshot.Tasks[1]["goal"] != "b-open" || len(tasks) != 4 || tasks[2]["goal"] != "c-closed" {
		t.Fatal("task order changed", snapshot.Tasks, tasks)
	}
	id, err := s.StartRun(ctx, store.Run{GoalID: store.BriefGoal, TaskID: store.BriefTask, Stage: "brief", StartedAt: time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(ctx, id, "succeeded", "", `{}`, store.Usage{Input: 100, CachedInput: 80, Output: 7}, time.Date(2026, 10, 9, 0, 1, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	checkGoalUsageOrder(t, h, append(want, store.BriefGoal))
	after, err := s.Goals(ctx)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("store goals changed", after, err)
	}
	checkZeroGoalOrder(t)
}

func seedConsoleOrder(t *testing.T, s *store.Store) {
	ctx := context.Background()
	for _, id := range []string{"z-done", "a-open", "c-closed", "b-open"} {
		goal, tasks, edges, err := graph.ParseGoalSpec([]byte(fmt.Sprintf(`{"id":%q,"title":"goal","spec":"spec","tasks":[{"id":"t","title":"task","spec":"spec","touches":["t.txt"]}]}`, id)))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
			t.Fatal(err)
		}
		ref := graph.TaskRef{GoalID: id, ID: "t"}
		if id == "c-closed" {
			transitionTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "operator"})
		}
		if id == "z-done" {
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "done"})
			if err := s.MarkGoalLanded(ctx, id, "done", goal.Design); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func checkGoalUsageOrder(t *testing.T, h http.Handler, want []string) {
	for _, path := range []string{"/api/usage?by=goal", "/api/usage"} {
		var usage struct {
			Rows  []consoleRow
			Total consoleRow
		}
		if err := json.Unmarshal([]byte(servedConsoleText(t, h, path)), &usage); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(consoleRowIDs(usage.Rows), want) || usage.Total["runs"] != float64(1) || usage.Total["input"] != float64(100) || usage.Total["uncached"] != float64(20) || usage.Total["output"] != float64(7) {
			t.Fatal(usage)
		}
	}
}

func consoleRowIDs(rows []consoleRow) []string {
	ids := []string{}
	for _, row := range rows {
		ids = append(ids, row["id"].(string))
	}
	return ids
}

func checkZeroGoalOrder(t *testing.T) {
	rows := []consoleRow{
		{"id": "z-zero", "seq": 0, "status": "open"},
		{"id": "c-terminal", "seq": 12, "status": "closed"},
		{"id": "a-zero", "seq": 0, "status": "ready"},
		{"id": "d-terminal", "seq": 0, "status": "done"},
		{"id": "b-new", "seq": 8, "status": "open"},
		{"id": "a-terminal", "seq": 0, "status": "closed"},
		{"id": "z-terminal", "seq": 15, "status": "done"},
	}
	sort.Slice(rows, func(i, j int) bool { return consoleGoalLess(rows[i], rows[j]) })
	want := []string{"b-new", "a-zero", "z-zero", "z-terminal", "c-terminal", "a-terminal", "d-terminal"}
	if !reflect.DeepEqual(consoleRowIDs(rows), want) {
		t.Fatal(rows)
	}
}

func TestConsoleSettingsSkipsModels(t *testing.T) {
	t.Parallel()
	dir, _, c, h := writeConsole(t)
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	writeTestFile(t, path, `{"roles":{"implementer":[{"provider":"codex","model":"z-config","effort":"high"},{"provider":"codex","model":"a-config","effort":"high"}],"reviewer":{"provider":"claude","model":"claude-config","effort":"high"},"briefer":{"provider":"xai","model":"xai-config","effort":"high"}}}`)
	c.models = func(context.Context, string, string) (consoleModelList, error) {
		t.Fatal("settings must not query models")
		return consoleModelList{}, nil
	}
	var settings struct{ Models map[string][]consoleModelItem }
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	want := map[string][]consoleModelItem{"codex": {{ID: "a-config"}, {ID: "z-config"}}, "claude": {{ID: "claude-config"}}, "xai": {{ID: "xai-config"}}}
	if !reflect.DeepEqual(settings.Models, want) {
		t.Fatal(settings.Models)
	}
	calls := []string{}
	c.models = func(_ context.Context, project, provider string) (consoleModelList, error) {
		if project != dir {
			t.Fatal(project)
		}
		calls = append(calls, provider)
		return consoleModelList{IDs: []string{"z-candidate", "a-config", "z-candidate"}}, nil
	}
	choices := readModelResponse(t, h)
	want["codex"] = []consoleModelItem{{ID: "a-config", Listed: true}, {ID: "z-candidate", Listed: true}, {ID: "z-config"}}
	want["xai"] = []consoleModelItem{{ID: "a-config", Listed: true}, {ID: "xai-config"}, {ID: "z-candidate", Listed: true}}
	want["claude"] = []consoleModelItem{{ID: "a-config", Listed: true}, {ID: "claude-config"}, {ID: "z-candidate", Listed: true}}
	if !reflect.DeepEqual(choices.lists(), want) || strings.Join(calls, ",") != "codex,claude,xai" {
		t.Fatal(choices, calls)
	}
	checkSettingsModelsAccess(t, h)
	if len(calls) != 9 {
		t.Fatal("rejected requests queried models", calls)
	}
	writeTestFile(t, path, `{`)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", "http://localhost:1234/api/settings/models", nil))
	if out.Code != 500 || len(calls) != 9 {
		t.Fatal(out.Code, out.Body, calls)
	}
	checkSettingsModelsAssets(t, h)
}

func TestConsoleSettingsModelsNoCandidates(t *testing.T) {
	t.Parallel()
	_, _, c, h := writeConsole(t)
	c.models = emptyConsoleModels
	var settings struct{ Models map[string][]consoleModelItem }
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &settings); err != nil {
		t.Fatal(err)
	}
	choices := readModelResponse(t, h).lists()
	if !reflect.DeepEqual(choices, settings.Models) || len(choices) != 3 {
		t.Fatal("missing configured model fallback", choices, settings.Models)
	}
	for provider, names := range choices {
		if names == nil {
			t.Fatal("model list must be an array", provider)
		}
	}
}

func checkSettingsModelsAccess(t *testing.T, h http.Handler) {
	for _, tc := range []struct {
		method, site string
		code         int
	}{
		{"GET", "same-origin", 200}, {"GET", "none", 200},
		{"GET", "cross-site", 403}, {"GET", "same-site", 403},
		{"POST", "same-origin", 405}, {"PUT", "same-origin", 405}, {"HEAD", "same-origin", 405},
	} {
		out := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, "http://localhost:1234/api/settings/models", nil)
		req.Header.Set("Sec-Fetch-Site", tc.site)
		h.ServeHTTP(out, req)
		if out.Code != tc.code || tc.code == 405 && out.Header().Get("Allow") != "GET" {
			t.Fatal(tc, out.Code, out.Header(), out.Body)
		}
	}
}

func checkSettingsModelsAssets(t *testing.T, h http.Handler) {
	js := servedConsoleText(t, h, "/static/console.js")
	view := consoleTextSection(t, js, "if (!state.settings ||", "async function loadSettingsModels(")
	requireConsoleSequence(t, view, "await get('/api/settings')", "if(screen==='settings')paintSettings(data)", "state.settingsDirty=false;")
	requireConsoleSequence(t, view, "function paintSettings(data)", "V.settings(data,", "bindRoleEntries(card)", "loadSettingsModels();")
	load := consoleTextSection(t, js, "async function loadSettingsModels(", "function paintShownModels()")
	requireConsoleSequence(t, load, "route!=='/settings/roles'", "(!force&&state.modelsRequested)", "state.modelsRequested=true;", "await get('/api/settings/models')", "state.settings.models=models;", "fillModelChoices();")
	fill := consoleTextSection(t, js, "function roleModelChoices(", "function markWindow(")
	requireConsoleText(t, fill, "entry.dataset.model||''", "menu.innerHTML=V.modelMenu", "state.settings.models")
	for _, part := range []string{"autosave(", "roleEffort(", ".value=", "content", "role-entries"} {
		if strings.Contains(load+fill, part) {
			t.Fatal("candidate load changes editor", part)
		}
	}
	views := servedConsoleText(t, h, "/static/views.js")
	chip := consoleTextSection(t, views, "export function eventChip", "export function quotaWindows")
	requireConsoleText(t, chip, "e.label==='실패'", "tone='error'")
}
