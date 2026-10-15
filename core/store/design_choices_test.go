package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const choiceCard = `{"title":"방식 선택","description":"직접 입력 가능","options":[{"id":"a","label":"첫째"},{"id":"b","label":"둘째"}],"recommended":"a"}`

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

func publishChoice(t *testing.T, s *Store, d DesignDelivery, run int64) {
	ctx, at := context.Background(), designAt()
	designError(t, s.AnswerDesignTurn(ctx, d.ID, run, "결정해 주세요", DesignTurnMeta{Decision: json.RawMessage(choiceCard)}, at), nil)
	designError(t, s.FinishRun(ctx, run, "succeeded", "", "null", Usage{}, at), nil)
}

func TestDesignChoiceAnswerOnce(t *testing.T) {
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
				d     DesignDelivery
				err   error
				input DesignTurnInput
			}
			results := make(chan result, 2)
			for i, writer := range []*Store{s, other} {
				input := DesignTurnInput{Text: "  자유 답변\n", RequestID: "answer", AcceptsChoices: true, Model: "snapshot"}
				if !same && i == 1 {
					input.RequestID = "other-tab"
				}
				go func(writer *Store, input DesignTurnInput) {
					<-start
					answer, err := writer.AnswerDesignChoice(context.Background(), d.ChatID, d.ID, "", input, designAt())
					results <- result{answer, err, input}
				}(writer, input)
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
			if a.d.Kind != "answer" || a.d.SourceTurnID == nil || *a.d.SourceTurnID != d.ID || !a.d.AcceptsChoices || !strings.Contains(a.d.Text, a.input.Text) {
				t.Fatal(a.d)
			}
			// The retry returns current state, not a second input, even after completion.
			designError(t, s.AnswerDesignTurn(context.Background(), a.d.ID, 0, "done", DesignTurnMeta{}, designAt()), nil)
			input := a.input
			input.Model = "changed effective default"
			again, err := other.AnswerDesignChoice(context.Background(), d.ChatID, d.ID, "", input, designAt())
			designError(t, err, nil)
			if again.ID != a.d.ID || again.Answer != "done" || again.Model != "snapshot" {
				t.Fatal(again)
			}
			input.Text += "different"
			_, err = s.AnswerDesignChoice(context.Background(), d.ChatID, d.ID, "", input, designAt())
			designError(t, err, ErrDesignRequestChanged)
			queueCounts(t, s, 1, 3, 1)
		})
	}
}

func TestDesignChoiceInvalidAnswer(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	d, _, run := choiceSource(t, s)
	publishChoice(t, s, d, run)
	foreign, _ := newDesignChat(t, s, "foreign", at)
	input := DesignTurnInput{Text: "free", RequestID: "answer"}
	for _, target := range []struct{ chat, source int64 }{{foreign, d.ID}, {d.ChatID, d.ID + 100}, {d.ChatID, d.ID + 1}} {
		_, err := s.AnswerDesignChoice(ctx, target.chat, target.source, "", input, at)
		designError(t, err, ErrDesignChoiceStale)
	}
	for _, invalid := range []struct {
		option, text, request string
		files                 []DesignAttachment
	}{
		{"", "", "answer", nil}, {"", " \n", "answer", nil}, {"missing", "", "answer", nil},
		{"a", "also text", "answer", nil}, {"", strings.Repeat("x", 32769), "answer", nil},
		{"a", "", "", nil}, {"a", "", "answer", []DesignAttachment{{Name: "x"}}},
	} {
		_, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, invalid.option, DesignTurnInput{Text: invalid.text, RequestID: invalid.request, Attachments: invalid.files}, at)
		if err == nil {
			t.Fatal("accepted invalid answer", invalid)
		}
	}
	c, _ := readDesignChat(t, s, d.ChatID)
	if c.PendingChoiceID != d.ID {
		t.Fatal(c)
	}
	answer, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, "a", DesignTurnInput{RequestID: "selected"}, at)
	designError(t, err, nil)
	if !strings.Contains(answer.Text, "option: a") || !strings.Contains(answer.Text, "첫째") {
		t.Fatal(answer)
	}
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, "b", DesignTurnInput{RequestID: "selected"}, at)
	designError(t, err, ErrDesignRequestChanged)
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, "b", DesignTurnInput{RequestID: "late"}, at)
	designError(t, err, ErrDesignChoiceStale)
}

