package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestStoreRunControl(t *testing.T) {
	t.Run("writes and comparisons", testControlWrites)
	t.Run("targets", testControlTargets)
	t.Run("absent comparisons", func(t *testing.T) {
		s := newStore(t)
		ctx := context.Background()
		initial := RunControl{Mode: ControlRunning}
		assertControl(t, s, initial)
		wrong := RunControl{Mode: ControlStopped}
		if changed, err := s.SetRunControl(ctx, wrong, &wrong); err != nil || changed {
			t.Fatalf("absent mismatched comparison: %v, %v", changed, err)
		}
		assertControl(t, s, initial)
		if changed, err := s.SetRunControl(ctx, wrong, &initial); err != nil || !changed {
			t.Fatalf("absent running comparison: %v, %v", changed, err)
		}
		assertControl(t, s, wrong)
	})
	t.Run("durable", testControlDurable)
	t.Run("canceled", func(t *testing.T) {
		s := newStore(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if changed, err := s.SetRunControl(ctx, RunControl{Mode: ControlStopped}, nil); changed || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled write: %v, %v", changed, err)
		}
		assertControl(t, s, RunControl{Mode: ControlRunning})
	})
	t.Run("global boundary", testControlGlobalBoundary)
}

func testControlWrites(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	addControlGoal(t, s, "g", "t", "a", "b")
	assertControl(t, s, RunControl{Mode: ControlRunning})
	for _, c := range []RunControl{
		{Mode: ControlUntil, Target: "g/t"},
		{Mode: ControlUntil, Target: "g/a"},
		{Mode: ControlUntil, Target: "g/b"},
	} {
		if changed, err := s.SetRunControl(ctx, c, nil); err != nil || !changed {
			t.Fatalf("set %+v: %v, %v", c, changed, err)
		}
		assertControl(t, s, c)
	}
	old := RunControl{Mode: ControlUntil, Target: "g/a"}
	if changed, err := s.SetRunControl(ctx, RunControl{Mode: ControlDraining}, &old); err != nil || changed {
		t.Fatalf("stale target comparison: %v, %v", changed, err)
	}
	current := RunControl{Mode: ControlUntil, Target: "g/b"}
	assertControl(t, s, current)
	wrongMode := RunControl{Mode: ControlRunning}
	if changed, err := s.SetRunControl(ctx, RunControl{Mode: ControlStopped}, &wrongMode); err != nil || changed {
		t.Fatalf("stale mode comparison: %v, %v", changed, err)
	}
	assertControl(t, s, current)
	if changed, err := s.SetRunControl(ctx, RunControl{Mode: ControlDraining}, &current); err != nil || !changed {
		t.Fatalf("matching comparison: %v, %v", changed, err)
	}
	assertControl(t, s, RunControl{Mode: ControlDraining})
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM run_control").Scan(&count); err != nil || count != 1 {
		t.Fatalf("single control row: %d, %v", count, err)
	}
}

