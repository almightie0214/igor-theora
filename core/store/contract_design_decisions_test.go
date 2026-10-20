package store

import (
	"context"
	"encoding/json"
	"errors"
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
		{"DesignDecisionOnce", checkDesignDecisionOnce},
		{"DesignDecisionRegisterLock", checkDesignDecisionRegisterLock},
		{"DesignChoiceAnswerOnce", checkDesignChoiceAnswerOnce},
		{"DesignChoiceInvalidAnswer", checkDesignChoiceInvalidAnswer},
		{"DesignChoiceTextLimit", checkDesignChoiceTextLimit},
		{"DesignChoiceAtomic", checkDesignChoiceAtomic},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkDesignDecisionOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "decisions.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	other, err := Open(path)
	designError(t, err, nil)
	defer other.Close()
	chat, _ := decisionProposal(t, s, "delete")
	start, results := make(chan struct{}), make(chan error, 2)
	for _, writer := range []*Store{s, other} {
		go func(writer *Store) {
			<-start
			_, err := decisionBegin(writer, chat, " \n초안삭제 r1\t ")
			results <- err
		}(writer)
	}
	close(start)
	first, second := <-results, <-results
	if first != nil && second == nil {
		first, second = second, first
	}
	designError(t, first, nil)
	designError(t, second, ErrDesignProposalAbsent)
	c, turns := readDesignChat(t, s, chat)
	if c.Revision != 2 || len(turns) != 2 || turns[1].RunID != 0 || c.Pending || turns[1].Answer == "" {
		t.Fatal(c, turns)
	}
	decisionRefused(t, s, chat, "초안삭제 r1", ErrDesignProposalAbsent)
	t.Run("stale draft", func(t *testing.T) {
		chat, _ := decisionProposal(t, s, "delete")
		_, err := s.SaveDesignDraft(context.Background(), chat, []byte(`{"id":"g","title":"changed"}`), designAt())
		designError(t, err, nil)
		decisionRefused(t, s, chat, "초안삭제 r1", ErrDesignDraftChanged)
	})
	t.Run("changed goal", func(t *testing.T) {
		chat, _ := decisionProposal(t, s, "delete")
		_, err := s.db.Exec(`UPDATE design_chats SET draft='{"id":"other","title":"changed"}' WHERE id=?`, chat)
		designError(t, err, nil)
		decisionRefused(t, s, chat, "초안삭제 r1", ErrDesignDraftChanged)
	})
	t.Run("latest turn only", func(t *testing.T) {
		chat, _ := decisionProposal(t, s, "delete")
		_, turn, err := s.AddDesignTurn(context.Background(), chat, DesignTurnInput{Text: "ordinary message"}, designAt())
		designError(t, err, nil)
		designError(t, s.AnswerDesignTurn(context.Background(), turn, 0, "ordinary answer", DesignTurnMeta{}, designAt()), nil)
		decisionRefused(t, s, chat, "초안삭제 r1", ErrDesignProposalAbsent)
	})
	t.Run("exact input", func(t *testing.T) {
		chat, _ := decisionProposal(t, s, "delete")
		for _, text := range []string{"초안삭제 r2", "초안삭제  r1", "초안삭제 r01", "초안삭제 r1 please", "등록 g r1"} {
			decisionRefused(t, s, chat, text, ErrDesignConfirmation)
		}
		before, turns := readDesignChat(t, s, chat)
		_, err := s.BeginDesignDecision(context.Background(), chat, DesignTurnInput{Text: "초안삭제 r1", Attachments: []DesignAttachment{{Name: "x"}}}, designAt())
		var attachmentErr *DesignAttachmentError
		if !errors.As(err, &attachmentErr) {
			t.Fatal(err)
		}
		after, now := readDesignChat(t, s, chat)
		if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) {
			t.Fatal("attachments refusal mutated chat")
		}
	})
}

