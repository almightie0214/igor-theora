package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestGoalAddUnregisteredDependencyExit2(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	path := filepath.Join(dir, "goal.json")
	writeTestFile(t, path, `{"id":"b","title":"B","spec":"B","tasks":[{"id":"t1","title":"T1","spec":"T1","touches":["t1.txt"],"deps":["a/t1"]}]}`)
	code, err := databaseCommand(context.Background(), arguments{command: "goal add", values: []string{path}, wakeAt: "127.0.0.1:1", issues: testIssues()}, dir, dir, &bytes.Buffer{})
	var se *graph.SpecError
	if code != 2 || !errors.As(err, &se) || se.Rule != "missing_dependency" || se.Path != "$.tasks[0].deps[0]" {
		t.Fatalf("code=%d err=%v", code, err)
	}
	goals, err := s.Goals(context.Background())
	if err != nil || len(goals) != 0 {
		t.Fatalf("partial goals=%+v %v", goals, err)
	}
}

func seedWaits(t *testing.T, s *store.Store) {
	for _, data := range []string{
		`{"id":"a","title":"A","spec":"A","tasks":[{"id":"t1","title":"First","spec":"First","touches":["t1.txt"]},{"id":"d","title":"Done","spec":"Done","touches":["d.txt"]}]}`,
		`{"id":"b","title":"B","spec":"B","tasks":[{"id":"t1","title":"Second","spec":"Second","touches":["t1.txt"],"deps":["a/t1","a/d"]},{"id":"local","title":"Local","spec":"Local","touches":["local.txt"]},{"id":"t2","title":"Same","spec":"Same","touches":["t2.txt"],"deps":["local"]},{"id":"mix","title":"Mix","spec":"Mix","touches":["mix.txt"],"deps":["a/t1","local","a/d"]}]}`,
	} {
		goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
			t.Fatal(err)
		}
	}
	finishWaitsTask(t, s, graph.TaskRef{GoalID: "a", ID: "d"})
}

func finishWaitsTask(t *testing.T, s *store.Store, ref graph.TaskRef) {
	for _, event := range []graph.Event{{Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: "merged-" + ref.GoalID + "-" + ref.ID}} {
		task, err := s.Task(context.Background(), ref)
		if err != nil {
			t.Fatal(err)
		}
		tr, err := graph.Next(task, event)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.ApplyTransition(context.Background(), ref, tr, time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStatusShowsWaits(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedWaits(t, s)
	for _, closed := range []bool{false, true} {
		if closed {
			if _, err := s.CloseGoal(context.Background(), "a", "stop", "human"); err != nil {
				t.Fatal(err)
			}
		}
		var out bytes.Buffer
		if err := statusOutput(context.Background(), s, nil, &out, dir); err != nil {
			t.Fatal(err)
		}
		assertWaitsStatus(t, out.String())
	}
	if err := s.Retry(context.Background(), graph.TaskRef{GoalID: "a", ID: "t1"}, "human"); err != nil {
		t.Fatal(err)
	}
	finishWaitsTask(t, s, graph.TaskRef{GoalID: "a", ID: "t1"})
	var out bytes.Buffer
	if err := statusOutput(context.Background(), s, []string{"b"}, &out, dir); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "waits a/") {
		t.Fatal(out.String())
	}
	// Also run the named CLI rejection case in the permitted Status test selection.
	t.Run("add-unregistered", TestGoalAddUnregisteredDependencyExit2)
}

func assertWaitsStatus(t *testing.T, text string) {
	rows := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 {
			rows[fields[1]] = line
		}
	}
	for _, tc := range []struct{ id, reason string }{{"b/t1", `"waits a/t1"`}, {"b/t2", `"waits local"`}, {"b/mix", `"waits a/t1, local"`}} {
		line := rows[tc.id]
		if !strings.Contains(line, tc.reason) || !strings.Contains(line, "pending") || strings.Contains(line, "a/d") {
			t.Fatalf("%s row=%s; output=%s", tc.id, line, text)
		}
	}
	if strings.Contains(rows["a/t1"], "waits") {
		t.Fatalf("outgoing edge blocked A: %s", rows["a/t1"])
	}
}

type waitsRow struct {
	Goal, ID, Title, Status string
	Seq                     int
	Deps, Before, After     []string
	Related                 []waitsRow
}

func assertWaitsSnapshot(t *testing.T, text string, done bool) {
	var snapshot struct{ Tasks []waitsRow }
	if err := json.Unmarshal([]byte(text), &snapshot); err != nil {
		t.Fatal(err)
	}
	for _, row := range snapshot.Tasks {
		if row.Goal != "b" || row.ID != "t1" {
			continue
		}
		deps := []string{"a/t1"}
		if done {
			deps = []string{}
		}
		if !reflect.DeepEqual(row.Deps, deps) || !reflect.DeepEqual(row.Before, []string{"a/d", "a/t1"}) || !reflect.DeepEqual(row.After, []string{"goal-review"}) {
			t.Fatalf("done=%v row=%+v", done, row)
		}
		return
	}
	t.Fatal("B task missing")
}

func assertWaitsRelated(t *testing.T, text string, done bool) {
	var detail waitsRow
	if err := json.Unmarshal([]byte(text), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Related) != 3 || detail.Related[1].Goal != "a" || detail.Related[1].ID != "t1" || detail.Related[1].Seq == 0 || detail.Related[1].Title != "First" {
		t.Fatalf("related=%+v", detail.Related)
	}
	status := "ready"
	if done {
		status = "done"
	}
	if detail.Related[1].Status != status {
		t.Fatal(detail.Related)
	}
}

func assertWaitsSource(t *testing.T, text string) {
	var detail waitsRow
	if err := json.Unmarshal([]byte(text), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Before) != 0 || len(detail.Deps) != 0 || !reflect.DeepEqual(detail.After, []string{"goal-review", "b/mix", "b/t1"}) || len(detail.Related) != 3 || detail.Related[1].Goal != "b" {
		t.Fatalf("source=%+v", detail)
	}
}

func TestSnapshotCrossGoalDeps(t *testing.T) {
	t.Parallel()
	dir, s := projectStore(t)
	seedWaits(t, s)
	for _, done := range []bool{false, true} {
		if done {
			finishWaitsTask(t, s, graph.TaskRef{GoalID: "a", ID: "t1"})
		}
		assertWaitsSnapshot(t, consoleGet(t, s, dir, "/api/snapshot"), done)
		assertWaitsRelated(t, consoleGet(t, s, dir, "/api/task/b/t1"), done)
		assertWaitsSource(t, consoleGet(t, s, dir, "/api/task/a/t1"))
	}
	views, err := consoleFiles.ReadFile("console/views.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"id.includes('/')?id.split('/'):[t.goal,id]", "d.goal===goal && d.id===taskID", "r.goal===goal && r.id===taskID", "if(id.includes('/')){const [goal,taskID]=id.split('/');", "dep?taskLabel(dep):id", "d.goal===t.goal && d.id===id", "taskLabel(dep,false):id"} {
		if !strings.Contains(string(views), text) {
			t.Fatalf("cross-goal view lookup missing: %s", text)
		}
	}
}
