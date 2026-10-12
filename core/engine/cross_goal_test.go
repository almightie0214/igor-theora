package engine

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

// Landing is outside this task's scope; record its durable completion here.
func markOtherGoalLanded(t *testing.T, f *fixture, commit string) {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(f.ctx, "UPDATE goals SET landed_commit=? WHERE id='a'", commit); err != nil {
		t.Fatal(err)
	}
}

func newOtherGoalFixture(t *testing.T) *fixture {
	f := newGitFixture(t, nil, nil)
	for _, data := range []string{
		`{"id":"a","title":"A","spec":"First goal","tasks":[{"id":"t1","title":"First task","spec":"First task","touches":["a.txt"]}]}`,
		`{"id":"b","title":"B","spec":"Second goal","tasks":[{"id":"t1","title":"Second task","spec":"Second task","deps":["a/t1"],"touches":["b.txt"]}]}`,
	} {
		goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		goal.Issue = 9
		if err := f.db.AddGoal(f.ctx, goal, tasks, edges); err != nil {
			t.Fatal(err)
		}
	}
	_, edges, err := f.e.graph(f.ctx)
	if err != nil || len(edges) != 1 || edges[0] != (graph.Edge{GoalID: "b", FromGoal: "a", From: "t1", To: "t1"}) {
		t.Fatalf("graph edges=%+v err=%v", edges, err)
	}
	assertOtherGoalDefinitions(t, f)
	return f
}

func otherGoalTask(t *testing.T, f *fixture, goal string, status graph.Status) graph.Task {
	task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: goal, ID: "t1"})
	if err != nil || task.Status != status {
		t.Fatalf("%s task=%+v err=%v want=%s", goal, task, err, status)
	}
	return task
}

func assertOtherGoalMerge(t *testing.T, f *fixture) {
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "a", ID: "t1"}, nil)
	merges := runsAt(runs, "merge")
	if err != nil || len(merges) != 1 || merges[0].Status != "succeeded" {
		t.Fatalf("merge=%+v %v", merges, err)
	}
}

func assertOtherGoalPacket(t *testing.T, f *fixture, packets <-chan string, commit string) {
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	select {
	case packet := <-packets:
		requireText(t, packet, "Dependency: a/t1: First task; merged_commit: "+commit)
	case <-timer.C:
		t.Fatalf("B packet did not arrive; logs=%s", f.log.String())
	case <-f.ctx.Done():
		t.Fatal(f.ctx.Err())
	}
	f.provider.mu.Lock()
	first := f.provider.requests[0].Items[0].Text
	f.provider.mu.Unlock()
	if strings.Contains(first, "Dependency:") {
		t.Fatalf("outgoing edge entered source packet: %s", first)
	}
}

func assertOtherGoalDefinitions(t *testing.T, f *fixture) {
	for _, id := range []string{"a", "b"} {
		goal, err := f.e.maestroGoal(f.ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		var definition struct {
			Tasks []goalTaskDefinition `json:"tasks"`
		}
		if err := json.Unmarshal([]byte(goal.JSON), &definition); err != nil {
			t.Fatal(err)
		}
		if len(definition.Tasks) != 1 {
			t.Fatal(definition)
		}
		deps := definition.Tasks[0].Deps
		if id == "a" && len(deps) != 0 || id == "b" && (len(deps) != 1 || deps[0] != "a/t1") {
			t.Fatalf("%s deps=%v", id, deps)
		}
		if _, err := f.db.UpdateGoal(f.ctx, []byte(goal.JSON), "maestro"); err != nil {
			t.Fatal(err)
		}
	}
}
