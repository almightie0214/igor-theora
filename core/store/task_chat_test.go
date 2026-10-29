package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

const taskQuestionBody = "T-4 · 필요: 선택\n이유: 사람 결정\n추천: 답변"

func TestTaskQuestionStorage(t *testing.T) {
	t.Run("concurrent identity and explicit settings", checkTaskQuestionIdentity)
	t.Run("source and write failures", checkTaskQuestionFailure)
	t.Run("old database and read only", checkTaskQuestionOpen)
	t.Run("schema failure rolls back additions", checkTaskQuestionSchemaFailure)
	t.Run("reserved user requests", checkTaskQuestionRequests)
	t.Run("reset keeps only current unanswered context", checkTaskQuestionReset)
	t.Run("reset write failures roll back across connections", checkTaskQuestionResetFailure)
	t.Run("context version migration", checkTaskQuestionContextOpen)
}

func checkTaskQuestionIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "task.sqlite3")
	a, err := Open(path)
	designError(t, err, nil)
	defer a.Close()
	ref, run, question := humanQuestionTask(t, a)
	b, err := Open(path)
	designError(t, err, nil)
	defer b.Close()
	ctx, at := context.Background(), designAt()
	type result struct {
		chat, turn int64
		err        error
	}
	start, results := make(chan struct{}), make(chan result, 2)
	for _, s := range []*Store{a, b} {
		go func(s *Store) {
			<-start
			chat, turn, err := s.PutTaskQuestion(ctx, ref, question, "initial", "sandbox", taskQuestionBody, at)
			results <- result{chat, turn, err}
		}(s)
	}
	close(start)
	first, second := <-results, <-results
	designError(t, first.err, nil)
	designError(t, second.err, nil)
	if first.chat == 0 || first.turn == 0 || first != second {
		t.Fatalf("concurrent links differ: %+v %+v", first, second)
	}
	c, _ := readDesignChat(t, a, first.chat)
	checkTaskQuestionRoom(t, c, ref)
	checkTaskQuestionTurn(t, a, c.ID, question)
	checkTaskQuestionSettings(t, a, b, c.ID, run, question, first.turn, ref)
	checkTaskQuestionOther(t, a, ref, question, c.ID, at)
	for _, query := range []string{
		`INSERT INTO design_chats(task_goal_id,task_id,title,created_at,updated_at) SELECT task_goal_id,task_id,title,created_at,updated_at FROM design_chats WHERE id=?`,
		`INSERT INTO design_turns(chat_id,task_question_seq,text,created_at) SELECT chat_id,task_question_seq,text,created_at FROM design_turns WHERE chat_id=? LIMIT 1`,
	} {
		if _, err := a.db.Exec(query, c.ID); err == nil {
			t.Fatal("database accepted duplicate task identity", query)
		}
	}
}

func checkTaskQuestionRoom(t *testing.T, c DesignChat, ref graph.TaskRef) {
	if c.TaskGoalID != ref.GoalID || c.TaskID != ref.ID || c.GoalID != "" || c.Model != "initial" || c.Mode != "sandbox" || c.Folders == nil || len(c.Folders) != 0 || c.Pending || c.Running || c.UnreadAnswers != 1 {
		t.Fatalf("new task room: %+v", c)
	}
}

func checkTaskQuestionTurn(t *testing.T, a *Store, chat, question int64) {
	ctx := context.Background()
	_, turns := readDesignChat(t, a, chat)
	if len(turns) != 1 || turns[0].TaskQuestionSeq != question || turns[0].Kind != "task_question" || turns[0].Answer != taskQuestionBody || turns[0].RunID != 0 || !turns[0].Unread || !turns[0].CreatedAt.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("question display: %+v", turns)
	}
	delivery, err := a.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	if len(delivery) != 1 || delivery[0].Delivery != "done" || delivery[0].TaskQuestionSeq != question {
		t.Fatal(delivery)
	}
	pending, err := a.PendingDesignTurns(ctx)
	designError(t, err, nil)
	if len(pending) != 0 {
		t.Fatal("display dispatched a designer", pending)
	}
}

