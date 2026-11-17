package store

import (
	"context"
	"fmt"
	"reflect"
	"testing"
)

func TestDesignAsks(t *testing.T) {
	t.Run("pending kinds and lifecycle", checkDesignAsksPending)
	for _, count := range []int{0, 1, 8} {
		t.Run(fmt.Sprintf("single query/%d", count), func(t *testing.T) {
			s, path := newExecutionStore(t)
			want := make([]DesignAsk, 0)
			for range count {
				chat, err := s.AddDesignChat(t.Context(), "sandbox", nil, designAt())
				designError(t, err, nil)
				for _, kind := range []string{"draft", "revise"} {
					turn := seedDesignAsk(t, s, chat, kind)
					want = append(want, DesignAsk{chat, "", turn, kind})
				}
			}
			statements := wrapWriterWait(t, s, path, nil, nil)
			*statements = 0
			got, err := s.DesignAsks(t.Context())
			designError(t, err, nil)
			if *statements != 1 || !reflect.DeepEqual(got, want) {
				t.Fatalf("DesignAsks statements=%d got=%+v want=%+v", *statements, got, want)
			}
		})
	}
}

func checkDesignAsksPending(t *testing.T) {
	s := newStore(t)
	ctx, at := t.Context(), designAt()
	first, err := s.AddDesignChat(ctx, "sandbox", nil, at)
	designError(t, err, nil)
	second, err := s.AddDesignChat(ctx, "sandbox", nil, at)
	designError(t, err, nil)
	_, err = s.db.Exec(`UPDATE design_chats SET title=CASE id WHEN ? THEN '먼저' ELSE '다음' END`, first)
	designError(t, err, nil)
	// Insert the later chat's turn first so chat/turn ordering is observable.
	secondTurn := seedDesignAsk(t, s, second, "revise")
	firstTurn := seedDesignAsk(t, s, first, "draft")
	nextTurn := seedDesignAsk(t, s, first, "revise")
	for _, kind := range []string{"", "register"} {
		seedDesignAsk(t, s, first, kind)
	}
	answered := seedDesignAsk(t, s, first, "draft")
	_, err = s.AnswerDesignChoice(ctx, first, answered, []DesignAnswer{{OptionID: "go"}}, DesignTurnInput{RequestID: "answer-ask"}, at)
	designError(t, err, nil)
	closed := seedDesignAsk(t, s, second, "revise")
	designError(t, s.CloseDesignChoice(ctx, second, closed, at), nil)
	failed := seedDesignAsk(t, s, second, "draft")
	_, err = s.db.Exec(`UPDATE design_turns SET error='failed' WHERE id=?`, failed)
	designError(t, err, nil)
	incomplete := seedDesignAsk(t, s, second, "revise")
	_, err = s.db.Exec(`UPDATE design_turns SET answer=NULL WHERE id=?`, incomplete)
	designError(t, err, nil)
	got, err := s.DesignAsks(ctx)
	designError(t, err, nil)
	want := []DesignAsk{{first, "먼저", firstTurn, "draft"}, {first, "먼저", nextTurn, "revise"}, {second, "다음", secondTurn, "revise"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pending asks=%+v want=%+v", got, want)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = s.DesignAsks(canceled)
	designError(t, err, context.Canceled)
	_, err = s.db.Exec(`DROP TABLE design_turns`)
	designError(t, err, nil)
	if _, err = s.DesignAsks(ctx); err == nil {
		t.Fatal("query failure hidden")
	}
}

func seedDesignAsk(t *testing.T, s *Store, chat int64, kind string) int64 {
	t.Helper()
	card := fmt.Sprintf(`{"kind":%q,"questions":[{"title":"초안을 쓸까요?","options":[{"id":"go","label":"작성"},{"id":"later","label":"아직"}],"recommended":"go"}]}`, kind)
	result, err := s.db.Exec(`INSERT INTO design_turns(chat_id,text,created_at,delivery,accepts_choices,answer,decision) VALUES(?,'질문',?,'done',1,'골라 주세요',?)`, chat, timestamp(designAt()), card)
	designError(t, err, nil)
	turn, err := result.LastInsertId()
	designError(t, err, nil)
	return turn
}
