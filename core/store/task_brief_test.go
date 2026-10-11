package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func briefGoalJSON(brief string) []byte {
	field := ""
	if brief != "" {
		field = `,"brief":` + brief
	}
	return []byte(`{"id":"g","title":"G","spec":"goal","tasks":[{"id":"a","title":"A","spec":"task","touches":["core/"]` + field + `}]}`)
}

func addBriefGoal(t *testing.T, s *Store, brief string) {
	goal, tasks, edges, err := graph.ParseGoalSpec(briefGoalJSON(brief))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(context.Background(), goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
}

func assertTaskBrief(t *testing.T, s *Store, want string) {
	ctx := context.Background()
	task, err := s.Task(ctx, graph.TaskRef{GoalID: "g", ID: "a"})
	if err != nil || task.Brief != want {
		t.Fatalf("task brief = %q, %v; want %q", task.Brief, err, want)
	}
	var stored string
	if err := s.db.QueryRow("SELECT brief FROM tasks WHERE goal_id='g' AND id='a'").Scan(&stored); err != nil || stored != want {
		t.Fatalf("stored = %q, %v", stored, err)
	}
	tasks, err := s.Tasks(ctx, "g")
	if err != nil || len(tasks) != 1 || tasks[0].Brief != want {
		t.Fatalf("tasks = %+v, %v", tasks, err)
	}
	bySeq, err := s.TaskBySeq(ctx, task.Seq)
	if err != nil || bySeq.Brief != want {
		t.Fatalf("by seq = %+v, %v", bySeq, err)
	}
}

func TestAddGoalStoresBrief(t *testing.T) {
	for _, brief := range []string{`{ "why":"왜", "what":"**무엇**", "how":"어떻게" }`, "", "null"} {
		t.Run(brief, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "db.sqlite3")
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			addBriefGoal(t, s, brief)
			want := brief
			if brief == "null" {
				want = ""
			}
			assertTaskBrief(t, s, want)
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err = Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			assertTaskBrief(t, s, want)
		})
	}
}

func TestGoalUpdateKeepsBriefWhenMissing(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "db.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	first := `{"why":"왜","what":"무엇","how":"어떻게"}`
	next := `{"why":"다른 이유","what":"무엇","how":"어떻게"}`
	addBriefGoal(t, s, first)
	cases := []struct {
		brief, want string
		count       int
	}{
		{"", first, 0}, {next, next, 1}, {next, next, 0}, {"null", "", 1}, {"", "", 0}, {first, first, 1},
	}
	for _, tc := range cases {
		count, err := s.UpdateGoal(context.Background(), briefGoalJSON(tc.brief), "human")
		if err != nil || count != tc.count {
			t.Fatalf("update %s: count=%d, %v", tc.brief, count, err)
		}
		assertTaskBrief(t, s, tc.want)
	}
	// Omitting brief during a title/spec change must not erase the saved value.
	data := []byte(`{"id":"g","title":"G","spec":"goal","tasks":[{"id":"a","title":"changed","spec":"new spec","touches":["core/"]}]}`)
	if count, err := s.UpdateGoal(context.Background(), data, "human"); err != nil || count != 1 {
		t.Fatalf("title update: %d %v", count, err)
	}
	assertTaskBrief(t, s, first)
	// Failed validation does not partially update the stored brief.
	if _, err := s.UpdateGoal(context.Background(), briefGoalJSON(`{"why":"why","what":"what"}`), "human"); err == nil {
		t.Fatal("invalid brief accepted")
	}
	assertTaskBrief(t, s, first)
}

func TestOpenAddsTaskBriefColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	addBriefGoal(t, s, "")
	if _, err := s.db.Exec("ALTER TABLE tasks DROP COLUMN brief"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		assertTaskBrief(t, s, "")
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
