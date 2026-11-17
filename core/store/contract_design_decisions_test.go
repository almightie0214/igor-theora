package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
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
		{"RegisterCardAnswer", checkRegisterCardAnswer},
		{"RegisterCardNotReady", checkRegisterCardNotReady},
		{"RegisterCardAuthority", checkRegisterCardAuthority},
		{"RegisterCardAtomic", checkRegisterCardAtomic},
		{"RegisterCardRecoveryPriority", checkRegisterCardRecoveryPriority},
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

func checkRegisterCardAnswer(t *testing.T) {
	for _, option := range []string{"go", "later"} {
		for _, note := range []string{"", "초안에 반영할 글"} {
			t.Run(option+"/"+note, func(t *testing.T) {
				s := newStore(t)
				ctx, at := t.Context(), designAt()
				chat, source, _ := registerChoiceSource(t, s)
				answers := []DesignAnswer{{OptionID: option, Text: note}}
				input := DesignTurnInput{RequestID: "register-answer", AcceptsChoices: true}
				d, err := s.AnswerDesignChoice(ctx, chat, source, answers, input, at)
				designError(t, err, nil)
				drafts, err := s.DesignDrafts(ctx, chat)
				designError(t, err, nil)
				var goals int
				designError(t, s.db.QueryRow(`SELECT count(*) FROM goals WHERE id='ready'`).Scan(&goals), nil)
				if (goals == 1) != (option == "go") || (drafts[0].GoalID == "ready") != (option == "go") {
					t.Fatal("registration outcome", goals, drafts)
				}
				want := "등록하지 않았습니다. 초안 패널이나 알림의 등록 버튼으로 나중에 등록할 수 있습니다."
				if option == "go" {
					want = "Goal ready를 등록했습니다. 바로 시작합니다. [Goal 확인](/projects)."
				}
				assertRegisterAnswerDelivery(t, s, d, note, want)
				again, err := s.AnswerDesignChoice(ctx, chat, source, answers, input, at)
				designError(t, err, nil)
				if !reflect.DeepEqual(again, d) {
					t.Fatal("retry changed answer", again, d)
				}
				var count int
				designError(t, s.db.QueryRow(`SELECT count(*) FROM design_turns WHERE source_turn_id=? AND kind='answer'`, source).Scan(&count), nil)
				if count != 1 {
					t.Fatal("duplicate answer", count)
				}
			})
		}
	}
}

func assertRegisterAnswerDelivery(t *testing.T, s *Store, d DesignDelivery, note, want string) {
	t.Helper()
	pending, err := s.PendingDesignTurns(t.Context())
	designError(t, err, nil)
	if note == "" {
		if d.Delivery != "done" || d.RunID != 0 || !d.AnsweredAt.Equal(designAt()) || d.Answer != want || len(pending) != 0 {
			t.Fatal("model-free answer", d, pending)
		}
	} else if d.Delivery != "ready" || d.Answer != "" || len(pending) != 1 || pending[0].ID != d.ID {
		t.Fatal("noted answer must reach designer", d, pending)
	}
}

func checkRegisterCardNotReady(t *testing.T) {
	for _, mode := range []string{"changed", "registered", "registering", "later-pass"} {
		t.Run(mode, func(t *testing.T) {
			s := newStore(t)
			ctx, at := t.Context(), designAt()
			chat, source, run := registerChoiceSource(t, s)
			switch mode {
			case "changed":
				_, err := s.db.Exec(`UPDATE design_drafts SET revision=2 WHERE chat_id=?`, chat)
				designError(t, err, nil)
			case "registered":
				_, err := s.db.Exec(`UPDATE design_drafts SET registered_run=? WHERE chat_id=?`, run, chat)
				designError(t, err, nil)
			case "registering":
				_, err := s.db.Exec(`UPDATE design_chats SET registering_turn_id=? WHERE id=?`, source, chat)
				designError(t, err, nil)
			case "later-pass":
				draftPass(t, s, chat, 1, "pass", "done", "")
			}
			before, turnsBefore := readDesignChat(t, s, chat)
			draftsBefore, err := s.DesignDrafts(ctx, chat)
			designError(t, err, nil)
			_, err = s.AnswerDesignChoice(ctx, chat, source, []DesignAnswer{{OptionID: "go"}}, DesignTurnInput{RequestID: "refused"}, at)
			designError(t, err, ErrDesignNotReady)
			after, turnsAfter := readDesignChat(t, s, chat)
			draftsAfter, err := s.DesignDrafts(ctx, chat)
			designError(t, err, nil)
			if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turnsBefore, turnsAfter) || !reflect.DeepEqual(draftsBefore, draftsAfter) {
				t.Fatal("refusal changed state", after, turnsAfter, draftsAfter)
			}
			var count int
			designError(t, s.db.QueryRow(`SELECT count(*) FROM goals WHERE id='ready'`).Scan(&count), nil)
			if count != 0 {
				t.Fatal("refused answer registered Goal")
			}
		})
	}
}

