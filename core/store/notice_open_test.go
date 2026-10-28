package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestNoticeOpen(t *testing.T) {
	for _, state := range []string{"initial", "existing", "view", "table"} {
		t.Run(state, func(t *testing.T) { checkNoticeOpen(t, state) })
	}
	t.Run("installation rollback", checkNoticeOpenFailure)
	for _, first := range []string{"open", "table"} {
		t.Run(first+" first", func(t *testing.T) { checkNoticeOpenOrder(t, first) })
	}
}

func noticeOpenFixture(t *testing.T, path, state string) {
	if state == "initial" {
		return
	}
	db := writerWaitDB(t, path)
	_, err := db.Exec(schema)
	designError(t, err, nil)
	definition := noticeSchema
	start, end := strings.Index(definition, "CREATE VIEW"), strings.Index(definition, "CREATE TABLE IF NOT EXISTS briefings")
	switch state {
	case "existing":
		definition = definition[:start] + definition[end:]
	case "view":
		definition = strings.Replace(definition, "kind IN ('newchat','delivery')", "kind='newchat'", 1)
	case "table":
		definition = `CREATE TABLE chat_marks (key TEXT PRIMARY KEY, goal_id TEXT, task_id TEXT, at TEXT NOT NULL);`
	}
	_, err = db.Exec(definition)
	designError(t, err, nil)
	noticeSeedMarks(t, db, state == "table")
	_, err = db.Exec(`INSERT INTO design_chats(id,title,created_at,updated_at) VALUES(71,'kept chat','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z');
	 INSERT INTO design_turns(id,chat_id,text,request_id,created_at) VALUES(72,71,'known source','forward:src:1:2:dst','2026-01-01T00:00:00Z'),(73,71,'unknown source','newchat:8:9','2026-01-01T00:00:00Z')`)
	designError(t, err, nil)
}

func noticeSeedMarks(t *testing.T, db *sql.DB, table bool) {
	query := `INSERT INTO telegram_messages(key,chat_id,message_id,goal_id,task_id,sent_at) VALUES(?,0,0,'g','t',?)`
	if table {
		query = `INSERT INTO chat_marks(key,goal_id,task_id,at) VALUES(?,'g','t',?)`
	}
	for _, key := range []string{"newchat:1:2", "forward:src:1:2:dst", "handover:g/t:1", "handover-chat:71", "handover-told:71", "delivery:71:72"} {
		_, err := db.Exec(query, key, timestamp(designAt()))
		designError(t, err, nil)
	}
}

func checkNoticeOpen(t *testing.T, state string) {
	path := filepath.Join(t.TempDir(), "open.sqlite3")
	noticeOpenFixture(t, path, state)
	s, err := Open(path)
	designError(t, err, nil)
	if state == "initial" {
		noticeSeedMarks(t, s.db, false)
	}
	checkNoticeObjects(t, s.db, state == "table")
	checkNoticeMarks(t, s)
	if state != "table" {
		checkNoticeViewKeys(t, s)
	}
	designError(t, s.Close(), nil)

	// A new connection must support ordinary writes, not merely inspect the final schema.
	s, err = Open(path)
	designError(t, err, nil)
	ctx, at := context.Background(), designAt()
	chat, turn, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "ordinary input", ScopeMode: "sandbox"}, at)
	designError(t, err, nil)
	designError(t, s.SaveChatMark(ctx, "handover-chat:900", graph.TaskRef{GoalID: "written", ID: "fresh"}, at), nil)
	target, source, err := s.AddTopicChat(ctx, chat, turn, false, DesignTurnInput{Text: "new source", ScopeMode: "sandbox"}, at)
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	checkNoticeObjects(t, s.db, state == "table")
	checkNoticeMarks(t, s)
	checkNoticeWritten(t, s, chat, turn, target, source)
	if state != "initial" {
		for id, text := range map[int64]string{72: "known source", 73: "unknown source"} {
			got, err := s.DesignTurn(ctx, id)
			if err != nil || got.ChatID != 71 || got.Text != text {
				t.Fatal("past input changed", got, err)
			}
		}
	}
}

