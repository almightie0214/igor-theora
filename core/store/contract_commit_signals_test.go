package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestCommitSignals(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	seed, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	addTasks(t, seed)
	if err := seed.Close(); err != nil {
		t.Fatal(err)
	}
	notices := make(chan []string, 16)
	observed := make(chan error, 16)
	SetCommitNotifier(func(p string, tables []string) {
		// Open's statistics writes are not application changes in this fixture.
		tables = slices.DeleteFunc(tables, func(table string) bool { return table == "sqlite_stat1" })
		if len(tables) == 0 {
			return
		}
		observed <- visibleNotice(p)
		notices <- tables
	})
	defer SetCommitNotifier(nil)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	commitNoticeChanges(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	if deadline, ok := t.Deadline(); ok {
		cancel()
		ctx, cancel = context.WithDeadline(context.Background(), deadline)
	}
	defer cancel()
	select {
	case tables := <-notices:
		if !reflect.DeepEqual(tables, []string{"tasks"}) {
			t.Fatal(tables)
		}
		if err := <-observed; err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	checkNoticeShutdown(t, s, ctx, notices, observed)
}

func checkNoticeShutdown(t *testing.T, s *Store, ctx context.Context, notices chan []string, observed <-chan error) {
	// Discarding a pooled connection must install hooks on its replacement.
	conn, err := s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Raw(func(any) error { return driver.ErrBadConn }); !errors.Is(err, driver.ErrBadConn) {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil && !errors.Is(err, sql.ErrConnDone) {
		t.Fatal(err)
	}
	// Close joins the notifier, so a finite drain proves rollback emitted no goal notice.
	if _, err := s.db.Exec("UPDATE tasks SET spec='last commit' WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	close(notices)
	flushed := 0
	for tables := range notices {
		flushed++
		if !slices.Equal(tables, []string{"tasks"}) {
			t.Fatal(tables)
		}
		if err := <-observed; err != nil {
			t.Fatal(err)
		}
	}
	if flushed == 0 {
		t.Fatal("close lost the final commit notice after connection replacement")
	}
}

func visibleNotice(path string) error {
	ro, err := OpenReadOnly(path)
	if err != nil {
		return err
	}
	var title string
	err = ro.db.QueryRow("SELECT title FROM tasks WHERE id='a'").Scan(&title)
	if title != "committed" {
		err = errors.Join(err, errors.New("notice preceded visible commit"))
	}
	return errors.Join(err, ro.Close())
}

func commitNoticeChanges(t *testing.T, s *Store) {
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("UPDATE goals SET title='rolled back'"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	tx, err = s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("UPDATE tasks SET title='committed' WHERE id='a'; UPDATE tasks SET spec='changed' WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}
