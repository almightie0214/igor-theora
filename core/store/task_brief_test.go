package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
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

func TestTaskBriefAndAllowedUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	ctx := context.Background()
	first := `{"why":"왜","what":"무엇","how":"어떻게"}`
	next := `{"why":"다른 이유","what":"무엇","how":"어떻게"}`
	input := func(fields string) []byte {
		return []byte(`{"id":"g","title":"G","spec":"goal","tasks":[{"id":"a","title":"A","spec":"task","touches":["core/"]` + fields + `}]}`)
	}
	goal, tasks, edges, err := graph.ParseGoalSpec(input(`,"brief":` + first + `,"allowed":["core/"]`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddGoal(ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	assertTaskBriefPaths(t, s, first, []string{"core/"})
	cases := []struct {
		name, fields, brief, rule string
		allowed                   []string
		count                     int
	}{
		{"omit both", "", first, "", []string{"core/"}, 0},
		{"brief only", `,"brief":` + next, next, "", []string{"core/"}, 1},
		{"allowed only", `,"allowed":["core/","docs/"]`, next, "", []string{"core/", "docs/"}, 1},
		{"invalid allowed", `,"brief":` + first + `,"allowed":["docs/"]`, next, "touches_outside_allowed", []string{"core/", "docs/"}, 0},
		{"invalid brief", `,"brief":{"why":"why","what":"what"},"allowed":[]`, next, "brief", []string{"core/", "docs/"}, 0},
		{"clear brief", `,"brief":null`, "", "", []string{"core/", "docs/"}, 1},
		{"clear allowed", `,"allowed":[]`, "", "", nil, 1},
		{"set both", `,"brief":` + first + `,"allowed":["core/"]`, first, "", []string{"core/"}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			count, err := s.UpdateGoal(ctx, input(tc.fields), "human")
			if tc.rule != "" {
				var se *graph.SpecError
				if !errors.As(err, &se) || se.Rule != tc.rule {
					t.Fatalf("error = %v; want %s", err, tc.rule)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if count != tc.count {
				t.Fatalf("count = %d; want %d", count, tc.count)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err = Open(path)
			if err != nil {
				t.Fatal(err)
			}
			assertTaskBriefPaths(t, s, tc.brief, tc.allowed)
		})
	}
	data := strings.Replace(string(input("")), `"spec":"task"`, `"spec":"new spec"`, 1)
	if count, err := s.UpdateGoal(ctx, []byte(data), "human"); err != nil || count != 1 {
		t.Fatalf("spec edit: count=%d err=%v", count, err)
	}
	assertTaskBriefPaths(t, s, first, []string{"core/"})
	ref := graph.TaskRef{GoalID: "g", ID: "a"}
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
	moveTask(t, s, ref, graph.Event{Kind: graph.AttemptMerged, Commit: "commit"})
	if _, err := s.UpdateGoal(ctx, []byte(strings.Replace(data, `"touches":["core/"]`, `"touches":["core/"],"brief":null,"allowed":[]`, 1)), "human"); err == nil {
		t.Fatal("done task edit accepted")
	}
	assertTaskBriefPaths(t, s, first, []string{"core/"})
}

func assertTaskBriefPaths(t *testing.T, s *Store, brief string, allowed []string) {
	assertTaskBrief(t, s, brief)
	task, err := s.Task(context.Background(), graph.TaskRef{GoalID: "g", ID: "a"})
	if err != nil || !slices.Equal(task.Allowed, allowed) {
		t.Fatalf("task=%+v err=%v; want allowed %v", task, err, allowed)
	}
	var raw string
	if err := s.db.QueryRow("SELECT allowed FROM tasks WHERE goal_id='g' AND id='a'").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	want := "[]"
	if len(allowed) > 0 {
		want = `["` + strings.Join(allowed, `","`) + `"]`
	}
	if raw != want {
		t.Fatalf("stored allowed=%s; want %s", raw, want)
	}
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