func checkNoticeWritten(t *testing.T, s *Store, chat, turn, target, source int64) {
	ctx, at := context.Background(), designAt()
	for _, row := range []struct {
		chat, turn int64
		text       string
		source     bool
	}{{chat, turn, "ordinary input", false}, {target, source, "new source", true}} {
		got, err := s.DesignTurn(ctx, row.turn)
		if err != nil || got.ChatID != row.chat || got.Text != row.text {
			t.Fatal("new connection lost input", got, err)
		}
		found, err := s.HasChatMark(ctx, fmt.Sprintf("delivery:%d:%d", row.chat, row.turn))
		if err != nil || found != row.source {
			t.Fatal("source changed", row, found, err)
		}
	}
	var goal, task, saved string
	err := s.db.QueryRow(`SELECT goal_id,task_id,at FROM chat_marks WHERE key='handover-chat:900'`).Scan(&goal, &task, &saved)
	if err != nil || goal != "written" || task != "fresh" || saved != timestamp(at) {
		t.Fatal("fresh mark metadata changed", goal, task, saved, err)
	}
}

func checkNoticeViewKeys(t *testing.T, s *Store) {
	ctx, at := context.Background(), designAt()
	for _, key := range []string{"delivery:0:2", "delivery:1:02", "delivery:1:2:3"} {
		if err := s.SaveChatMark(ctx, key, graph.TaskRef{}, at); err == nil {
			t.Fatal("invalid source accepted", key)
		}
		var count int
		designError(t, s.db.QueryRow(`SELECT count(*) FROM telegram_messages WHERE key=?`, key).Scan(&count), nil)
		if count != 0 {
			t.Fatal("rejected source left a record", key)
		}
	}
	for _, row := range []struct {
		key  string
		chat int
	}{{"delivery:71:074", 0}, {"delivery:71:75", 71}} {
		_, err := s.db.Exec(`INSERT INTO telegram_messages VALUES(?,?,0,'g','t',?)`, row.key, row.chat, timestamp(at))
		designError(t, err, nil)
		found, err := s.HasChatMark(ctx, row.key)
		if err != nil || found {
			t.Fatal("non-source exposed", row, found, err)
		}
	}
}

func checkNoticeMarks(t *testing.T, s *Store) {
	for _, key := range []string{"newchat:1:2", "forward:src:1:2:dst", "handover:g/t:1", "handover-chat:71", "handover-told:71", "delivery:71:72"} {
		var goal, task, at string
		err := s.db.QueryRow(`SELECT goal_id,task_id,at FROM chat_marks WHERE key=?`, key).Scan(&goal, &task, &at)
		if err != nil || goal != "g" || task != "t" || at != timestamp(designAt()) {
			t.Fatal("mark metadata changed", key, goal, task, at, err)
		}
	}
	found, err := s.HasChatMark(context.Background(), "delivery:71:73")
	if err != nil || found {
		t.Fatal("unknown past input gained source", found, err)
	}
}

func checkNoticeObjects(t *testing.T, db *sql.DB, table bool) {
	wantType, wantObjects, wantRows := "view", 3, 2
	if table {
		wantType, wantObjects, wantRows = "table", 0, 0
	}
	var kind string
	err := db.QueryRow(`SELECT type FROM sqlite_master WHERE name='chat_marks'`).Scan(&kind)
	if err != nil || kind != wantType {
		t.Fatal("wrong chat_marks object", kind, err)
	}
	var objects, rows int
	err = db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name IN ('telegram_messages','briefings','chat_marks_insert')`).Scan(&objects)
	designError(t, err, nil)
	err = db.QueryRow(`SELECT (SELECT count(*) FROM goals WHERE id='theora-briefer')+(SELECT count(*) FROM tasks WHERE goal_id='theora-briefer')`).Scan(&rows)
	if err != nil || objects != wantObjects || rows != wantRows {
		t.Fatal("dedicated installation state", objects, rows, err)
	}
}

func checkNoticeOpenFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "failure.sqlite3")
	noticeOpenFixture(t, path, "view")
	db := writerWaitDB(t, path)
	var before string
	designError(t, db.QueryRow(`SELECT sql FROM sqlite_master WHERE name='chat_marks'`).Scan(&before), nil)
	_, err := db.Exec(`DROP TABLE briefings; CREATE TRIGGER reject_brief_task BEFORE INSERT ON tasks WHEN NEW.goal_id='theora-briefer' BEGIN SELECT RAISE(ABORT,'brief task rejected'); END`)
	designError(t, err, nil)
	s, err := Open(path)
	if err == nil {
		s.Close()
		t.Fatal("installation failure ignored")
	}
	var after string
	designError(t, db.QueryRow(`SELECT sql FROM sqlite_master WHERE name='chat_marks'`).Scan(&after), nil)
	var goals, marks, tables int
	designError(t, db.QueryRow(`SELECT count(*) FROM goals WHERE id='theora-briefer'`).Scan(&goals), nil)
	designError(t, db.QueryRow(`SELECT count(*) FROM telegram_messages`).Scan(&marks), nil)
	designError(t, db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='briefings'`).Scan(&tables), nil)
	if before != after || goals != 0 || marks != 6 || tables != 0 {
		t.Fatal("failed installation did not roll back", before, after, goals, marks, tables)
	}
}

