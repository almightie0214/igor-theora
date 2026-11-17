package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDesignDecisions(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"DesignChoiceAnswerOnce", checkDesignChoiceAnswerOnce},
		{"DesignChoiceInvalidAnswer", checkDesignChoiceInvalidAnswer},
		{"DesignChoiceAtomic", checkDesignChoiceAtomic},
		{"DesignChoiceClose", checkDesignChoiceClose},
		{"DesignChoiceCloseStale", checkDesignChoiceCloseStale},
		{"DesignChoiceCloseFailure", checkDesignChoiceCloseFailure},
		{"MessageClosesChoice", checkMessageClosesChoice},
		{"MessageChoiceRollback", checkMessageChoiceRollback},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkDesignChoiceAnswerOnce(t *testing.T) {
	for _, same := range []bool{false, true} {
		t.Run(map[bool]string{false: "two tabs", true: "same request"}[same], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "choices.sqlite3")
			s, err := Open(path)
			designError(t, err, nil)
			defer s.Close()
			d, _, run := choiceSource(t, s)
			publishChoice(t, s, d, run)
			other, err := Open(path)
			designError(t, err, nil)
			defer other.Close()
			start := make(chan struct{})
			type result struct {
				d       DesignDelivery
				err     error
				answers []DesignAnswer
				input   DesignTurnInput
			}
			results := make(chan result, 2)
			for i, writer := range []*Store{s, other} {
				answers := []DesignAnswer{{OptionID: "a", Text: "첫 줄\n둘째 줄"}, {OptionID: "b", Text: " 원문 유지 "}}
				input := DesignTurnInput{RequestID: "answer", AcceptsChoices: true, Model: "snapshot", RequestedModel: []byte(`{}`)}
				if !same && i == 1 {
					input.RequestID = "other-tab"
				}
				go func(writer *Store, input DesignTurnInput, answers []DesignAnswer) {
					<-start
					answer, err := writer.AnswerDesignChoice(context.Background(), d.ChatID, d.ID, answers, input, designAt())
					results <- result{answer, err, answers, input}
				}(writer, input, answers)
			}
			close(start)
			a, b := <-results, <-results
			if a.err != nil {
				a, b = b, a
			}
			designError(t, a.err, nil)
			if same {
				designError(t, b.err, nil)
				if !reflect.DeepEqual(a.d, b.d) {
					t.Fatal(a, b)
				}
			} else {
				designError(t, b.err, ErrDesignChoiceStale)
			}
			assertDesignChoiceAnswer(t, a.d, d.ID, a.answers)
			designError(t, s.AnswerDesignTurn(context.Background(), a.d.ID, 0, "done", DesignTurnMeta{}, designAt()), nil)
			input := a.input
			input.Model = "changed effective default"
			again, err := other.AnswerDesignChoice(context.Background(), d.ChatID, d.ID, a.answers, input, designAt())
			designError(t, err, nil)
			if again.ID != a.d.ID || again.Answer != "done" || again.Model != "snapshot" {
				t.Fatal(again)
			}
			for _, first := range []DesignAnswer{{OptionID: "b", Text: a.answers[0].Text}, {OptionID: "a", Text: "다른 글"}} {
				changed := []DesignAnswer{first, a.answers[1]}
				_, err = s.AnswerDesignChoice(context.Background(), d.ChatID, d.ID, changed, input, designAt())
				designError(t, err, ErrDesignRequestChanged)
			}
			queueCounts(t, s, 1, 3, 1)
		})
	}
}

func assertDesignChoiceAnswer(t *testing.T, answer DesignDelivery, source int64, answers []DesignAnswer) {
	t.Helper()
	want := "방식 선택: 첫째 — 첫 줄\n  둘째 줄\n다음 방식: 둘째 —  원문 유지 "
	var saved []DesignAnswer
	designError(t, json.Unmarshal(answer.Answers, &saved), nil)
	if !reflect.DeepEqual(saved, answers) {
		t.Fatal("answer notes were not stored", saved)
	}
	if answer.Kind != "answer" || answer.SourceTurnID == nil || *answer.SourceTurnID != source || !answer.AcceptsChoices || answer.Text != want {
		t.Fatal(answer)
	}
}

