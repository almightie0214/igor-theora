package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestStoreDesignTurnStop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "design.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	t.Cleanup(func() { designError(t, s.Close(), nil) })
	ctx, at := context.Background(), designAt()
	chat, turn, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "question", Attachments: []DesignAttachment{{Name: "note.txt", Mime: "text/plain", Data: []byte("keep me")}}}, at)
	designError(t, err, nil)
	_, err = s.SaveDesignDraft(ctx, chat, []byte(`{"id":"g","title":"draft"}`), at)
	designError(t, err, nil)
	other, otherTurn := newDesignChat(t, s, "other", at)
	otherBefore, otherTurns := readDesignChat(t, s, other)
	before, turnsBefore := readDesignChat(t, s, chat)
	attachments, err := s.DesignAttachments(ctx, chat)
	designError(t, err, nil)
	t.Run("reject invalid and mismatched targets", func(t *testing.T) {
		for _, ids := range [][2]int64{{0, turn}, {chat, 0}, {-1, turn}, {chat, -1}} {
			if err := s.StopDesignTurn(ctx, ids[0], ids[1], at); err == nil {
				t.Fatal("accepted invalid ids", ids)
			}
		}
		designError(t, s.StopDesignTurn(ctx, chat+100, turn, at), sql.ErrNoRows)
		designError(t, s.StopDesignTurn(ctx, chat, turn+100, at), sql.ErrNoRows)
		designError(t, s.StopDesignTurn(ctx, other, turn, at), ErrDesignTurnChatMismatch)
		after, turns := readDesignChat(t, s, chat)
		if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turnsBefore, turns) {
			t.Fatal("rejected stop changed chat", after, turns)
		}
	})
	stoppedAt := at.Add(time.Minute)
	designError(t, s.StopDesignTurn(ctx, chat, turn, stoppedAt), nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	c, turns := readDesignChat(t, s, chat)
	want := turnsBefore[0]
	want.Error, want.AnsweredAt = DesignTurnStopped, stoppedAt
	before.Pending, before.Error = false, DesignTurnStopped
	if !reflect.DeepEqual(c, before) || !reflect.DeepEqual(turns, []DesignTurn{want}) {
		t.Fatal(c, turns)
	}
	gotAttachments, err := s.DesignAttachments(ctx, chat)
	designError(t, err, nil)
	otherAfter, gotOtherTurns := readDesignChat(t, s, other)
	if !reflect.DeepEqual(attachments, gotAttachments) || !reflect.DeepEqual(otherBefore, otherAfter) || !reflect.DeepEqual(otherTurns, gotOtherTurns) {
		t.Fatal("stop changed attachments or another chat")
	}
	pending, err := s.PendingDesignTurn(ctx)
	designError(t, err, nil)
	if pending == nil || pending.ID != otherTurn {
		t.Fatal("stopped turn remained pending", pending)
	}
	designError(t, s.StopDesignTurn(ctx, chat, turn, at.Add(2*time.Minute)), ErrDesignTurnNotPending)
	_, turns = readDesignChat(t, s, chat)
	if !reflect.DeepEqual(turns, []DesignTurn{want}) {
		t.Fatal("repeated stop changed timestamp", turns)
	}
	t.Run("single winner", testDesignStopWinner)
	t.Run("write failure", testDesignStopWriteFailure)
}

