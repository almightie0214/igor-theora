package store

import (
	"context"
	"database/sql"

	"path/filepath"
	"reflect"
	"testing"
)

func TestDesignQueue(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"DesignQueueRetryAfterEdit", checkDesignQueueRetryAfterEdit},
		{"DesignQueueClaimSnapshot", checkDesignQueueClaimSnapshot},
		{"DesignDispatchClaimRace", checkDesignDispatchClaimRace},
		{"DesignQueueInvalid", checkDesignQueueInvalid},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkDesignQueueRetryAfterEdit(t *testing.T) {
	for _, action := range []string{"cancel", "promote"} {
		t.Run(action, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "queue.sqlite3")
			s, err := Open(path)
			designError(t, err, nil)
			ctx, at := context.Background(), designAt()
			chat, initial := queuedTurn(t, s, "request")
			input := queueInput("request")
			edited := DesignTurnInput{Text: "edited", Model: `{"model":"changed"}`, RequestedModel: []byte(`{"model":"changed"}`), Attachments: []DesignAttachment{{Name: "new", Mime: "text/plain", Data: []byte("edited")}}}
			current, err := s.EditDesignQueue(ctx, chat, initial.ID, 0, edited, at)
			designError(t, err, nil)
			if current.EditVersion != 1 || current.Text != edited.Text || current.Model != edited.Model || !current.AcceptsChoices {
				t.Fatal(current)
			}
			// Retry uses original client intent, not effective defaults or edited content.
			input.Model = "newly resolved defaults"
			again, err := s.AcceptDesignTurn(ctx, chat, input, at)
			designError(t, err, nil)
			if !reflect.DeepEqual(again, current) {
				t.Fatal(again, current)
			}
			changed := input
			changed.Text = edited.Text
			_, err = s.AcceptDesignTurn(ctx, chat, changed, at)
			designError(t, err, ErrDesignRequestChanged)
			if action == "cancel" {
				current, err = s.CancelDesignQueue(ctx, chat, initial.ID, 1, at)
			} else {
				current, err = s.PromoteDesignQueue(ctx, chat, initial.ID, 1, at)
			}
			designError(t, err, nil)
			if current.EditVersion != 2 {
				t.Fatal(current)
			}
			var repeated DesignDelivery
			if action == "cancel" {
				repeated, err = s.CancelDesignQueue(ctx, chat, initial.ID, 1, at)
			} else {
				repeated, err = s.PromoteDesignQueue(ctx, chat, initial.ID, 1, at)
			}
			designError(t, err, nil)
			if !reflect.DeepEqual(current, repeated) {
				t.Fatal(repeated)
			}
			designError(t, s.Close(), nil)
			s, err = Open(path)
			designError(t, err, nil)
			defer s.Close()
			again, err = s.AcceptDesignTurn(ctx, chat, input, at)
			designError(t, err, nil)
			if !reflect.DeepEqual(again, current) {
				t.Fatal(again, current)
			}
			_, err = s.AcceptDesignTurn(ctx, chat, changed, at)
			designError(t, err, ErrDesignRequestChanged)
			files, err := s.DesignAttachments(ctx, chat)
			designError(t, err, nil)
			if len(files) != 1 || string(files[0].Data) != "edited" {
				t.Fatal(files)
			}
			queueCounts(t, s, 1, 2, 1)
		})
	}
}

