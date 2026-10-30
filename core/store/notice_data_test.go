package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func TestNoticeDataChange(t *testing.T) {
	for _, state := range []string{"initial", "existing", "view", "table"} {
		t.Run(state, func(t *testing.T) { checkNoticeDataChange(t, state) })
	}
	t.Run("SQL rollback", checkNoticeDataFailure)
	for _, first := range []string{"prepared", "final"} {
		t.Run(first+" lock first", func(t *testing.T) { checkNoticeDataOrder(t, first) })
	}
}

func noticeDataFixture(t *testing.T, path, state string) ([][2]int64, string) {
	if state == "initial" {
		return nil, ""
	}
	s := noticePreparedOpen(t, path)
	designError(t, ensureDisplayColumns(s.db), nil)
	_, err := s.db.Exec(`ALTER TABLE goals ADD COLUMN related_goals TEXT NOT NULL DEFAULT '[]'`)
	designError(t, err, nil)
	designError(t, ensurePauseReason(s.db), nil)
	designError(t, ensureModelUsage(s.db), nil)
	ctx, at := context.Background(), designAt()
	for _, key := range []string{"newchat:1:2", "forward:src:1:2:dst", "handover:g/t:1", "handover-chat:71", "handover-told:71", "delivery:71:72"} {
		designError(t, s.SaveChatMark(ctx, key, graph.TaskRef{GoalID: "g", ID: "t"}, at), nil)
	}
	_, err = s.db.Exec(`INSERT INTO goals(id,title,spec,seq,created_at) VALUES('g','kept goal','spec',20,'2026-01-01T00:00:00Z');
 INSERT INTO tasks(goal_id,id,title,spec,status,seq,created_at,updated_at) VALUES('g','t','task','spec','ready',21,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z');
 UPDATE goals SET seq=11 WHERE id='theora-briefer'; UPDATE tasks SET seq=12 WHERE goal_id='theora-briefer';
 INSERT INTO runs(id,goal_id,task_id,attempt,round,stage,status,started_at,input_tokens,output_tokens) VALUES(91,'theora-briefer','briefer',0,1,'brief','succeeded','2026-01-01T00:00:00Z',123,45);
 INSERT INTO events(seq,run_id,at,kind,payload) VALUES(92,91,'2026-01-01T00:00:00Z','note','{"kept":true}');
 INSERT INTO model_usage VALUES('fixture/model',2,123,12,45);
 INSERT INTO design_chats(id,kind,title,draft,checkpoint,created_at,updated_at) VALUES(71,'telegram','kept title','kept draft','{"summary":"kept"}','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z');
 INSERT INTO design_turns(id,chat_id,text,request_id,created_at) VALUES(72,71,'known source','forward:src:1:2:dst','2026-01-01T00:00:00Z'),(73,71,'unknown source','newchat:8:9','2026-01-01T00:00:00Z'),(74,71,'handover','handover:g/t:1','2026-01-01T00:00:00Z');
 INSERT INTO design_drafts(chat_id,id,title,revision,body,updated_at) VALUES(71,'d','draft',3,'kept body','2026-01-01T00:00:00Z');
 INSERT INTO design_attachments(turn_id,name,mime,size,data) VALUES(72,'kept.txt','text/plain',4,x'6b657074');
 UPDATE sqlite_sequence SET seq=150 WHERE name='design_turns'`)
	designError(t, err, nil)
	sources := make([][2]int64, 0)
	for _, tainted := range []bool{false, true} {
		chat, turn, err := s.AddTopicChat(ctx, 71, 72+int64(len(sources)), tainted, DesignTurnInput{Text: "actual topic", ScopeMode: "sandbox"}, at)
		designError(t, err, nil)
		sources = append(sources, [2]int64{chat, turn})
	}
	for _, keep := range []bool{false, true} {
		key := fmt.Sprintf("forward:src:71:%d:dst", len(sources)+80)
		chat, turn, err := s.AddForwardChat(ctx, key, DesignTurnInput{Text: "actual forward", ScopeMode: "sandbox"}, at, keep)
		designError(t, err, nil)
		sources = append(sources, [2]int64{chat, turn})
	}
	deleted, _, err := s.AddTopicChat(ctx, 31, 32, false, DesignTurnInput{Text: "deleted topic", ScopeMode: "sandbox"}, at)
	designError(t, err, nil)
	designError(t, s.DeleteDesignChat(ctx, deleted), nil)
	_, err = s.db.Exec(`UPDATE telegram_messages SET goal_id=NULL,task_id=NULL WHERE key=?`, fmt.Sprintf("delivery:%d:%d", sources[0][0], sources[0][1]))
	designError(t, err, nil)
	noticeExcludedRows(t, s.db)
	marks := seqRows(t, s, `SELECT json_array(key,goal_id,task_id,at) FROM chat_marks ORDER BY key`)
	if state == "existing" || state == "view" {
		_, err = s.db.Exec(`DROP TRIGGER chat_marks_insert; DROP VIEW chat_marks`)
		designError(t, err, nil)
		if state == "view" {
			_, err = s.db.Exec(strings.Replace(noticeSchema, "kind IN ('newchat','delivery')", "kind='newchat'", 1))
		}
	} else if state == "table" {
		_, err = s.db.Exec(`CREATE TABLE marks_next (key TEXT PRIMARY KEY,goal_id TEXT,task_id TEXT,at TEXT NOT NULL);
   INSERT INTO marks_next SELECT * FROM chat_marks; DROP TRIGGER chat_marks_insert; DROP VIEW chat_marks;
   ALTER TABLE marks_next RENAME TO chat_marks; DROP TABLE telegram_messages; DROP TABLE briefings;`)
	}
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	return sources, marks
}