func testDesignStopWinner(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	for _, first := range []string{"stop", "reply", "failure"} {
		chat, turn := newDesignChat(t, s, first, at)
		switch first {
		case "stop":
			designError(t, s.StopDesignTurn(ctx, chat, turn, at), nil)
			if err := s.AnswerDesignTurn(ctx, turn, 99, "late", DesignTurnMeta{}, at.Add(time.Minute)); err == nil {
				t.Fatal("late answer accepted")
			}
			designError(t, s.FailDesignTurn(ctx, turn, 99, "late failure", DesignTurnMeta{}), nil)
		case "reply":
			designError(t, s.AnswerDesignTurn(ctx, turn, 17, "answer", DesignTurnMeta{}, at), nil)
		case "failure":
			designError(t, s.FailDesignTurn(ctx, turn, 17, "failure", DesignTurnMeta{}), nil)
		}
		before, turnsBefore := readDesignChat(t, s, chat)
		designError(t, s.StopDesignTurn(ctx, chat, turn, at.Add(time.Minute)), ErrDesignTurnNotPending)
		after, turns := readDesignChat(t, s, chat)
		if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turnsBefore, turns) {
			t.Fatal(first, after, turns)
		}
		if first == "stop" && (turns[0].Error != DesignTurnStopped || turns[0].Answer != "" || turns[0].RunID != 0 || !turns[0].AnsweredAt.Equal(at)) {
			t.Fatal("reply overwrote stop", turns)
		}
	}
	chat, turn := newDesignChat(t, s, "registered", at)
	designError(t, s.AnswerDesignTurn(ctx, turn, 17, "answer", DesignTurnMeta{}, at), nil)
	_, err := s.SaveDesignDraft(ctx, chat, []byte(`{"id":"g"}`), at)
	designError(t, err, nil)
	_, err = s.BeginDesignRegistration(ctx, chat, 1)
	designError(t, err, nil)
	designError(t, s.StopDesignTurn(ctx, chat, turn, at), ErrDesignRegistering)
	designError(t, s.FinishDesignRegistration(ctx, chat, "g", at), nil)
	designError(t, s.StopDesignTurn(ctx, chat, turn, at), ErrDesignChatRegistered)
}

func testDesignStopWriteFailure(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "question", at)
	before, turnsBefore := readDesignChat(t, s, chat)
	_, err := s.db.Exec(`CREATE TRIGGER reject_design_stop BEFORE UPDATE OF error ON design_turns BEGIN SELECT RAISE(ABORT,'stop write failed'); END`)
	designError(t, err, nil)
	if err := s.StopDesignTurn(ctx, chat, turn, at); err == nil {
		t.Fatal("write failure ignored")
	}
	after, turns := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turnsBefore, turns) {
		t.Fatal("failed write changed state", after, turns)
	}
}

func TestStoreDesignTurnRun(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "question", at)
	for _, run := range []int64{17, 18} {
		designError(t, s.SetDesignTurnRun(ctx, turn, run), nil)
		c, turns := readDesignChat(t, s, chat)
		pending, err := s.PendingDesignTurn(ctx)
		designError(t, err, nil)
		if !c.Pending || turns[0].RunID != run || pending == nil || pending.RunID != run {
			t.Fatal(c, turns, pending)
		}
	}
	stoppedAt := at.Add(time.Minute)
	designError(t, s.StopDesignTurn(ctx, chat, turn, stoppedAt), nil)
	designError(t, s.SetDesignTurnRun(ctx, turn, 99), ErrDesignTurnNotPending)
	meta := DesignTurnMeta{AnsweredModel: "codex/model", ContextUsed: 123, ContextWindow: 1000}
	designError(t, s.FinishStoppedDesignTurn(ctx, turn, 18, meta), nil)
	_, turns := readDesignChat(t, s, chat)
	want := DesignTurn{ID: turn, ChatID: chat, Text: "question", CreatedAt: at, RunID: 18, Error: DesignTurnStopped, AnsweredAt: stoppedAt, AnsweredModel: meta.AnsweredModel, ContextUsed: 123, ContextWindow: 1000}
	if !reflect.DeepEqual(turns, []DesignTurn{want}) {
		t.Fatal(turns)
	}
	for _, invalid := range []DesignTurnMeta{{}, {AnsweredModel: "/"}, {AnsweredModel: "codex/"}, {AnsweredModel: "/model"}, {AnsweredModel: "codex/model", ContextUsed: -1}, {AnsweredModel: "codex/model", ContextWindow: -1}} {
		designError(t, s.FinishStoppedDesignTurn(ctx, turn, 99, invalid), nil)
		_, turns = readDesignChat(t, s, chat)
		if !reflect.DeepEqual(turns, []DesignTurn{want}) {
			t.Fatal("finish erased measurement or run", turns)
		}
	}
	_, waiting := newDesignChat(t, s, "waiting", at)
	if err := s.FinishStoppedDesignTurn(ctx, waiting, 99, meta); err == nil {
		t.Fatal("finished a pending turn as stopped")
	}
	designError(t, s.SetDesignTurnRun(ctx, waiting+100, 99), ErrDesignTurnNotPending)
	t.Run("unlinked finish", testDesignStoppedUnlinkedRun)
	_, err := s.db.Exec(`CREATE TRIGGER reject_design_run BEFORE UPDATE OF run_id ON design_turns BEGIN SELECT RAISE(ABORT,'run write failed'); END`)
	designError(t, err, nil)
	if err := s.SetDesignTurnRun(ctx, waiting, 99); err == nil || err == ErrDesignTurnNotPending {
		t.Fatal("DB error not distinguished", err)
	}
}

