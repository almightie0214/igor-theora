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
		{"DesignQueueHoldSteer", checkDesignQueueHoldSteer},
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

func checkDesignQueueHoldSteer(t *testing.T) {
	t.Run("hold", testDesignQueueHold)
	t.Run("stale queued hold", testDesignQueuedHoldConflict)
	t.Run("run bound", testDesignQueueBound)
	t.Run("choice before hold retry", testDesignQueueHoldChoice)
	t.Run("edit and stop", testDesignSteerStop)
	t.Run("pause", func(t *testing.T) { testDesignQueuePause(t, false) })
	t.Run("failure", func(t *testing.T) { testDesignQueuePause(t, true) })
}

func designSteerFixture(t *testing.T) (*Store, DesignDelivery, DesignDelivery, DesignDelivery, int64) {
	s := newStore(t)
	active, queued, run := choiceSource(t, s)
	input := queueInput("steer")
	input.Mode = "steer"
	steer, err := s.AcceptDesignTurn(context.Background(), active.ChatID, input, designAt())
	designError(t, err, nil)
	if active.Delivery != "running" || queued.Delivery != "queued" || steer.Delivery != "steer" {
		t.Fatal(active, queued, steer)
	}
	return s, active, queued, steer, run
}

func testDesignQueuedHoldConflict(t *testing.T) {
	for _, change := range []string{"edit", "pause"} {
		t.Run(change, func(t *testing.T) { testDesignQueuedHoldVersions(t, change) })
	}
}

func testDesignQueuedHoldVersions(t *testing.T, change string) {
	s, active, queued, steer, _ := designSteerFixture(t)
	ctx, at := context.Background(), designAt()
	chat, target := active.ChatID, queued
	if change == "pause" {
		target = steer
	}
	for i := 0; i < 2; i++ {
		if change == "pause" && i == 1 {
			designError(t, s.PauseDesignQueue(ctx, chat), nil)
			continue
		}
		var err error
		target, err = s.EditDesignQueue(ctx, chat, target.ID, target.EditVersion, DesignTurnInput{Text: "edited queue"}, at)
		designError(t, err, nil)
	}
	before, err := s.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	if change == "pause" {
		target = before[2]
	}
	state, err := s.DesignInputState(ctx, chat)
	designError(t, err, nil)
	beforeChat, _ := readDesignChat(t, s, chat)
	if target.Delivery != "queued" || target.EditVersion != 2 || state.QueuePaused != (change == "pause") {
		t.Fatal("queued setup", target, state)
	}
	for _, tc := range []struct {
		name    string
		version int64
		want    error
	}{
		{"previous", 1, nil},
		{"current", 2, ErrDesignQueueChanged},
		{"older", 0, ErrDesignQueueChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.HoldDesignQueue(ctx, chat, target.ID, tc.version, at.AddDate(0, 0, 1))
			designError(t, err, tc.want)
			if tc.want == nil && !reflect.DeepEqual(got, target) {
				t.Fatal("hold did not return the current row", got, target)
			}
			after, err := s.DesignDeliveries(ctx, chat)
			designError(t, err, nil)
			afterState, err := s.DesignInputState(ctx, chat)
			designError(t, err, nil)
			afterChat, _ := readDesignChat(t, s, chat)
			if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(state, afterState) || !reflect.DeepEqual(beforeChat, afterChat) {
				t.Fatal("hold changed state", after, afterState, afterChat)
			}
		})
	}
}

func testDesignQueueBound(t *testing.T) {
	for _, delivery := range []string{"steer", "queued"} {
		t.Run(delivery, func(t *testing.T) {
			s, active, _, steer, _ := designSteerFixture(t)
			ctx, at := context.Background(), designAt()
			if delivery == "queued" {
				_, err := s.HoldDesignQueue(ctx, active.ChatID, steer.ID, steer.EditVersion, at)
				designError(t, err, nil)
			}
			run := fieldRun(t, s, "design", "", true)
			designError(t, s.SetDesignTurnRun(ctx, steer.ID, run), nil)
			before, err := s.DesignDeliveries(ctx, active.ChatID)
			designError(t, err, nil)
			if before[2].Delivery != delivery || before[2].RunID != run {
				t.Fatal("run-bound setup", before[2])
			}
			_, err = s.HoldDesignQueue(ctx, active.ChatID, steer.ID, steer.EditVersion, at)
			designError(t, err, ErrDesignQueueChanged)
			after, err := s.DesignDeliveries(ctx, active.ChatID)
			designError(t, err, nil)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("run-bound hold changed rows", before, after)
			}
		})
	}
}

