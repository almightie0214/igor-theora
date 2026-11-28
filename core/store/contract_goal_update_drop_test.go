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
		{"pending", updateOriginal, "T-2", "", []string{"T-2"}, []string{}, false},
		{"blocked", updateOriginal, "T-2", "", []string{"T-2"}, []string{}, true},
		{"cross", strings.Replace(updateOriginal, `"deps":["1"]`, `"deps":["G-1/T-1"]`, 1), "G-1/T-1", "", []string{"G-1/T-1"}, []string{}, false},
		{"reverse", strings.Replace(updateOriginal, `"spec":"first spec"`, `"spec":"first spec","deps":["G-1/T-1"]`, 1), "T-2", `,{"id":"T-2","add_deps":["T-3"]}`, []string{"T-2"}, []string{}, false},
		{"partial", strings.Replace(updateOriginal, `"deps":["1"]`, `"deps":["1","G-1/T-1"]`, 1), "T-2", "", []string{"T-2", "G-1/T-1"}, []string{"G-1/T-1"}, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			ctx := context.Background()
			addGoalText(t, s, `{"title":"Other","spec":"s","tasks":[{"title":"T","spec":"s","touches":["core/"]}]}`)
			seedTaskAddition(t, s, row.base)
			ref := graph.TaskRef{GoalID: "G-2", ID: "T-3"}
			if row.blocked {
				moveTask(t, s, ref, graph.Event{Kind: graph.Close, Reason: "waiting"})
			}
			before, err := s.Task(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			run := actionRun(t, s, ref, "implement", "")
			entries := fmt.Sprintf(`{"id":"T-3","drop_deps":[%q]}`, row.dep) + row.extra
			wantCount := 1
			if row.extra != "" {
				wantCount++
			}
			count, err := s.UpdateGoal(ctx, []byte(`{"id":"G-2","update":[`+entries+`]}`), "human")
			if err != nil || count != wantCount {
				t.Fatalf("drop: %d %v; want %d", count, err, wantCount)
			}
			after, err := s.Task(ctx, ref)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("lifecycle changed: %+v -> %+v: %v", before, after, err)
			}
			checkPrerequisiteAction(t, s, run, row.before, row.after)
			edges, err := s.Edges(ctx, "G-2")
			remaining := 0
			for _, edge := range edges {
				if edge.GoalID == "G-2" && edge.To == "T-3" {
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
			checkAddedReviewEdges(t, s, "G-2", "T-2", "T-3")
		})
	}
}

func checkGoalUpdateDropFailures(t *testing.T) {
	for _, row := range []struct{ name, status, entries, rule, path, sql string }{
		{"missing", "pending", `{"id":"T-2","drop_deps":["T-1","T-99"]}`, "deps_changed", "$.update[0].drop_deps[1]", ""},
		{"review", "pending", `{"id":"T-3","drop_deps":["T-1"]}`, "deps_changed", "$.update[0].drop_deps[0]", ""},
		{"running", "running", `{"id":"T-2","drop_deps":["T-1"]}`, "deps_changed", "$.update[0].drop_deps[0]", ""},
		{"done", "done", `{"id":"T-2","drop_deps":["T-1"]}`, "deps_changed", "$.update[0].drop_deps[0]", ""},
		{"ready", "ready", `{"id":"T-2","drop_deps":["T-1"]}`, "deps_changed", "$.update[0].drop_deps[0]", ""},
		{"invalid final graph", "pending", `{"id":"T-2","drop_deps":["T-1"],"add_deps":["T-3"]}`, "cycle", "$.update[0].add_deps", ""},
		{"write failure", "pending", `{"id":"T-2","drop_deps":["T-1"]}`, "", "", `CREATE TRIGGER fail_goal BEFORE UPDATE ON goals BEGIN SELECT RAISE(ABORT,'write failed'); END`},
		{"delete failure", "pending", `{"id":"T-2","drop_deps":["T-1"]}`, "", "", `CREATE TRIGGER fail_edge BEFORE DELETE ON task_edges BEGIN SELECT RAISE(ABORT,'delete failed'); END`},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			seedUpdateGoal(t, s)
			if _, err := s.db.Exec(`UPDATE tasks SET status=? WHERE goal_id='G-1' AND id='T-2'`, row.status); err != nil {
				t.Fatal(err)
			}
			if row.sql != "" {
				if _, err := s.db.Exec(row.sql); err != nil {
					t.Fatal(err)
				}
			}
			before := goalUpdateSnapshot(t, s)
			count, err := s.UpdateGoal(context.Background(), []byte(`{"id":"G-1","goal":{"title":"changed"},"update":[`+row.entries+`]}`), "human")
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
