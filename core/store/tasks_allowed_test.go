package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestStoreTaskAllowedRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g","title":"goal","spec":"s","tasks":[{"id":"t","title":"task","spec":"s","touches":["core/x.go"],"allowed":["core/","docs/"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil || !slices.Equal(got.Allowed, []string{"core/", "docs/"}) {
		t.Fatalf("task=%+v err=%v", got, err)
	}
	all, err := s.Tasks(ctx, "g")
	if err != nil || len(all) != 1 || !slices.Equal(all[0].Allowed, got.Allowed) {
		t.Fatalf("tasks=%+v err=%v", all, err)
	}
	var raw string
	if err := s.db.QueryRow("SELECT allowed FROM tasks WHERE goal_id='g' AND id='t'").Scan(&raw); err != nil || raw != `["core/","docs/"]` {
		t.Fatalf("stored=%s err=%v", raw, err)
	}
}

func TestTaskAllowedColumnAddedOnOldDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(schema, "  allowed TEXT NOT NULL DEFAULT '[]',\n", "", 1)
	if _, err := db.Exec(old); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO goals(id,title,spec,created_at) VALUES('g','goal','s','2026-10-10');
 INSERT INTO tasks(goal_id,id,title,spec,touches,status,created_at,updated_at) VALUES('g','t','task','s','["core/x.go"]','ready','2026-10-10','2026-10-10')`); err != nil {
		t.Fatal(err)
	}
	found, err := columnExists(db, "tasks", "allowed")
	if err != nil || found {
		t.Fatalf("old column=%v err=%v", found, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var raw string
		if err := s.db.QueryRow("SELECT allowed FROM tasks WHERE goal_id='g' AND id='t'").Scan(&raw); err != nil || raw != "[]" {
			t.Fatalf("default=%s err=%v", raw, err)
		}
		task, err := s.Task(context.Background(), graph.TaskRef{GoalID: "g", ID: "t"})
		if err != nil || len(task.Allowed) != 0 || !slices.Equal(task.Touches, []string{"core/x.go"}) {
			t.Fatalf("task=%+v err=%v", task, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGoalUpdateAllowed(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	base := `{"id":"g","title":"goal","spec":"s","tasks":[{"id":"t","title":"task","spec":"s","touches":["core/x.go"]%s}]}`
	input := func(field string) []byte { return []byte(strings.Replace(base, "%s", field, 1)) }
	goal, tasks, edges, err := graph.ParseGoalSpec(input(`,"allowed":["core/"]`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "g", ID: "t"}
	cases := []struct {
		field string
		want  []string
		count int
		rule  string
	}{
		{"", []string{"core/"}, 0, ""},
		{`,"allowed":["core/","docs/"]`, []string{"core/", "docs/"}, 1, ""},
		{"", []string{"core/", "docs/"}, 0, ""},
		{`,"allowed":["docs/"]`, []string{"core/", "docs/"}, 0, "touches_outside_allowed"},
		{`,"allowed":[]`, nil, 1, ""},
		{"", nil, 0, ""},
	}
	for _, c := range cases {
		t.Run(c.field, func(t *testing.T) {
			count, err := s.UpdateGoal(ctx, input(c.field), "human")
			if c.rule != "" {
				var se *graph.SpecError
				if !errors.As(err, &se) || se.Rule != c.rule || se.Path != "$.tasks[0].touches[0]" {
					t.Fatalf("error=%v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			got, err := s.Task(ctx, ref)
			if err != nil || count != c.count || !slices.Equal(got.Allowed, c.want) {
				t.Fatalf("count=%d task=%+v err=%v", count, got, err)
			}
		})
	}
}

func TestGoalUpdateAllowedTaskEdits(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	data := `{"id":"g","title":"goal","spec":"s","tasks":[{"id":"t","title":"task","spec":"s","touches":["core/x.go"],"allowed":["core/"]},{"id":"next","title":"Next","spec":"pending","touches":["next.txt"],"deps":["t"]},{"id":"goal-review","title":"Goal 전체 리뷰","spec":"이 Goal이 main에 넣은 변경 전체를 Goal의 목적·설계와 대조한 Goal 리뷰의 지적을 고친다.","touches":["core/x.go","next.txt"],"allowed":["core/","next.txt"],"deps":["t","next"]}]}`
	goal, tasks, edges, err := graph.ParseGoalSpec([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	ref := graph.TaskRef{GoalID: "g", ID: "t"}
	// A successful spec edit with allowed omitted must not erase the stored list.
	changed := strings.Replace(strings.Replace(data, `,"allowed":["core/"]`, "", 1), `"spec":"s"`, `"spec":"new"`, 2)
	if _, err := s.UpdateGoal(ctx, []byte(changed), "human"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Task(ctx, ref)
	if err != nil || !slices.Equal(got.Allowed, []string{"core/"}) || got.Spec != "new" {
		t.Fatalf("task=%+v err=%v", got, err)
	}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "commit"})
	_, err = s.UpdateGoal(ctx, []byte(strings.Replace(changed, `"touches":["core/x.go"]`, `"touches":["core/x.go"],"allowed":[]`, 1)), "human")
	var se *graph.SpecError
	if !errors.As(err, &se) || se.Rule != "done_task_changed" {
		t.Fatalf("done update=%v", err)
	}
	got, err = s.Task(ctx, ref)
	if err != nil || !slices.Equal(got.Allowed, []string{"core/"}) {
		t.Fatalf("done task=%+v err=%v", got, err)
	}
}
