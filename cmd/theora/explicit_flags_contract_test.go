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

	// Compare Goal with non-"theora-compare-" ID must work in goal stop/start, /run/goal, and compare list.
	cmpMeta := `{"source":"source/one","pair":1,"base":"1111111111111111111111111111111111111111","arm":"a","role":{"Provider":"codex","Model":"m1"},"reviewer":{"Provider":"codex","Model":"rev"},"grader":{"Provider":"claude","Model":"gr"}}`
	designOK(t, s.AddGoal(ctx, graph.Goal{ID: "cmp-ab", Title: "Compare AB", Spec: "spec", Compare: true}, []graph.Task{
		{GoalID: "cmp-ab", ID: "p1-a", Title: "[a] T", Spec: "s", Status: graph.ReadyStatus, Compare: cmpMeta},
	}, nil))
	// Ordinary Goal with "theora-compare-" prefix (Compare: false) must NOT be treated as a compare Goal.
	designOK(t, s.AddGoal(ctx, graph.Goal{ID: "theora-compare-ordinary", Title: "Ordinary", Spec: "spec"}, []graph.Task{
		{GoalID: "theora-compare-ordinary", ID: "t1", Title: "T1", Spec: "s", Status: graph.ReadyStatus, Touches: []string{"a.go"}},
		{GoalID: "theora-compare-ordinary", ID: "final-check", Title: "Goal 최종 검토", Spec: "review", Status: graph.Pending, Touches: []string{"a.go"}, GoalReview: true},
	}, []graph.Edge{{GoalID: "theora-compare-ordinary", From: "t1", To: "final-check"}}))

	// CLI goal start / stop on cmp-ab uses compare stop path.
	for _, action := range []string{"start", "stop"} {
		code, out, stderr := invoke(t, dir, "goal", action, "cmp-ab")
		if code != 0 || stderr != "" || !strings.Contains(out, "cmp-ab") {
			t.Fatalf("CLI goal %s cmp-ab: code=%d out=%q err=%q", action, code, out, stderr)
		}
		state, err := s.TaskExecution(ctx, graph.TaskRef{GoalID: "cmp-ab", ID: "p1-a"})
		designOK(t, err)
		if state.Selected != (action == "start") {
			t.Fatalf("cmp-ab selection after %s: %+v", action, state)
		}
	}

	// HTTP /run/goal accepts cmp-ab (Compare: true) and rejects theora-compare-ordinary (Compare: false) with 409.
	signals := newConsoleSignals(ctx)
	c := newConsoleControl(ctx, dir, "", signals)
	c.wakeEngine = func(string, string) {}
	handler := uiHandlerControl(s, dir, "127.0.0.1:1234", "", signals, c)
	if out := consolePost(handler, "/run/goal", `{"goal":"cmp-ab","action":"start"}`); out.Code != 200 {
		t.Fatalf("/run/goal cmp-ab: %d %s", out.Code, out.Body)
	}
	if out := consolePost(handler, "/run/goal", `{"goal":"theora-compare-ordinary","action":"start"}`); out.Code != 409 {
		t.Fatalf("/run/goal ordinary theora-compare- goal: %d %s", out.Code, out.Body)
	}

	// consoleCompareList selects strictly by Goal.Compare.
	list, err := consoleCompareList(ctx, s, time.Now().UTC().Add(time.Minute))
	designOK(t, err)
	compares := list["compares"].([]consoleRow)
	if len(compares) != 1 || compares[0]["goal"] != "cmp-ab" {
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
	if !goalCompare["cmp-ab"] || goalCompare["theora-compare-ordinary"] {
		t.Fatalf("snapshot goal compare flags: %+v", goalCompare)
	}
	for _, row := range rows {
		id := row["goal"].(string) + "/" + row["id"].(string)
		switch id {
		case "cmp-ab/p1-a":
			if row["compare"] != true || row["goal_review"] != false {
				t.Fatalf("compare task row flags: %+v", row)
			}
		case "theora-compare-ordinary/final-check":
			if row["compare"] != false || row["goal_review"] != true {
				t.Fatalf("custom review task row flags: %+v", row)
			}
		case "theora-compare-ordinary/t1":
			if row["compare"] != false || row["goal_review"] != false {
				t.Fatalf("ordinary task row flags: %+v", row)
			}
		}
	}
	detail, err := consoleGoal(ctx, s, "cmp-ab")
	designOK(t, err)
	if detail["compare"] != true {
		t.Fatalf("consoleGoal compare flag: %+v", detail)
	}
}