func checkDesignDecisionRegisterLock(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	chat, _ := decisionProposal(t, s, "register")
	before, turns := readDesignChat(t, s, chat)
	_, err := s.db.Exec(`CREATE TRIGGER reject_decision BEFORE INSERT ON design_turns BEGIN SELECT RAISE(ABORT,'turn failed'); END`)
	designError(t, err, nil)
	// Register confirmations are rejected before attempting any turn insertion.
	decisionRefused(t, s, chat, "등록 g r1", ErrDesignProposalAbsent)
	after, now := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) {
		t.Fatal("partial lock or confirmation", before, after, turns, now)
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_decision`)
	designError(t, err, nil)
	decisionRefused(t, s, chat, "등록 g r1", ErrDesignProposalAbsent)
	_, _, err = s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "등록 g r1"}, designAt())
	designError(t, err, nil)
	after, now = readDesignChat(t, s, chat)
	if after.RegisteringRevision != nil || after.GoalID != "" || !after.Pending || len(now) != 2 || now[1].Answer != "" {
		t.Fatal(after, now)
	}
	chat, _ = decisionProposal(t, s, "register")
	_, _, err = s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "pending"}, designAt())
	designError(t, err, nil)
	decisionRefused(t, s, chat, "등록 g r1", ErrDesignTurnPending)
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
				answers := []DesignAnswer{{OptionID: "a"}, {Text: "직접\n방식 선택: 가짜"}}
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
			want := "방식 선택: 첫째\n다음 방식: 직접\n  방식 선택: 가짜"
			if a.d.Kind != "answer" || a.d.SourceTurnID == nil || *a.d.SourceTurnID != d.ID || !a.d.AcceptsChoices || a.d.Text != want {
				t.Fatal(a.d)
			}
			// The retry returns current state, not a second input, even after completion.
			designError(t, s.AnswerDesignTurn(context.Background(), a.d.ID, 0, "done", DesignTurnMeta{}, designAt()), nil)
			input := a.input
			input.Model = "changed effective default"
			again, err := other.AnswerDesignChoice(context.Background(), d.ChatID, d.ID, a.answers, input, designAt())
			designError(t, err, nil)
			if again.ID != a.d.ID || again.Answer != "done" || again.Model != "snapshot" {
				t.Fatal(again)
			}
			changed := []DesignAnswer{{OptionID: "b"}, a.answers[1]}
			_, err = s.AnswerDesignChoice(context.Background(), d.ChatID, d.ID, changed, input, designAt())
			designError(t, err, ErrDesignRequestChanged)
			queueCounts(t, s, 1, 3, 1)
		})
	}
}

func checkDesignChoiceInvalidAnswer(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	d, _, run := choiceSource(t, s)
	publishChoice(t, s, d, run)
	foreign, _ := newDesignChat(t, s, "foreign", at)
	input := DesignTurnInput{RequestID: "answer"}
	answers := []DesignAnswer{{OptionID: "a"}, {Text: "free"}}
	for _, target := range []struct{ chat, source int64 }{{foreign, d.ID}, {d.ChatID, d.ID + 100}, {d.ChatID, d.ID + 1}} {
		_, err := s.AnswerDesignChoice(ctx, target.chat, target.source, answers, input, at)
		designError(t, err, ErrDesignChoiceStale)
	}
	for _, invalid := range []struct {
		answers []DesignAnswer
		request string
		files   []DesignAttachment
	}{
		{nil, "answer", nil},
		{[]DesignAnswer{{OptionID: "a"}}, "answer", nil},
		{[]DesignAnswer{{}, {Text: "free"}}, "answer", nil},
		{[]DesignAnswer{{Text: " \n"}, {Text: "free"}}, "answer", nil},
		{[]DesignAnswer{{OptionID: "a", Text: "also text"}, {Text: "free"}}, "answer", nil},
		{[]DesignAnswer{{OptionID: "missing"}, {Text: "free"}}, "answer", nil},
		{[]DesignAnswer{{Text: strings.Repeat("x", 32769)}, {Text: "free"}}, "answer", nil},
		{answers, "", nil},
		{answers, "answer", []DesignAttachment{{Name: "x"}}},
	} {
		_, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, invalid.answers, DesignTurnInput{RequestID: invalid.request, Attachments: invalid.files}, at)
		if err == nil {
			t.Fatal("accepted invalid answer", invalid)
		}
	}
	c, _ := readDesignChat(t, s, d.ChatID)
	if c.PendingChoiceID != d.ID {
		t.Fatal(c)
	}
	answer, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, DesignTurnInput{RequestID: "selected"}, at)
	designError(t, err, nil)
	if answer.Text != "방식 선택: 첫째\n다음 방식: free" || strings.Contains(answer.Text, "option:") || strings.Contains(answer.Text, "# Question") {
		t.Fatal(answer)
	}
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, []DesignAnswer{{OptionID: "b"}, {Text: "free"}}, DesignTurnInput{RequestID: "selected"}, at)
	designError(t, err, ErrDesignRequestChanged)
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, []DesignAnswer{{OptionID: "b"}, {Text: "free"}}, DesignTurnInput{RequestID: "late"}, at)
	designError(t, err, ErrDesignChoiceStale)
}

// checkDesignChoiceTextLimit counts only the free text the person typed, so the
// console and the store agree on the 32 KiB cap.
func checkDesignChoiceTextLimit(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	d, _, run := choiceSource(t, s)
	publishChoice(t, s, d, run)
	// Option labels are not the person's text, so they cannot spend the cap.
	answers := []DesignAnswer{{OptionID: "a"}, {Text: strings.Repeat("x", 32768)}}
	answer, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, DesignTurnInput{RequestID: "limit"}, at)
	designError(t, err, nil)
	if answer.Text != "방식 선택: 첫째\n다음 방식: "+strings.Repeat("x", 32768) {
		t.Fatalf("label bytes counted against the free-text cap: %d bytes", len(answer.Text))
	}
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
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, []DesignAnswer{{OptionID: "a"}, {OptionID: "b"}}, DesignTurnInput{RequestID: "atomic"}, at)
	if err == nil {
		t.Fatal("expected answer failure")
	}
	c, turns := readDesignChat(t, s, d.ChatID)
	if c.PendingChoiceID != d.ID || len(turns) != 2 {
		t.Fatal(c, turns)
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_answer`)
	designError(t, err, nil)
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, []DesignAnswer{{OptionID: "a"}, {OptionID: "b"}}, DesignTurnInput{RequestID: "atomic"}, at)
	designError(t, err, nil)
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, []DesignAnswer{{OptionID: "b"}, {OptionID: "a"}}, DesignTurnInput{RequestID: "duplicate"}, at)
	if !errors.Is(err, ErrDesignChoiceStale) {
		t.Fatal(err)
	}
}