func checkRegisterCardAuthority(t *testing.T) {
	for _, recovery := range []bool{false, true} {
		for _, row := range []struct {
			kind, card       string
			accepts, allowed bool
		}{
			{"review", registerChoiceCard, true, true},
			{"review", choiceCard, true, false},
			{"review", registerChoiceCard, false, false},
			{"", registerChoiceCard, true, false},
			{"revise", registerChoiceCard, true, false},
			{"answer", registerChoiceCard, true, false},
			{"", choiceCard, true, true},
		} {
			t.Run(fmt.Sprintf("recovery=%t/%s/accepts=%t/register=%t", recovery, row.kind, row.accepts, row.card == registerChoiceCard), func(t *testing.T) {
				s := newStore(t)
				ctx, at := t.Context(), designAt()
				chat, turn := newDesignChat(t, s, "authority", at)
				_, err := s.db.Exec(`UPDATE design_turns SET kind=?,accepts_choices=? WHERE id=?`, row.kind, row.accepts, turn)
				designError(t, err, nil)
				before, turnsBefore := readDesignChat(t, s, chat)
				meta := DesignTurnMeta{Decision: json.RawMessage(row.card)}
				if recovery {
					err = s.FinishDesignReviewRegistration(ctx, chat, turn, 0, "PASS", meta, at)
				} else {
					err = s.AnswerDesignTurnThen(ctx, turn, 0, "answer", meta, at, nil)
				}
				allowed := row.allowed && (!recovery || row.kind == "review")
				if allowed {
					designError(t, err, nil)
					after, turns := readDesignChat(t, s, chat)
					if after.PendingChoiceID != turn || string(turns[0].Decision) != row.card {
						t.Fatal("allowed decision not published", after, turns)
					}
				} else {
					if err == nil {
						t.Fatal("published unauthorized decision")
					}
					after, turns := readDesignChat(t, s, chat)
					if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turnsBefore, turns) {
						t.Fatal("unauthorized write changed turn", after, turns)
					}
				}
			})
		}
	}
}

func checkRegisterCardRecoveryPriority(t *testing.T) {
	for _, mode := range []string{"normal", "stopped", "waiting"} {
		t.Run(mode, func(t *testing.T) {
			s := newStore(t)
			ctx, at := t.Context(), designAt()
			chat, source, run := registerChoiceSource(t, s)
			_, err := s.db.Exec(`UPDATE design_turns SET answer=NULL,decision=NULL,delivery='running' WHERE id=?`, source)
			designError(t, err, nil)
			if mode == "stopped" {
				designError(t, s.StopDesignTurn(ctx, chat, source, at), nil)
			}
			if mode == "waiting" {
				_, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "new direction", Mode: "queue", RequestID: "waiting"}, at)
				designError(t, err, nil)
			}
			meta := DesignTurnMeta{Decision: json.RawMessage(registerChoiceCard), Notice: "ready"}
			designError(t, s.FinishDesignReviewRegistration(ctx, chat, source, run, "PASS", meta, at), nil)
			c, turns := readDesignChat(t, s, chat)
			review := turns[1]
			if review.ID != source || review.Answer != "PASS" || review.Notice != "ready" || review.Error != "" || (c.PendingChoiceID == source) != (mode == "normal") || (review.Decision != nil) != (mode == "normal") {
				t.Fatal("recovery ignored input priority", c, turns)
			}
		})
	}
}

func checkRegisterCardAtomic(t *testing.T) {
	s := newStore(t)
	ctx, at := t.Context(), designAt()
	chat, source, _ := registerChoiceSource(t, s)
	_, err := s.db.Exec(`CREATE TRIGGER reject_card_answer BEFORE INSERT ON design_turns BEGIN SELECT RAISE(ABORT,'card answer failed'); END`)
	designError(t, err, nil)
	before, turnsBefore := readDesignChat(t, s, chat)
	_, err = s.AnswerDesignChoice(ctx, chat, source, []DesignAnswer{{OptionID: "go"}}, DesignTurnInput{RequestID: "atomic"}, at)
	if err == nil || !strings.Contains(err.Error(), "card answer failed") {
		t.Fatal("expected answer failure", err)
	}
	after, turnsAfter := readDesignChat(t, s, chat)
	drafts, err := s.DesignDrafts(ctx, chat)
	designError(t, err, nil)
	var count int
	designError(t, s.db.QueryRow(`SELECT count(*) FROM goals WHERE id='ready'`).Scan(&count), nil)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turnsBefore, turnsAfter) || drafts[0].GoalID != "" || count != 0 {
		t.Fatal("partial card registration", after, turnsAfter, drafts, count)
	}
}

func publishChoice(t *testing.T, s *Store, d DesignDelivery, run int64) {
	ctx, at := context.Background(), designAt()
	designError(t, s.AnswerDesignTurn(ctx, d.ID, run, "결정해 주세요", DesignTurnMeta{Decision: json.RawMessage(choiceCard)}, at), nil)
	designError(t, s.FinishRun(ctx, run, "succeeded", "", "null", at), nil)
}
