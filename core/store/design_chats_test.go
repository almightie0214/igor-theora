package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
)

func designAt() time.Time { return time.Date(2026, 10, 12, 12, 0, 0, 0, time.UTC) }

func designError(t *testing.T, got, want error) {
	if !errors.Is(got, want) {
		t.Fatalf("error: %v; want %v", got, want)
	}
}

func newDesignChat(t *testing.T, s *Store, text string, at time.Time) (int64, int64) {
	chat, turn, err := s.AddDesignTurn(context.Background(), 0, DesignTurnInput{Text: text}, at)
	designError(t, err, nil)
	return chat, turn
}

func readDesignChat(t *testing.T, s *Store, id int64) (DesignChat, []DesignTurn) {
	chat, turns, err := s.DesignChat(context.Background(), id)
	designError(t, err, nil)
	return chat, turns
}

func TestPendingDesignTurnsPerChat(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	pending, err := s.PendingDesignTurns(ctx)
	designError(t, err, nil)
	if len(pending) != 0 {
		t.Fatal(pending)
	}
	b, first := newDesignChat(t, s, "B", at)
	a, second := newDesignChat(t, s, "A", at.Add(-time.Hour))
	_, failed := newDesignChat(t, s, "C", at)
	designError(t, s.FailDesignTurn(ctx, failed, 0, "failed", DesignTurnMeta{}), nil)
	d, _ := newDesignChat(t, s, "D", at)
	// A registered chat can retain a pending row after interrupted registration.
	_, err = s.db.ExecContext(ctx, `UPDATE design_chats SET goal_id='registered' WHERE id=?`, d)
	designError(t, err, nil)
	// Deliberately seed two pending rows in B to verify oldest-per-chat selection.
	_, err = s.db.ExecContext(ctx, `INSERT INTO design_turns(chat_id,text,created_at) VALUES(?, 'later B', ?)`, b, at)
	designError(t, err, nil)
	designError(t, s.SetDesignTurnRun(ctx, first, 17), nil)
	pending, err = s.PendingDesignTurns(ctx)
	designError(t, err, nil)
	if len(pending) != 2 || pending[0].ID != first || pending[0].ChatID != b || pending[0].RunID != 17 || pending[1].ID != second || pending[1].ChatID != a {
		t.Fatal(pending)
	}
	one, err := s.PendingDesignTurn(ctx)
	designError(t, err, nil)
	if one == nil || one.ID != first {
		t.Fatal(one)
	}
}

func TestStoreDesignRunResult(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "proposal", at)
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: at})
	designError(t, err, nil)
	designError(t, s.SetDesignTurnRun(ctx, turn, run), nil)
	result := map[string]any{"text": "proposal", "draft_action": DraftAction{Action: "delete", Revision: 1, Goal: "g"}}
	usage := Usage{Input: 5, Output: 3, CachedInput: 2}
	designError(t, s.SetDesignRunResult(ctx, run, result, usage), nil)
	ref := graph.TaskRef{GoalID: DesignGoal, ID: DesignTask}
	before, err := s.LastRun(ctx, ref, "design")
	designError(t, err, nil)
	if before.Status != "running" || !before.FinishedAt.IsZero() || before.Usage != usage || designDraftAction(before.Result) == nil {
		t.Fatal(before)
	}
	_, turns := readDesignChat(t, s, chat)
	if turns[0].Answer != "" || turns[0].DraftAction != nil {
		t.Fatal("run result alone exposed a proposal", turns)
	}
	decisionRefused(t, s, chat, "초안삭제 r1", ErrDesignTurnPending)
	// A stop between the durable result and conditional answer remains the winner.
	designError(t, s.StopDesignTurn(ctx, chat, turn, at), nil)
	if err := s.AnswerDesignTurn(ctx, turn, run, "proposal", DesignTurnMeta{}, at); err == nil {
		t.Fatal("late reply beat stop")
	}
	decisionRefused(t, s, chat, "초안삭제 r1", ErrDesignProposalAbsent)
	if err := s.SetDesignRunResult(ctx, run, make(chan int), usage); err == nil {
		t.Fatal("unencodable result accepted")
	}
	after, err := s.LastRun(ctx, ref, "design")
	designError(t, err, nil)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("failed encoding changed run", before, after)
	}
	designError(t, s.FinishRun(ctx, run, "interrupted", graph.Interrupted, before.Result, usage, at), nil)
	if err := s.SetDesignRunResult(ctx, run, result, usage); err == nil {
		t.Fatal("closed run changed")
	}
	if err := s.SetDesignRunResult(ctx, run+100, result, usage); err == nil {
		t.Fatal("missing run accepted")
	}
}

