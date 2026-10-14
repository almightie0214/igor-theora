package store

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestDesignChatGoalsByPrefix(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx := context.Background()
	at := designAt()
	for _, input := range []struct {
		text, goal string
		at         time.Time
	}{
		{"retro 카드 R1.1를 상담하자", "late", at.Add(time.Minute)},
		{"retro 카드 R1.10를 상담하자", "wrong-card", at},
		{"retro 카드 R1.1를 상담하자", "first", at},
		{"retro 카드 R1.1에 대해 상담하자", "tie", at},
		{"unrelated", "not-first-turn", at},
	} {
		chat, turn := newDesignChat(t, s, input.text, at)
		designError(t, s.AnswerDesignTurn(ctx, turn, 0, "answer", DesignTurnMeta{}, at), nil)
		if input.goal == "not-first-turn" {
			_, next, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "retro 카드 R1.1"}, at)
			designError(t, err, nil)
			designError(t, s.AnswerDesignTurn(ctx, next, 0, "answer", DesignTurnMeta{}, at), nil)
		}
		_, err := s.SaveDesignDraft(ctx, chat, []byte(`{"id":"draft"}`), at)
		designError(t, err, nil)
		_, err = s.BeginDesignRegistration(ctx, chat, 1)
		designError(t, err, nil)
		designError(t, s.FinishDesignRegistration(ctx, chat, input.goal, input.at), nil)
	}
	newDesignChat(t, s, "retro 카드 R1.1", at) // Unregistered chats cannot adopt.
	goals, err := s.DesignChatGoalsByPrefix(ctx, "retro 카드 R1.1")
	designError(t, err, nil)
	if !reflect.DeepEqual(goals, []string{"first", "tie", "late"}) {
		t.Fatal(goals)
	}
}
