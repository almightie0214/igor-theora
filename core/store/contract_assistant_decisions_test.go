package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestAssistantDecisions(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"AssistantAskDecisions", checkAssistantAskDecisions},
		{"AssistantAskExpired", checkAssistantAskExpired},
		{"AssistantAskConcurrent", checkAssistantAskConcurrent},
		{"AssistantAskWriteFailure", checkAssistantAskWriteFailure},
		{"AcceptAssistantTelegramConcurrent", checkAcceptAssistantTelegramConcurrent},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkAssistantAskDecisions(t *testing.T) {
	t.Parallel()
	for _, decision := range []string{"allow", "always", "deny"} {
		t.Run(decision, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			_, _, run := newAssistantAsk(t, s, true)
			ctx := context.Background()
			asks, err := s.PendingAssistantAsks(ctx)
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
			asks, err = s.PendingAssistantAsks(ctx)
			if err != nil || len(asks) != 0 {
				t.Fatal(asks, err)
			}
		})
	}
}

func checkAssistantAskWriteFailure(t *testing.T) {
	s := newStore(t)
	_, _, run := newAssistantAsk(t, s, true)
	ctx := context.Background()
	_, err := s.db.Exec(`CREATE TRIGGER reject_decision BEFORE INSERT ON events WHEN json_type(NEW.payload,'$.assistant_decision')='object' BEGIN SELECT RAISE(ABORT,'decision refused'); END`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DecideAssistantAsk(ctx, run, 1, "allow", "human", designAt()); err == nil {
		t.Fatal("decision write accepted")
	}
	state, err := s.AssistantAskState(ctx, run, 1)
	if err != nil || state != "open" {
		t.Fatal(state, err)
	}
	decision, err := s.AssistantDecision(ctx, run, 1)
	if err != nil || decision != "" {
		t.Fatal(decision, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_decision`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DecideAssistantAsk(ctx, run, 1, "allow", "human", designAt()); err != nil {
		t.Fatal(err)
	}
}

func checkAssistantAskExpired(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		state   string
		saved   string
		reject  bool
		want    error
		pending int
	}{
		{"timeout", "decided", "allow", false, nil, 0},
		{"closed", "closed", "closed", true, ErrAssistantAskExpired, 0},
		{"finished", "closed", "", true, ErrAssistantAskExpired, 0},
		{"stopped", "closed", "", true, ErrAssistantAskExpired, 0},
		{"answered", "closed", "", true, ErrAssistantAskExpired, 0},
		{"missing", "closed", "", true, ErrAssistantAskExpired, 1},
		{"no rule", "open", "", true, nil, 1},
		{"bad decision", "open", "", true, nil, 1},
		{"bad by", "open", "", true, ErrInvalidBy, 1},
		{"human closed", "open", "", true, nil, 1},
		{"engine allow", "open", "", true, nil, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			chat, turn, run := newAssistantAsk(t, s, false)
			ctx := context.Background()
			decision, by, seq, now := assistantAskCase(t, s, chat, turn, run, tc.name)
			_, err := s.DecideAssistantAsk(ctx, run, seq, decision, by, now)
			if (err != nil) != tc.reject {
				t.Fatal("decision acceptance", err)
			}
			if tc.want != nil {
				designError(t, err, tc.want)
			}
			saved, err := s.AssistantDecision(ctx, run, 1)
			if err != nil || saved != tc.saved {
				t.Fatal("saved decision", saved, err)
			}
			state, err := s.AssistantAskState(ctx, run, seq)
			if err != nil || state != tc.state {
				t.Fatal("request state", state, err)
			}
			asks, err := s.PendingAssistantAsks(ctx)
			if err != nil || len(asks) != tc.pending {
				t.Fatal(asks, err)
			}
		})
	}
}

func checkAssistantAskConcurrent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		first  string
		second string
		race   bool
	}{
		{"human human", "always", "always", true},
		{"human first", "allow", "closed", false},
		{"engine first", "closed", "allow", false},
		{"human engine race", "allow", "closed", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "core.sqlite3")
			s, err := Open(path)
			designError(t, err, nil)
			defer s.Close()
			other, err := Open(path)
			designError(t, err, nil)
			defer other.Close()
			ctx := context.Background()
			_, _, run := newAssistantAsk(t, s, true)
			type result struct {
				decision string
				err      error
			}
			results := make(chan result, 2)
			decide := func(db *Store, decision string) {
				by := "human"
				if decision == "closed" {
					by = "engine"
				}
				_, err := db.DecideAssistantAsk(ctx, run, 1, decision, by, designAt())
				results <- result{decision, err}
			}
			if tc.race {
				go decide(s, tc.first)
				go decide(other, tc.second)
			} else {
				decide(s, tc.first)
				decide(other, tc.second)
			}
			a, b := <-results, <-results
			if a.err != nil {
				a, b = b, a
			}
			if a.err != nil {
				t.Fatal("no accepted decision", a.err, b.err)
			}
			if !tc.race && a.decision != tc.first {
				t.Fatal("first transition did not win", a.decision)
			}
			wantErr, wantState := ErrAssistantAskDecided, "decided"
			if a.decision == "closed" {
				wantErr, wantState = ErrAssistantAskExpired, "closed"
			}
			if !errors.Is(b.err, wantErr) {
				t.Fatal("second decision result", b.err, wantErr)
			}
			var count int
			designError(t, s.db.QueryRow(`SELECT count(*) FROM events WHERE run_id=? AND json_extract(payload,'$.assistant_decision.seq')=1`, run).Scan(&count), nil)
			if count != 1 {
				t.Fatal("termination records", count)
			}
			for _, db := range []*Store{s, other} {
				state, err := db.AssistantAskState(ctx, run, 1)
				if err != nil || state != wantState {
					t.Fatal(state, err)
				}
				saved, err := db.AssistantDecision(ctx, run, 1)
				if err != nil || saved != a.decision {
					t.Fatal(saved, err)
				}
			}
		})
	}
}

func checkAcceptAssistantTelegramConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telegram.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	second, err := Open(path)
	designError(t, err, nil)
	defer second.Close()
	type result struct {
		id  int64
		err error
	}
	results := make(chan result, 8)
	for i := 0; i < 8; i++ {
		target := s
		if i%2 == 0 {
			target = second
		}
		go func() {
			id, err := target.AcceptAssistantTelegram(context.Background(), 42, 1, "once", "", "sandbox", nil, designAt())
			results <- result{id, err}
		}()
	}
	var id int64
	for i := 0; i < 8; i++ {
		r := <-results
		if r.err != nil || (id != 0 && r.id != id) {
			t.Fatal(r, id)
		}
		id = r.id
	}
	var turns, keys int
	designError(t, s.db.QueryRow(`SELECT count(*) FROM design_turns`).Scan(&turns), nil)
	designError(t, s.db.QueryRow(`SELECT count(*) FROM telegram_messages`).Scan(&keys), nil)
	if turns != 1 || keys != 1 {
		t.Fatal(turns, keys)
	}
}

func newAssistantAsk(t *testing.T, s *Store, rule bool) (int64, int64, int64) {
	ctx := context.Background()
	chat, err := s.AddDesignChat(ctx, "sandbox", nil, designAt())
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

func assistantAskCase(t *testing.T, s *Store, chat, turn, run int64, mode string) (decision, by string, seq int64, now time.Time) {
	ctx := context.Background()
	decision, by, seq, now = "allow", "human", 1, designAt()
	switch mode {
	case "timeout":
		now = now.Add(11 * time.Minute)
		asks, err := s.PendingAssistantAsks(ctx)
		if err != nil || len(asks) != 1 {
			t.Fatal("old open request missing", asks, err)
		}
	case "closed":
		_, err := s.DecideAssistantAsk(ctx, run, 1, "closed", "engine", now)
		designError(t, err, nil)
	case "finished":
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
	case "human closed":
		decision = "closed"
	case "engine allow":
		by = "engine"
	}

	return
}
