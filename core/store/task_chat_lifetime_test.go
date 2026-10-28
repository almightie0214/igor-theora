package store

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
)

func TestTaskChatLifetime(t *testing.T) {
	for _, state := range []string{"running", "pending", "paused", "user_stop", "answer_wait", "deselected", "goal stopped"} {
		t.Run(state, func(t *testing.T) { checkTaskChatUnfinished(t, state) })
	}
	for _, state := range []string{"done", "closed"} {
		t.Run(state, func(t *testing.T) { checkTaskChatFinished(t, state) })
	}
	t.Run("previous writer deletion and reopen", checkTaskChatPreviousWriter)
}

func taskChatWithRows(t *testing.T, s *Store) (int64, int64) {
	ref, _, question := humanQuestionTask(t, s)
	ctx, at := context.Background(), designAt()
	chat, _, err := s.PutTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at)
	designError(t, err, nil)
	_, turn, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "human", Attachments: []DesignAttachment{{Name: "notes.md", Mime: "text/plain", Data: []byte("notes")}}}, at)
	designError(t, err, nil)
	_, err = s.PutDesignDraft(ctx, chat, "draft", []byte(`{"title":"draft"}`), at)
	designError(t, err, nil)
	return chat, turn
}

func checkTaskChatUnfinished(t *testing.T, state string) {
	s := newStore(t)
	chat, _ := taskChatWithRows(t, s)
	status, reason := state, ""
	switch state {
	case "paused", "user_stop", "answer_wait":
		status, reason = "paused", "user_stop"
		if state == "answer_wait" {
			reason = state
		}
	case "deselected", "goal stopped":
		status = "running"
	}
	_, err := s.db.Exec(`UPDATE tasks SET status=?,pause_reason=?,execution_selected=CASE WHEN ?='answer_wait' THEN 1 ELSE 0 END WHERE goal_id='g' AND id='a'`, status, reason, state)
	designError(t, err, nil)
	if state == "goal stopped" {
		_, err = s.db.Exec(`UPDATE goals SET stopped=1 WHERE id='g'`)
		designError(t, err, nil)
	}
	before, turns := readDesignChat(t, s, chat)
	designError(t, s.DeleteDesignChat(context.Background(), chat), ErrTaskChatUnfinished)
	assertTaskChatRows(t, s, chat, before, turns)
}

func assertTaskChatRows(t *testing.T, s *Store, chat int64, before DesignChat, turns []DesignTurn) {
	after, now := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) {
		t.Fatal("refused delete changed chat or turns", after, now)
	}
	checkChatRows(t, s, chat, 1, 2, 1)
	drafts, err := s.DesignDrafts(context.Background(), chat)
	designError(t, err, nil)
	if len(drafts) != 1 || string(drafts[0].Body) != `{"title":"draft"}` {
		t.Fatal("refused delete lost draft contents", drafts)
	}
	files, err := s.DesignAttachments(context.Background(), chat)
	designError(t, err, nil)
	if len(files) != 1 || string(files[0].Data) != "notes" {
		t.Fatal("refused delete lost attachment contents", files)
	}
}

func checkTaskChatFinished(t *testing.T, state string) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := taskChatWithRows(t, s)
	status, reason := "done", ""
	if state == "closed" {
		status, reason = "blocked", "closed: withdrawn"
	}
	_, err := s.db.Exec(`UPDATE tasks SET status=?,blocked_reason=? WHERE goal_id='g' AND id='a'`, status, reason)
	designError(t, err, nil)
	run := chatRun(t, s, turn, at)
	designError(t, s.AnswerDesignTurn(ctx, turn, run, "answer", DesignTurnMeta{}, at), nil)
	before, turns := readDesignChat(t, s, chat)
	designError(t, s.DeleteDesignChat(ctx, chat), ErrDesignChatRunning)
	assertTaskChatRows(t, s, chat, before, turns)
	designError(t, s.FinishRun(ctx, run, "succeeded", "", "", Usage{}, at), nil)
	checkDesignChatDeleted(t, s, chat, turn)
}

func checkTaskChatPreviousWriter(t *testing.T) {
	path := taskQuestionOldDB(t)
	writer, err := sql.Open("sqlite", writerDSN(path))
	designError(t, err, nil)
	// Force the connection to exist before Open installs columns and the trigger.
	designError(t, writer.Ping(), nil)
	s, err := Open(path)
	designError(t, err, nil)
	chat, _ := taskChatWithRows(t, s)
	before, turns := readDesignChat(t, s, chat)
	for range 2 {
		oldTaskChatDelete(t, writer, chat)
		assertTaskChatRows(t, s, chat, before, turns)
		designError(t, writer.Close(), nil)
		designError(t, s.Close(), nil)
		s, err = Open(path)
		designError(t, err, nil)
		writer, err = sql.Open("sqlite", writerDSN(path))
		designError(t, err, nil)
		assertTaskChatRows(t, s, chat, before, turns)
	}
	defer s.Close()
	defer writer.Close()
	_, err = writer.Exec(`INSERT INTO design_chats(title,created_at,updated_at) VALUES('old writer','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`)
	designError(t, err, nil)
	inputCount(t, s.db, `SELECT count(*) FROM sqlite_master WHERE name IN ('task_chat_task','task_chat_question','task_chat_delete')`, 3)
}

func oldTaskChatDelete(t *testing.T, db *sql.DB, chat int64) {
	tx, err := db.Begin()
	designError(t, err, nil)
	for _, query := range []string{
		`DELETE FROM design_attachments WHERE turn_id IN (SELECT id FROM design_turns WHERE chat_id=?)`,
		`DELETE FROM design_turns WHERE chat_id=?`,
		`DELETE FROM design_drafts WHERE chat_id=?`,
	} {
		_, err = tx.Exec(query, chat)
		designError(t, err, nil)
	}
	if _, err = tx.Exec(`DELETE FROM design_chats WHERE id=?`, chat); err == nil {
		t.Error("old writer deleted an unfinished task room")
	}
	designError(t, tx.Rollback(), nil)
}