func checkDesignChoiceInvalidAnswer(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	d, _, run := choiceSource(t, s)
	publishChoice(t, s, d, run)
	foreign, _ := newDesignChat(t, s, "foreign", at)
	input := DesignTurnInput{RequestID: "answer"}
	answers := []DesignAnswer{{OptionID: "a"}, {OptionID: "b"}}
	for _, target := range []struct{ chat, source int64 }{{foreign, d.ID}, {d.ChatID, d.ID + 100}, {d.ChatID, d.ID + 1}} {
		_, err := s.AnswerDesignChoice(ctx, target.chat, target.source, answers, input, at)
		designError(t, err, ErrDesignChoiceStale)
	}
	for _, invalid := range []struct {
		answers []DesignAnswer
		request string
		files   []DesignAttachment
		reason  string
	}{
		{nil, "answer", nil, "one answer per question"},
		{answers[:1], "answer", nil, "one answer per question"},
		{[]DesignAnswer{{}, {OptionID: "b"}}, "answer", nil, "option is not in the question"},
		{[]DesignAnswer{{Text: "글만"}, {OptionID: "b"}}, "answer", nil, "option is not in the question"},
		{[]DesignAnswer{{OptionID: "a", Text: " \t\n\u2003"}, {OptionID: "b"}}, "answer", nil, "must not be whitespace only"},
		{[]DesignAnswer{{OptionID: "a"}, {OptionID: "b", Text: " \n"}}, "answer", nil, "must not be whitespace only"},
		{[]DesignAnswer{{OptionID: "a", Text: strings.Repeat("x", 16384)}, {OptionID: "b", Text: strings.Repeat("가", 5461) + "xy"}}, "answer", nil, "exceeds 32 KiB"},
		{[]DesignAnswer{{OptionID: "missing"}, {OptionID: "b"}}, "answer", nil, "option is not in the question"},
		{answers, "", nil, "requires chat, source, request id"},
		{answers, "answer", []DesignAttachment{{Name: "valid.txt", Mime: "text/plain", Data: []byte("text")}}, "does not accept attachments"},
	} {
		before, turnsBefore := readDesignChat(t, s, d.ChatID)
		_, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, invalid.answers, DesignTurnInput{RequestID: invalid.request, Attachments: invalid.files}, at)
		if err == nil || !strings.Contains(err.Error(), invalid.reason) {
			t.Fatalf("invalid answer: %v", err)
		}
		after, turns := readDesignChat(t, s, d.ChatID)
		if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turnsBefore, turns) {
			t.Fatal("rejected answer changed state", after, turns)
		}
	}
	answer, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, DesignTurnInput{RequestID: "selected"}, at)
	designError(t, err, nil)
	if answer.Text != "방식 선택: 첫째\n다음 방식: 둘째" {
		t.Fatal(answer)
	}
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, []DesignAnswer{{OptionID: "b"}, {OptionID: "b"}}, DesignTurnInput{RequestID: "selected"}, at)
	designError(t, err, ErrDesignRequestChanged)
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, DesignTurnInput{RequestID: "late"}, at)
	designError(t, err, ErrDesignChoiceStale)
	t.Run("text limit boundary excludes labels", func(t *testing.T) {
		s := newStore(t)
		d, _, run := choiceSource(t, s)
		publishChoice(t, s, d, run)
		answers := []DesignAnswer{{OptionID: "a", Text: strings.Repeat("x", 16384)}, {OptionID: "b", Text: strings.Repeat("가", 5461) + "x"}}
		answer, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, input, at)
		designError(t, err, nil)
		if answer.Text != "방식 선택: 첫째 — "+answers[0].Text+"\n다음 방식: 둘째 — "+answers[1].Text {
			t.Fatal("boundary answer text changed")
		}
	})
}

func checkDesignChoiceAtomic(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	d, _, run := choiceSource(t, s)
	_, err := s.db.Exec(`CREATE TRIGGER reject_question BEFORE UPDATE OF decision ON design_turns BEGIN SELECT RAISE(ABORT,'question failed'); END`)
	designError(t, err, nil)
	if err = s.AnswerDesignTurn(ctx, d.ID, run, "question", DesignTurnMeta{Decision: json.RawMessage(choiceCard)}, at); err == nil {
		t.Fatal("expected publication failure")
	}
	_, turns := readDesignChat(t, s, d.ChatID)
	if turns[0].Answer != "" || turns[0].Decision != nil {
		t.Fatal(turns[0])
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_question`)
	designError(t, err, nil)
	publishChoice(t, s, d, run)
	_, err = s.db.Exec(`CREATE TRIGGER reject_answer BEFORE UPDATE OF updated_at ON design_chats BEGIN SELECT RAISE(ABORT,'answer failed'); END`)
	designError(t, err, nil)
	before, turnsBefore := readDesignChat(t, s, d.ChatID)
	input := DesignTurnInput{RequestID: "atomic"}
	answers := []DesignAnswer{{OptionID: "a", Text: "원자적 저장"}, {OptionID: "b"}}
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, input, at)
	if err == nil || !strings.Contains(err.Error(), "answer failed") {
		t.Fatal("expected answer failure", err)
	}
	after, turns := readDesignChat(t, s, d.ChatID)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turnsBefore, turns) {
		t.Fatal(after, turns)
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_answer`)
	designError(t, err, nil)
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, input, at)
	designError(t, err, nil)
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, DesignTurnInput{RequestID: "duplicate"}, at)
	designError(t, err, ErrDesignChoiceStale)
}

