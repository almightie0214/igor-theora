package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestConsoleSearchNumbers(t *testing.T) {
	home := projectHome(t)
	dir, s := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{{Path: dir, Name: "Phoenix", Prefix: "PX"}})
	ctx := contractContext(t)
	at := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)

	gSeq1, tSeq1 := seedDoneCompareTask(t, ctx, s, at, "alpha", "Alpha 목표 제목", "first", "첫번째 작업", "unique-spec-alpha-needle")
	gSeq2, tSeq2 := seedDoneCompareTask(t, ctx, s, at, "beta", "Beta 다른 제목", "second", "두번째 작업", "other-spec-beta-only")
	h := uiHandler(s, dir, "127.0.0.1:1234", "")

	cases := []struct {
		name string
		q    string
		want []string
	}{
		{"prefix_goal", fmt.Sprintf("PX-%d", gSeq1), []string{"alpha/first"}},
		{"prefix_goal_lower", fmt.Sprintf("px-%d", gSeq1), []string{"alpha/first"}},
		{"canonical_goal", fmt.Sprintf("G-%d", gSeq1), []string{"alpha/first"}},
		{"canonical_task", fmt.Sprintf("T-%d", tSeq1), []string{"alpha/first"}},
		{"prefix_goal_task", fmt.Sprintf("PX-%d/T-%d", gSeq1, tSeq1), []string{"alpha/first"}},
		{"canonical_goal_task", fmt.Sprintf("G-%d/T-%d", gSeq1, tSeq1), []string{"alpha/first"}},
		{"goal_title", "Alpha 목표 제목", []string{"alpha/first"}},
		{"task_title", "첫번째 작업", []string{"alpha/first"}},
		{"spec_text", "unique-spec-alpha-needle", []string{"alpha/first"}},
		{"second_prefix_pair", fmt.Sprintf("PX-%d/T-%d", gSeq2, tSeq2), []string{"beta/second"}},
		{"wrong_prefix", fmt.Sprintf("ZZ-%d", gSeq1), nil},
		{"wrong_pair", fmt.Sprintf("PX-%d/T-%d", gSeq1, tSeq2), nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertAllSearchEndpoints(t, h, "", tc.q, tc.want)
		})
	}
	t.Run("explicit_project_source", checkConsoleSearchExplicitProject)
}

func seedDoneCompareTask(t *testing.T, ctx context.Context, s *store.Store, at time.Time, goal, goalTitle, taskID, taskTitle, spec string) (int, int) {
	t.Helper()
	g := graph.Goal{ID: goal, Title: goalTitle, Spec: goalTitle + " spec"}
	task := graph.Task{GoalID: goal, ID: taskID, Title: taskTitle, Spec: spec, Status: graph.ReadyStatus, Touches: []string{"a.go"}}
	designOK(t, s.AddGoal(ctx, g, []graph.Task{task}, nil))
	ref := graph.TaskRef{GoalID: goal, ID: taskID}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	implID, err := s.StartRun(ctx, store.Run{GoalID: goal, TaskID: taskID, Attempt: 1, Round: 1, Stage: "implement", BaseCommit: "base-" + taskID, StartedAt: at})
	designOK(t, err)
	designOK(t, s.FinishRun(ctx, implID, "succeeded", "", "", at.Add(time.Second)))
	mergeID, err := s.StartRun(ctx, store.Run{GoalID: goal, TaskID: taskID, Attempt: 1, Round: 1, Stage: "merge", StartedAt: at.Add(2 * time.Second)})
	designOK(t, err)
	designOK(t, s.FinishRun(ctx, mergeID, "succeeded", "", "", at.Add(3*time.Second)))
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "merged-" + taskID})
	storedGoal, err := s.Goal(ctx, goal)
	designOK(t, err)
	storedTask, err := s.Task(ctx, ref)
	designOK(t, err)
	return storedGoal.Seq, storedTask.Seq
}

