package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDesignDecisions(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"DesignChoiceAnswerOnce", checkDesignChoiceAnswerOnce},
		{"DesignChoiceInvalidAnswer", checkDesignChoiceInvalidAnswer},
		{"DesignChoiceTextLimit", checkDesignChoiceTextLimit},
		{"DesignChoiceNoteFiles", checkDesignChoiceNoteFiles},
		{"DesignChoiceAtomic", checkDesignChoiceAtomic},
		{"DesignChoiceAnswersColumn", checkDesignChoiceAnswersColumn},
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
		{[]DesignAnswer{{OptionID: "a", Text: " \n"}, {Text: "free"}}, "answer", nil},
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
	beforeFiles, err := s.DesignAttachments(ctx, d.ChatID)
	designError(t, err, nil)
	input := DesignTurnInput{RequestID: "atomic", Attachments: []DesignAttachment{{Name: "shot.png", Mime: "image/png", Data: designPNG(t, 1, 1)}}}
	answers := []DesignAnswer{{OptionID: "a", Files: 1}, {OptionID: "b"}}
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, input, at)
	if err == nil {
		t.Fatal("expected answer failure")
	}
	c, turns := readDesignChat(t, s, d.ChatID)
	files, fileErr := s.DesignAttachments(ctx, d.ChatID)
	designError(t, fileErr, nil)
	if c.PendingChoiceID != d.ID || len(turns) != 2 || !reflect.DeepEqual(files, beforeFiles) {
		t.Fatal(c, turns, files)
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_answer`)
	designError(t, err, nil)
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, input, at)
	designError(t, err, nil)
	_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, []DesignAnswer{{OptionID: "b"}, {OptionID: "a"}}, DesignTurnInput{RequestID: "duplicate"}, at)
	if !errors.Is(err, ErrDesignChoiceStale) {
		t.Fatal(err)
	}
}

func checkDesignChoiceNoteFiles(t *testing.T) {
	t.Run("note and file", func(t *testing.T) {
		s := newStore(t)
		ctx, at := context.Background(), designAt()
		d, _, run := choiceSource(t, s)
		publishChoice(t, s, d, run)
		png := designPNG(t, 1, 1)
		answers := []DesignAnswer{{OptionID: "a", Text: "이 부분 수정"}, {Text: "화면 참고", Files: 1}}
		input := DesignTurnInput{RequestID: "files", Attachments: []DesignAttachment{{Name: "shot.png", Mime: "image/png", Data: png}}}
		answer, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, input, at)
		designError(t, err, nil)
		if answer.Text != "방식 선택: 첫째 — 이 부분 수정\n다음 방식: 화면 참고 (첨부: shot.png)" {
			t.Fatal(answer)
		}
		again, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, input, at)
		designError(t, err, nil)
		if again.ID != answer.ID {
			t.Fatal(again, answer)
		}
		stored, err := s.DesignTurn(ctx, answer.ID)
		designError(t, err, nil)
		var saved []DesignAnswer
		designError(t, json.Unmarshal(stored.Answers, &saved), nil)
		if !reflect.DeepEqual(saved, answers) || !bytes.Equal(answer.Answers, stored.Answers) || !bytes.Equal(again.Answers, stored.Answers) {
			t.Fatalf("answer structure changed: got %s, want %+v", stored.Answers, answers)
		}
		input.Attachments[0].Data = designPNG(t, 2, 1)
		_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, input, at)
		designError(t, err, ErrDesignRequestChanged)
		files, err := s.DesignAttachments(ctx, d.ChatID)
		designError(t, err, nil)
		if len(files) != 2 || files[1].TurnID != answer.ID || files[1].Name != "shot.png" || files[1].Mime != "image/png" || !bytes.Equal(files[1].Data, png) {
			t.Fatal(files)
		}
	})
	t.Run("file only", func(t *testing.T) {
		s := newStore(t)
		ctx, at := context.Background(), designAt()
		d, _, run := choiceSource(t, s)
		publishChoice(t, s, d, run)
		answer, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, []DesignAnswer{{OptionID: "a"}, {Files: 1}}, DesignTurnInput{RequestID: "file only", Attachments: []DesignAttachment{{Name: "shot.png", Mime: "image/png", Data: designPNG(t, 1, 1)}}}, at)
		designError(t, err, nil)
		if answer.Text != "방식 선택: 첫째\n다음 방식: (첨부: shot.png)" {
			t.Fatal(answer)
		}
	})
	t.Run("invalid", checkDesignChoiceInvalidFiles)
}

func checkDesignChoiceInvalidFiles(t *testing.T) {
	png := DesignAttachment{Name: "shot.png", Mime: "image/png", Data: designPNG(t, 1, 1)}
	for _, row := range []struct {
		name   string
		answer DesignAnswer
		files  []DesignAttachment
	}{
		{"missing count", DesignAnswer{Text: "screen"}, []DesignAttachment{png}},
		{"excess count", DesignAnswer{Files: 2}, []DesignAttachment{png}},
		{"negative count", DesignAnswer{Text: "screen", Files: -1}, nil},
		{"blank text", DesignAnswer{Text: " \n", Files: 1}, []DesignAttachment{png}},
		{"absent answer", DesignAnswer{}, nil},
		{"six files", DesignAnswer{Files: 6}, []DesignAttachment{png, png, png, png, png, png}},
		{"wrong MIME", DesignAnswer{Files: 1}, []DesignAttachment{{Name: "shot.png", Mime: "image/png", Data: []byte("not a PNG")}}},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := newStore(t)
			ctx, at := context.Background(), designAt()
			d, _, run := choiceSource(t, s)
			publishChoice(t, s, d, run)
			beforeFiles, err := s.DesignAttachments(ctx, d.ChatID)
			designError(t, err, nil)
			_, err = s.AnswerDesignChoice(ctx, d.ChatID, d.ID, []DesignAnswer{{OptionID: "a"}, row.answer}, DesignTurnInput{RequestID: "invalid files", Attachments: row.files}, at)
			if err == nil {
				t.Fatal("accepted invalid answer", row)
			}
			c, turns := readDesignChat(t, s, d.ChatID)
			files, err := s.DesignAttachments(ctx, d.ChatID)
			designError(t, err, nil)
			if c.PendingChoiceID != d.ID || len(turns) != 2 || !reflect.DeepEqual(files, beforeFiles) {
				t.Fatal(c, turns, files)
			}
		})
	}
}

func checkDesignChoiceAnswersColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "choices.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	ctx, at := context.Background(), designAt()
	d, _, run := choiceSource(t, s)
	publishChoice(t, s, d, run)
	answers := []DesignAnswer{{OptionID: "a"}, {Text: "free"}}
	input := DesignTurnInput{RequestID: "old answer"}
	answer, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, input, at)
	designError(t, err, nil)
	_, err = s.db.Exec(`ALTER TABLE design_turns DROP COLUMN answers`)
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	stored, err := s.DesignTurn(ctx, answer.ID)
	designError(t, err, nil)
	if stored.Answers != nil || stored.Text != answer.Text {
		t.Fatalf("existing answer changed on open: %+v", stored)
	}
	again, err := s.AnswerDesignChoice(ctx, d.ChatID, d.ID, answers, input, at)
	designError(t, err, nil)
	if again.ID != answer.ID || again.Answers != nil {
		t.Fatalf("retry filled an existing answer: %+v", again)
	}
}

func publishChoice(t *testing.T, s *Store, d DesignDelivery, run int64) {
	ctx, at := context.Background(), designAt()
	designError(t, s.AnswerDesignTurn(ctx, d.ID, run, "결정해 주세요", DesignTurnMeta{Decision: json.RawMessage(choiceCard)}, at), nil)
	designError(t, s.FinishRun(ctx, run, "succeeded", "", "null", Usage{}, at), nil)
}
