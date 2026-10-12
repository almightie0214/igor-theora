package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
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

// The connector runs a second real Store write immediately before the first
// write statement of the automatic transition. With a deferred read-first
// transaction this commits after its snapshot, causing SQLITE_BUSY_SNAPSHOT.
// A write-first transaction instead acquires its snapshot after the user commit.
type controlConnector struct {
	base        driver.Driver
	dsn         string
	beforeWrite func()
}

func (c controlConnector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.base.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	return &controlConnection{Conn: conn, beforeWrite: c.beforeWrite}, nil
}

func (c controlConnector) Driver() driver.Driver { return c.base }

type controlConnection struct {
	driver.Conn
	beforeWrite func()
}

func (c *controlConnection) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if c.beforeWrite != nil {
		call := c.beforeWrite
		c.beforeWrite = nil
		call()
	}
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c *controlConnection) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func TestStoreRunControlOverlappingWriters(t *testing.T) {
	for _, absent := range []bool{false, true} {
		t.Run(fmt.Sprint("absent=", absent), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "core.sqlite3")
			automatic, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := automatic.Close(); err != nil {
					t.Error(err)
				}
			})
			addControlGoal(t, automatic, "g", "a", "b")
			ctx := context.Background()
			from := RunControl{Mode: ControlRunning}
			if !absent {
				from = RunControl{Mode: ControlUntil, Target: "g/a"}
				if _, err := automatic.SetRunControl(ctx, from, nil); err != nil {
					t.Fatal(err)
				}
			}
			user, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := user.Close(); err != nil {
					t.Error(err)
				}
			})
			latest := RunControl{Mode: ControlUntil, Target: "g/b"}
			calls := 0
			beforeWrite := func() {
				calls++
				if changed, err := user.SetRunControl(ctx, latest, nil); err != nil || !changed {
					t.Fatalf("overlapping user write: %v, %v", changed, err)
				}
			}
			u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), OmitHost: true}
			u.RawQuery = url.Values{"_pragma": {"journal_mode(WAL)", "foreign_keys(ON)", "busy_timeout(5000)"}}.Encode()
			db := sql.OpenDB(controlConnector{base: automatic.db.Driver(), dsn: u.String(), beforeWrite: beforeWrite})
			db.SetMaxOpenConns(1)
			if err := automatic.db.Close(); err != nil {
				t.Fatal(err)
			}
			automatic.db = db
			if changed, err := automatic.SetRunControl(ctx, RunControl{Mode: ControlDraining}, &from); err != nil || changed {
				t.Fatalf("automatic transition after overlapping user commit: %v, %v", changed, err)
			}
			if calls != 1 {
				t.Fatalf("user write calls: %d", calls)
			}
			assertControl(t, automatic, latest)
			assertControl(t, user, latest)
		})
	}
}

func assertControl(t *testing.T, s *Store, want RunControl) {
	if got, err := s.RunControl(context.Background()); err != nil || got != want {
		t.Fatalf("run control: %+v, %v; want %+v", got, err, want)
	}
}
