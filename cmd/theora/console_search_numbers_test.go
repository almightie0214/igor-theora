package main

import (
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

	seedDoneCompareTask := func(goal, goalTitle, taskID, taskTitle, spec string) (int, int) {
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

	gSeq1, tSeq1 := seedDoneCompareTask("alpha", "Alpha 목표 제목", "first", "첫번째 작업", "unique-spec-alpha-needle")
	gSeq2, tSeq2 := seedDoneCompareTask("beta", "Beta 다른 제목", "second", "두번째 작업", "other-spec-beta-only")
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
			escaped := url.QueryEscape(tc.q)
			compareEqual(t, searchEndpointKeys(t, h, "/api/project-search?q="+escaped, "matches"), tc.want)
			compareEqual(t, searchEndpointKeys(t, h, "/api/project-done?view=tasks&q="+escaped, "rows"), tc.want)
			compareEqual(t, searchGroupKeys(t, h, "/api/project-done?view=goals&q="+escaped), tc.want)
			compareEqual(t, searchEndpointKeys(t, h, "/api/done?q="+escaped, "rows"), tc.want)
			compareEqual(t, searchEndpointKeys(t, h, "/api/compare/candidates?q="+escaped, "rows"), tc.want)
		})
	}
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