func testDesignQueueHoldChoice(t *testing.T) {
	s, active, _, steer, run := designSteerFixture(t)
	ctx, at := context.Background(), designAt()
	held, err := s.HoldDesignQueue(ctx, active.ChatID, steer.ID, steer.EditVersion, at)
	designError(t, err, nil)
	publishChoice(t, s, active, run)
	chat, _ := readDesignChat(t, s, active.ChatID)
	if chat.PendingChoiceID != active.ID {
		t.Fatal("choice was not published", chat)
	}
	before, err := s.DesignDeliveries(ctx, active.ChatID)
	designError(t, err, nil)
	_, err = s.HoldDesignQueue(ctx, active.ChatID, steer.ID, steer.EditVersion, at)
	designError(t, err, ErrDesignChoicePending)
	after, err := s.DesignDeliveries(ctx, active.ChatID)
	designError(t, err, nil)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("choice rejection changed rows", before, after)
	}
	designError(t, s.CloseDesignChoice(ctx, active.ChatID, active.ID, at), nil)
	again, err := s.HoldDesignQueue(ctx, active.ChatID, steer.ID, steer.EditVersion, at)
	designError(t, err, nil)
	if !reflect.DeepEqual(held, again) {
		t.Fatal("retry after closing choice", held, again)
	}
}

func testDesignQueueHold(t *testing.T) {
	s, active, queued, steer, run := designSteerFixture(t)
	ctx, at := context.Background(), designAt()
	chat := active.ChatID
	other, ready := newDesignChat(t, s, "ready", at)
	before, err := s.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	otherBefore, err := s.DesignDeliveries(ctx, other)
	designError(t, err, nil)
	for _, target := range []struct{ chat, turn, version int64 }{
		{chat, queued.ID, queued.EditVersion},
		{chat, active.ID, active.EditVersion},
		{chat, steer.ID, steer.EditVersion + 1},
		{other, ready, 0},
	} {
		_, err = s.HoldDesignQueue(ctx, target.chat, target.turn, target.version, at)
		designError(t, err, ErrDesignQueueChanged)
	}
	after, err := s.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	otherAfter, err := s.DesignDeliveries(ctx, other)
	designError(t, err, nil)
	if !reflect.DeepEqual(after, before) || !reflect.DeepEqual(otherAfter, otherBefore) {
		t.Fatal("rejected hold changed a row", after, otherAfter)
	}
	pending, err := s.DesignSteerPending(ctx, active.ID)
	designError(t, err, nil)
	if !pending {
		t.Fatal("steer missing before hold")
	}
	held, err := s.HoldDesignQueue(ctx, chat, steer.ID, steer.EditVersion, at)
	designError(t, err, nil)
	want := steer
	want.Delivery, want.EditVersion = "queued", steer.EditVersion+1
	if !reflect.DeepEqual(held, want) {
		t.Fatal(held, want)
	}
	repeated, err := s.HoldDesignQueue(ctx, chat, steer.ID, steer.EditVersion, at)
	designError(t, err, nil)
	if !reflect.DeepEqual(repeated, held) {
		t.Fatal(repeated, held)
	}
	_, err = s.HoldDesignQueue(ctx, chat, held.ID, held.EditVersion, at)
	designError(t, err, ErrDesignQueueChanged)
	after, err = s.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	if !reflect.DeepEqual(after[2], held) {
		t.Fatal("rejected hold changed queued row", after[2])
	}
	pending, err = s.DesignSteerPending(ctx, active.ID)
	designError(t, err, nil)
	if pending {
		t.Fatal("held input still interrupts")
	}
	input := queueInput("cancel-steer")
	input.Mode = "steer"
	cancelTurn, err := s.AcceptDesignTurn(ctx, chat, input, at)
	designError(t, err, nil)
	pending, err = s.DesignSteerPending(ctx, active.ID)
	designError(t, err, nil)
	if !pending {
		t.Fatal("new steer not visible")
	}
	canceled, err := s.CancelDesignQueue(ctx, chat, cancelTurn.ID, cancelTurn.EditVersion, at)
	designError(t, err, nil)
	want = cancelTurn
	want.Delivery, want.EditVersion = "cancelled", cancelTurn.EditVersion+1
	if !reflect.DeepEqual(canceled, want) {
		t.Fatal(canceled, want)
	}
	again, err := s.CancelDesignQueue(ctx, chat, cancelTurn.ID, cancelTurn.EditVersion, at)
	designError(t, err, nil)
	if !reflect.DeepEqual(again, canceled) {
		t.Fatal(again, canceled)
	}
	pending, err = s.DesignSteerPending(ctx, active.ID)
	designError(t, err, nil)
	if pending {
		t.Fatal("canceled input still interrupts")
	}
	designError(t, s.AnswerDesignTurn(ctx, active.ID, run, "answer", DesignTurnMeta{}, at), nil)
	designError(t, s.FinishRun(ctx, run, "succeeded", "", "null", Usage{}, at), nil)
	testDesignHeldDispatch(t, s, queued, held)
}