func noticeExcludedRows(t *testing.T, db *sql.DB) {
	for _, row := range []struct {
		key           string
		chat, message int
	}{
		{"newchat:0:2", 0, 0}, {"newchat:1:abc", 0, 0}, {"delivery:0:2", 0, 0}, {"delivery:1:02", 0, 0}, {"delivery:1:2:3", 0, 0},
		{"forward:src:1:2", 0, 0}, {"handover:g/:1", 0, 0}, {"handover-chat:0", 0, 0}, {"handover-told:-1", 0, 0},
		{"assistant-out:4", 0, 0}, {`newchat:1\:2`, 0, 0}, {"handover-chat:42", 42, 0}, {"handover-told:42", 0, 42}, {"delivery:71:75", 71, 1},
	} {
		_, err := db.Exec(`INSERT INTO telegram_messages VALUES(?,?,?,'g','t',?)`, row.key, row.chat, row.message, timestamp(designAt()))
		designError(t, err, nil)
	}
}

func checkNoticeDataChange(t *testing.T, state string) {
	ctx, at := context.Background(), designAt()
	path := filepath.Join(t.TempDir(), "data.sqlite3")
	sources, marks := noticeDataFixture(t, path, state)
	var before, counters string
	if state != "initial" {
		db := writerWaitDB(t, path)
		before = noticeDataSnapshot(t, db)
		counters = seqRows(t, &Store{db: db}, `SELECT json_array(name,seq) FROM sqlite_sequence WHERE name IN ('runs','events','design_chats','design_turns') ORDER BY name`)
	}
	// This API connection is already open when another connection converts the VIEW.
	var prior *Store
	if state == "view" {
		prior = &Store{db: writerWaitDB(t, path)}
		found, err := prior.HasChatMark(ctx, "newchat:1:2")
		if err != nil || !found {
			t.Fatal("pre-conversion API read failed", found, err)
		}
	}
	s, err := Open(path)
	designError(t, err, nil)
	t.Cleanup(func() { s.Close() })
	checkNoticeDataObjects(t, s.db, state != "initial")
	if state != "initial" {
		if after := noticeDataSnapshot(t, s.db); after != before {
			t.Fatal("existing data changed", before, after)
		}
		if got := seqRows(t, s, `SELECT json_array(name,seq) FROM sqlite_sequence WHERE name IN ('runs','events','design_chats','design_turns') ORDER BY name`); got != counters {
			t.Fatal("sequence counters changed", counters, got)
		}
		checkNoticeDataMarks(t, s, sources)
		if got := seqRows(t, s, `SELECT json_array(key,goal_id,task_id,at) FROM chat_marks ORDER BY key`); got != marks {
			t.Fatal("projection and direct transfer differ", marks, got)
		}
	}
	if prior != nil {
		found, err := prior.HasChatMark(ctx, "delivery:71:72")
		if err != nil || !found {
			t.Fatal("open connection lost source", found, err)
		}
		designError(t, prior.SaveChatMark(ctx, "handover-told:777", graph.TaskRef{GoalID: "prior", ID: "api"}, at), nil)
		designError(t, prior.Close(), nil)
	}
	checkNoticeDataKeys(t, s)
	if state != "initial" {
		checkNoticeDataDeletion(t, s)
	}
	designError(t, s.Close(), nil)
	checkNoticeDataCycle(t, path, state, sources, before)
}