func checkMessageClosesChoice(t *testing.T) {
	for _, mode := range []string{"send", "queue", "steer", "attachment"} {
		t.Run(mode, func(t *testing.T) {
			s := newStore(t)
			ctx, at := t.Context(), designAt()
			d, _, run := choiceSource(t, s)
			publishChoice(t, s, d, run)
			input := DesignTurnInput{Text: "not ready to choose", RequestID: "ordinary", Mode: mode, AcceptsChoices: true}
			if mode == "attachment" {
				input.Mode = "send"
				input.Text = ""
				input.Attachments = []DesignAttachment{{Name: "note.txt", Mime: "text/plain", Data: []byte("not ready")}}
			}
			accepted, err := s.AcceptDesignTurn(ctx, d.ChatID, input, at.Add(time.Minute))
			designError(t, err, nil)
			chat, turns := readDesignChat(t, s, d.ChatID)
			if chat.PendingChoiceID != 0 || len(turns) != 3 || !turns[0].ChoiceClosedAt.Equal(at.Add(time.Minute)) || accepted.Kind == "answer" || accepted.SourceTurnID != nil || len(accepted.Answers) != 0 {
				t.Fatal(chat, turns, accepted)
			}
			_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, []DesignAnswer{{OptionID: "a"}, {OptionID: "b"}}, DesignTurnInput{RequestID: "late"}, at)
			designError(t, err, ErrDesignChoiceStale)
			// Publish a later card through the normal execution path, then replay the old request.
			if accepted.Delivery == "queued" {
				accepted, err = s.PromoteDesignQueue(ctx, d.ChatID, accepted.ID, accepted.EditVersion, at)
				designError(t, err, nil)
			}
			nextRun := fieldRun(t, s, "design", "", true)
			claimed, err := s.ClaimDesignQueue(ctx, d.ChatID, accepted.ID, accepted.EditVersion, nextRun, at)
			designError(t, err, nil)
			publishChoice(t, s, claimed, nextRun)
			before, beforeTurns := readDesignChat(t, s, d.ChatID)
			again, err := s.AcceptDesignTurn(ctx, d.ChatID, input, at.Add(2*time.Minute))
			designError(t, err, nil)
			after, afterTurns := readDesignChat(t, s, d.ChatID)
			if again.ID != accepted.ID || before.PendingChoiceID != accepted.ID || !reflect.DeepEqual(before, after) || !reflect.DeepEqual(beforeTurns, afterTurns) {
				t.Fatal("retry closed a later card", again, after, afterTurns)
			}
		})
	}
}

func checkMessageChoiceRollback(t *testing.T) {
	for _, failure := range []string{"empty", "text limit", "attachment limit", "reserved", "close write", "turn write"} {
		t.Run(failure, func(t *testing.T) {
			s := newStore(t)
			ctx, at := t.Context(), designAt()
			d, _, run := choiceSource(t, s)
			publishChoice(t, s, d, run)
			input := DesignTurnInput{Text: "ordinary", RequestID: "ordinary"}
			reason := ""
			switch failure {
			case "empty":
				input.Text = " \n"
				reason = "requires text or attachments"
			case "text limit":
				input.Text = strings.Repeat("x", 32769)
				reason = "within 32 KiB"
			case "attachment limit":
				input.Attachments = make([]DesignAttachment, 6)
				reason = "at most 5 files"
			case "reserved":
				input.RequestID = "carried:1:2"
				reason = "reserved"
			case "close write", "turn write":
				query := `CREATE TRIGGER reject_message BEFORE UPDATE OF choice_closed_at ON design_turns BEGIN SELECT RAISE(ABORT,'message failed'); END`
				if failure == "turn write" {
					query = `CREATE TRIGGER reject_message BEFORE INSERT ON design_turns BEGIN SELECT RAISE(ABORT,'message failed'); END`
				}
				_, err := s.db.Exec(query)
				designError(t, err, nil)
				reason = "message failed"
			}
			before, turnsBefore := readDesignChat(t, s, d.ChatID)
			_, err := s.AcceptDesignTurn(ctx, d.ChatID, input, at)
			if err == nil || !strings.Contains(err.Error(), reason) {
				t.Fatal("expected message failure", err)
			}
			after, turns := readDesignChat(t, s, d.ChatID)
			if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turnsBefore, turns) {
				t.Fatal("failed message closed card", after, turns)
			}
		})
	}
}

func checkDesignChoiceClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "choices.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	defer func() { s.Close() }()
	ctx, at := context.Background(), designAt()
	d, queued, run := choiceSource(t, s)
	publishChoice(t, s, d, run)
	_, err = s.CancelDesignQueue(ctx, d.ChatID, queued.ID, queued.EditVersion, at)
	designError(t, err, nil)
	designError(t, s.PauseDesignQueue(ctx, d.ChatID), nil)
	before, turnsBefore := readDesignChat(t, s, d.ChatID)
	if before.PendingChoiceID != d.ID || !before.Pending {
		t.Fatal(before)
	}
	designError(t, s.CloseDesignChoice(ctx, d.ChatID, d.ID, at.Add(time.Minute)), nil)
	designError(t, s.CloseDesignChoice(ctx, d.ChatID, d.ID, at.Add(2*time.Minute)), nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	after, turns := readDesignChat(t, s, d.ChatID)
	state, err := s.DesignInputState(ctx, d.ChatID)
	designError(t, err, nil)
	if after.PendingChoiceID != 0 || after.Pending || !after.UpdatedAt.Equal(before.UpdatedAt) || !state.QueuePaused || after.UnreadAnswers != before.UnreadAnswers || len(turns) != len(turnsBefore) || !turns[0].ChoiceClosedAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("close not durable or changed unrelated state: %+v %+v %+v", after, state, turns)
	}
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, []DesignAnswer{{OptionID: "a"}, {OptionID: "b"}}, DesignTurnInput{RequestID: "late"}, at)
	designError(t, err, ErrDesignChoiceStale)
	_, err = s.AcceptDesignTurn(ctx, d.ChatID, DesignTurnInput{Text: "ordinary", RequestID: "ordinary"}, at)
	designError(t, err, nil)
}

func checkDesignChoiceCloseStale(t *testing.T) {
	for _, kind := range []string{"answered", "foreign", "ordinary", "absent", "missing chat"} {
		t.Run(kind, func(t *testing.T) {
			s := newStore(t)
			ctx, at := context.Background(), designAt()
			d, queued, run := choiceSource(t, s)
			publishChoice(t, s, d, run)
			chat, source, want := d.ChatID, d.ID, ErrDesignChoiceStale
			switch kind {
			case "answered":
				_, err := s.AnswerDesignChoice(ctx, chat, source, []DesignAnswer{{OptionID: "a"}, {OptionID: "b"}}, DesignTurnInput{RequestID: "answer"}, at)
				designError(t, err, nil)
			case "foreign":
				chat, _ = newDesignChat(t, s, "foreign", at)
			case "ordinary":
				source = queued.ID
			case "absent":
				source += 100
			case "missing chat":
				chat += 100
				want = sql.ErrNoRows
			}
			designError(t, s.CloseDesignChoice(ctx, chat, source, at), want)
			turn, err := s.DesignTurn(ctx, d.ID)
			designError(t, err, nil)
			if !turn.ChoiceClosedAt.IsZero() {
				t.Fatal("rejected close changed question", turn)
			}
		})
	}
}

func checkDesignChoiceCloseFailure(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	d, _, run := choiceSource(t, s)
	publishChoice(t, s, d, run)
	_, err := s.db.Exec(`CREATE TRIGGER reject_close BEFORE UPDATE OF choice_closed_at ON design_turns BEGIN SELECT RAISE(ABORT,'close failed'); END`)
	designError(t, err, nil)
	if err := s.CloseDesignChoice(ctx, d.ChatID, d.ID, at); err == nil {
		t.Fatal("close write error hidden")
	}
	chat, turns := readDesignChat(t, s, d.ChatID)
	if chat.PendingChoiceID != d.ID || !turns[0].ChoiceClosedAt.IsZero() {
		t.Fatal("failed close changed state", chat, turns)
	}
}

func publishChoice(t *testing.T, s *Store, d DesignDelivery, run int64) {
	ctx, at := context.Background(), designAt()
	designError(t, s.AnswerDesignTurn(ctx, d.ID, run, "결정해 주세요", DesignTurnMeta{Decision: json.RawMessage(choiceCard)}, at), nil)
	designError(t, s.FinishRun(ctx, run, "succeeded", "", "null", at), nil)
}
