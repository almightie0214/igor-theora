package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestExplicitGoalAndReviewFlags(t *testing.T) {
	testHome(t)
	ctx := t.Context()
	dir, s := projectStore(t)

	// Compare Goal uses numeric ID with Compare: true and works in goal stop/start, /run/goal, and compare list.
	cmpMeta := `{"source":"G-9/T-9","pair":1,"base":"1111111111111111111111111111111111111111","arm":"a","role":{"Provider":"codex","Model":"m1"},"reviewer":{"Provider":"codex","Model":"rev"},"grader":{"Provider":"claude","Model":"gr"}}`
	designOK(t, s.AddGoal(ctx, graph.Goal{ID: "G-1", Title: "Compare AB", Spec: "spec", Compare: true}, []graph.Task{
		{GoalID: "G-1", ID: "T-1", Title: "[a] T", Spec: "s", Status: graph.ReadyStatus, Compare: cmpMeta},
	}, nil))
	// Ordinary Goal (Compare: false) with explicit GoalReview task.
	designOK(t, s.AddGoal(ctx, graph.Goal{ID: "G-2", Title: "Ordinary", Spec: "spec"}, []graph.Task{
		{GoalID: "G-2", ID: "T-2", Title: "T1", Spec: "s", Status: graph.ReadyStatus, Touches: []string{"a.go"}},
		{GoalID: "G-2", ID: "T-3", Title: "Goal 최종 검토", Spec: "review", Status: graph.Pending, Touches: []string{"a.go"}, GoalReview: true},
	}, []graph.Edge{{GoalID: "G-2", From: "T-2", To: "T-3"}}))

	// CLI goal start / stop on G-1 uses compare stop path.
	for _, action := range []string{"start", "stop"} {
		code, out, stderr := invoke(t, dir, "goal", action, "G-1")
		if code != 0 || stderr != "" || !strings.Contains(out, "G-1") {
			t.Fatalf("CLI goal %s G-1: code=%d out=%q err=%q", action, code, out, stderr)
		}
		state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: "G-1", ID: "T-1"})
		designOK(t, err)
		if state.Selected != (action == "start") {
			t.Fatalf("G-1 selection after %s: %+v", action, state)
		}
	}

	// HTTP /run/goal accepts G-1 (Compare: true) and rejects G-2 (Compare: false) with 409.
	signals := newConsoleSignals(ctx)
	c := newConsoleControl(ctx, dir, "", signals)
	c.wakeEngine = func(string, string) {}
	handler := uiHandlerControl(s, dir, "127.0.0.1:1234", "", signals, c)
	if out := consolePost(handler, "/run/goal", `{"goal":"G-1","action":"start"}`); out.Code != 200 {
		t.Fatalf("/run/goal G-1: %d %s", out.Code, out.Body)
	}
	if out := consolePost(handler, "/run/goal", `{"goal":"G-2","action":"start"}`); out.Code != 409 {
		t.Fatalf("/run/goal ordinary goal: %d %s", out.Code, out.Body)
	}

	// consoleCompareList selects strictly by Goal.Compare.
	list, err := consoleCompareList(ctx, s, time.Now().UTC().Add(time.Minute))
	designOK(t, err)
	compares := list["compares"].([]consoleRow)
	if len(compares) != 1 || compares[0]["goal"] != "G-1" {
		t.Fatalf("consoleCompareList: %+v", compares)
	}

	// Snapshot and Goal detail propagate compare and goal_review explicitly.
	checkSnapshotExplicitFlags(t, ctx, s)
}

func checkSnapshotExplicitFlags(t *testing.T, ctx context.Context, s *store.Store) {
	t.Helper()
	goals, rows, _, err := consoleTasks(ctx, s, "")
	designOK(t, err)
	goalCompare := map[string]bool{}
	for _, g := range goals {
		goalCompare[g["id"].(string)] = g["compare"].(bool)
	}
	if !goalCompare["G-1"] || goalCompare["G-2"] {
		t.Fatalf("snapshot goal compare flags: %+v", goalCompare)
	}
	for _, row := range rows {
		id := row["goal"].(string) + "/" + row["id"].(string)
		switch id {
		case "G-1/T-1":
			if row["compare"] != true || row["goal_review"] != false {
				t.Fatalf("compare task row flags: %+v", row)
			}
		case "G-2/T-3":
			if row["compare"] != false || row["goal_review"] != true {
				t.Fatalf("custom review task row flags: %+v", row)
			}
		case "G-2/T-2":
			if row["compare"] != false || row["goal_review"] != false {
				t.Fatalf("ordinary task row flags: %+v", row)
			}
		}
	}
	detail, err := consoleGoal(ctx, s, "G-1")
	designOK(t, err)
	if detail["compare"] != true {
		t.Fatalf("consoleGoal compare flag: %+v", detail)
	}
}
