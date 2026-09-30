package flow

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestShutdownDrainsTransactionAndKeepsDatabaseBorrowed(t *testing.T) {
	r, q := settlementFixture(t)
	entered, release := make(chan struct{}), make(chan struct{})
	transaction := make(chan error, 1)
	go func() {
		transaction <- r.store.write(context.Background(), func(*sql.Tx) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered
	stopped := make(chan struct{})
	go func() { r.Shutdown(); close(stopped) }()
	select {
	case <-stopped:
		t.Error("shutdown returned with an admitted transaction")
	default:
	}
	close(release)
	if err := <-transaction; err != nil {
		t.Fatal(err)
	}
	<-stopped
	r.Shutdown()
	if err := r.store.db.Ping(); err != nil {
		t.Fatal("Flow closed borrowed DB", err)
	}
	if _, err := r.Settle(context.Background(), successResult(q)); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatal(err)
	}
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_execution_records WHERE id=?", q.RunID).Scan(&state); err != nil || state != "running" {
		t.Fatal(state, err)
	}
}
