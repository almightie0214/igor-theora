package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"modernc.org/sqlite"
)

const noticeSeed = `INSERT INTO goals(id,title,spec,seq,created_at) VALUES('g','goal','spec',100,'2026-10-17T00:00:00Z');
INSERT INTO tasks(goal_id,id,title,spec,status,seq,created_at,updated_at) VALUES('g','a','task','spec','ready',100,'2026-10-17T00:00:00Z','2026-10-17T00:00:00Z');
INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at) VALUES(1,'g','a',1,1,'implement','running','2026-10-17T00:00:00Z');`

func noticePath(t testing.TB) string {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(noticeSeed)
	if err = errors.Join(err, s.Close()); err != nil {
		t.Fatal(err)
	}
	return path
}

func openNotice(t testing.TB, path string, fn func(string, []string)) *Store {
	SetCommitNotifier(fn)
	t.Cleanup(func() { SetCommitNotifier(nil) })
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func takeNotice(t *testing.T, ch <-chan []string, want ...string) {
	select {
	case got := <-ch:
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("tables = %v, want %v", got, want)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("no commit notice")
	}
}

func noticeStage(t *testing.T, ch <-chan struct{}) {
	select {
	case <-ch:
	case <-time.After(15 * time.Second):
		t.Fatal("notice stage did not arrive")
	}
}

func noNotice(t *testing.T, ch <-chan []string) {
	select {
	case got := <-ch:
		t.Fatalf("unexpected notice %v", got)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestStoreCommitNotice(t *testing.T) {
	t.Run("close", TestStoreCloseFlushesNotice)
	t.Run("disabled", testNoticeDisabled)
	path := noticePath(t)
	ch := make(chan []string, 10)
	visible := make(chan error, 10)
	s := openNotice(t, path, func(dbPath string, tables []string) {
		ro, err := OpenReadOnly(dbPath)
		if err == nil {
			var count int
			err = ro.db.QueryRow("SELECT count(*) FROM tasks WHERE id='b'").Scan(&count)
			if err == nil && count != 1 {
				err = errors.New("committed task is not visible")
			}
			err = errors.Join(err, ro.Close())
		}
		if dbPath != path {
			err = errors.Join(err, errors.New("wrong database path"))
		}
		visible <- err
		ch <- tables
	})
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(`INSERT INTO tasks(goal_id,id,title,spec,status,created_at,updated_at) VALUES('g','b','second','spec','ready','','');
UPDATE runs SET worktree='changed' WHERE id=1;
INSERT INTO events(run_id,at,kind,payload) VALUES(1,'','note','{}');
UPDATE runs SET worktree='again' WHERE id=1;`)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	takeNotice(t, ch, "events", "runs", "tasks")
	if err := <-visible; err != nil {
		t.Fatal(err)
	}
	tx, err = s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("UPDATE goals SET title='rolled back' WHERE id='g'"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	noNotice(t, ch)
	if _, err := s.db.Exec("UPDATE goals SET title='committed' WHERE id='g'"); err != nil {
		t.Fatal(err)
	}
	takeNotice(t, ch, "goals")
	if err := <-visible; err != nil {
		t.Fatal(err)
	}
	noNotice(t, ch)
}

func testNoticeDisabled(t *testing.T) {
	path := noticePath(t)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	conn, err := s.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Raw(func(raw any) error {
		if _, ok := raw.(*changeConn); ok || s.changes != nil {
			t.Error("disabled notifier installed hooks")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	SetCommitNotifier(func(string, []string) { t.Error("read-only store notified") })
	defer SetCommitNotifier(nil)
	ro, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	readConn, err := ro.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer readConn.Close()
	if err := readConn.Raw(func(raw any) error {
		if _, ok := raw.(*changeConn); ok || ro.changes != nil {
			t.Error("read-only store installed hooks")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestStoreCommitNoticeOrder(t *testing.T) {
	path := noticePath(t)
	ch := make(chan []string, 10)
	first := make(chan struct{})
	goOn := make(chan struct{})
	s := openOrderedNotice(t, path, func(_ string, tables []string) {
		ch <- tables
		if reflect.DeepEqual(tables, []string{"tasks"}) {
			close(first)
			<-goOn
		}
	})
	defer close(goOn)
	firstConn, err := s.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := firstConn.Raw(func(raw any) error {
		returns := 0
		raw.(*changeConn).changeDriverConn.(*noticeHooks).onReturn = func() {
			returns++
			// The writer returns first, then the worker. At the worker's
			// return boundary it must already have emptied pending.
			if returns == 2 && len(s.changes.pending) != 0 {
				t.Error("worker released its connection before taking pending tables")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_, err = firstConn.ExecContext(context.Background(), "UPDATE tasks SET title='first' WHERE id='a'")
	if err := errors.Join(err, firstConn.Close()); err != nil {
		t.Fatal(err)
	}
	noticeStage(t, first)
	takeNotice(t, ch, "tasks")
	conn, err := s.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	inside := make(chan struct{})
	finish := make(chan struct{})
	defer close(finish)
	// Replace only the commit hook, retaining its pending-table move and signal.
	if err := conn.Raw(func(raw any) error {
		c := raw.(*changeConn)
		commit := c.changeDriverConn.(*noticeHooks).commit
		c.RegisterCommitHook(func() int32 {
			code := commit()
			close(inside)
			<-finish
			return code
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := conn.ExecContext(context.Background(), "UPDATE goals SET title='second' WHERE id='g'")
		result <- errors.Join(err, conn.Close())
	}()
	noticeStage(t, inside)
	goOn <- struct{}{}
	noNotice(t, ch) // The second commit is still inside SQLite, not readable yet.
	// Let the write finish before Close waits for the notification worker.
	finish <- struct{}{}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	takeNotice(t, ch, "goals")
}

type noticeConnector struct{ driver.Connector }

func (c noticeConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &noticeHooks{changeDriverConn: conn.(changeDriverConn)}, nil
}

// Interpose only to capture the real hooks installed by the production connector.
func openOrderedNotice(t *testing.T, path string, fn func(string, []string)) *Store {
	base, err := sqlite.NewConnector(path + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	c := &changes{pending: make(map[string]bool), wake: make(chan struct{}, 1),
		stop: make(chan struct{}), done: make(chan error, 1), notify: fn, path: path}
	db := sql.OpenDB(&changeConnector{noticeConnector{base}, c})
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	s := &Store{db: db, changes: c}
	go c.run(db)
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

// Observe nil registrations on the discarded physical connection, before the
// SQLite driver invalidates its native handle.
type noticeHooks struct {
	changeDriverConn
	removed  []string
	commit   sqlite.CommitHookFn
	onReturn func()
}

func (c *noticeHooks) IsValid() bool {
	if c.onReturn != nil {
		c.onReturn()
	}
	return c.changeDriverConn.IsValid()
}

func (c *noticeHooks) RegisterPreUpdateHook(fn sqlite.PreUpdateHookFn) {
	if fn == nil {
		c.removed = append(c.removed, "preupdate")
	}
	c.changeDriverConn.RegisterPreUpdateHook(fn)
}

func (c *noticeHooks) RegisterCommitHook(fn sqlite.CommitHookFn) {
	c.commit = fn
	if fn == nil {
		c.removed = append(c.removed, "commit")
	}
	c.changeDriverConn.RegisterCommitHook(fn)
}

func (c *noticeHooks) RegisterRollbackHook(fn sqlite.RollbackHookFn) {
	if fn == nil {
		c.removed = append(c.removed, "rollback")
	}
	c.changeDriverConn.RegisterRollbackHook(fn)
}

func TestStoreCommitNoticeAfterReconnect(t *testing.T) {
	path := noticePath(t)
	ch := make(chan []string, 10)
	s := openNotice(t, path, func(_ string, tables []string) { ch <- tables })
	conn, err := s.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var old *noticeHooks
	if err := conn.Raw(func(raw any) error {
		c := raw.(*changeConn)
		old = &noticeHooks{changeDriverConn: c.changeDriverConn}
		c.changeDriverConn = old
		return driver.ErrBadConn // Force database/sql to discard this connection.
	}); !errors.Is(err, driver.ErrBadConn) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(old.removed, []string{"preupdate", "commit", "rollback"}) {
		t.Fatalf("discarded connection hooks not removed: %v", old.removed)
	}
	if _, err := s.db.Exec("UPDATE tasks SET title='new connection' WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	takeNotice(t, ch, "tasks")
	conn, err = s.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var current *noticeHooks
	if err := conn.Raw(func(raw any) error {
		c := raw.(*changeConn)
		current = &noticeHooks{changeDriverConn: c.changeDriverConn}
		c.changeDriverConn = current
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(current.removed, []string{"preupdate", "commit", "rollback"}) {
		t.Fatalf("closed connection hooks not removed: %v", current.removed)
	}
}

func TestStoreCloseFlushesNotice(t *testing.T) {
	path := noticePath(t)
	ch := make(chan []string, 10)
	goOn := make(chan struct{})
	s := openNotice(t, path, func(_ string, tables []string) {
		ch <- tables
		if reflect.DeepEqual(tables, []string{"tasks"}) {
			<-goOn
		}
	})
	defer close(goOn)
	if _, err := s.db.Exec("UPDATE tasks SET title='first' WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	takeNotice(t, ch, "tasks")
	// While the worker is in its first callback, leave a second notice pending.
	// Repeated tables must coalesce, and a rollback must not remove pending data.
	for _, query := range []string{
		"UPDATE goals SET title='second' WHERE id='g'",
		"UPDATE goals SET title='third' WHERE id='g'",
		"UPDATE runs SET worktree='changed' WHERE id=1",
		"BEGIN; UPDATE tasks SET title='rolled back' WHERE id='a'; ROLLBACK",
	} {
		if _, err := s.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	// Consume the wake so only Close's explicit final flush can deliver this set.
	noticeStage(t, s.changes.wake)
	result := make(chan error, 1)
	go func() { result <- s.Close() }()
	goOn <- struct{}{}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	select {
	case tables := <-ch:
		if !reflect.DeepEqual(tables, []string{"goals", "runs"}) {
			t.Fatalf("tables = %v", tables)
		}
	default:
		t.Fatal("Close returned before final callback")
	}
	if _, err := s.db.Exec("SELECT 1"); err == nil {
		t.Fatal("Close left database open")
	}
}

func BenchmarkAppendEventCommitNotice(b *testing.B) {
	for _, enabled := range []bool{false, true} {
		name := "off"
		if enabled {
			name = "on"
		}
		b.Run(name, func(b *testing.B) {
			path := noticePath(b)
			var fn func(string, []string)
			if enabled {
				fn = func(string, []string) {}
			}
			s := openNotice(b, path, fn)
			ctx := context.Background()
			at := time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := s.AppendEvent(ctx, 1, "note", `{"text":"event"}`, at); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			if err := s.Close(); err != nil {
				b.Fatal(err)
			}
		})
	}
}
