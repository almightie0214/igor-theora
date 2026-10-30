package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func checkGoalUpdateDropsPrerequisite(t *testing.T) {
	for _, row := range []struct {
		name, base, dep, extra string
		before, after          []string
		blocked                bool
	}{
		{"pending", updateOriginal, "a", "", []string{"a"}, []string{}, false},
		{"blocked", updateOriginal, "a", "", []string{"a"}, []string{}, true},
		{"cross", strings.Replace(updateOriginal, `"deps":["a"]`, `"deps":["other/t"]`, 1), "other/t", "", []string{"other/t"}, []string{}, false},
		{"reverse", strings.Replace(updateOriginal, `"spec":"first spec"`, `"spec":"first spec","deps":["other/t"]`, 1), "a", `,{"id":"a","add_deps":["b"]}`, []string{"a"}, []string{}, false},
		{"partial", strings.Replace(updateOriginal, `"deps":["a"]`, `"deps":["a","other/t"]`, 1), "a", "", []string{"a", "other/t"}, []string{"other/t"}, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			ctx := context.Background()
			addGoalText(t, s, `{"id":"other","title":"Other","spec":"s","tasks":[{"id":"t","title":"T","spec":"s","touches":["core/"]}]}`)
			seedTaskAddition(t, s, row.base)
			ref := graph.TaskRef{GoalID: "g", ID: "b"}
			if row.blocked {
				moveTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "waiting"})
			}
			before, err := s.Task(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			run := actionRun(t, s, ref, "implement", "")
			entries := fmt.Sprintf(`{"id":"b","drop_deps":[%q]}`, row.dep) + row.extra
			wantCount := 1
			if row.extra != "" {
				wantCount++
			}
			count, err := s.UpdateGoal(ctx, []byte(`{"id":"g","update":[`+entries+`]}`), "human")
			if err != nil || count != wantCount {
				t.Fatalf("drop: %d %v; want %d", count, err, wantCount)
			}
			after, err := s.Task(ctx, ref)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("lifecycle changed: %+v -> %+v: %v", before, after, err)
			}
			checkPrerequisiteAction(t, s, run, row.before, row.after)
			edges, err := s.Edges(ctx, "g")
			remaining := 0
			for _, edge := range edges {
				if edge.GoalID == "g" && edge.To == "b" {
					remaining++
				}
			}
			if err != nil || remaining != len(row.after) {
				t.Fatalf("dropped edge remains: %+v %v", edges, err)
			}
			if row.blocked {
				if err := s.Reopen(ctx, ref, "human"); err != nil {
					t.Fatal(err)
				}
			}
			checkPrerequisiteReady(t, s, ref, len(row.after) == 0)
			checkAddedReviewEdges(t, s, "a", "b")
		})
	}
}

func checkGoalUpdateDropFailures(t *testing.T) {
	for _, row := range []struct{ name, status, entries, rule, path, sql string }{
		{"missing", "pending", `{"id":"b","drop_deps":["a","absent"]}`, "deps_changed", "$.update[0].drop_deps[1]", ""},
		{"review", "pending", `{"id":"goal-review","drop_deps":["a"]}`, "deps_changed", "$.update[0].drop_deps[0]", ""},
		{"running", "running", `{"id":"b","drop_deps":["a"]}`, "deps_changed", "$.update[0].drop_deps[0]", ""},
		{"done", "done", `{"id":"b","drop_deps":["a"]}`, "deps_changed", "$.update[0].drop_deps[0]", ""},
		{"ready", "ready", `{"id":"b","drop_deps":["a"]}`, "deps_changed", "$.update[0].drop_deps[0]", ""},
		{"invalid final graph", "pending", `{"id":"b","drop_deps":["a"],"add_deps":["goal-review"]}`, "cycle", "$.update[0].add_deps", ""},
		{"write failure", "pending", `{"id":"b","drop_deps":["a"]}`, "", "", `CREATE TRIGGER fail_goal BEFORE UPDATE ON goals BEGIN SELECT RAISE(ABORT,'write failed'); END`},
		{"delete failure", "pending", `{"id":"b","drop_deps":["a"]}`, "", "", `CREATE TRIGGER fail_edge BEFORE DELETE ON task_edges BEGIN SELECT RAISE(ABORT,'delete failed'); END`},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			seedUpdateGoal(t, s)
			if _, err := s.db.Exec(`UPDATE tasks SET status=? WHERE goal_id='g' AND id='b'`, row.status); err != nil {
				t.Fatal(err)
			}
			if row.sql != "" {
				if _, err := s.db.Exec(row.sql); err != nil {
					t.Fatal(err)
				}
			}
			before := goalUpdateSnapshot(t, s)
			count, err := s.UpdateGoal(context.Background(), []byte(`{"id":"g","goal":{"title":"changed"},"update":[`+row.entries+`]}`), "human")
			var se *graph.SpecError
			if err == nil || count != 0 || before != goalUpdateSnapshot(t, s) {
				t.Fatalf("failure did not roll back: %d %v", count, err)
			}
			if row.rule != "" && (!errors.As(err, &se) || se.Rule != row.rule || se.Path != row.path) {
				t.Fatalf("error: %v; want %s at %s", err, row.rule, row.path)
			}
		})
	}
}