func checkNoticeDataCycle(t *testing.T, path, state string, sources [][2]int64, before string) {
	ctx, at := context.Background(), designAt()
	// New connection through the frozen prepared installer, ordinary API writes,
	// close, then final Open: this is not an execution of an older binary.
	prepared := noticePreparedOpen(t, path)
	checkNoticeDataObjects(t, prepared.db, state != "initial")
	chat, turn, err := prepared.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "ordinary input", ScopeMode: "sandbox"}, at)
	designError(t, err, nil)
	target, source, err := prepared.AddTopicChat(ctx, chat, turn, false, DesignTurnInput{Text: "new source", ScopeMode: "sandbox"}, at)
	designError(t, err, nil)
	designError(t, prepared.SaveChatMark(ctx, "handover-chat:900", graph.TaskRef{GoalID: "written", ID: "fresh"}, at), nil)
	designError(t, prepared.Close(), nil)
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	checkNoticeDataObjects(t, s.db, state != "initial")
	checkNoticeWritten(t, s, chat, turn, target, source)
	if state == "view" {
		checkNoticeMarkMetadata(t, s, "handover-told:777", "prior", "api")
	}
	if state != "initial" {
		checkNoticeDataMarks(t, s, sources)
		if got := noticeDataSnapshot(t, s.db); got != before {
			t.Fatal("cross-version reopen changed existing data", before, got)
		}
		if chat <= 75 || turn <= 154 {
			t.Fatal("sequence numbers reused", chat, turn)
		}
	}
}