func testDesignStoppedUnlinkedRun(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "unlinked", at)
	designError(t, s.StopDesignTurn(ctx, chat, turn, at), nil)
	designError(t, s.FinishStoppedDesignTurn(ctx, turn, 99, DesignTurnMeta{AnsweredModel: "codex/model"}), nil)
	_, turns := readDesignChat(t, s, chat)
	want := DesignTurn{ID: turn, ChatID: chat, Text: "unlinked", CreatedAt: at, RunID: 99, Error: DesignTurnStopped, AnsweredAt: at, AnsweredModel: "codex/model"}
	if !reflect.DeepEqual(turns, []DesignTurn{want}) {
		t.Fatal(turns)
	}
}

func TestStoreDesignTurnDraft(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "question", at)
	other, otherTurn := newDesignChat(t, s, "other", at)
	for _, ids := range [][2]int64{{0, turn}, {chat, 0}, {chat, -1}} {
		if _, err := s.SaveDesignTurnDraft(ctx, ids[0], ids[1], []byte(`{}`), at); err == nil {
			t.Fatal("accepted invalid ids", ids)
		}
	}
	_, err := s.SaveDesignTurnDraft(ctx, chat, otherTurn, []byte(`{}`), at)
	designError(t, err, ErrDesignTurnChatMismatch)
	_, err = s.SaveDesignTurnDraft(ctx, chat, turn+100, []byte(`{}`), at)
	designError(t, err, sql.ErrNoRows)
	revision, err := s.SaveDesignTurnDraft(ctx, chat, turn, []byte(`{"id":"saved"}`), at.Add(time.Minute))
	designError(t, err, nil)
	if revision != 1 {
		t.Fatal(revision)
	}
	designError(t, s.StopDesignTurn(ctx, chat, turn, at.Add(2*time.Minute)), nil)
	before, _ := readDesignChat(t, s, chat)
	_, err = s.SaveDesignTurnDraft(ctx, chat, turn, []byte(`{"id":"late"}`), at.Add(3*time.Minute))
	designError(t, err, ErrDesignTurnNotPending)
	afterRejected, _ := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(before, afterRejected) {
		t.Fatal("rejected save changed draft, revision or timestamp", afterRejected)
	}
	_, next, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "next"}, at.Add(4*time.Minute))
	designError(t, err, nil)
	_, err = s.SaveDesignTurnDraft(ctx, chat, turn, []byte(`{"id":"still late"}`), at)
	designError(t, err, ErrDesignTurnNotPending)
	after, _ := readDesignChat(t, s, chat)
	if string(after.Draft) != `{"id":"saved"}` || after.Revision != before.Revision || string(before.Draft) != string(after.Draft) {
		t.Fatal("late save overwrote pre-stop draft", after)
	}
	revision, err = s.SaveDesignTurnDraft(ctx, chat, next, []byte(`{"id":"next"}`), at)
	designError(t, err, nil)
	if revision != 2 {
		t.Fatal(revision)
	}
	_, err = s.SaveDesignTurnDraft(ctx, other, otherTurn, []byte(`{"id":"other"}`), at)
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurn(ctx, otherTurn, 17, "done", DesignTurnMeta{}, at), nil)
	_, err = s.SaveDesignTurnDraft(ctx, other, otherTurn, []byte(`{}`), at)
	designError(t, err, ErrDesignTurnNotPending)
}