func testDesignHeldDispatch(t *testing.T, s *Store, queued, held DesignDelivery) {
	ctx, at := context.Background(), designAt()
	for _, turn := range []DesignDelivery{queued, held} {
		pending, err := s.PendingDesignTurn(ctx)
		designError(t, err, nil)
		if pending == nil || pending.ID != turn.ID {
			t.Fatal("waiting order changed", pending, turn)
		}
		run := fieldRun(t, s, "design", "", true)
		claimed, err := s.ClaimDesignQueue(ctx, turn.ChatID, turn.ID, turn.EditVersion, run, at)
		designError(t, err, nil)
		if claimed.Text != turn.Text || claimed.Model != turn.Model || !reflect.DeepEqual(claimed.Attachments, turn.Attachments) {
			t.Fatal("held contents changed", claimed, turn)
		}
		designError(t, s.AnswerDesignTurn(ctx, turn.ID, run, "answer", DesignTurnMeta{}, at), nil)
		designError(t, s.FinishRun(ctx, run, "succeeded", "", "null", Usage{}, at), nil)
	}
}

func editDesignSteer(t *testing.T, s *Store, active, steer DesignDelivery) DesignDelivery {
	ctx, at := context.Background(), designAt()
	chat := active.ChatID
	invalid := DesignTurnInput{Text: "bad", Attachments: []DesignAttachment{{Name: "bad/name", Mime: "text/plain"}}}
	if _, err := s.EditDesignQueue(ctx, chat, steer.ID, steer.EditVersion, invalid, at); err == nil {
		t.Fatal("invalid attachment accepted")
	}
	rows, err := s.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	if !reflect.DeepEqual(rows[2], steer) {
		t.Fatal("invalid edit changed steer", rows[2])
	}
	input := DesignTurnInput{Text: "edited", Model: `{"model":"changed"}`, RequestedModel: []byte(`{"model":"changed"}`), Attachments: []DesignAttachment{{Name: "new", Mime: "text/plain", Data: []byte("edited bytes")}}}
	edited, err := s.EditDesignQueue(ctx, chat, steer.ID, steer.EditVersion, input, at)
	designError(t, err, nil)
	if edited.Delivery != "steer" || edited.EditVersion != steer.EditVersion+1 || edited.Text != input.Text || edited.Model != input.Model || len(edited.Attachments) != 1 || edited.Attachments[0].Name != "new" {
		t.Fatal(edited)
	}
	_, err = s.EditDesignQueue(ctx, chat, steer.ID, steer.EditVersion, input, at)
	designError(t, err, ErrDesignQueueChanged)
	return edited
}