func checkNoticeDataObjects(t *testing.T, db *sql.DB, past bool) {
	var kind string
	designError(t, db.QueryRow(`SELECT type FROM sqlite_master WHERE name='chat_marks'`).Scan(&kind), nil)
	var objects, rows int
	designError(t, db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name IN ('telegram_messages','briefings','chat_marks_insert')`).Scan(&objects), nil)
	designError(t, db.QueryRow(`SELECT (SELECT count(*) FROM goals WHERE id='theora-briefer')+(SELECT count(*) FROM tasks WHERE goal_id='theora-briefer')`).Scan(&rows), nil)
	want := 0
	if past {
		want = 2
	}
	if kind != "table" || objects != 0 || rows != want {
		t.Fatal("wrong final objects", kind, objects, rows, want)
	}
}

func checkNoticeDataMarks(t *testing.T, s *Store, sources [][2]int64) {
	ctx := context.Background()
	for _, key := range []string{"newchat:1:2", "forward:src:1:2:dst", "handover:g/t:1", "handover-chat:71", "handover-told:71", "delivery:71:72"} {
		checkNoticeMarkMetadata(t, s, key, "g", "t")
	}
	keys, err := s.HandoverKeys(ctx, graph.TaskRef{GoalID: "g", ID: "t"})
	if err != nil || !reflect.DeepEqual(keys, []string{"handover:g/t:1"}) {
		t.Fatal("ownership input lost", keys, err)
	}
	for _, key := range []string{"delivery:71:73", "delivery:71:75", "handover-chat:42", "handover-told:42", "newchat:0:2", "delivery:1:02"} {
		found, err := s.HasChatMark(ctx, key)
		if err != nil || found {
			t.Fatal("invalid or unknown source promoted", key, found, err)
		}
	}
	checkNoticeSources(t, s, sources)
}

func checkNoticeSources(t *testing.T, s *Store, sources [][2]int64) {
	notices, err := s.DesignNotices(context.Background())
	designError(t, err, nil)
	for i, pair := range sources {
		var goal, task sql.NullString
		var at string
		err := s.db.QueryRow(`SELECT goal_id,task_id,at FROM chat_marks WHERE key=?`, fmt.Sprintf("delivery:%d:%d", pair[0], pair[1])).Scan(&goal, &task, &at)
		if err != nil || goal.Valid != (i != 0) || task.Valid != (i != 0) || goal.String != "" || task.String != "" || at != timestamp(designAt()) {
			t.Fatal("actual source metadata changed", pair, goal, task, at, err)
		}
		found := false
		for _, n := range notices {
			found = found || n.ChatID == pair[0] && n.Key == fmt.Sprintf("delivery:%d", pair[1])
		}
		if !found {
			t.Fatal("actual source lost", pair, notices)
		}
	}
}

func checkNoticeWritten(t *testing.T, s *Store, chat, turn, target, source int64) {
	for _, row := range []struct {
		chat, turn int64
		text       string
		source     bool
	}{{chat, turn, "ordinary input", false}, {target, source, "new source", true}} {
		got, err := s.DesignTurn(context.Background(), row.turn)
		if err != nil || got.ChatID != row.chat || got.Text != row.text {
			t.Fatal("new connection lost input", got, err)
		}
		found, err := s.HasChatMark(context.Background(), fmt.Sprintf("delivery:%d:%d", row.chat, row.turn))
		if err != nil || found != row.source {
			t.Fatal("new source changed", row, found, err)
		}
	}
	checkNoticeMarkMetadata(t, s, "handover-chat:900", "written", "fresh")
	checkNoticeMarkMetadata(t, s, fmt.Sprintf("delivery:%d:%d", target, source), "", "")
}

func checkNoticeMarkMetadata(t *testing.T, s *Store, key, wantGoal, wantTask string) {
	var goal, task, at string
	err := s.db.QueryRow(`SELECT goal_id,task_id,at FROM chat_marks WHERE key=?`, key).Scan(&goal, &task, &at)
	if err != nil || goal != wantGoal || task != wantTask || at != timestamp(designAt()) {
		t.Fatal("metadata changed", key, goal, task, at, err)
	}
}

func checkNoticeDataKeys(t *testing.T, s *Store) {
	for _, key := range []string{"delivery:0:2", "delivery:1:02", "delivery:1:2:3", "newchat:1:abc", "forward:src:1:2", "handover:g/:1", "handover-chat:0", "handover-told:-1", "unknown:1"} {
		_, err := s.db.Exec(`INSERT INTO chat_marks(key,at) VALUES(?,?)`, key, timestamp(designAt()))
		if err == nil {
			t.Fatal("invalid plain insert accepted", key)
		}
		found, err := s.HasChatMark(context.Background(), key)
		if err != nil || found {
			t.Fatal("invalid insert left record", key, found, err)
		}
	}
}

func checkNoticeDataDeletion(t *testing.T, s *Store) {
	ctx, at := context.Background(), designAt()
	_, _, err := s.AddTopicChat(ctx, 31, 32, false, DesignTurnInput{Text: "must not recreate", ScopeMode: "sandbox"}, at)
	if !errors.Is(err, ErrForwardDeleted) {
		t.Fatal("deletion mark lost", err)
	}
	// Existing input wins, but an old writer's input gains no target provenance.
	chat, turn, err := s.AddTopicChat(ctx, 8, 9, false, DesignTurnInput{Text: "not rewritten", ScopeMode: "sandbox"}, at)
	if err != nil || chat != 71 || turn != 73 {
		t.Fatal("old input not reused", chat, turn, err)
	}
	found, err := s.HasChatMark(ctx, "delivery:71:73")
	if err != nil || found {
		t.Fatal("source assigned retroactively", found, err)
	}
}

func noticeDataSnapshot(t *testing.T, db *sql.DB) string {
	var out strings.Builder
	for _, query := range []string{
		`SELECT * FROM goals WHERE id IN ('g','theora-briefer') ORDER BY id`,
		`SELECT * FROM tasks WHERE goal_id IN ('g','theora-briefer') ORDER BY goal_id,id`,
		`SELECT * FROM runs ORDER BY id`, `SELECT * FROM events ORDER BY seq`, `SELECT * FROM model_usage ORDER BY id`,
		`SELECT * FROM design_chats WHERE id<=75 ORDER BY id`, `SELECT * FROM design_turns WHERE id<=154 ORDER BY id`,
		`SELECT * FROM design_drafts ORDER BY chat_id,id`, `SELECT * FROM design_attachments ORDER BY id`,
	} {
		rows, err := db.Query(query)
		designError(t, err, nil)
		cols, err := rows.Columns()
		designError(t, err, nil)
		for rows.Next() {
			values := make([]any, len(cols))
			dest := make([]any, len(cols))
			for i := range values {
				dest[i] = &values[i]
			}
			designError(t, rows.Scan(dest...), nil)
			raw, err := json.Marshal(values)
			designError(t, err, nil)
			out.Write(raw)
			out.WriteByte('\n')
		}
		designError(t, rows.Err(), nil)
		designError(t, rows.Close(), nil)
	}
	return out.String()
}