func checkDesignQueueClaimSnapshot(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, d := queuedTurn(t, s, "claim")
	_, turns := readDesignChat(t, s, chat)
	firstRun := fieldRun(t, s, "design", "", true)
	designError(t, s.SetDesignTurnRun(ctx, turns[0].ID, firstRun), nil)
	promoted, err := s.PromoteDesignQueue(ctx, chat, d.ID, 0, at)
	designError(t, err, nil)
	if promoted.Delivery != "steer" || promoted.Model != d.Model || !reflect.DeepEqual(promoted.Attachments, d.Attachments) {
		t.Fatal(promoted)
	}
	// Promotion was accepted before the terminal write, so the old input yields.
	designError(t, s.AnswerDesignTurn(ctx, turns[0].ID, firstRun, "done", DesignTurnMeta{}, at), ErrDesignSteered)
	designError(t, s.FinishRun(ctx, firstRun, "succeeded", "", "null", Usage{}, at), nil)
	run := fieldRun(t, s, "design", "", true)
	claimed, err := s.ClaimDesignQueue(ctx, chat, d.ID, 1, run, at)
	designError(t, err, nil)
	if claimed.Delivery != "running" || claimed.RunID != run || claimed.PreviousTurnID == nil || *claimed.PreviousTurnID != turns[0].ID {
		t.Fatal(claimed)
	}
	assertDesignLast(t, s, chat, d.ID)
	_, err = s.EditDesignQueue(ctx, chat, d.ID, 1, DesignTurnInput{Text: "late"}, at)
	designError(t, err, ErrDesignQueueChanged)
	_, err = s.CancelDesignQueue(ctx, chat, d.ID, 2, at)
	designError(t, err, ErrDesignQueueChanged)
	again, err := s.AcceptDesignTurn(ctx, chat, queueInput("claim"), at)
	designError(t, err, nil)
	if !reflect.DeepEqual(again, claimed) {
		t.Fatal(again)
	}
}

func checkDesignDispatchClaimRace(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "dispatch.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	other, err := Open(path)
	designError(t, err, nil)
	defer other.Close()
	ctx, at := context.Background(), designAt()
	chat, first := newDesignChat(t, s, "first", at)
	runs := []int64{fieldRun(t, s, "design", "", true), fieldRun(t, s, "design", "", true)}
	start, results := make(chan struct{}), make(chan error, 2)
	for i, db := range []*Store{s, other} {
		go func(db *Store, run int64) {
			<-start
			_, err := db.ClaimDesignQueue(ctx, chat, first, 0, run, at)
			results <- err
		}(db, runs[i])
	}
	close(start)
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	designError(t, a, nil)
	designError(t, b, ErrDesignQueueChanged)
	turns, err := s.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	if turns[0].PreviousTurnID != nil || turns[0].EditVersion != 1 || turns[0].Delivery != "running" {
		t.Fatal("duplicate claim changed execution root", turns)
	}
}

func checkDesignQueueInvalid(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	for _, input := range []DesignTurnInput{{}, {Text: " \n"}, {Text: "x", Mode: "queue"}, {Text: "x", Mode: "steer"}, {Text: "x", Mode: "unknown", RequestID: "bad"}} {
		if _, err := s.AcceptDesignTurn(ctx, 0, input, at); err == nil {
			t.Fatal(input)
		}
	}
	queueCounts(t, s, 0, 0, 0)
	chat, d := queuedTurn(t, s, "input")
	_, err := s.EditDesignQueue(ctx, chat, d.ID, 1, DesignTurnInput{Text: "stale"}, at)
	designError(t, err, ErrDesignQueueChanged)
	_, err = s.CancelDesignQueue(ctx, chat, d.ID+100, 0, at)
	designError(t, err, sql.ErrNoRows)
	other, _ := newDesignChat(t, s, "other", at)
	_, err = s.CancelDesignQueue(ctx, other, d.ID, 0, at)
	designError(t, err, ErrDesignTurnChatMismatch)
}

func queuedTurn(t *testing.T, s *Store, request string) (int64, DesignDelivery) {
	chat, _ := newDesignChat(t, s, "active", designAt())
	d, err := s.AcceptDesignTurn(context.Background(), chat, queueInput(request), designAt())
	designError(t, err, nil)
	if d.Delivery != "queued" {
		t.Fatal(d)
	}
	return chat, d
}

func fieldRun(t *testing.T, s *Store, stage, result string, open bool) int64 {
	ctx, at := context.Background(), designAt()
	designError(t, addDesignTask(s.db), nil)
	id, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: stage, StartedAt: at})
	designError(t, err, nil)
	if !open {
		designError(t, s.FinishRun(ctx, id, "succeeded", "", result, Usage{}, at), nil)
	}
	return id
}

func assertDesignLast(t *testing.T, s *Store, chat, want int64) {
	var last int64
	designError(t, s.db.QueryRow(`SELECT last_design_turn_id FROM design_chats WHERE id=?`, chat).Scan(&last), nil)
	if last != want {
		t.Fatal("wrong last designer turn", last, want)
	}
}
