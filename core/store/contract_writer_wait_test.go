package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestWriterWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	if deadline, ok := t.Deadline(); ok {
		cancel()
		ctx, cancel = context.WithDeadline(context.Background(), deadline)
	}
	defer cancel()
	for _, scenario := range []struct {
		name  string
		check func(*testing.T, context.Context)
	}{
		{"interleaved writer", checkWriterInterleaving},
		{"latest committed dependencies", checkWriterLatestState},
		{"read-only queries during write", checkWriterReaders},
	} {
		t.Run(scenario.name, func(t *testing.T) { scenario.check(t, ctx) })
	}
}

func checkWriterInterleaving(t *testing.T, ctx context.Context) {
	s, path := newExecutionStore(t)
	ref := addTasks(t, s)
	other := writerWaitDB(t, path)
	task, err := s.Task(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	transition, err := graph.Next(task, graph.Event{Kind: graph.AttemptStarted})
	if err != nil {
		t.Fatal(err)
	}
	const write = "UPDATE tasks SET title='other commit' WHERE goal_id='g' AND id='b'"
	var attempted bool
	var interleaved error
	wrapWriterWait(t, s, path, nil, func() {
		attempted = true
		_, interleaved = other.ExecContext(ctx, write)
	})
	transitionErr := s.ApplyTransition(ctx, ref, transition, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if transitionErr != nil {
		t.Fatalf("transition after competing write: %v (competitor: %v)", transitionErr, interleaved)
	}
	var coded interface{ Code() int }
	if !attempted || !errors.As(interleaved, &coded) || coded.Code()&255 != 5 {
		t.Fatalf("competing write must be SQLITE_BUSY: attempted=%t, error=%v", attempted, interleaved)
	}
	if _, err := other.ExecContext(ctx, write); err != nil {
		t.Fatalf("write after transition commit: %v", err)
	}
	var status, title string
	if err := other.QueryRowContext(ctx, "SELECT status FROM tasks WHERE goal_id='g' AND id='a'").Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := other.QueryRowContext(ctx, "SELECT title FROM tasks WHERE goal_id='g' AND id='b'").Scan(&title); err != nil {
		t.Fatal(err)
	}
	if status != string(graph.Running) || title != "other commit" {
		t.Fatalf("durable writes: status=%q title=%q", status, title)
	}
}

func checkWriterLatestState(t *testing.T, ctx context.Context) {
	s, path := newExecutionStore(t)
	addTasks(t, s)
	other := writerWaitDB(t, path)
	writer, err := other.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback()
	if _, err := writer.ExecContext(ctx, "UPDATE tasks SET status='done' WHERE goal_id='g' AND id='a'"); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	wrapWriterWait(t, s, path, func() { close(started) }, nil)
	finished := make(chan error, 1)
	ref := graph.TaskRef{GoalID: "g", ID: "b"}
	workerCtx, cancel := context.WithCancel(ctx)
	joined := false
	go func() {
		finished <- s.ApplyTransition(workerCtx, ref, graph.Transition{From: graph.Pending, To: graph.ReadyStatus}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	}()
	defer func() {
		cancel()
		writer.Rollback()
		if !joined {
			<-finished
		}
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := writer.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		joined = true
		if err != nil {
			t.Fatalf("transition after dependency commit: %v", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	task, err := s.Task(ctx, ref)
	if err != nil || task.Status != graph.ReadyStatus {
		t.Fatalf("latest dependency state not applied: %+v, %v", task, err)
	}
}

func checkWriterReaders(t *testing.T, ctx context.Context) {
	s, path := newExecutionStore(t)
	addTasks(t, s)
	chatID, _, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "committed title"}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	other := writerWaitDB(t, path)
	writer, err := other.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback()
	if _, err := writer.ExecContext(ctx, "UPDATE design_chats SET title='pending title' WHERE id=?", chatID); err != nil {
		t.Fatal(err)
	}
	chat, turns, err := s.DesignChat(ctx, chatID)
	if err != nil || chat.Title != "committed title" || len(turns) != 1 {
		t.Fatalf("design query during write: %+v, turns=%d, %v", chat, len(turns), err)
	}
	if err := s.CheckExecution(ctx, ExecutionRequest{Scope: "project", Action: "start"}); err != nil {
		t.Fatalf("execution check during write: %v", err)
	}
}

func writerWaitDB(t *testing.T, path string) *sql.DB {
	db, err := sql.Open("sqlite", writerDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := db.Exec("PRAGMA busy_timeout=0"); err != nil {
		t.Fatal(err)
	}
	return db
}

func wrapWriterWait(t *testing.T, s *Store, path string, beforeBegin, afterRead func()) *int {
	statements := new(int)
	db := sql.OpenDB(writerWaitConnector{base: s.db.Driver(), dsn: writerDSN(path), beforeBegin: beforeBegin, afterRead: afterRead, statements: statements})
	db.SetMaxOpenConns(1)
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	s.db = db
	return statements
}

type writerWaitConnector struct {
	base                   driver.Driver
	dsn                    string
	beforeBegin, afterRead func()
	statements             *int
}

func (c writerWaitConnector) Driver() driver.Driver { return c.base }

func (c writerWaitConnector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.base.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	return &writerWaitConnection{Conn: conn, beforeBegin: c.beforeBegin, afterRead: c.afterRead, statements: c.statements}, nil
}

type writerWaitConnection struct {
	driver.Conn
	beforeBegin, afterRead func()
	statements             *int
}

func (c *writerWaitConnection) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if call := c.beforeBegin; call != nil {
		c.beforeBegin = nil
		call()
	}
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
}

func (c *writerWaitConnection) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if c.statements != nil {
		*c.statements++
	}
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c *writerWaitConnection) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if c.statements != nil {
		*c.statements++
	}
	rows, err := c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
	if err != nil {
		return nil, err
	}
	if call := c.afterRead; call != nil {
		c.afterRead = nil
		return &writerWaitRows{Rows: rows, afterRead: call}, nil
	}
	return rows, nil
}

type writerWaitRows struct {
	driver.Rows
	afterRead func()
}

func (r *writerWaitRows) Close() error {
	err := r.Rows.Close()
	if call := r.afterRead; call != nil {
		r.afterRead = nil
		call()
	}
	return err
}
