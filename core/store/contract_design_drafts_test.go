package store

import (
	"context"
	"testing"
	"time"
)

func TestDesignDrafts(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "draft chat", at)
	designError(t, s.AnswerDesignTurn(ctx, turn, 17, "answer", DesignTurnMeta{}, at), nil)
	checkDesignDraftRevisions(t, s, chat)
	checkDesignDraftAfterRegistration(t, s, chat, at)
}

func checkDesignDraftRevisions(t *testing.T, s *Store, chat int64) {
	ctx, at := context.Background(), designAt()
	for _, tc := range []struct {
		id   string
		want int64
	}{{"first", 1}, {"second", 1}, {"first", 2}, {"first", 3}} {
		revision, err := s.PutDesignDraft(ctx, chat, tc.id, []byte(`{"title":"`+tc.id+` draft","id":"`+tc.id+`"}`), at)
		designError(t, err, nil)
		if revision != tc.want {
			t.Fatalf("%s revision = %d, want %d", tc.id, revision, tc.want)
		}
	}
	drafts, err := s.DesignDrafts(ctx, chat)
	designError(t, err, nil)
	if len(drafts) != 2 || drafts[0].ID != "first" || drafts[0].Revision != 3 || drafts[0].Title != "first draft" || drafts[1].ID != "second" || drafts[1].Revision != 1 {
		t.Fatalf("drafts = %+v", drafts)
	}
	// One draft's Goal link is independent of the other's and survives a resave.
	if _, err := s.db.Exec(`UPDATE design_drafts SET goal_id='registered' WHERE chat_id=? AND id='first'`, chat); err != nil {
		t.Fatal(err)
	}
	revision, err := s.PutDesignDraft(ctx, chat, "first", []byte(`{"title":"edited"}`), at)
	designError(t, err, nil)
	drafts, err = s.DesignDrafts(ctx, chat)
	designError(t, err, nil)
	if revision != 4 || drafts[0].GoalID != "registered" || drafts[1].GoalID != "" || string(drafts[0].Body) != `{"title":"edited"}` {
		t.Fatalf("draft links = %+v", drafts)
	}
	if _, err := s.PutDesignDraft(ctx, chat, " ", nil, at); err == nil {
		t.Fatal("accepted a draft without an id")
	}
}

// A chat that owns a registered Goal still takes input, draft saves and dispatch.
func checkDesignDraftAfterRegistration(t *testing.T, s *Store, chat int64, at time.Time) {
	ctx := context.Background()
	if _, err := s.db.Exec(`UPDATE design_chats SET goal_id='goal-of-chat',draft='',registering_revision=2,registering_turn_id=1 WHERE id=?`, chat); err != nil {
		t.Fatal(err)
	}
	turn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "after registration"}, at)
	designError(t, err, nil)
	revision, err := s.PutDesignDraft(ctx, chat, "first", []byte(`{"title":"after"}`), at)
	designError(t, err, nil)
	pending, err := s.PendingDesignTurn(ctx)
	designError(t, err, nil)
	if turn.ID == 0 || revision != 5 || pending == nil || pending.ID != turn.ID {
		t.Fatalf("turn = %+v, revision = %d, pending = %+v", turn, revision, pending)
	}
	// The accepted input clears an older registration marker and its processing
	// answer, so no stale marker blocks later writes.
	stored, _ := readDesignChat(t, s, chat)
	if stored.RegisteringRevision != nil || stored.GoalID != "goal-of-chat" {
		t.Fatalf("stale marker survived accepted input: %+v", stored)
	}
}
