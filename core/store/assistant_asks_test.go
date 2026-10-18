package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func newAssistantAsk(t *testing.T, s *Store, rule bool) (int64, int64, int64) {
	ctx := context.Background()
	chat, err := s.AssistantChat(ctx, designAt())
	designError(t, err, nil)
	turn, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "do work"}, designAt())
	designError(t, err, nil)
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: designAt()})
	designError(t, err, nil)
	designError(t, s.SetDesignTurnRun(ctx, turn.ID, run), nil)
	ask := AssistantAsk{Seq: 1, At: designAt(), Kind: "run", Argv: []string{"theora", "status"}, Cwd: t.TempDir(), Outside: true}
	if rule {
		ask.Rule = &AssistantRule{Kind: "run", Target: ask.Argv, Outside: true, Action: "allow"}
	}
	raw, err := json.Marshal(map[string]any{"assistant_ask": ask})
	designError(t, err, nil)
	designError(t, s.AppendEvent(ctx, run, "note", string(raw), designAt()), nil)
	return chat, turn.ID, run
}

func TestAssistantAskDecisions(t *testing.T) {
	t.Parallel()
	for _, decision := range []string{"allow", "always", "deny"} {
		t.Run(decision, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			_, _, run := newAssistantAsk(t, s, true)
			ctx := context.Background()
			asks, err := s.PendingAssistantAsks(ctx, designAt())
			if err != nil || len(asks) != 1 || asks[0].RunID != run || asks[0].Seq != 1 || asks[0].Rule == nil {
				t.Fatal(asks, err)
			}
			got, err := s.DecideAssistantAsk(ctx, run, 1, decision, "human", designAt().Add(time.Second))
			if err != nil || got.Cwd != asks[0].Cwd || got.Rule.Kind != "run" {
				t.Fatal(got, err)
			}
			saved, err := s.AssistantDecision(ctx, run, 1)
			if err != nil || saved != decision {
				t.Fatal(saved, err)
			}
			_, err = s.DecideAssistantAsk(ctx, run, 1, "always", "human", designAt())
			designError(t, err, ErrAssistantAskDecided)
			asks, err = s.PendingAssistantAsks(ctx, designAt())
			if err != nil || len(asks) != 0 {
				t.Fatal(asks, err)
			}
		})
	}
}

func TestAssistantAskExpired(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"timeout", "closed", "stopped", "answered", "missing", "no rule", "bad decision", "bad by", "not assistant"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			chat, turn, run := newAssistantAsk(t, s, false)
			ctx := context.Background()
			var now time.Time
			decision, by, seq := "allow", "human", int64(1)
			decision, by, seq, now = assistantAskCase(t, s, chat, turn, run, mode)
			_, err := s.DecideAssistantAsk(ctx, run, seq, decision, by, now)
			if err == nil {
				t.Fatal("invalid decision accepted")
			}
			switch mode {
			case "timeout", "closed", "stopped", "answered", "missing", "not assistant":
				designError(t, err, ErrAssistantAskExpired)
			}
			saved, err := s.AssistantDecision(ctx, run, 1)
			if err != nil || saved != "" {
				t.Fatal("invalid decision persisted", saved, err)
			}
			switch mode {
			case "timeout", "closed", "stopped", "answered", "not assistant":
				asks, err := s.PendingAssistantAsks(ctx, now)
				if err != nil || len(asks) != 0 {
					t.Fatal(asks, err)
				}
			}
		})
	}
}

func TestAssistantAskConcurrent(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	other, err := Open(path)
	designError(t, err, nil)
	defer other.Close()
	_, _, run := newAssistantAsk(t, s, true)
	results := make(chan error, 2)
	for _, db := range []*Store{s, other} {
		go func() {
			_, err := db.DecideAssistantAsk(context.Background(), run, 1, "always", "human", designAt())
			results <- err
		}()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, ErrAssistantAskDecided) || b == nil && errors.Is(a, ErrAssistantAskDecided)) {
		t.Fatal(a, b)
	}
}

func TestAssistantAskDetectOldCheck(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	row := JudgeUsage{At: designAt(), Purpose: "relevant_files", Requests: 1, InputTokens: 7}
	seedJudgeUsageCheck(t, path, row, true)
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	row.Purpose = "assistant_detect"
	designError(t, s.AddJudgeUsage(context.Background(), row), nil)
	var id int64
	designError(t, s.db.QueryRow("SELECT id FROM judge_usage WHERE purpose='assistant_detect'").Scan(&id), nil)
	if id != 201 {
		t.Fatal("usage sequence lost", id)
	}
	totals, err := s.JudgeTotals(context.Background(), designAt())
	if err != nil || totals.Month.InputTokens != 14 {
		t.Fatal(totals, err)
	}
}

func assistantAskCase(t *testing.T, s *Store, chat, turn, run int64, mode string) (decision, by string, seq int64, now time.Time) {
	ctx := context.Background()
	decision, by, seq, now = "allow", "human", 1, designAt()
	switch mode {
	case "timeout":
		now = now.Add(10 * time.Minute)
	case "closed":
		designError(t, s.FinishRun(ctx, run, "interrupted", "interrupted", "", Usage{}, now), nil)
	case "stopped":
		designError(t, s.StopDesignTurn(ctx, chat, turn, now), nil)
	case "answered":
		designError(t, s.AnswerDesignTurn(ctx, turn, run, "done", DesignTurnMeta{}, now), nil)
	case "missing":
		seq = 2
	case "no rule":
		decision = "always"
	case "bad decision":
		decision = "bad"
	case "bad by":
		by = "model"
	case "not assistant":
		_, err := s.db.Exec("UPDATE design_chats SET kind='' WHERE id=?", chat)
		designError(t, err, nil)
	}

	return
}