func checkTaskQuestionSettings(t *testing.T, a, b *Store, id, run, question, first int64, ref graph.TaskRef) {
	ctx, at := context.Background(), designAt()
	c, _ := readDesignChat(t, a, id)
	folders := []string{t.TempDir()}
	designError(t, a.SetDesignChatScope(ctx, c.ID, "unrestricted", folders, at), nil)
	designError(t, a.SetDesignChatModel(ctx, c.ID, "explicit", at), nil)
	_, err := a.MarkDesignTurnsRead(ctx, c.ID, []int64{first})
	designError(t, err, nil)
	before, oldTurns := readDesignChat(t, a, c.ID)
	_, _, err = b.PutTaskQuestion(ctx, ref, question, "replacement", "sandbox", taskQuestionBody, at.Add(time.Hour))
	designError(t, err, nil)
	after, oldNow := readDesignChat(t, a, c.ID)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(oldTurns, oldNow) {
		t.Fatal("retry changed settings, time or unread state", after, oldNow)
	}
	later := taskWaitQuestion(t, a, run, at)
	chat, turn, err := b.PutTaskQuestion(ctx, ref, later, "replacement", "sandbox", "later", at)
	designError(t, err, nil)
	if chat != c.ID || turn == first {
		t.Fatalf("later question did not reuse room: %d %d", chat, turn)
	}
	c, turns := readDesignChat(t, b, c.ID)
	if c.Model != "explicit" || c.Mode != "unrestricted" || !reflect.DeepEqual(c.Folders, folders) || len(turns) != 2 || turns[0].Unread {
		t.Fatalf("later question overwrote explicit settings/read state: %+v %+v", c, turns)
	}
}

func checkTaskQuestionOther(t *testing.T, s *Store, ref graph.TaskRef, question, chat int64, at time.Time) {
	ctx := context.Background()
	other := graph.TaskRef{GoalID: ref.GoalID, ID: "b"}
	if _, _, err := s.PutTaskQuestion(ctx, other, question, "", "sandbox", taskQuestionBody, at); err == nil {
		t.Fatal("linked a question to another task")
	}
	_, err := s.db.Exec(`UPDATE tasks SET attempt=1,status='running' WHERE goal_id=? AND id=?`, other.GoalID, other.ID)
	designError(t, err, nil)
	run, err := s.StartRun(ctx, Run{GoalID: other.GoalID, TaskID: other.ID, Attempt: 1, Round: 1, Stage: "implement", StartedAt: at})
	designError(t, err, nil)
	seq := taskWaitQuestion(t, s, run, at)
	id, _, err := s.PutTaskQuestion(ctx, other, seq, "", "sandbox", "other task", at)
	designError(t, err, nil)
	if id == chat {
		t.Fatal("different tasks share a room")
	}
	inputCount(t, s.db, `SELECT count(*) FROM design_chats WHERE task_goal_id='g'`, 2)
}

func checkTaskQuestionFailure(t *testing.T) {
	s := newStore(t)
	ref, run, question := humanQuestionTask(t, s)
	ctx, at := context.Background(), designAt()
	for _, query := range []string{
		`CREATE TRIGGER reject_question BEFORE INSERT ON design_turns WHEN NEW.kind='task_question' BEGIN SELECT RAISE(ABORT,'display insert failed'); END`,
		`CREATE TRIGGER reject_question BEFORE UPDATE OF answer ON design_turns WHEN NEW.kind='task_question' BEGIN SELECT RAISE(ABORT,'display completion failed'); END`,
		`CREATE TRIGGER reject_question BEFORE UPDATE OF updated_at ON design_chats BEGIN SELECT RAISE(ABORT,'room update failed'); END`,
	} {
		_, err := s.db.Exec(query)
		designError(t, err, nil)
		if _, _, err := s.PutTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at); err == nil {
			t.Fatal("display failure accepted")
		}
		queueCounts(t, s, 0, 0, 0)
		_, err = s.db.Exec(`DROP TRIGGER reject_question`)
		designError(t, err, nil)
	}
	for _, tc := range []struct {
		ref  graph.TaskRef
		seq  int64
		mode string
		body string
	}{
		{graph.TaskRef{}, question, "sandbox", taskQuestionBody},
		{graph.TaskRef{GoalID: "g", ID: "b"}, question, "sandbox", taskQuestionBody},
		{ref, question + 1000, "sandbox", taskQuestionBody},
		{ref, question, "wrong", taskQuestionBody},
		{ref, question, "sandbox", " "},
	} {
		if _, _, err := s.PutTaskQuestion(ctx, tc.ref, tc.seq, "", tc.mode, tc.body, at); err == nil {
			t.Fatalf("invalid display accepted: %+v", tc)
		}
		queueCounts(t, s, 0, 0, 0)
	}
	humanQuestionActive(t, s)
	designError(t, s.Tell(ctx, ref, "answer", "human"), nil)
	if _, _, err := s.PutTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at); err == nil {
		t.Fatal("answered question acquired a display")
	}
	fresh := taskWaitQuestion(t, s, run, at)
	_, _, err := s.PutTaskQuestion(ctx, ref, fresh, "", "sandbox", taskQuestionBody, at)
	designError(t, err, nil)
	if _, _, err := s.PutTaskQuestion(ctx, ref, fresh, "", "sandbox", "different", at); err == nil {
		t.Fatal("retry overwrote question body")
	}
	inputCount(t, s.db, `SELECT count(*) FROM design_turns WHERE answer='different'`, 0)
}