func TestStoreDesignTurnsLifecycle(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	text := strings.Repeat("설", 65) + "\nsecond line"
	chat, first := newDesignChat(t, s, text, at)
	other, second := newDesignChat(t, s, "other", at.Add(-24*time.Hour))
	t.Run("admission", func(t *testing.T) {
		c, turns := readDesignChat(t, s, chat)
		if c.Title != strings.Repeat("설", 60) || !c.Pending || len(turns) != 1 || turns[0].Text != text || !turns[0].CreatedAt.Equal(at) {
			t.Fatal(c, turns)
		}
		_, _, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "again"}, at)
		designError(t, err, ErrDesignTurnPending)
		pending, err := s.PendingDesignTurn(ctx)
		designError(t, err, nil)
		if pending == nil || pending.ID != first {
			t.Fatal(pending)
		}
	})
	t.Run("answer", func(t *testing.T) {
		if err := s.AnswerDesignTurn(ctx, first, 17, " \n ", DesignTurnMeta{}, at); err == nil {
			t.Fatal("empty answer accepted")
		}
		designError(t, s.AnswerDesignTurn(ctx, first, 17, "answer", DesignTurnMeta{}, at), nil)
		designError(t, s.FailDesignTurn(ctx, first, 99, "late failure", DesignTurnMeta{}), nil)
		if err := s.AnswerDesignTurn(ctx, first, 99, "replacement", DesignTurnMeta{}, at); err == nil {
			t.Fatal("answered turn replaced")
		}
		c, turns := readDesignChat(t, s, chat)
		want := DesignTurn{ID: first, ChatID: chat, Text: text, CreatedAt: at, RunID: 17, Answer: "answer", AnsweredAt: at}
		if c.Pending || !reflect.DeepEqual(turns, []DesignTurn{want}) {
			t.Fatal(c, turns)
		}
	})
	t.Run("failure", func(t *testing.T) {
		for _, line := range []string{"", " ", "two\nlines", "two\rlines"} {
			if err := s.FailDesignTurn(ctx, second, 18, line, DesignTurnMeta{}); err == nil {
				t.Fatalf("accepted error %q", line)
			}
		}
		designError(t, s.FailDesignTurn(ctx, second, 18, "failed", DesignTurnMeta{}), nil)
		c, turns := readDesignChat(t, s, other)
		if c.Pending || turns[0].RunID != 18 || turns[0].Error != "failed" {
			t.Fatal(c, turns)
		}
		p, err := s.PendingDesignTurn(ctx)
		designError(t, err, nil)
		if p != nil {
			t.Fatal(p)
		}
	})
	t.Run("new turns after completion", func(t *testing.T) {
		_, third, err := s.AddDesignTurn(ctx, other, DesignTurnInput{Text: "next"}, at)
		designError(t, err, nil)
		_, _, err = s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "next"}, at)
		designError(t, err, nil)
		p, err := s.PendingDesignTurn(ctx)
		designError(t, err, nil)
		if p == nil || p.ID != third {
			t.Fatal(p)
		}
	})
	t.Run("text limits", func(t *testing.T) {
		for _, invalid := range []string{"", " \t\n", strings.Repeat("a", 32769), strings.Repeat("설", 10923)} {
			if _, _, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: invalid}, at); err == nil {
				t.Fatalf("accepted %d bytes", len(invalid))
			}
		}
		chats, err := s.DesignChats(ctx)
		designError(t, err, nil)
		if len(chats) != 2 {
			t.Fatal(chats)
		}
		boundary, _ := newDesignChat(t, s, strings.Repeat("x", 32768), at)
		if c, _ := readDesignChat(t, s, boundary); len(c.Title) != 60 {
			t.Fatal(c)
		}
		short, _ := newDesignChat(t, s, "first line\nsecond line", at)
		if c, _ := readDesignChat(t, s, short); c.Title != "first line" {
			t.Fatal(c)
		}
	})
}

