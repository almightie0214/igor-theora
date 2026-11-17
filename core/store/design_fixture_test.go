package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func designError(t *testing.T, got, want error) {
	if !errors.Is(got, want) {
		t.Fatalf("error: %v; want %v", got, want)
	}
}

func designAt() time.Time { return time.Date(2026, 10, 12, 12, 0, 0, 0, time.UTC) }

func newDesignChat(t *testing.T, s *Store, text string, at time.Time) (int64, int64) {
	chat, turn, err := s.AddDesignTurn(context.Background(), 0, DesignTurnInput{Text: text}, at)
	designError(t, err, nil)
	return chat, turn
}

func readDesignChat(t *testing.T, s *Store, id int64) (DesignChat, []DesignTurn) {
	chat, turns, err := s.DesignChat(context.Background(), id)
	designError(t, err, nil)
	return chat, turns
}

const choiceCard = `{"questions":[{"title":"방식 선택","description":"방식을 고르세요","options":[{"id":"a","label":"첫째"},{"id":"b","label":"둘째"}],"recommended":"a"},{"title":"다음 방식","description":"다음 방식을 고르세요","options":[{"id":"a","label":"첫째"},{"id":"b","label":"둘째"}],"recommended":"b"}]}`

func choiceSource(t *testing.T, s *Store) (DesignDelivery, DesignDelivery, int64) {
	ctx, at := context.Background(), designAt()
	d, err := s.AcceptDesignTurn(ctx, 0, DesignTurnInput{Text: "질문 요청", AcceptsChoices: true}, at)
	designError(t, err, nil)
	q, err := s.AcceptDesignTurn(ctx, d.ChatID, queueInput("waiting"), at)
	designError(t, err, nil)
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	d, err = s.ClaimDesignQueue(ctx, d.ChatID, d.ID, d.EditVersion, run, at)
	designError(t, err, nil)
	return d, q, run
}

func queueInput(request string) DesignTurnInput {
	return DesignTurnInput{Text: "original  \n", Mode: "queue", RequestID: request,
		RequestedModel: json.RawMessage(`{"provider":"codex","model":"test","effort":"high","service_tier":"priority","context_tokens":100}`),
		Model:          `{"provider":"codex","model":"test","effort":"high","service_tier":"priority","context_tokens":100}`,
		AcceptsChoices: true, Attachments: []DesignAttachment{{Name: "notes", Mime: "text/plain", Data: []byte("original")}}}
}

const registerChoiceCard = `{"kind":"register","questions":[{"title":"Goal ready를 등록할까요?","options":[{"id":"go","label":"등록"},{"id":"later","label":"아직"}],"recommended":"go"}]}`

func registerChoiceSource(t *testing.T, s *Store) (int64, int64, int64) {
	t.Helper()
	ctx, at := t.Context(), designAt()
	chat := readyDraft(t, s)
	run := fieldRun(t, s, "design_review", `{"goal":"ready","revision":1,"review":{"verdict":"pass"}}`, false)
	res, err := s.db.Exec(`INSERT INTO design_turns(chat_id,kind,text,created_at,run_id,delivery,accepts_choices) VALUES(?,'review','review',?,?,'running',1)`, chat, timestamp(at), run)
	designError(t, err, nil)
	turn, err := res.LastInsertId()
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurnThen(ctx, turn, run, "PASS", DesignTurnMeta{Decision: json.RawMessage(registerChoiceCard), Notice: "ready"}, at, nil), nil)
	return chat, turn, run
}

func queueCounts(t *testing.T, s *Store, chats, turns, files int) {
	for table, want := range map[string]int{"design_chats": chats, "design_turns": turns, "design_attachments": files} {
		var got int
		designError(t, s.db.QueryRow("SELECT count(*) FROM "+table).Scan(&got), nil)
		if got != want {
			t.Fatalf("%s: %d, want %d", table, got, want)
		}
	}
}
