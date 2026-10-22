package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestDesignUnread(t *testing.T) {
	t.Run("CompletedTurnsAreCounted", checkUnreadCounts)
	t.Run("ReadMarksClearRepeatedTurns", checkUnreadReadMarks)
	t.Run("OtherChatTurnsStayUnread", checkUnreadForeignTurns)
	t.Run("TelegramChatStaysRead", checkUnreadTelegram)
	t.Run("ColumnAdditionLeavesOldTurnsRead", checkUnreadColumnAddition)
}

func chatCounts(t *testing.T, s *Store, id int64) DesignChat {
	chats, err := s.DesignChats(context.Background())
	designError(t, err, nil)
	for _, c := range chats {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("chat %d missing from %+v", id, chats)
	return DesignChat{}
}

func checkUnreadByChat(t *testing.T, s *Store, want map[int64]int64) {
	counts, err := s.DesignUnreadByChat(context.Background())
	designError(t, err, nil)
	if counts == nil || len(counts) != len(want) {
		t.Fatalf("unread by chat = %v, want nonnil %v", counts, want)
	}
	for chat, count := range want {
		if got, ok := counts[chat]; !ok || got != count {
			t.Fatalf("unread by chat = %v, want %v", counts, want)
		}
	}
}

func checkUnreadCounts(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, first := newDesignChat(t, s, "first", at)
	designError(t, s.AnswerDesignTurn(ctx, first, 0, "답", DesignTurnMeta{}, at), nil)
	_, second, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "second"}, at)
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurn(ctx, second, 0, "답", DesignTurnMeta{}, at), nil)
	_, third, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "third"}, at)
	designError(t, err, nil)
	designError(t, s.FailDesignTurn(ctx, third, 0, "실패", DesignTurnMeta{}), nil)
	_, waiting, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "waiting"}, at)
	designError(t, err, nil)
	if c := chatCounts(t, s, chat); c.UnreadAnswers != 2 || c.UnreadErrors != 1 {
		t.Fatalf("counts = %d/%d, want 2/1", c.UnreadAnswers, c.UnreadErrors)
	}
	if _, turns := readDesignChat(t, s, chat); len(turns) != 4 || !turns[0].Unread || !turns[1].Unread || !turns[2].Unread || turns[3].Unread || turns[3].ID != waiting {
		t.Fatalf("turn marks = %+v", turns)
	}
	steeredChat, queued := queuedTurn(t, s, "steer")
	_, steeredTurns := readDesignChat(t, s, steeredChat)
	run := fieldRun(t, s, "design", "", true)
	designError(t, s.SetDesignTurnRun(ctx, steeredTurns[0].ID, run), nil)
	_, err = s.PromoteDesignQueue(ctx, steeredChat, queued.ID, 0, at)
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurn(ctx, steeredTurns[0].ID, run, "늦은 답", DesignTurnMeta{}, at), ErrDesignSteered)
	if c := chatCounts(t, s, steeredChat); c.UnreadAnswers != 0 || c.UnreadErrors != 0 {
		t.Fatalf("steered counts = %d/%d", c.UnreadAnswers, c.UnreadErrors)
	}
	newDesignChat(t, s, "pending only", at)
	_, err = s.AddDesignChat(ctx, "sandbox", nil, at)
	designError(t, err, nil)
	checkUnreadByChat(t, s, map[int64]int64{chat: 3})
}

func checkUnreadReadMarks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unread.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	t.Cleanup(func() { designError(t, s.Close(), nil) })
	ctx, at := context.Background(), designAt()
	chat, first := newDesignChat(t, s, "first", at)
	designError(t, s.AnswerDesignTurn(ctx, first, 0, "답", DesignTurnMeta{}, at), nil)
	_, second, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "second"}, at)
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurn(ctx, second, 0, "답", DesignTurnMeta{}, at), nil)
	_, third, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "third"}, at)
	designError(t, err, nil)
	designError(t, s.FailDesignTurn(ctx, third, 0, "실패", DesignTurnMeta{}), nil)
	before := chatCounts(t, s, chat)
	read, err := s.MarkDesignTurnsRead(ctx, chat, []int64{first, second})
	designError(t, err, nil)
	if read != 2 {
		t.Fatalf("read = %d, want 2", read)
	}
	checkUnreadByChat(t, s, map[int64]int64{chat: 1})
	if c := chatCounts(t, s, chat); c.UnreadAnswers != 0 || c.UnreadErrors != 1 {
		t.Fatalf("counts = %d/%d, want 0/1", c.UnreadAnswers, c.UnreadErrors)
	} else if !c.UpdatedAt.Equal(before.UpdatedAt) {
		// Reading is not chat activity, so the list keeps its order.
		t.Fatalf("read changed updated_at: %v -> %v", before.UpdatedAt, c.UpdatedAt)
	}
	if read, err = s.MarkDesignTurnsRead(ctx, chat, []int64{first, second}); err != nil || read != 0 {
		t.Fatalf("repeated read = %d, %v", read, err)
	}
	if read, err = s.MarkDesignTurnsRead(ctx, chat, []int64{third}); err != nil || read != 1 {
		t.Fatalf("error read = %d, %v", read, err)
	}
	if c := chatCounts(t, s, chat); c.UnreadAnswers != 0 || c.UnreadErrors != 0 {
		t.Fatalf("counts = %d/%d, want 0/0", c.UnreadAnswers, c.UnreadErrors)
	}
	checkUnreadByChat(t, s, map[int64]int64{})
	_, fourth, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "fourth"}, at)
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurn(ctx, fourth, 0, "답", DesignTurnMeta{}, at), nil)
	if c := chatCounts(t, s, chat); c.UnreadAnswers != 1 || c.UnreadErrors != 0 {
		t.Fatalf("counts = %d/%d, want 1/0", c.UnreadAnswers, c.UnreadErrors)
	}
	checkUnreadReopen(t, s, path, chat, fourth)
}