func taskQuestionOldDB(t *testing.T) string {
	path := filepath.Join(t.TempDir(), "old.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	for _, query := range []string{
		`DROP TRIGGER task_inputs_add`,
		`DROP TRIGGER task_chat_delete`,
		`DROP INDEX task_chat_task`,
		`DROP INDEX task_chat_question`,
		`ALTER TABLE design_chats DROP COLUMN task_goal_id`,
		`ALTER TABLE design_chats DROP COLUMN task_id`,
		`ALTER TABLE design_chats DROP COLUMN context_version`,
		`ALTER TABLE design_turns DROP COLUMN task_question_seq`,
		`INSERT INTO design_chats(title,created_at,updated_at) VALUES('existing','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
	} {
		_, err = s.db.Exec(query)
		designError(t, err, nil)
	}
	designError(t, s.Close(), nil)
	return path
}

func checkTaskQuestionOpen(t *testing.T) {
	path := taskQuestionOldDB(t)
	if s, err := OpenReadOnly(path); !errors.Is(err, ErrReadSchemaUnsupported) {
		if s != nil {
			s.Close()
		}
		t.Fatalf("unfilled read-only source accepted: %v", err)
	}
	s, err := Open(path)
	designError(t, err, nil)
	ref, _, question := humanQuestionTask(t, s)
	queueCounts(t, s, 1, 0, 0) // Open does not publish existing unanswered questions.
	chat, turn, err := s.PutTaskQuestion(context.Background(), ref, question, "", "sandbox", taskQuestionBody, designAt())
	designError(t, err, nil)
	before, turns := readDesignChat(t, s, chat)
	designError(t, s.Close(), nil)
	for range 2 {
		s, err = Open(path)
		designError(t, err, nil)
		now, got := readDesignChat(t, s, chat)
		if !reflect.DeepEqual(before, now) || !reflect.DeepEqual(turns, got) || got[0].ID != turn {
			t.Fatal("reopen changed task links", now, got)
		}
		designError(t, s.Close(), nil)
	}
	s, err = OpenReadOnly(path)
	designError(t, err, nil)
	defer s.Close()
	c, got := readDesignChat(t, s, chat)
	if c.TaskGoalID != ref.GoalID || got[0].TaskQuestionSeq != question {
		t.Fatal("read-only projection lost links", c, got)
	}
	old, _ := readDesignChat(t, s, 1)
	if old.Title != "existing" || old.TaskGoalID != "" || old.TaskID != "" {
		t.Fatal("old room reclassified", old)
	}
}

func checkTaskQuestionSchemaFailure(t *testing.T) {
	path := taskQuestionOldDB(t)
	db, err := sql.Open("sqlite", writerDSN(path))
	designError(t, err, nil)
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE task_chat_question(id INTEGER)`)
	designError(t, err, nil)
	if s, err := Open(path); err == nil {
		s.Close()
		t.Fatal("accepted broken schema install")
	}
	for _, column := range []struct{ table, name string }{{"design_chats", "task_goal_id"}, {"design_chats", "task_id"}, {"design_turns", "task_question_seq"}} {
		found, err := columnExists(db, column.table, column.name)
		designError(t, err, nil)
		if found {
			t.Fatal("failed schema install retained column", column)
		}
	}
	inputCount(t, db, `SELECT count(*) FROM sqlite_master WHERE name IN ('task_chat_task','task_chat_delete')`, 0)
}

