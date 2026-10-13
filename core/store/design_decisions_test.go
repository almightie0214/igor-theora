package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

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

func decisionBegin(s *Store, chat int64, text string) (DesignDecision, error) {
	return s.BeginDesignDecision(context.Background(), chat, DesignTurnInput{Text: text, Model: "ignored"}, designAt().Add(time.Minute))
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

func TestDesignDecisionOnce(t *testing.T) {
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
		chat, _ := decisionProposal(t, s, "register")
		for _, text := range []string{"등록 other r1", "등록 g r2", "등록  g r1", "등록 g r01", "등록 g r1 please", "초안삭제 r1"} {
			decisionRefused(t, s, chat, text, ErrDesignConfirmation)
		}
		before, turns := readDesignChat(t, s, chat)
		_, err := s.BeginDesignDecision(context.Background(), chat, DesignTurnInput{Text: "등록 g r1", Attachments: []DesignAttachment{{Name: "x"}}}, designAt())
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

func TestDesignDecisionEligible(t *testing.T) {
	s := newStore(t)
	for _, state := range []string{"no answer", "error", "different run", "missing run", "invalid result"} {
		t.Run(state, func(t *testing.T) {
			chat, turn := decisionProposal(t, s, "delete")
			var err error
			want := ErrDesignProposalAbsent
			switch state {
			case "no answer":
				_, err = s.db.Exec(`UPDATE design_turns SET answer=NULL WHERE id=?`, turn)
				want = ErrDesignTurnPending
			case "error":
				_, err = s.db.Exec(`UPDATE design_turns SET error='stopped' WHERE id=?`, turn)
			case "different run":
				_, err = s.db.Exec(`UPDATE design_turns SET run_id=? WHERE id=?`, designRun(t, s, "succeeded", Usage{}), turn)
			case "missing run":
				_, err = s.db.Exec(`UPDATE design_turns SET run_id=NULL WHERE id=?`, turn)
			case "invalid result":
				_, err = s.db.Exec(`UPDATE runs SET result='{"draft_action":{"action":"delete","revision":1.5,"goal":"g"}}' WHERE id=(SELECT run_id FROM design_turns WHERE id=?)`, turn)
			}
			designError(t, err, nil)
			_, turns := readDesignChat(t, s, chat)
			if turns[0].DraftAction != nil {
				t.Fatal("ineligible proposal exposed", turns)
			}
			decisionRefused(t, s, chat, "초안삭제 r1", want)
		})
	}
	chat, _ := decisionProposal(t, s, "delete")
	_, turns := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(turns[0].DraftAction, &DraftAction{Action: "delete", Revision: 1, Goal: "g"}) {
		t.Fatal("eligible proposal missing", turns)
	}
}

func TestDesignDecisionDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "delete.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	defer func() { s.Close() }()
	chat, _ := decisionProposal(t, s, "delete")
	before, turns := readDesignChat(t, s, chat)
	attachments, err := s.DesignAttachments(context.Background(), chat)
	designError(t, err, nil)
	_, err = s.db.Exec(`CREATE TRIGGER reject_delete_turn BEFORE INSERT ON design_turns BEGIN SELECT RAISE(ABORT,'turn failed'); END`)
	designError(t, err, nil)
	if _, err := decisionBegin(s, chat, "초안삭제 r1"); err == nil {
		t.Fatal("delete turn failure ignored")
	}
	unchanged, sameTurns := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(before, unchanged) || !reflect.DeepEqual(turns, sameTurns) {
		t.Fatal("failed confirmation deleted draft or changed revision")
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_delete_turn`)
	designError(t, err, nil)
	decision, err := decisionBegin(s, chat, "초안삭제 r1")
	designError(t, err, nil)
	if decision.TurnID == 0 || decision.Card != nil {
		t.Fatal(decision)
	}
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	after, now := readDesignChat(t, s, chat)
	want := before
	want.Revision++
	want.Draft, want.DraftID, want.DraftTitle = []byte{}, "", ""
	want.UpdatedAt = designAt().Add(time.Minute)
	if !reflect.DeepEqual(after, want) {
		t.Fatal(want, after)
	}
	if len(now) != len(turns)+1 || !reflect.DeepEqual(now[:len(turns)], turns) || now[1].RunID != 0 || now[1].AnsweredAt.IsZero() || !strings.Contains(now[1].Answer, "삭제했습니다") {
		t.Fatal(turns, now)
	}
	data, err := s.DesignAttachments(context.Background(), chat)
	designError(t, err, nil)
	if !reflect.DeepEqual(data, attachments) {
		t.Fatal(attachments, data)
	}
	pending, err := s.PendingDesignTurn(context.Background())
	designError(t, err, nil)
	if pending != nil {
		t.Fatal("confirmation queued a designer run", pending)
	}
	decisionRefused(t, s, chat, "초안삭제 r1", ErrDesignProposalAbsent)
}

func TestDesignDecisionRegisterLock(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	chat, _ := decisionProposal(t, s, "register")
	before, turns := readDesignChat(t, s, chat)
	_, err := s.db.Exec(`CREATE TRIGGER reject_decision BEFORE INSERT ON design_turns BEGIN SELECT RAISE(ABORT,'turn failed'); END`)
	designError(t, err, nil)
	if _, err := decisionBegin(s, chat, "등록 g r1"); err == nil {
		t.Fatal("turn failure ignored")
	}
	after, now := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) {
		t.Fatal("partial lock or confirmation", before, after, turns, now)
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_decision`)
	designError(t, err, nil)
	decision, err := decisionBegin(s, chat, "등록 g r1")
	designError(t, err, nil)
	after, now = readDesignChat(t, s, chat)
	if after.RegisteringRevision == nil || *after.RegisteringRevision != decision.Revision || decision.Revision != before.Revision || !bytes.Equal(decision.Card, before.Draft) || len(now) != 2 || now[1].ID != decision.TurnID || now[1].Answer != designDecisionProcessing || now[1].RunID != 0 || after.Pending {
		t.Fatal(decision, after, now)
	}
	decisionRefused(t, s, chat, "등록 g r1", ErrDesignRegistering)
	_, err = s.SaveDesignDraft(ctx, chat, []byte(`{}`), designAt())
	designError(t, err, ErrDesignRegistering)
	_, _, err = s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "next"}, designAt())
	designError(t, err, ErrDesignRegistering)
	designError(t, s.FinishDesignDecision(ctx, chat, decision.TurnID, "g", "registered /goals/g", designAt()), nil)
	decisionRefused(t, s, chat, "등록 g r1", ErrDesignChatRegistered)
	chat, _ = decisionProposal(t, s, "register")
	_, _, err = s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "pending"}, designAt())
	designError(t, err, nil)
	decisionRefused(t, s, chat, "등록 g r1", ErrDesignTurnPending)
}

