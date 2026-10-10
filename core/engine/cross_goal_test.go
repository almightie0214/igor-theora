package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestSchedulerStartsAfterOtherGoalLanding(t *testing.T) {
	t.Parallel()
	f := newOtherGoalFixture(t)
	entered := make(chan struct{})
	proceed := make(chan struct{})
	packets := make(chan string, 1)
	f.provider.set("t1/implementer", func(ctx context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet := req.Items[0].Text
		if strings.Contains(packet, "# Goal\n\nA\n") {
			close(entered)
			select {
			case <-proceed:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
			return writeSubmit("a.txt", "first\n"), nil
		}
		packets <- packet
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	f.tick()
	awaitSignal(t, entered)
	otherGoalTask(t, f, "a", graph.Running)
	otherGoalTask(t, f, "b", graph.Pending)
	if f.provider.count("t1/implementer") != 1 {
		t.Fatal("dependent provider started before source merged")
	}
	close(proceed)
	f.waitJobs()
	assertOtherGoalMerge(t, f)
	f.tick()
	a := otherGoalTask(t, f, "a", graph.Done)
	otherGoalTask(t, f, "b", graph.Pending)
	if f.provider.count("t1/implementer") != 1 {
		t.Fatal("dependent provider started before source landed")
	}
	if f.gitCmd("rev-parse", "main") != f.base || f.gitCmd("rev-parse", "goal/a") != a.MergedCommit {
		t.Fatal("Task merge did not stay on its Goal branch")
	}
	// Complete landing in the test remote before recording its durable result.
	f.gitCmd("merge", "--ff-only", a.MergedCommit)
	f.gitCmd("push", "fixture", "main")
	markOtherGoalLanded(t, f, a.MergedCommit)
	f.tick()
	b := otherGoalTask(t, f, "b", graph.Running)
	if a.MergedCommit == "" || b.Attempt != 1 {
		t.Fatalf("A=%+v B=%+v", a, b)
	}
	assertOtherGoalPacket(t, f, packets, a.MergedCommit)
	runs, err := f.db.Runs(f.ctx, graph.TaskRef{GoalID: "b", ID: "t1"}, nil)
	prepares := runsAt(runs, "prepare")
	if err != nil || len(prepares) != 1 || prepares[0].Status != "succeeded" {
		t.Fatalf("dependent Goal prepare: %+v %v", prepares, err)
	}
	var result struct {
		Base string `json:"base_commit"`
	}
	if err := json.Unmarshal([]byte(prepares[0].Result), &result); err != nil || result.Base != a.MergedCommit || f.gitCmd("rev-parse", "goal/b") != a.MergedCommit {
		t.Fatalf("dependent Goal did not start from landed remote main: %s %v", prepares[0].Result, err)
	}
}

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

func TestSchedulerHoldsWholeGoalUntilLanding(t *testing.T) {
	t.Parallel()
	f := newOtherGoalFixture(t)
	independent := graph.Task{ID: "t2", Title: "Independent", Spec: "Independent", Touches: []string{"b2.txt"}}
	if err := f.db.AddTask(f.ctx, "b", independent); err != nil {
		t.Fatal(err)
	}
	ready, err := f.e.ready(f.ctx)
	if err != nil || len(ready) != 1 || ready[0].GoalID != "a" {
		t.Fatalf("before source done: ready=%+v err=%v", ready, err)
	}
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: "merged"}} {
		task, err := f.db.Task(f.ctx, graph.TaskRef{GoalID: "a", ID: "t1"})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.e.transition(f.ctx, task, event); err != nil {
			t.Fatal(err)
		}
	}
	ready, err = f.e.ready(f.ctx)
	if err != nil || len(ready) != 0 {
		t.Fatalf("source done but not landed: ready=%+v err=%v", ready, err)
	}
	otherGoalTask(t, f, "b", graph.Pending)
	markOtherGoalLanded(t, f, "merged")
	ready, err = f.e.ready(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ready) != 2 {
		t.Fatalf("source landed: ready=%+v", ready)
	}
	for i, id := range []string{"t2", "t1"} {
		if ready[i].GoalID != "b" || ready[i].ID != id {
			t.Fatalf("source landed: ready=%+v", ready)
		}
	}
	otherGoalTask(t, f, "b", graph.ReadyStatus)
}

func newOtherGoalFixture(t *testing.T) *fixture {
	f := newFixture(t, nil, nil)
	for _, data := range []string{
		`{"id":"a","title":"A","spec":"First goal","tasks":[{"id":"t1","title":"First task","spec":"First task","touches":["a.txt"]}]}`,
		`{"id":"b","title":"B","spec":"Second goal","tasks":[{"id":"t1","title":"Second task","spec":"Second task","deps":["a/t1"],"touches":["b.txt"]}]}`,
	} {
		goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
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
