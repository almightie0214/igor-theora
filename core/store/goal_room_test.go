package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func checkGoalRoomInput(t *testing.T) {
	t.Run("rollback includes first room", checkGoalRoomInputFailure)
	for _, same := range []bool{true, false} {
		t.Run(fmt.Sprintf("same request=%t", same), func(t *testing.T) { checkConcurrentGoalRoomInput(t, same) })
	}
}

func checkGoalRoomInputFailure(t *testing.T) {
	s, path := newExecutionStore(t)
	ref := addTasks(t, s)
	ctx, at := t.Context(), designAt()
	r, err := OpenReadOnly(path)
	designError(t, err, nil)
	defer r.Close()
	input := DesignTurnInput{GoalID: ref.GoalID, RequestID: "first", Text: "question", Model: "first model", ScopeMode: "unrestricted"}
	_, err = s.db.Exec(`CREATE TRIGGER reject_first BEFORE INSERT ON design_turns BEGIN SELECT RAISE(ABORT,'turn not saved'); END`)
	designError(t, err, nil)
	if _, err := s.AcceptDesignTurn(ctx, 0, input, at); err == nil || !strings.Contains(err.Error(), "turn not saved") {
		t.Fatal("did not reach failing turn write", err)
	}
	queueCounts(t, r, 0, 0, 0)
	_, err = s.db.Exec(`DROP TRIGGER reject_first`)
	designError(t, err, nil)
	accepted, err := s.AcceptDesignTurn(ctx, 0, input, at)
	designError(t, err, nil)
	room, turns := readDesignChat(t, r, accepted.ChatID)
	if room.GoalID != ref.GoalID || room.Mode != "unrestricted" || room.Model != input.Model || len(turns) != 1 || turns[0].ID != accepted.ID {
		t.Fatal("room and retried first turn not published together", room, turns)
	}
}

func checkConcurrentGoalRoomInput(t *testing.T, same bool) {
	path := filepath.Join(t.TempDir(), "rooms.sqlite3")
	a, err := Open(path)
	designError(t, err, nil)
	defer a.Close()
	ref := addTasks(t, a)
	addGoalText(t, a, seqGoal("other", "work"))
	b, err := Open(path)
	designError(t, err, nil)
	defer b.Close()
	before, err := b.DesignChats(t.Context())
	designError(t, err, nil)
	if len(before) != 0 {
		t.Fatal("registration or viewing created a room", before)
	}
	ctx, at := contractContext(t), designAt()
	input := DesignTurnInput{GoalID: ref.GoalID, RequestID: "first", Text: "first"}
	other := input
	if !same {
		other.RequestID, other.Text = "second", "second"
	}
	type result struct {
		turn DesignDelivery
		err  error
	}
	start, results := make(chan struct{}), make(chan result, 2)
	for i, s := range []*Store{a, b} {
		go func(s *Store, request DesignTurnInput) {
			<-start
			turn, err := s.AcceptDesignTurn(ctx, 0, request, at)
			results <- result{turn, err}
		}(s, []DesignTurnInput{input, other}[i])
	}
	close(start)
	first, second := <-results, <-results
	designError(t, first.err, nil)
	designError(t, second.err, nil)
	if first.turn.ChatID == 0 || first.turn.ChatID != second.turn.ChatID || first.turn.ID == 0 || (first.turn.ID == second.turn.ID) != same {
		t.Fatal("concurrent Goal sends resolved to wrong identities", first, second)
	}
	chat := first.turn.ChatID
	checkGoalRoomRetry(t, a, input, chat)
	checkGoalRoomSendDeliveries(t, b, chat, input, other, same)
}

func checkGoalRoomSendDeliveries(t *testing.T, s *Store, chat int64, input, other DesignTurnInput, same bool) {
	t.Helper()
	deliveries, err := s.DesignDeliveries(t.Context(), chat)
	designError(t, err, nil)
	want := []string{"ready", "queued"}
	if same {
		want = want[:1]
	}
	if len(deliveries) != len(want) {
		t.Fatalf("stored deliveries = %+v; want %d", deliveries, len(want))
	}
	bodies := map[string]string{input.RequestID: input.Text, other.RequestID: other.Text}
	for i, d := range deliveries {
		if d.Delivery != want[i] || d.Text != bodies[d.RequestID] {
			t.Fatalf("unexpected delivery in commit order: %+v", d)
		}
		delete(bodies, d.RequestID)
	}
	_, err = s.AcceptDesignTurn(t.Context(), chat, DesignTurnInput{RequestID: "chat-request", Text: "direct send"}, designAt())
	designError(t, err, ErrDesignTurnPending)
	queueCounts(t, s, 1, len(want), 0)
}

func checkGoalRoomRetry(t *testing.T, s *Store, input DesignTurnInput, chat int64) {
	t.Helper()
	ctx, at := t.Context(), designAt()
	deliveries, err := s.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	retry, err := s.AcceptDesignTurn(ctx, 0, input, at)
	designError(t, err, nil)
	var originalID int64
	for _, original := range deliveries {
		if original.RequestID == input.RequestID {
			originalID = original.ID
			break
		}
	}
	if originalID == 0 || retry.ID != originalID || retry.ChatID != chat {
		t.Fatal("retry changed the original delivery", retry, deliveries)
	}
	for _, change := range []DesignTurnInput{
		{GoalID: input.GoalID, RequestID: input.RequestID, Text: "changed", Mode: input.Mode},
		{GoalID: "other", RequestID: input.RequestID, Text: input.Text, Mode: input.Mode},
	} {
		_, err := s.AcceptDesignTurn(ctx, 0, change, at)
		designError(t, err, ErrDesignRequestChanged)
	}
	if _, err = s.AcceptDesignTurn(ctx, chat, input, at); err == nil {
		t.Fatal("accepted both Goal and room id")
	}
	_, err = s.AcceptDesignTurn(ctx, 0, DesignTurnInput{GoalID: "absent", Text: "first"}, at)
	designError(t, err, sql.ErrNoRows)
}