func TestStoreSetDesignTurnRun(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	for _, state := range []string{"answered", "failed"} {
		t.Run(state, func(t *testing.T) {
			chat, id := newDesignChat(t, s, "question", at)
			designError(t, s.SetDesignTurnRun(ctx, id, 17), nil)
			c, turns := readDesignChat(t, s, chat)
			pending, err := s.PendingDesignTurn(ctx)
			designError(t, err, nil)
			if !c.Pending || turns[0].RunID != 17 || pending == nil || pending.ID != id || pending.RunID != 17 {
				t.Fatal(c, turns, pending)
			}
			if state == "answered" {
				designError(t, s.AnswerDesignTurn(ctx, id, 17, "answer", DesignTurnMeta{}, at), nil)
			} else {
				designError(t, s.FailDesignTurn(ctx, id, 17, "failed", DesignTurnMeta{}), nil)
			}
			_, before := readDesignChat(t, s, chat)
			designError(t, s.SetDesignTurnRun(ctx, id, 99), ErrDesignTurnNotPending)
			_, after := readDesignChat(t, s, chat)
			if !reflect.DeepEqual(before, after) {
				t.Fatal(before, after)
			}
		})
	}
}

func TestStoreDesignTurnAtomic(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	_, err := s.db.Exec(`CREATE TRIGGER reject_design_turn BEFORE INSERT ON design_turns BEGIN SELECT RAISE(ABORT,'turn write failed'); END`)
	designError(t, err, nil)
	if _, _, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "question"}, designAt()); err == nil {
		t.Fatal("injected turn write failure was ignored")
	}
	chats, err := s.DesignChats(ctx)
	designError(t, err, nil)
	if len(chats) != 0 {
		t.Fatal("failed first turn left a chat", chats)
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_design_turn`)
	designError(t, err, nil)
	chat, _ := newDesignChat(t, s, "question", designAt())
	c, turns := readDesignChat(t, s, chat)
	if !c.Pending || len(turns) != 1 {
		t.Fatal(c, turns)
	}
}

func TestStoreDesignDraftRevision(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "question", at)
	for i, card := range []string{`{"id":"g","title":"first"}`, `{"id":"g","title":"second"}`} {
		revision, err := s.SaveDesignDraft(ctx, chat, []byte(card), at.Add(time.Duration(i)*time.Minute))
		designError(t, err, nil)
		c, _ := readDesignChat(t, s, chat)
		if revision != int64(i+1) || c.Revision != revision || string(c.Draft) != card {
			t.Fatal(c, revision)
		}
	}
	designError(t, s.AnswerDesignTurn(ctx, turn, 1, "done", DesignTurnMeta{}, at), nil)
	_, err := s.BeginDesignRegistration(ctx, chat, 2)
	designError(t, err, nil)
	designError(t, s.FinishDesignRegistration(ctx, chat, "g", at), nil)
	_, err = s.SaveDesignDraft(ctx, chat, []byte(`{}`), at)
	designError(t, err, ErrDesignChatRegistered)
	_, _, err = s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "again"}, at)
	designError(t, err, ErrDesignChatRegistered)
	_, err = s.BeginDesignRegistration(ctx, chat, 2)
	designError(t, err, ErrDesignChatRegistered)
	c, _ := readDesignChat(t, s, chat)
	if c.Revision != 2 || c.DraftTitle != "second" {
		t.Fatal(c)
	}
}

func TestStoreDesignRegistrationLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "design.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	t.Cleanup(func() { s.Close() })
	ctx, at := context.Background(), designAt()
	chat, turn := newDesignChat(t, s, "question", at)
	draft := []byte("{\n  \"id\":\"g\", \"title\":\"Goal\"\n}")
	t.Run("preconditions", func(t *testing.T) {
		_, err := s.BeginDesignRegistration(ctx, chat, 0)
		designError(t, err, ErrDesignTurnPending)
		designError(t, s.AnswerDesignTurn(ctx, turn, 1, "done", DesignTurnMeta{}, at), nil)
		_, err = s.BeginDesignRegistration(ctx, chat, 0)
		designError(t, err, ErrDesignDraftChanged)
		_, err = s.SaveDesignDraft(ctx, chat, draft, at)
		designError(t, err, nil)
		_, err = s.BeginDesignRegistration(ctx, chat, 2)
		designError(t, err, ErrDesignDraftChanged)
		_, turn, err = s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "another"}, at)
		designError(t, err, nil)
		_, err = s.BeginDesignRegistration(ctx, chat, 1)
		designError(t, err, ErrDesignTurnPending)
		designError(t, s.FailDesignTurn(ctx, turn, 2, "failed", DesignTurnMeta{}), nil)
	})
	t.Run("durable marker", func(t *testing.T) {
		card, err := s.BeginDesignRegistration(ctx, chat, 1)
		designError(t, err, nil)
		if !bytes.Equal(card, draft) {
			t.Fatal(string(card))
		}
		designError(t, s.Close(), nil)
		s, err = Open(path)
		designError(t, err, nil)
		c, _ := readDesignChat(t, s, chat)
		if c.RegisteringRevision == nil || *c.RegisteringRevision != 1 {
			t.Fatal(c)
		}
		_, _, err = s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "locked"}, at)
		designError(t, err, ErrDesignRegistering)
		_, err = s.SaveDesignDraft(ctx, chat, []byte(`{}`), at)
		designError(t, err, ErrDesignRegistering)
		_, err = s.BeginDesignRegistration(ctx, chat, 1)
		designError(t, err, ErrDesignRegistering)
		c, _ = readDesignChat(t, s, chat)
		if c.Revision != 1 || !bytes.Equal(c.Draft, draft) {
			t.Fatal(c)
		}
	})
	t.Run("cancel and finish", func(t *testing.T) {
		designError(t, s.CancelDesignRegistration(ctx, chat), nil)
		revision, err := s.SaveDesignDraft(ctx, chat, draft, at)
		designError(t, err, nil)
		if revision != 2 {
			t.Fatal(revision)
		}
		_, turn, err = s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "unlocked"}, at)
		designError(t, err, nil)
		designError(t, s.AnswerDesignTurn(ctx, turn, 3, "done", DesignTurnMeta{}, at), nil)
		_, err = s.BeginDesignRegistration(ctx, chat, 2)
		designError(t, err, nil)
		designError(t, s.FinishDesignRegistration(ctx, chat, "g", at), nil)
		c, _ := readDesignChat(t, s, chat)
		if c.GoalID != "g" || !c.RegisteredAt.Equal(at) || c.RegisteringRevision != nil || !bytes.Equal(c.Draft, draft) {
			t.Fatal(c)
		}
	})
}

func designRun(t *testing.T, s *Store, status string, usage Usage) int64 {
	ctx := context.Background()
	id, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: designAt()})
	designError(t, err, nil)
	failure := graph.Failure("")
	if status == "failed" {
		failure = graph.NoSubmit
	}
	designError(t, s.FinishRun(ctx, id, status, failure, "", usage, designAt()), nil)
	return id
}

func TestStoreDesignChatsList(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	empty, _ := newDesignChat(t, s, "no draft", at)
	chat, turn := newDesignChat(t, s, "draft", at.Add(time.Minute))
	run := designRun(t, s, "failed", Usage{Input: 120, CachedInput: 90, Output: 17})
	designError(t, s.FailDesignTurn(ctx, turn, run, "no reply", DesignTurnMeta{}), nil)
	_, err := s.SaveDesignDraft(ctx, chat, []byte(`{"id":"g","title":"draft title"}`), at.Add(2*time.Minute))
	designError(t, err, nil)
	t.Run("list with empty draft", func(t *testing.T) {
		chats, err := s.DesignChats(ctx)
		designError(t, err, nil)
		if len(chats) != 2 {
			t.Fatal(chats)
		}
		want := []DesignChat{
			{ID: chat, Title: "draft", DraftID: "g", DraftTitle: "draft title", Draft: []byte(`{"id":"g","title":"draft title"}`), Revision: 1, Error: "no reply", CreatedAt: at.Add(time.Minute), UpdatedAt: at.Add(2 * time.Minute)},
			{ID: empty, Title: "no draft", Draft: []byte{}, Pending: true, CreatedAt: at, UpdatedAt: at},
		}
		if !reflect.DeepEqual(chats, want) {
			t.Fatal(chats)
		}
	})
	t.Run("tokens and latest error", func(t *testing.T) {
		_, turns := readDesignChat(t, s, chat)
		if len(turns) != 1 || turns[0].Uncached != 30 || turns[0].Output != 17 || turns[0].RunID != run {
			t.Fatal(turns)
		}
		_, turn, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "next"}, at.Add(3*time.Minute))
		designError(t, err, nil)
		run := designRun(t, s, "succeeded", Usage{Input: 60, CachedInput: 20, Output: 8})
		designError(t, s.AnswerDesignTurn(ctx, turn, run, "answer", DesignTurnMeta{}, at), nil)
		_, turns = readDesignChat(t, s, chat)
		if len(turns) != 2 || turns[1].Uncached != 40 || turns[1].Output != 8 || turns[0].Error != "no reply" {
			t.Fatal(turns)
		}
		chats, err := s.DesignChats(ctx)
		designError(t, err, nil)
		if chats[0].Error != "" || chats[0].Pending {
			t.Fatal(chats)
		}
	})
	_, _, err = s.DesignChat(ctx, 999)
	designError(t, err, sql.ErrNoRows)
}

func TestStoreReservedDesignerGoal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.sqlite3")
	ctx := context.Background()
	for range 2 {
		s, err := Open(path)
		designError(t, err, nil)
		checkDesignerGoal(t, s)
		designError(t, s.Close(), nil)
	}
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	t.Run("dependency target", func(t *testing.T) {
		goal := graph.Goal{ID: "work", Title: "work", Spec: "work"}
		tasks := []graph.Task{{GoalID: "work", ID: "t", Title: "task", Spec: "task", Status: graph.ReadyStatus}}
		err := s.AddGoal(ctx, goal, tasks, []graph.Edge{{GoalID: "work", FromGoal: DesignGoal, From: DesignTask, To: "t"}})
		var specErr *graph.SpecError
		if !errors.As(err, &specErr) || specErr.Rule != "missing_dependency" {
			t.Fatal(err)
		}
		designError(t, s.AddGoal(ctx, goal, tasks, nil), nil)
	})
	t.Run("run usage", func(t *testing.T) {
		id, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design", StartedAt: designAt()})
		designError(t, err, nil)
		current, err := s.LatestTaskRuns(ctx)
		designError(t, err, nil)
		if len(current) != 0 {
			t.Fatal(current)
		}
		designError(t, s.FinishRun(ctx, id, "succeeded", "", "", Usage{Input: 25, CachedInput: 10, Output: 3}, designAt()), nil)
		usage, err := s.Usage(ctx, "")
		designError(t, err, nil)
		want := []UsageRow{{ID: DesignGoal, Runs: 1, Input: 25, Cached: 10, Output: 3}, {ID: "work"}}
		if !reflect.DeepEqual(usage, want) {
			t.Fatal(usage)
		}
		stages, err := s.StageUsage(ctx)
		designError(t, err, nil)
		if len(stages) != 1 || stages[0].ID != "design" {
			t.Fatal(stages)
		}
	})
}

func checkDesignerGoal(t *testing.T, s *Store) {
	ctx := context.Background()
	task, err := s.Task(ctx, graph.TaskRef{GoalID: DesignGoal, ID: DesignTask})
	designError(t, err, nil)
	if task.Status != graph.Blocked || task.BlockedReason != "closed: reserved for design runs" {
		t.Fatal(task)
	}
	tasks, err := s.Tasks(ctx, DesignGoal)
	designError(t, err, nil)
	if len(tasks) != 1 {
		t.Fatal(tasks)
	}
	goals, err := s.Goals(ctx)
	designError(t, err, nil)
	if len(goals) != 0 {
		t.Fatal(goals)
	}
	ids, err := s.GoalIDsWithPrefix(ctx, "")
	designError(t, err, nil)
	if len(ids) != 0 {
		t.Fatal(ids)
	}
	times, err := s.TaskTimes(ctx)
	designError(t, err, nil)
	if len(times) != 0 {
		t.Fatal(times)
	}
	usage, err := s.Usage(ctx, "")
	designError(t, err, nil)
	if len(usage) != 0 {
		t.Fatal(usage)
	}
}