func checkUnreadReopen(t *testing.T, s *Store, path string, chat, fourth int64) {
	designError(t, s.Close(), nil)
	var err error
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer func() { designError(t, s.Close(), nil) }()
	if c := chatCounts(t, s, chat); c.UnreadAnswers != 1 || c.UnreadErrors != 0 {
		t.Fatalf("reopened counts = %d/%d, want 1/0", c.UnreadAnswers, c.UnreadErrors)
	}
	_, turns := readDesignChat(t, s, chat)
	if len(turns) != 4 || turns[3].ID != fourth || !turns[3].Unread || turns[0].Unread {
		t.Fatalf("reopened marks = %+v", turns)
	}
}

func checkUnreadForeignTurns(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, first := newDesignChat(t, s, "first", at)
	designError(t, s.AnswerDesignTurn(ctx, first, 0, "답", DesignTurnMeta{}, at), nil)
	other, otherTurn := newDesignChat(t, s, "other", at)
	designError(t, s.AnswerDesignTurn(ctx, otherTurn, 0, "답", DesignTurnMeta{}, at), nil)
	read, err := s.MarkDesignTurnsRead(ctx, other, []int64{first})
	designError(t, err, nil)
	if read != 0 {
		t.Fatalf("foreign turn read = %d", read)
	}
	if c := chatCounts(t, s, chat); c.UnreadAnswers != 1 {
		t.Fatalf("foreign read changed the owner: %+v", c)
	}
	if _, err = s.MarkDesignTurnsRead(ctx, chat+1000, []int64{first}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("absent chat error = %v", err)
	}
	if c := chatCounts(t, s, chat); c.UnreadAnswers != 1 {
		t.Fatalf("absent chat read changed the owner: %+v", c)
	}
}

func checkUnreadTelegram(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, err := s.TelegramChat(ctx, "sandbox", nil, at)
	designError(t, err, nil)
	turn, err := s.AcceptAssistantTelegram(ctx, 42, 1, "질문", "", "sandbox", nil, at)
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurn(ctx, turn, 0, "답", DesignTurnMeta{}, at), nil)
	if c := chatCounts(t, s, chat); c.UnreadAnswers != 0 || c.UnreadErrors != 0 {
		t.Fatalf("telegram counts = %d/%d, want 0/0", c.UnreadAnswers, c.UnreadErrors)
	}
	if _, turns := readDesignChat(t, s, chat); !turns[0].Unread {
		t.Fatalf("telegram turn mark = %+v", turns)
	}
	checkUnreadByChat(t, s, map[int64]int64{})
}

func checkUnreadColumnAddition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unread.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	t.Cleanup(func() { designError(t, s.Close(), nil) })
	ctx, at := context.Background(), designAt()
	chat, first := newDesignChat(t, s, "old", at)
	designError(t, s.AnswerDesignTurn(ctx, first, 0, "답", DesignTurnMeta{}, at), nil)
	for _, statement := range []string{`DROP TRIGGER design_turn_unread`, `ALTER TABLE design_turns DROP COLUMN unread`} {
		if _, err = s.db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	designError(t, s.Close(), nil)
	readOnly, err := OpenReadOnly(path)
	if readOnly != nil || !errors.Is(err, ErrReadSchemaUnsupported) {
		t.Fatalf("read open without unread column = %v, %v", readOnly, err)
	}
	s, err = Open(path)
	designError(t, err, nil)
	if c := chatCounts(t, s, chat); c.UnreadAnswers != 0 || c.UnreadErrors != 0 {
		t.Fatalf("old turn counted after open: %d/%d", c.UnreadAnswers, c.UnreadErrors)
	}
	_, second, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "new"}, at)
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurn(ctx, second, 0, "답", DesignTurnMeta{}, at), nil)
	if c := chatCounts(t, s, chat); c.UnreadAnswers != 1 || c.UnreadErrors != 0 {
		t.Fatalf("counts after open = %d/%d, want 1/0", c.UnreadAnswers, c.UnreadErrors)
	}
	if _, turns := readDesignChat(t, s, chat); turns[0].Unread || !turns[1].Unread {
		t.Fatalf("marks after open = %+v", turns)
	}
}