func publishChoice(t *testing.T, s *Store, d DesignDelivery, run int64) {
	ctx, at := context.Background(), designAt()
	designError(t, s.AnswerDesignTurn(ctx, d.ID, run, "결정해 주세요", DesignTurnMeta{Decision: json.RawMessage(choiceCard)}, at), nil)
	designError(t, s.FinishRun(ctx, run, "succeeded", "", "null", Usage{}, at), nil)
}

func decisionRefused(t *testing.T, s *Store, chat int64, text string, want error) {
	before, turns := readDesignChat(t, s, chat)
	_, err := decisionBegin(s, chat, text)
	designError(t, err, want)
	after, now := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) {
		t.Fatal("refusal changed chat or turns", before, after, turns, now)
	}
}

func decisionBegin(s *Store, chat int64, text string) (DesignDecision, error) {
	return s.BeginDesignDecision(context.Background(), chat, DesignTurnInput{Text: text, Model: "ignored"}, designAt().Add(time.Minute))
}

func decisionProposal(t *testing.T, s *Store, action string) (int64, int64) {
	ctx, at := context.Background(), designAt()
	chat, turn, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "original title", Attachments: []DesignAttachment{{Name: "notes.txt", Mime: "text/plain", Data: []byte("original attachment")}}}, at)
	designError(t, err, nil)
	_, err = s.SaveDesignDraft(ctx, chat, []byte("{\n  \"id\":\"g\", \"title\":\"Draft\"\n}"), at)
	designError(t, err, nil)
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	result := fmt.Sprintf(`{"action":"reply","text":"proposal","draft_action":{"action":%q,"revision":1,"goal":"g"}}`, action)
	designError(t, s.FinishRun(ctx, run, "succeeded", "", result, Usage{}, at), nil)
	designError(t, s.AnswerDesignTurn(ctx, turn, run, "proposal", DesignTurnMeta{}, at), nil)
	return chat, turn
}
