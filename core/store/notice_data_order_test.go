package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func checkNoticeDataFailure(t *testing.T) {
	for _, state := range []string{"existing", "view"} {
		t.Run(state, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "failed.sqlite3")
			noticeDataFixture(t, path, state)
			db := writerWaitDB(t, path)
			_, err := db.Exec(`INSERT INTO briefings(id,chat_id,message_id,text,created_at) VALUES(1,1,1,'kept','2026-01-01T00:00:00Z');
    CREATE TABLE notice_blocker(id INTEGER REFERENCES briefings(id)); INSERT INTO notice_blocker VALUES(1)`)
			designError(t, err, nil)
			before := noticeDataSnapshot(t, db)
			objects := noticeObjectSnapshot(t, db)
			marks := seqRows(t, &Store{db: db}, `SELECT json_array(key,chat_id,message_id,goal_id,task_id,sent_at) FROM telegram_messages ORDER BY key`)
			s, err := Open(path)
			if err == nil {
				s.Close()
				t.Fatal("drop failure ignored")
			}
			if got := noticeObjectSnapshot(t, db); got != objects {
				t.Fatal("failed SQL changed schema", objects, got)
			}
			if got := noticeDataSnapshot(t, db); got != before {
				t.Fatal("failed SQL changed data", before, got)
			}
			if got := seqRows(t, &Store{db: db}, `SELECT json_array(key,chat_id,message_id,goal_id,task_id,sent_at) FROM telegram_messages ORDER BY key`); got != marks {
				t.Fatal("failed SQL changed marks", marks, got)
			}
			var text string
			designError(t, db.QueryRow(`SELECT text FROM briefings WHERE id=1`).Scan(&text), nil)
			if text != "kept" {
				t.Fatal("failed SQL changed briefings", text)
			}
			_, err = db.Exec(`DROP TABLE notice_blocker`)
			designError(t, err, nil)
			s, err = Open(path)
			designError(t, err, nil)
			checkNoticeDataObjects(t, s.db, true)
			designError(t, s.Close(), nil)
		})
	}
}

func noticeObjectSnapshot(t *testing.T, db *sql.DB) string {
	return seqRows(t, &Store{db: db}, `SELECT json_array(type,name,sql) FROM sqlite_master WHERE name NOT LIKE 'sqlite_%' ORDER BY type,name`)
}

func checkNoticeDataOrder(t *testing.T, first string) {
	ctx, cancel := context.WithCancel(context.Background())
	if deadline, ok := t.Deadline(); ok {
		cancel()
		ctx, cancel = context.WithDeadline(context.Background(), deadline)
	}
	defer cancel()
	path := filepath.Join(t.TempDir(), "order.sqlite3")
	noticeDataFixture(t, path, "view")
	read, proceed := make(chan struct{}), make(chan struct{})
	base := writerWaitDB(t, path)
	db := sql.OpenDB(writerWaitConnector{base: base.Driver(), dsn: writerDSN(path), afterRead: func() { close(read); <-proceed }})
	db.SetMaxOpenConns(1)
	defer db.Close()
	apply := applyOpenSchema
	if first == "prepared" {
		apply = noticePreparedApply
	}
	finished := make(chan error, 1)
	go func() { finished <- apply(db) }()
	joined := false
	defer func() {
		if !joined {
			close(proceed)
			<-finished
		}
	}()
	select {
	case <-read:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	other := writerWaitDB(t, path)
	tx, err := other.BeginTx(ctx, nil)
	if err == nil {
		tx.Rollback()
		t.Fatal("second writer entered after object read")
	}
	var coded interface{ Code() int }
	if !errors.As(err, &coded) || coded.Code()&255 != 5 {
		t.Fatal("expected SQLITE_BUSY", err)
	}
	close(proceed)
	select {
	case err := <-finished:
		joined = true
		designError(t, err, nil)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// After the competing decision, each installer re-reads under its own lock.
	if first == "prepared" {
		designError(t, applyOpenSchema(other), nil)
	} else {
		designError(t, noticePreparedApply(other), nil)
	}
	checkNoticeDataObjects(t, other, true)
}