func checkTaskQuestionRequests(t *testing.T) {
	s := newStore(t)
	ref, _, question := humanQuestionTask(t, s)
	ctx, at := context.Background(), designAt()
	chat, turn, err := s.PutTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at)
	designError(t, err, nil)
	request := fmt.Sprintf("task-question:%d", question)
	// A matching hash makes an unguarded duplicate lookup succeed, not just conflict.
	input := DesignTurnInput{RequestID: request, Text: "forged"}
	hash, err := designRequestHash(chat, input)
	designError(t, err, nil)
	_, err = s.db.Exec(`UPDATE design_turns SET request_hash=? WHERE id=?`, hash, turn)
	designError(t, err, nil)
	if _, err := s.AcceptDesignTurn(ctx, chat, input, at); err == nil {
		t.Fatal("accepted forged reserved request")
	}
	if _, err := s.FindDesignRequest(ctx, chat, 0, nil, input); err == nil {
		t.Fatal("found reserved request as user input")
	}
	choice := input
	choice.RequestID = "ordinary-choice"
	hash, err = designChoiceHash(chat, turn, nil, choice)
	designError(t, err, nil)
	_, err = s.db.Exec(`UPDATE design_turns SET request_hash=? WHERE id=?`, hash, turn)
	designError(t, err, nil)
	if _, err := s.AnswerDesignChoice(ctx, chat, turn, nil, input, at); err == nil {
		t.Fatal("accepted reserved choice answer")
	}
	c, turns := readDesignChat(t, s, chat)
	if c.UnreadAnswers != 1 || len(turns) != 1 || turns[0].Answer != taskQuestionBody {
		t.Fatal("forgery changed stored question", c, turns)
	}
}

func checkTaskQuestionReset(t *testing.T) {
	for _, state := range []string{"unanswered", "answered", "retired", "inactive", "different task", "different kind"} {
		t.Run(state, func(t *testing.T) {
			s := newStore(t)
			ref, _, question := humanQuestionTask(t, s)
			humanQuestionActive(t, s)
			ctx, at := context.Background(), designAt()
			chat, turn, err := s.PutTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at)
			designError(t, err, nil)
			designError(t, s.CompactDesignChat(ctx, chat, "old checkpoint", []int64{turn}, true, 0, at), nil)
			setTaskQuestionResetState(t, s, ref, chat, turn, state)
			for version := int64(2); version <= 3; version++ {
				designError(t, s.ResetDesignChat(ctx, chat, at), nil)
				c, turns := readDesignChat(t, s, chat)
				if c.ContextVersion != version || c.Checkpoint != "" || c.CheckpointTainted || len(turns) != 1 {
					t.Fatalf("reset did not publish one context: %+v %+v", c, turns)
				}
				if turns[0].CompactedAt.IsZero() != (state == "unanswered") {
					t.Fatalf("reset question eligibility %s: %+v", state, turns[0])
				}
				if err := s.CompactDesignChat(ctx, chat, "stale checkpoint", nil, true, version-1, at); err == nil {
					t.Fatal("stale compaction replaced reset context")
				}
				after, got := readDesignChat(t, s, chat)
				if !reflect.DeepEqual(c, after) || !reflect.DeepEqual(turns, got) {
					t.Fatal("stale compaction changed stored context", after, got)
				}
			}
			c, _ := readDesignChat(t, s, chat)
			var ids []int64
			if state == "unanswered" {
				ids = []int64{turn}
			}
			designError(t, s.CompactDesignChat(ctx, chat, "new checkpoint", ids, true, c.ContextVersion, at), nil)
			c, turns := readDesignChat(t, s, chat)
			if c.ContextVersion != 4 || c.Checkpoint != "new checkpoint" || !c.CheckpointTainted || turns[0].CompactedAt.IsZero() {
				t.Fatal("current compaction did not publish context", c, turns)
			}
		})
	}
}

func checkTaskQuestionResetFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reset.sqlite3")
	a, err := Open(path)
	designError(t, err, nil)
	defer a.Close()
	ref, run, question := humanQuestionTask(t, a)
	humanQuestionActive(t, a)
	ctx, at := context.Background(), designAt()
	chat, turn, err := a.PutTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at)
	designError(t, err, nil)
	designError(t, a.CompactDesignChat(ctx, chat, "old checkpoint", []int64{turn}, true, 0, at), nil)
	later := taskWaitQuestion(t, a, run, at)
	_, _, err = a.PutTaskQuestion(ctx, ref, later, "", "sandbox", "later question", at)
	designError(t, err, nil)
	b, err := OpenReadOnly(path)
	designError(t, err, nil)
	defer b.Close()
	before, oldTurns := readDesignChat(t, b, chat)
	for _, query := range []string{
		`CREATE TRIGGER reject_reset BEFORE UPDATE OF compacted_at ON design_turns WHEN NEW.compacted_at IS NULL BEGIN SELECT RAISE(ABORT,'question restoration failed'); END`,
		`CREATE TRIGGER reject_reset BEFORE UPDATE OF checkpoint ON design_chats BEGIN SELECT RAISE(ABORT,'checkpoint reset failed'); END`,
	} {
		_, err = a.db.Exec(query)
		designError(t, err, nil)
		if err = a.ResetDesignChat(ctx, chat, at.Add(time.Hour)); err == nil {
			t.Fatal("reset write failure accepted")
		}
		after, turns := readDesignChat(t, b, chat)
		if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(oldTurns, turns) {
			t.Fatal("failed reset published partial context", after, turns)
		}
		_, err = a.db.Exec(`DROP TRIGGER reject_reset`)
		designError(t, err, nil)
	}
	designError(t, a.ResetDesignChat(ctx, chat, at.Add(time.Hour)), nil)
	c, turns := readDesignChat(t, b, chat)
	if c.Checkpoint != "" || c.CheckpointTainted || c.ContextVersion != before.ContextVersion+1 || len(turns) != 2 || !turns[0].CompactedAt.IsZero() || !turns[1].CompactedAt.IsZero() {
		t.Fatal("reset did not publish the complete context", c, turns)
	}
}

func setTaskQuestionResetState(t *testing.T, s *Store, ref graph.TaskRef, chat, turn int64, state string) {
	var err error
	switch state {
	case "answered":
		err = s.Tell(context.Background(), ref, "human answer", "human")
	case "retired":
		_, err = s.db.Exec(`UPDATE tasks SET attempt=2 WHERE goal_id=? AND id=?`, ref.GoalID, ref.ID)
	case "inactive":
		_, err = s.db.Exec(`UPDATE run_control SET task_inputs_active=0`)
	case "different task":
		_, err = s.db.Exec(`UPDATE design_chats SET task_id='b' WHERE id=?`, chat)
	case "different kind":
		_, err = s.db.Exec(`UPDATE design_turns SET kind='' WHERE id=?`, turn)
	}
	designError(t, err, nil)
}

func checkTaskQuestionContextOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "version.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	_, err = s.db.Exec(`ALTER TABLE design_chats DROP COLUMN context_version`)
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	if reader, err := OpenReadOnly(path); !errors.Is(err, ErrReadSchemaUnsupported) {
		if reader != nil {
			reader.Close()
		}
		t.Fatalf("read-only accepted absent context version: %v", err)
	}
	s, err = Open(path)
	designError(t, err, nil)
	ctx, at := context.Background(), designAt()
	chat, _, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "user"}, at)
	designError(t, err, nil)
	c, _ := readDesignChat(t, s, chat)
	if c.ContextVersion != 0 {
		t.Fatal("migrated version is not initial", c)
	}
	designError(t, s.ResetDesignChat(ctx, chat, at), nil)
	designError(t, s.Close(), nil)
	for range 2 {
		s, err = Open(path)
		designError(t, err, nil)
		c, _ = readDesignChat(t, s, chat)
		if c.ContextVersion != 1 {
			t.Fatal("reopen lost context version", c)
		}
		designError(t, s.Close(), nil)
	}
	s, err = OpenReadOnly(path)
	designError(t, err, nil)
	defer s.Close()
	c, _ = readDesignChat(t, s, chat)
	if c.ContextVersion != 1 {
		t.Fatal("read-only lost context version", c)
	}
}