func checkConsoleSearchExplicitProject(t *testing.T) {
	home := projectHome(t)
	dirA, sA := projectStore(t)
	dirB, sB := projectStore(t)
	writeConsoleSourceRegistry(t, home, []projectEntry{
		{Path: dirA, Name: "Alpha", Prefix: "AL"},
		{Path: dirB, Name: "Beta", Prefix: "BE"},
	})
	ctx := contractContext(t)
	at := time.Date(2026, 2, 3, 0, 0, 0, 0, time.UTC)

	gA, tA := seedDoneCompareTask(t, ctx, sA, at, "goal-a", "공통 검색 제목", "task-a", "A 완료 작업", "shared-spec-needle")
	gB, tB := seedDoneCompareTask(t, ctx, sB, at, "goal-b", "공통 검색 제목", "task-b", "B 완료 작업", "shared-spec-needle")
	sourceA := consoleSourceID(t, dirA, dirA)
	sourceB := consoleSourceID(t, dirA, dirB)
	h := uiHandler(sA, dirA, "127.0.0.1:1234", "")

	cases := []struct {
		name    string
		project string
		q       string
		want    []string
	}{
		{"b_prefix", sourceB, fmt.Sprintf("BE-%d", gB), []string{"goal-b/task-b"}},
		{"b_prefix_task", sourceB, fmt.Sprintf("BE-%d/T-%d", gB, tB), []string{"goal-b/task-b"}},
		{"b_canonical_only_b", sourceB, fmt.Sprintf("G-%d", gB), []string{"goal-b/task-b"}},
		{"b_shared_title_only_b", sourceB, "공통 검색 제목", []string{"goal-b/task-b"}},
		{"b_rejects_a_prefix", sourceB, fmt.Sprintf("AL-%d", gA), nil},
		{"a_prefix", sourceA, fmt.Sprintf("AL-%d", gA), []string{"goal-a/task-a"}},
		{"a_prefix_task", sourceA, fmt.Sprintf("AL-%d/T-%d", gA, tA), []string{"goal-a/task-a"}},
		{"a_rejects_b_prefix", sourceA, fmt.Sprintf("BE-%d", gB), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertAllSearchEndpoints(t, h, tc.project, tc.q, tc.want)
		})
	}
	for _, bad := range []string{"/api/done?project=unknown-source&q=G-1", "/api/compare/candidates?project=unknown-source&q=G-1"} {
		out := consoleGetRequest(h, bad)
		if out.Code != http.StatusBadRequest {
			t.Fatalf("%s: got %d (%s); want 400", bad, out.Code, out.Body)
		}
	}
}

func consoleSourceID(t *testing.T, startup, target string) string {
	t.Helper()
	for _, src := range consoleProjectSources(startup).Sources {
		if sameProjectPath(src.Path, target) {
			return src.ID
		}
	}
	t.Fatalf("source not found for %s", target)
	return ""
}

func assertAllSearchEndpoints(t *testing.T, h http.Handler, project, q string, want []string) {
	t.Helper()
	params := url.Values{"q": {q}}
	if project != "" {
		params.Set("project", project)
	}
	qs := params.Encode()
	compareEqual(t, searchEndpointKeys(t, h, "/api/project-search?"+qs, "matches"), want)
	compareEqual(t, searchEndpointKeys(t, h, "/api/project-done?view=tasks&"+qs, "rows"), want)
	compareEqual(t, searchGroupKeys(t, h, "/api/project-done?view=goals&"+qs), want)
	compareEqual(t, searchEndpointKeys(t, h, "/api/done?"+qs, "rows"), want)
	compareEqual(t, searchEndpointKeys(t, h, "/api/compare/candidates?"+qs, "rows"), want)
}

func searchEndpointKeys(t *testing.T, h http.Handler, path, field string) []string {
	t.Helper()
	out := consoleGetRequest(h, path)
	if out.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", path, out.Code, out.Body)
	}
	var payload map[string]any
	designOK(t, json.Unmarshal(out.Body.Bytes(), &payload))
	rawRows := payload[field].([]any)
	var keys []string
	for _, item := range rawRows {
		row := item.(map[string]any)
		keys = append(keys, fmt.Sprintf("%s/%s", row["goal"], row["id"]))
	}
	return keys
}

func searchGroupKeys(t *testing.T, h http.Handler, path string) []string {
	t.Helper()
	out := consoleGetRequest(h, path)
	if out.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", path, out.Code, out.Body)
	}
	var payload map[string]any
	designOK(t, json.Unmarshal(out.Body.Bytes(), &payload))
	var keys []string
	for _, group := range payload["groups"].([]any) {
		for _, item := range group.(map[string]any)["rows"].([]any) {
			row := item.(map[string]any)
			keys = append(keys, fmt.Sprintf("%s/%s", row["goal"], row["id"]))
		}
	}
	return keys
}
