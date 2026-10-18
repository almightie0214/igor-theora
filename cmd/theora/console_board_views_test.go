package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

// A retried Task can change while its closed Goal status/count stays fixed.
func TestConsoleClosedGoalTasksChange(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	addSeqGoal(t, s, `{"id":"g","title":"Goal","spec":"s","tasks":[{"id":"a","title":"First","spec":"s","touches":["a.txt"]},{"id":"b","title":"Second","spec":"s","touches":["b.txt"]}]}`)
	ctx := context.Background()
	if _, err := s.CloseGoal(ctx, "g", "stop", "human"); err != nil {
		t.Fatal(err)
	}
	var before, after struct {
		Status string
		Tasks  []struct{ ID, Status string }
	}
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/goal/g")), &before); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	if err := s.Retry(ctx, ref, "human"); err != nil {
		t.Fatal(err)
	}
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "0123456789abcdef"})
	if err := json.Unmarshal([]byte(consoleGet(t, s, dir, "/api/goal/g")), &after); err != nil {
		t.Fatal(err)
	}
	if before.Status != "closed" || after.Status != "closed" || len(before.Tasks) != 3 || len(after.Tasks) != 3 {
		t.Fatalf("Goal status/count changed: before=%+v after=%+v", before, after)
	}
	if before.Tasks[0].ID != "a" || before.Tasks[0].Status != "blocked" || after.Tasks[0].ID != "a" || after.Tasks[0].Status != "done" || after.Tasks[1].Status != "blocked" {
		t.Fatalf("single retried Task: before=%+v after=%+v", before, after)
	}
}

func TestConsoleBoardGraph(t *testing.T) {
	t.Parallel()
	graph := consoleTextSection(t, mustConsoleAsset(t, "views.js"), "export async function boardGraph(", "export function eventChip(")
	for _, forbidden := range []string{"style=", "http", "<script"} {
		if strings.Contains(graph, forbidden) {
			t.Fatal("graph violates offline CSP", forbidden)
		}
	}
}