func testControlTargets(t *testing.T) {
	for _, tc := range []struct {
		name    string
		c       RunControl
		sql     string
		want    error
		invalid bool
	}{
		{name: "unknown goal", c: RunControl{ControlUntil, "absent"}, want: ErrControlTargetUnknown},
		{name: "unknown goal task", c: RunControl{ControlUntil, "absent/t"}, want: ErrControlTargetUnknown},
		{name: "unknown task", c: RunControl{ControlUntil, "g/absent"}, want: ErrControlTargetUnknown},
		{name: "done task only", c: RunControl{ControlUntil, "g/a"}, sql: "UPDATE tasks SET status='done' WHERE goal_id='g' AND id='a'", want: ErrControlTargetDone},
		{name: "done and closed goal", c: RunControl{ControlUntil, "g"}, sql: "UPDATE tasks SET status=CASE WHEN id='a' THEN 'done' ELSE 'blocked' END,blocked_reason='closed: finished' WHERE goal_id='g'", want: ErrControlTargetDone},
		{name: "done target with earlier work", c: RunControl{ControlUntil, "g/b"}, sql: "UPDATE tasks SET status='done' WHERE goal_id='g' AND id='b'"},
		{name: "goal boundary includes last task", c: RunControl{ControlUntil, "g"}, sql: "UPDATE tasks SET status='done' WHERE goal_id='g' AND id<>'goal-review'"},
		{name: "empty until", c: RunControl{Mode: ControlUntil}, invalid: true},
		{name: "running target", c: RunControl{ControlRunning, "g/a"}, invalid: true},
		{name: "stopped target", c: RunControl{ControlStopped, "g/a"}, invalid: true},
		{name: "draining target", c: RunControl{ControlDraining, "g/a"}, invalid: true},
		{name: "unknown mode", c: RunControl{Mode: "other"}, invalid: true},
		{name: "empty task", c: RunControl{ControlUntil, "g/"}, invalid: true},
		{name: "empty goal", c: RunControl{ControlUntil, "/a"}, invalid: true},
		{name: "extra slash", c: RunControl{ControlUntil, "g/a/b"}, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			addControlGoal(t, s, "g", "a", "b")
			if tc.sql != "" {
				if _, err := s.db.Exec(tc.sql); err != nil {
					t.Fatal(err)
				}
			}
			initial := RunControl{Mode: ControlStopped}
			if changed, err := s.SetRunControl(context.Background(), initial, nil); err != nil || !changed {
				t.Fatalf("initial control: %v, %v", changed, err)
			}
			changed, err := s.SetRunControl(context.Background(), tc.c, nil)
			failed := tc.invalid || tc.want != nil
			if (err != nil) != failed || changed == failed || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("set %+v: changed=%v err=%v, want error=%v invalid=%v", tc.c, changed, err, tc.want, tc.invalid)
			}
			want := tc.c
			if failed {
				want = initial
			}
			assertControl(t, s, want)
		})
	}
}

func testControlDurable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	addControlGoal(t, s, "g", "t")
	c := RunControl{ControlUntil, "g/t"}
	changed, setErr := s.SetRunControl(context.Background(), c, nil)
	closeErr := s.Close()
	if setErr != nil || !changed || closeErr != nil {
		t.Fatalf("write and close: %v, %v, %v", changed, setErr, closeErr)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	assertControl(t, s, c)
}

func testControlGlobalBoundary(t *testing.T) {
	s := newStore(t)
	// Registration order, not Goal name order, sets the global boundary.
	addControlGoal(t, s, "z", "t")
	addControlGoal(t, s, "a", "t")
	if _, err := s.db.Exec("UPDATE tasks SET status='done' WHERE goal_id='a'"); err != nil {
		t.Fatal(err)
	}
	c := RunControl{ControlUntil, "a"}
	if changed, err := s.SetRunControl(context.Background(), c, nil); err != nil || !changed {
		t.Fatalf("done Goal with earlier work: %v, %v", changed, err)
	}
	assertControl(t, s, c)
	if _, err := s.db.Exec("UPDATE tasks SET status='done' WHERE goal_id='z'"); err != nil {
		t.Fatal(err)
	}
	addControlGoal(t, s, "later", "t")
	if changed, err := s.SetRunControl(context.Background(), c, nil); changed || !errors.Is(err, ErrControlTargetDone) {
		t.Fatalf("later work outside boundary: %v, %v", changed, err)
	}
	assertControl(t, s, c)
}

func addControlGoal(t *testing.T, s *Store, goal string, ids ...string) {
	var tasks []graph.Task
	for _, id := range ids {
		tasks = append(tasks, graph.Task{GoalID: goal, ID: id, Status: graph.Pending})
	}
	if err := s.AddGoal(context.Background(), graph.Goal{ID: goal}, tasks, nil); err != nil {
		t.Fatal(err)
	}
}

func assertControl(t *testing.T, s *Store, want RunControl) {
	if got, err := s.RunControl(context.Background()); err != nil || got != want {
		t.Fatalf("run control: %+v, %v; want %+v", got, err, want)
	}
}
