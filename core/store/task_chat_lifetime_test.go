package store

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestTaskChatLifetime(t *testing.T) {
	for _, state := range []string{"running", "pending", "paused", "user_stop", "answer_wait", "deselected", "goal stopped"} {
		t.Run(state, func(t *testing.T) { checkTaskChatUnfinished(t, state) })
	}
	t.Run("other Task is unfinished", checkGoalRoomOtherTask)
	for _, state := range []string{"done", "closed"} {
		t.Run(state, func(t *testing.T) { checkTaskChatFinished(t, state) })
	}
}

func taskChatWithRows(t *testing.T, s *Store) (int64, int64) {
	ref, _, question := humanQuestionTask(t, s)
	ctx, at := context.Background(), designAt()
	chat, _, err := s.seedTaskQuestion(ctx, ref, question, "", "sandbox", taskQuestionBody, at)
	designError(t, err, nil)
	_, turn, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "human", Attachments: []DesignAttachment{{Name: "notes.md", Mime: "text/plain", Data: []byte("notes")}}}, at)
	designError(t, err, nil)
	_, _, err = s.seedDesignDraft(ctx, chat, "", []byte(`{"title":"draft"}`), at)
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
	_, err := s.db.Exec(`UPDATE tasks SET status=?,pause_reason=?,execution_selected=CASE WHEN ?='answer_wait' THEN 1 ELSE 0 END WHERE goal_id='G-1' AND id='T-1'`, status, reason, state)
	designError(t, err, nil)
	if state == "goal stopped" {
		_, err = s.db.Exec(`UPDATE goals SET stopped=1 WHERE id='G-1'`)
		designError(t, err, nil)
	}
	before, turns := readDesignChat(t, s, chat)
	designError(t, s.DeleteDesignChat(context.Background(), chat), ErrGoalRoomUnfinished)
	assertTaskChatRows(t, s, chat, before, turns)
}

func checkGoalRoomOtherTask(t *testing.T) {
	s := newStore(t)
	chat, turn := taskChatWithRows(t, s)
	_, err := s.db.Exec(`UPDATE tasks SET status='done' WHERE goal_id='G-1' AND id<>'T-2'`)
	designError(t, err, nil)
	designError(t, s.DeleteDesignChat(t.Context(), chat), ErrGoalRoomUnfinished)
	if _, err := s.db.Exec(`DELETE FROM design_chats WHERE id=?`, chat); err == nil || !strings.Contains(err.Error(), ErrGoalRoomUnfinished.Error()) {
		t.Fatalf("database did not enforce the unfinished Goal rule: %v", err)
	}
	_, err = s.db.Exec(`UPDATE tasks SET status='blocked',blocked_reason='closed: abandoned' WHERE goal_id='G-1' AND id='T-2'`)
	designError(t, err, nil)
	checkDesignChatDeleted(t, s, chat, turn)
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
	_, err := s.db.Exec(`UPDATE tasks SET status=?,blocked_reason=? WHERE goal_id='G-1'`, status, reason)
	designError(t, err, nil)
	run := chatRun(t, s, turn, at)
	designError(t, s.AnswerDesignTurn(ctx, turn, run, "answer", DesignTurnMeta{}, at), nil)
	before, turns := readDesignChat(t, s, chat)
	designError(t, s.DeleteDesignChat(ctx, chat), ErrDesignChatRunning)
	assertTaskChatRows(t, s, chat, before, turns)
	designError(t, s.FinishRun(ctx, run, "succeeded", "", "", at), nil)
	checkDesignChatDeleted(t, s, chat, turn)
}