func TestDesignChoiceBlocksSend(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	d, q, run := choiceSource(t, s)
	_, err := s.SaveDesignDraft(ctx, d.ChatID, []byte(`{"id":"g","title":"draft"}`), at)
	designError(t, err, nil)
	publishChoice(t, s, d, run)
	for _, mode := range []string{"", "queue", "steer"} {
		_, err = s.AcceptDesignTurn(ctx, d.ChatID, DesignTurnInput{Text: "send", Mode: mode, RequestID: "blocked"}, at)
		designError(t, err, ErrDesignChoicePending)
	}
	_, err = s.EditDesignQueue(ctx, d.ChatID, q.ID, 0, DesignTurnInput{Text: "edit"}, at)
	designError(t, err, ErrDesignChoicePending)
	_, err = s.PromoteDesignQueue(ctx, d.ChatID, q.ID, 0, at)
	designError(t, err, ErrDesignChoicePending)
	_, err = s.SaveDesignDraft(ctx, d.ChatID, []byte(`{}`), at)
	designError(t, err, ErrDesignChoicePending)
	_, err = s.BeginDesignRegistration(ctx, d.ChatID, 1)
	designError(t, err, ErrDesignChoicePending)
	err = s.AnswerDesignTurnThen(ctx, q.ID, 0, "review proposal", DesignTurnMeta{}, at, &DesignTurnNext{Kind: "review", Text: "review"})
	designError(t, err, ErrDesignChoicePending)
	_, err = s.BeginDesignDecision(ctx, d.ChatID, DesignTurnInput{Text: "초안삭제 r1"}, at)
	designError(t, err, ErrDesignTurnPending)
	cancelled, err := s.CancelDesignQueue(ctx, d.ChatID, q.ID, 0, at)
	designError(t, err, nil)
	if cancelled.Delivery != "cancelled" {
		t.Fatal(cancelled)
	}
	c, turns := readDesignChat(t, s, d.ChatID)
	if !c.Pending || c.PendingChoiceID != d.ID || string(turns[0].Decision) != choiceCard || c.Revision != 1 {
		t.Fatal(c, turns)
	}
	files, err := s.DesignAttachments(ctx, d.ChatID)
	designError(t, err, nil)
	if len(files) != 1 {
		t.Fatal(files)
	}
	pending, err := s.PendingDesignTurns(ctx)
	designError(t, err, nil)
	if len(pending) != 0 {
		t.Fatal(pending)
	}
}

func TestDesignChoicePriority(t *testing.T) {
	path := filepath.Join(t.TempDir(), "priority.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	ctx, at := context.Background(), designAt()
	d, q, run := choiceSource(t, s)
	steer, err := s.AcceptDesignTurn(ctx, d.ChatID, DesignTurnInput{Text: "steer", Mode: "queue", RequestID: "steer"}, at)
	designError(t, err, nil)
	publishChoice(t, s, d, run)
	// Seed a preexisting pending steer beside the published question. A live
	// steer admitted before publication now supersedes the question instead.
	_, err = s.db.Exec(`UPDATE design_turns SET delivery='steer' WHERE id=?`, steer.ID)
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	c, _ := readDesignChat(t, s, d.ChatID)
	if c.PendingChoiceID != d.ID {
		t.Fatal(c)
	}
	pending, err := s.PendingDesignTurn(ctx)
	designError(t, err, nil)
	if pending != nil {
		t.Fatal("question lost on reopen", pending)
	}
	answer, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, "a", DesignTurnInput{RequestID: "answer", AcceptsChoices: true}, at)
	designError(t, err, nil)
	for _, want := range []DesignDelivery{answer, steer, q} {
		pending, err = s.PendingDesignTurn(ctx)
		designError(t, err, nil)
		if pending == nil || pending.ID != want.ID {
			t.Fatal(pending, want)
		}
		designError(t, s.AnswerDesignTurn(ctx, want.ID, 0, "done", DesignTurnMeta{}, at), nil)
	}
	rows, err := s.DesignDeliveries(ctx, d.ChatID)
	designError(t, err, nil)
	if rows[1].Text != q.Text || rows[1].Model != q.Model || !reflect.DeepEqual(rows[1].Attachments, q.Attachments) {
		t.Fatal("queue changed", rows[1], q)
	}
}

func TestDesignChoiceAtomic(t *testing.T) {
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
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, "a", DesignTurnInput{RequestID: "atomic"}, at)
	if err == nil {
		t.Fatal("expected answer failure")
	}
	c, turns := readDesignChat(t, s, d.ChatID)
	if c.PendingChoiceID != d.ID || len(turns) != 2 {
		t.Fatal(c, turns)
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_answer`)
	designError(t, err, nil)
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, "a", DesignTurnInput{RequestID: "atomic"}, at)
	designError(t, err, nil)
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, "b", DesignTurnInput{RequestID: "duplicate"}, at)
	if !errors.Is(err, ErrDesignChoiceStale) {
		t.Fatal(err)
	}
}
