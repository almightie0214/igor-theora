package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func seedIssueWait(t *testing.T, s *store.Store) {
	for _, id := range []string{"missing", "numbered", "theora-test"} {
		issue := 0
		if id == "numbered" {
			issue = 9
		}
		if err := s.AddGoal(context.Background(), graph.Goal{ID: id, Title: id, Spec: "spec", Issue: issue}, []graph.Task{{GoalID: id, ID: "t", Title: "Task", Spec: "spec", Status: graph.Pending, Touches: []string{"t.txt"}}}, nil); err != nil {
			t.Fatal(err)
		}
	}
}
func checkIssueWaitRows(t *testing.T, s *store.Store, waiting bool) {
	goals, _, _, err := consoleTasks(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range goals {
		if g["issue_wait"] != (waiting && g["id"] == "missing") {
			t.Fatal(g)
		}
	}
}
func TestSnapshotIssueWaitFalse(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir, s := projectStore(t)
	seedIssueWait(t, s)
	data, err := consoleSnapshot(context.Background(), s, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Goals) != 3 {
		t.Fatal(data.Goals)
	}
	for _, goal := range data.Goals {
		if goal["issue_wait"] != false {
			t.Fatal(goal)
		}
	}
}

func TestStatusShowsIssueWait(t *testing.T) {
	t.Parallel()
	_, s := projectStore(t)
	ctx := context.Background()
	seedIssueWait(t, s)
	var out bytes.Buffer
	if err := statusOutput(ctx, s, nil, &out); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.Contains(line, "missing") && strings.HasPrefix(line, "G-") && strings.Contains(line, "issue 없음 — 대기") {
			t.Fatal(line)
		}
	}
	if strings.Count(out.String(), "issue 없음 — 대기") != 0 {
		t.Fatal(out.String())
	}
	checkIssueWaitRows(t, s, false)
	view, err := os.ReadFile("console/views.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(view), "g.issue_wait?'issue 없음 — 대기':") {
		t.Fatal("Goal card lacks issue wait display")
	}
	if _, err := s.SetGoalIssueIfMissing(ctx, "missing", 9); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := statusOutput(ctx, s, []string{"missing"}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "issue 없음 — 대기") {
		t.Fatal(out.String())
	}
	checkIssueWaitRows(t, s, false)
}