func testDesignSteerStop(t *testing.T) {
	s, active, queued, steer, run := designSteerFixture(t)
	ctx, at := context.Background(), designAt()
	chat := active.ChatID
	edited := editDesignSteer(t, s, active, steer)
	before, err := s.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	designError(t, s.StopDesignTurn(ctx, chat, active.ID, at), nil)
	state, err := s.DesignInputState(ctx, chat)
	designError(t, err, nil)
	after, err := s.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	if state.QueuePaused || !reflect.DeepEqual(before[1:], after[1:]) || after[0].Error != DesignTurnStopped {
		t.Fatal("stop changed waiting inputs", state, after)
	}
	designError(t, s.FinishStoppedDesignTurn(ctx, active.ID, run, DesignTurnMeta{}), nil)
	testDesignSteerDispatch(t, s, active, queued, edited, run)
}

func testDesignSteerDispatch(t *testing.T, s *Store, active, queued, edited DesignDelivery, run int64) {
	ctx, at := context.Background(), designAt()
	chat := active.ChatID
	nextRun := fieldRun(t, s, "design", "", true)
	_, err := s.ClaimDesignQueue(ctx, chat, edited.ID, edited.EditVersion, nextRun, at)
	designError(t, err, ErrDesignQueueChanged)
	designError(t, s.FinishRun(ctx, run, "interrupted", "interrupted", "null", Usage{}, at), nil)
	pending, err := s.PendingDesignTurn(ctx)
	designError(t, err, nil)
	if pending == nil || pending.ID != edited.ID || pending.Text != edited.Text || pending.Model != edited.Model {
		t.Fatal("edited steer not first", pending)
	}
	claimed, err := s.ClaimDesignQueue(ctx, chat, edited.ID, edited.EditVersion, nextRun, at)
	designError(t, err, nil)
	if claimed.Text != edited.Text || claimed.Model != edited.Model || len(claimed.Attachments) != 1 || claimed.Attachments[0].Name != "new" {
		t.Fatal(claimed)
	}
	file, err := s.DesignAttachmentData(ctx, claimed.Attachments[0].ID)
	designError(t, err, nil)
	if file.TurnID != edited.ID || string(file.Data) != "edited bytes" {
		t.Fatal("edited attachment bytes not stored", file)
	}
	designError(t, s.AnswerDesignTurn(ctx, edited.ID, nextRun, "answer", DesignTurnMeta{}, at), nil)
	designError(t, s.FinishRun(ctx, nextRun, "succeeded", "", "null", Usage{}, at), nil)
	pending, err = s.PendingDesignTurn(ctx)
	designError(t, err, nil)
	if pending == nil || pending.ID != queued.ID {
		t.Fatal("queued input not next", pending)
	}
	lastRun := fieldRun(t, s, "design", "", true)
	_, err = s.ClaimDesignQueue(ctx, chat, queued.ID, queued.EditVersion, lastRun, at)
	designError(t, err, nil)
}

func testDesignQueuePause(t *testing.T, failure bool) {
	s, active, queued, steer, run := designSteerFixture(t)
	ctx, at := context.Background(), designAt()
	chat := active.ChatID
	if failure {
		designError(t, s.FailDesignTurn(ctx, active.ID, run, "failed", DesignTurnMeta{}), nil)
	} else {
		designError(t, s.PauseDesignQueue(ctx, chat), nil)
	}
	state, err := s.DesignInputState(ctx, chat)
	designError(t, err, nil)
	rows, err := s.DesignDeliveries(ctx, chat)
	designError(t, err, nil)
	if !state.QueuePaused || !reflect.DeepEqual(rows[1], queued) || rows[2].Delivery != "queued" || rows[2].EditVersion != steer.EditVersion+1 {
		t.Fatal("failure pause changed", state, rows)
	}
	if !failure {
		designError(t, s.StopDesignTurn(ctx, chat, active.ID, at), nil)
		state, err = s.DesignInputState(ctx, chat)
		designError(t, err, nil)
		after, err := s.DesignDeliveries(ctx, chat)
		designError(t, err, nil)
		if !state.QueuePaused || !reflect.DeepEqual(rows[1:], after[1:]) {
			t.Fatal("stop changed an already paused queue", state, after)
		}
	}
	designError(t, s.FinishRun(ctx, run, "interrupted", "interrupted", "null", Usage{}, at), nil)
	pending, err := s.PendingDesignTurn(ctx)
	designError(t, err, nil)
	if pending != nil {
		t.Fatal("paused queue was selected", pending)
	}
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