func TestDesignDecisionFinish(t *testing.T) {
	for _, outcome := range []string{"success", "failure", "interrupted"} {
		t.Run(outcome, func(t *testing.T) { checkDecisionFinish(t, outcome) })
	}
}

func checkDecisionCleanup(t *testing.T, s *Store, chat int64) {
	ctx := context.Background()
	c, turns := readDesignChat(t, s, chat)
	if c.RegisteringRevision == nil || turns[1].Answer != designDecisionProcessing || c.GoalID != "" || c.Pending {
		t.Fatal("open executed or altered decision", c, turns)
	}
	_, err := s.db.Exec(`CREATE TRIGGER reject_decision_end BEFORE UPDATE OF answer ON design_turns BEGIN SELECT RAISE(ABORT,'answer failed'); END`)
	designError(t, err, nil)
	if err := s.CancelDesignRegistration(ctx, chat); err == nil {
		t.Fatal("cleanup answer failure ignored")
	}
	after, now := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(c, after) || !reflect.DeepEqual(turns, now) {
		t.Fatal("cleanup partially committed")
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_decision_end`)
	designError(t, err, nil)
	designError(t, s.CancelDesignRegistration(ctx, chat), nil)
	designError(t, s.CancelDesignRegistration(ctx, chat), nil)
}

func checkDecisionFinishAtomic(t *testing.T, s *Store, chat, turn int64, goal, answer string) {
	before, turns := readDesignChat(t, s, chat)
	_, err := s.db.Exec(`CREATE TRIGGER reject_decision_end BEFORE UPDATE OF registering_revision ON design_chats BEGIN SELECT RAISE(ABORT,'marker failed'); END`)
	designError(t, err, nil)
	if err := s.FinishDesignDecision(context.Background(), chat, turn, goal, answer, designAt()); err == nil {
		t.Fatal("marker failure ignored")
	}
	after, now := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) {
		t.Fatal("finish partially committed")
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_decision_end`)
	designError(t, err, nil)
	designError(t, s.FinishDesignDecision(context.Background(), chat, turn, goal, answer, designAt().Add(2*time.Minute)), nil)
}

func checkDecisionFinish(t *testing.T, outcome string) {
	path := filepath.Join(t.TempDir(), "finish.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	defer func() { s.Close() }()
	ctx := context.Background()
	chat, _ := decisionProposal(t, s, "register")
	decision, err := decisionBegin(s, chat, "등록 g r1")
	designError(t, err, nil)
	goal, answer := "", "등록 실패: duplicate id"
	if outcome == "success" {
		goal, answer = "g", "등록 완료 /goals/g; warning: issue 대기"
	}
	if outcome == "interrupted" {
		designError(t, s.Close(), nil)
		s, err = Open(path)
		designError(t, err, nil)
		checkDecisionCleanup(t, s, chat)
		answer = designDecisionUnknown
	} else {
		checkDecisionFinishAtomic(t, s, chat, decision.TurnID, goal, answer)
	}
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	c, turns := readDesignChat(t, s, chat)
	if c.RegisteringRevision != nil || c.GoalID != goal || c.Revision != 1 || len(turns) != 2 || turns[1].Answer != answer || turns[1].RunID != 0 || c.Pending {
		t.Fatal(c, turns)
	}
	if err := s.FinishDesignDecision(ctx, chat, decision.TurnID, "wrong", "late replacement", designAt()); err == nil {
		t.Fatal("final answer replaced")
	}
	want := ErrDesignProposalAbsent
	if goal != "" {
		want = ErrDesignChatRegistered
	}
	decisionRefused(t, s, chat, "등록 g r1", want)
	pending, err := s.PendingDesignTurn(ctx)
	designError(t, err, nil)
	if pending != nil {
		t.Fatal("decision queued automatic execution", pending)
	}
}