// Only the fixture performs the physical change; Open must never perform it.
const noticeTableChange = `CREATE TABLE chat_marks_next (key TEXT PRIMARY KEY, goal_id TEXT, task_id TEXT, at TEXT NOT NULL);
 INSERT INTO chat_marks_next SELECT key,goal_id,task_id,at FROM chat_marks;
 DROP TRIGGER chat_marks_insert; DROP VIEW chat_marks;
 ALTER TABLE chat_marks_next RENAME TO chat_marks;
 DROP TABLE telegram_messages; DROP TABLE briefings;
 DELETE FROM tasks WHERE goal_id='theora-briefer'; DELETE FROM goals WHERE id='theora-briefer';`

func checkNoticeOpenOrder(t *testing.T, first string) {
	ctx, cancel := context.WithCancel(context.Background())
	if deadline, ok := t.Deadline(); ok {
		cancel()
		ctx, cancel = context.WithDeadline(context.Background(), deadline)
	}
	defer cancel()
	path := filepath.Join(t.TempDir(), "order.sqlite3")
	noticeOpenFixture(t, path, "view")
	s, err := Open(path)
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	other := writerWaitDB(t, path)
	if first == "open" {
		checkNoticeOpenFirst(t, ctx, path, other)
	} else {
		checkNoticeTableFirst(t, ctx, path, other)
	}
	checkNoticeObjects(t, other, true)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	checkNoticeObjects(t, s.db, true)
	checkNoticeMarks(t, s)
}

func noticeSchemaDB(t *testing.T, path string, beforeBegin, afterRead func()) *sql.DB {
	base := writerWaitDB(t, path)
	db := sql.OpenDB(writerWaitConnector{base: base.Driver(), dsn: writerDSN(path), beforeBegin: beforeBegin, afterRead: afterRead})
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

func checkNoticeOpenFirst(t *testing.T, ctx context.Context, path string, other *sql.DB) {
	read, proceed := make(chan struct{}), make(chan struct{})
	db := noticeSchemaDB(t, path, nil, func() { close(read); <-proceed })
	finished := make(chan error, 1)
	go func() { finished <- applyOpenSchema(db) }()
	joined := false
	defer func() {
		if !joined {
			close(proceed)
			designError(t, <-finished, nil)
		}
	}()
	select {
	case <-read:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	tx, err := other.BeginTx(ctx, nil)
	if err == nil {
		tx.Rollback()
		t.Fatal("TABLE transition acquired writer after Open's object read")
	}
	var coded interface{ Code() int }
	if !errors.As(err, &coded) || coded.Code()&255 != 5 {
		t.Fatal("expected competing writer SQLITE_BUSY", err)
	}
	// Complete installation before letting the second transaction change the object.
	close(proceed)
	err = <-finished
	joined = true
	designError(t, err, nil)
	tx, err = other.BeginTx(ctx, nil)
	designError(t, err, nil)
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, noticeTableChange)
	designError(t, err, nil)
	designError(t, tx.Commit(), nil)
}

func checkNoticeTableFirst(t *testing.T, ctx context.Context, path string, other *sql.DB) {
	tx, err := other.BeginTx(ctx, nil)
	designError(t, err, nil)
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, noticeTableChange)
	designError(t, err, nil)
	started := make(chan struct{})
	db := noticeSchemaDB(t, path, func() { close(started) }, nil)
	finished := make(chan error, 1)
	go func() { finished <- applyOpenSchema(db) }()
	joined := false
	defer func() {
		tx.Rollback()
		if !joined {
			<-finished
		}
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	designError(t, tx.Commit(), nil)
	select {
	case err := <-finished:
		joined = true
		designError(t, err, nil)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
