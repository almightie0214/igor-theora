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
	ctx, at := context.Background(), designAt()
	path := filepath.Join(t.TempDir(), "data.sqlite3")
	sources, marks := noticeDataFixture(t, path)
	s, err := Open(path)
	designError(t, err, nil)
	t.Cleanup(func() { s.Close() })
	checkNoticeDataMarks(t, s, sources)
	if got := seqRows(t, s, `SELECT json_array(key,goal_id,task_id,at) FROM chat_marks ORDER BY key`); got != marks {
		t.Fatal("reopen changed marks", marks, got)
	}
	checkNoticeDataKeys(t, s)
	checkNoticeDataDeletion(t, s)
	before := noticeDataSnapshot(t, s.db)
	chat, turn, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "ordinary input", ScopeMode: "sandbox"}, at)
	designError(t, err, nil)
	target, source, err := s.AddTopicChat(ctx, chat, turn, false, DesignTurnInput{Text: "new source", ScopeMode: "sandbox"}, at)
	designError(t, err, nil)
	designError(t, s.SaveChatMark(ctx, "handover-chat:900", graph.TaskRef{GoalID: "written", ID: "fresh"}, at), nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	checkNoticeWritten(t, s, chat, turn, target, source)
	checkNoticeDataMarks(t, s, sources)
	if got := noticeDataSnapshot(t, s.db); got != before {
		t.Fatal("reopen changed existing data", before, got)
	}
	if chat <= 75 || turn <= 154 {
		t.Fatal("sequence numbers reused", chat, turn)
	}
}

func noticeDataFixture(t *testing.T, path string) ([][2]int64, string) {
	s, err := Open(path)
	designError(t, err, nil)
	noticePastBrief(t, s)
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
	_, err = s.db.Exec(`UPDATE chat_marks SET goal_id=NULL,task_id=NULL WHERE key=?`, fmt.Sprintf("delivery:%d:%d", sources[0][0], sources[0][1]))
	designError(t, err, nil)
	marks := seqRows(t, s, `SELECT json_array(key,goal_id,task_id,at) FROM chat_marks ORDER BY key`)
	designError(t, s.Close(), nil)
	return sources, marks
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
	for _, key := range []string{"newchat:0:2", `newchat:1\:2`, "assistant-out:4", "delivery:0:2", "delivery:1:02", "delivery:1:2:3", "newchat:1:abc", "forward:src:1:2", "handover:g/:1", "handover-chat:0", "handover-told:-1", "unknown:1"} {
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
