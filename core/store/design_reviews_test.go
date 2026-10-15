package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/graph"
)

func reviewTurn(t *testing.T, s *Store, kind string) (int64, int64) {
	ctx, at := context.Background(), designAt()
	chat, turn, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "register please"}, at)
	designError(t, err, nil)
	designError(t, s.AnswerDesignTurnThen(ctx, turn, 0, "starting", DesignTurnMeta{}, at, &DesignTurnNext{Kind: kind, Text: "engine message"}), nil)
	_, turns := readDesignChat(t, s, chat)
	return chat, turns[1].ID
}

func TestDesignTurnKind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "turns.sqlite3")
	s, err := Open(path)
	designError(t, err, nil)
	ctx, at := context.Background(), designAt()
	chat, turn, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "old message"}, at)
	designError(t, err, nil)
	_, err = s.db.Exec(`DROP INDEX design_answer_source; ALTER TABLE design_turns DROP COLUMN kind`)
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	_, turns := readDesignChat(t, s, chat)
	if turns[0].Kind != "" {
		t.Fatal("old turn kind", turns)
	}
	t.Run("invalid kind and atomic insertion", func(t *testing.T) {
		for _, kind := range []string{"", "user", "design", "REVIEW"} {
			if err := s.AnswerDesignTurnThen(ctx, turn, 0, "answer", DesignTurnMeta{}, at, &DesignTurnNext{Kind: kind, Text: "next"}); err == nil {
				t.Fatal("accepted kind", kind)
			}
		}
		_, err = s.db.Exec(`CREATE TRIGGER reject_next BEFORE INSERT ON design_turns BEGIN SELECT RAISE(ABORT,'next failed'); END`)
		designError(t, err, nil)
		if err := s.AnswerDesignTurnThen(ctx, turn, 0, "answer", DesignTurnMeta{}, at, &DesignTurnNext{Kind: "review", Text: "review"}); err == nil {
			t.Fatal("next insert should fail")
		}
		_, turns = readDesignChat(t, s, chat)
		if len(turns) != 1 || turns[0].Answer != "" {
			t.Fatal("reply escaped rollback", turns)
		}
		_, err = s.db.Exec(`DROP TRIGGER reject_next`)
		designError(t, err, nil)
	})
	meta := DesignTurnMeta{AnsweredModel: "provider/model", ContextUsed: 40, ContextWindow: 100}
	for _, kind := range []string{"review", "revise"} {
		designError(t, s.AnswerDesignTurnThen(ctx, turn, 0, "answer", meta, at, &DesignTurnNext{Kind: kind, Text: "next message"}), nil)
		_, turns = readDesignChat(t, s, chat)
		previous, next := turns[len(turns)-2], turns[len(turns)-1]
		if previous.Answer != "answer" || previous.AnsweredModel != meta.AnsweredModel || previous.ContextUsed != 40 || previous.AnsweredAt != at || next.Kind != kind || next.Text != "next message" || next.Answer != "" {
			t.Fatal(turns)
		}
		_, _, err = s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "user"}, at)
		designError(t, err, ErrDesignTurnPending)
		_, err = s.BeginDesignDecision(ctx, chat, DesignTurnInput{Text: "등록 g r1"}, at)
		designError(t, err, ErrDesignTurnPending)
		turn = next.ID
	}
	designError(t, s.StopDesignTurn(ctx, chat, turn, at), nil)
	_, before := readDesignChat(t, s, chat)
	if err := s.AnswerDesignTurnThen(ctx, turn, 0, "late", meta, at, &DesignTurnNext{Kind: "review", Text: "next"}); err == nil {
		t.Fatal("answered stopped turn")
	}
	_, after := readDesignChat(t, s, chat)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("stopped turn mutated", before, after)
	}
}

func TestDesignReviewStage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stages.sqlite3")
	old := runsStoreWithDefinition(t, path, "native", strings.Replace(schema, ",'design_review'", "", 1))
	ref := addTasks(t, old)
	ctx, at := context.Background(), designAt()
	id, err := old.StartRun(ctx, Run{GoalID: ref.GoalID, TaskID: ref.ID, Attempt: 1, Stage: "implement", StartedAt: at})
	designError(t, err, nil)
	designError(t, old.FinishRun(ctx, id, "succeeded", "", `{"done":true}`, Usage{Input: 12}, at), nil)
	before, err := old.Runs(ctx, ref, nil)
	designError(t, err, nil)
	designError(t, old.Close(), nil)
	s, err := Open(path)
	designError(t, err, nil)
	defer s.Close()
	after, err := s.Runs(ctx, ref, nil)
	designError(t, err, nil)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("old runs changed", before, after)
	}
	run, err := s.StartRun(ctx, Run{GoalID: DesignGoal, TaskID: DesignTask, Stage: "design_review", StartedAt: at})
	designError(t, err, nil)
	result := map[string]any{"revision": 1, "goal": "g", "review": map[string]string{"verdict": "pass"}}
	usage := Usage{Input: 30, CachedInput: 10, Output: 4}
	designError(t, s.SetDesignRunResult(ctx, run, result, usage), nil)
	got, err := s.LastRun(ctx, graph.TaskRef{GoalID: DesignGoal, ID: DesignTask}, "design_review")
	designError(t, err, nil)
	if got.ID != run || got.Attempt != 0 || got.Status != "running" || got.Usage != usage || got.Result != `{"goal":"g","review":{"verdict":"pass"},"revision":1}` {
		t.Fatal(got)
	}
	designError(t, s.FinishRun(ctx, run, "succeeded", "", got.Result, usage, at), nil)
	if err := s.SetDesignRunResult(ctx, run, result, usage); err == nil {
		t.Fatal("wrote closed run")
	}
}

func TestDesignReviewFinish(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	meta := DesignTurnMeta{AnsweredModel: "p/m", ContextUsed: 22, ContextWindow: 100}
	for _, state := range []string{"pending", "stopped", "failure"} {
		t.Run(state, func(t *testing.T) {
			chat, turn := reviewTurn(t, s, "review")
			if state == "stopped" {
				designError(t, s.StopDesignTurn(ctx, chat, turn, at), nil)
			}
			goal := "g"
			if state == "failure" {
				goal = ""
			}
			designError(t, s.FinishDesignReviewRegistration(ctx, chat, turn, 7, goal, "final result", meta, at), nil)
			c, turns := readDesignChat(t, s, chat)
			got := turns[1]
			if c.GoalID != goal || got.Answer != "final result" || got.Error != "" || got.RunID != 7 || got.AnsweredModel != "p/m" || got.ContextUsed != 22 || got.ContextWindow != 100 || got.AnsweredAt != at {
				t.Fatal(c, turns)
			}
			if goal != "" && c.RegisteredAt != at {
				t.Fatal("missing registration time", c)
			}
		})
	}
	for _, state := range []string{"user", "revise", "other chat", "registered", "answered", "failed"} {
		t.Run(state, func(t *testing.T) {
			chat, turn := reviewTurn(t, s, "review")
			var err error
			switch state {
			case "user":
				_, err = s.db.Exec(`UPDATE design_turns SET kind='' WHERE id=?`, turn)
			case "revise":
				_, err = s.db.Exec(`UPDATE design_turns SET kind='revise' WHERE id=?`, turn)
			case "other chat":
				_, turn = reviewTurn(t, s, "review")
			case "registered":
				_, err = s.db.Exec(`UPDATE design_chats SET goal_id='g' WHERE id=?`, chat)
			case "answered":
				err = s.AnswerDesignTurn(ctx, turn, 0, "done", DesignTurnMeta{}, at)
			case "failed":
				err = s.FailDesignTurn(ctx, turn, 0, "failed", DesignTurnMeta{})
			}
			designError(t, err, nil)
			before, turns := readDesignChat(t, s, chat)
			if err := s.FinishDesignReviewRegistration(ctx, chat, turn, 0, "g", "result", meta, at); err == nil {
				t.Fatal("accepted", state)
			}
			after, now := readDesignChat(t, s, chat)
			if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) {
				t.Fatal("refusal mutated chat", state)
			}
		})
	}
}

func registrationTurn(t *testing.T, s *Store) (int64, int64, int64) {
	ctx, at := context.Background(), designAt()
	chat, parent, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "register"}, at)
	designError(t, err, nil)
	_, err = s.SaveDesignDraft(ctx, chat, []byte(reviewCard), at)
	designError(t, err, nil)
	run := fieldRun(t, s, "design", fieldProposal, false)
	designError(t, s.AnswerDesignTurnThen(ctx, parent, run, "proposal", DesignTurnMeta{}, at, &DesignTurnNext{Kind: "review", Text: "review"}), nil)
	_, turns := readDesignChat(t, s, chat)
	turn := turns[1].ID
	run = fieldRun(t, s, "design_review", "", true)
	designError(t, s.SetDesignTurnRun(ctx, turn, run), nil)
	designError(t, s.SetDesignRunResult(ctx, run, map[string]any{"revision": 1, "goal": "g", "review": map[string]string{"verdict": "pass"}}, Usage{}), nil)
	return chat, turn, run
}

func TestDesignRegisterInputRace(t *testing.T) {
	t.Parallel()
	for _, order := range []string{"input", "register", "concurrent"} {
		t.Run(order, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "race.sqlite3")
			s, err := Open(path)
			designError(t, err, nil)
			defer s.Close()
			chat, turn, run := registrationTurn(t, s)
			other, err := Open(path)
			designError(t, err, nil)
			defer other.Close()
			ctx, at := context.Background(), designAt()
			start, sent, locked := make(chan struct{}), make(chan error, 1), make(chan error, 1)
			sentDone, lockDone := make(chan struct{}), make(chan struct{})
			go func() {
				<-start
				if order == "register" {
					<-lockDone
				}
				_, err := other.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "new intent", Mode: "queue", RequestID: "race"}, at)
				sent <- err
				close(sentDone)
			}()
			go func() {
				<-start
				if order == "input" {
					<-sentDone
				}
				locked <- s.BeginDesignReviewRegistration(ctx, chat, turn, run, 1, "g", DesignTurnMeta{}, at)
				close(lockDone)
			}()
			close(start)
			sendErr, lockErr := <-sent, <-locked
			if lockErr == nil {
				designError(t, sendErr, ErrDesignRegistering)
				checkReviewAdmissionLock(t, s, chat, turn)
				designError(t, s.FinishDesignReviewRegistration(ctx, chat, turn, run, "", "registration failed", DesignTurnMeta{}, at), nil)
				_, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "after failure"}, at)
				designError(t, err, nil)
			} else {
				designError(t, sendErr, nil)
				designError(t, lockErr, ErrDesignSteered)
				_, turns := readDesignChat(t, s, chat)
				if len(turns) != 3 || turns[1].Answer != DesignSteeredText || turns[2].Text != "new intent" {
					t.Fatal(turns)
				}
			}
		})
	}
}

func TestDesignRegisterAdmission(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"stop", "revision", "source", "choice", "foreign source"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			s := newStore(t)
			chat, turn, run := registrationTurn(t, s)
			ctx, at := context.Background(), designAt()
			want := ErrDesignProposalAbsent
			var err error
			switch mode {
			case "stop":
				err = s.StopDesignTurn(ctx, chat, turn, at)
				want = ErrDesignTurnNotPending
			case "revision":
				_, err = s.db.Exec(`UPDATE design_chats SET draft_revision=2 WHERE id=?`, chat)
				want = ErrDesignDraftChanged
			case "source":
				_, err = s.db.Exec(`UPDATE design_turns SET source_turn_id=NULL,text='original message' WHERE id=?`, turn)
				designError(t, err, nil)
				_, err = s.db.Exec(`UPDATE runs SET result='{}' WHERE id=(SELECT run_id FROM design_turns WHERE chat_id=? AND kind='')`, chat)
				want = ErrDesignTurnNotPending
			case "choice":
				_, err = s.db.Exec(`UPDATE design_turns SET decision='{}' WHERE chat_id=? AND kind=''`, chat)
				want = ErrDesignChoicePending
			case "foreign source":
				parent := fieldTurn(t, s, fieldChat(t, s), "", fieldRun(t, s, "design", fieldProposal, false), "proposal")
				_, err = s.db.Exec(`UPDATE design_turns SET source_turn_id=? WHERE id=?`, parent, turn)
			}
			designError(t, err, nil)
			designError(t, s.BeginDesignReviewRegistration(ctx, chat, turn, run, 1, "g", DesignTurnMeta{}, at), want)
			var owner any
			designError(t, s.db.QueryRow(`SELECT registering_turn_id FROM design_chats WHERE id=?`, chat).Scan(&owner), nil)
			if owner != nil {
				t.Fatal("rejected admission retained a lock", owner)
			}
		})
	}
}

func checkReviewAdmissionLock(t *testing.T, s *Store, chat, turn int64) {
	ctx, at := context.Background(), designAt()
	for i, mode := range []string{"send", "queue", "steer"} {
		_, err := s.AcceptDesignTurn(ctx, chat, DesignTurnInput{Text: "late", Mode: mode, RequestID: fmt.Sprint(i)}, at)
		designError(t, err, ErrDesignRegistering)
	}
	designError(t, s.StopDesignTurn(ctx, chat, turn, at), ErrDesignRegistering)
	_, err := s.AnswerDesignChoice(ctx, chat, turn, "option", DesignTurnInput{RequestID: "late-choice"}, at)
	if !errors.Is(err, ErrDesignRegistering) {
		t.Fatal(err)
	}
	var owner int64
	designError(t, s.db.QueryRow(`SELECT registering_turn_id FROM design_chats WHERE id=?`, chat).Scan(&owner), nil)
	if owner != turn {
		t.Fatal(owner)
	}
}

const reviewCard = `{"id":"g","title":"goal","summary":"summary","spec":"goal spec","design":"design","tasks":[{"id":"a","title":"first","spec":"first spec","touches":["core/store/"],"allowed":["core/store/"],"deps":["other/t1"]},{"id":"b","title":"second","spec":"second spec","touches":["core/store/"],"deps":["a"]}]}`

func TestDesignCardRegistered(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	addGoalText(t, s, `{"id":"other","title":"other","spec":"other","tasks":[{"id":"t1","title":"one","spec":"one","touches":["core/store/"]},{"id":"t2","title":"two","spec":"two","touches":["core/store/"]}]}`)
	same, err := s.DesignCardRegistered(ctx, []byte(reviewCard))
	designError(t, err, nil)
	if same {
		t.Fatal("missing goal matched")
	}
	addGoalText(t, s, reviewCard)
	addGoalText(t, s, `{"id":"waiting","title":"waiting","spec":"waiting","tasks":[{"id":"w","title":"waiting","spec":"waiting","touches":["core/store/"],"deps":["g/a"]}]}`)
	same, err = s.DesignCardRegistered(ctx, []byte(reviewCard))
	designError(t, err, nil)
	if !same {
		t.Fatal("identical card with added goal-review and outgoing edge did not match")
	}
	for _, change := range []struct{ old, next string }{
		{`"first spec"`, `"changed"`},
		{`"allowed":["core/store/"]`, `"allowed":["core/"]`},
		{`"touches":["core/store/"]`, `"touches":["core/store/design_chats.go"]`},
		{`"deps":["a"]`, `"deps":[]`},
		{`"deps":["other/t1"]`, `"deps":[]`},
		{`"other/t1"`, `"other/t2"`},
		{`"summary":"summary"`, `"summary":"different"`},
		{`"title":"first"`, `"title":"different"`},
	} {
		card := strings.Replace(reviewCard, change.old, change.next, 1)
		same, err := s.DesignCardRegistered(ctx, []byte(card))
		designError(t, err, nil)
		if same {
			t.Fatal("different card matched", change)
		}
	}
	if _, err := s.DesignCardRegistered(ctx, []byte(`{`)); err == nil {
		t.Fatal("accepted invalid card")
	}
	// A new stored dependency is also a mismatch, not just a missing one.
	_, err = s.db.Exec(`INSERT INTO task_edges(goal_id,from_goal,from_task,to_task) VALUES('g','other','t2','a')`)
	designError(t, err, nil)
	same, err = s.DesignCardRegistered(ctx, []byte(reviewCard))
	designError(t, err, nil)
	if same {
		t.Fatal("extra stored dependency ignored")
	}
}

func TestDesignCardRegisteredFinalTask(t *testing.T) {
	const finalTask = `{"id":"goal-review","title":"Goal 전체 리뷰","spec":"이 Goal이 main에 넣은 변경 전체를 Goal의 목적·설계와 대조한 Goal 리뷰의 지적을 고친다.","touches":["core/store/"],"deps":["a","b"]}`
	for _, tc := range []struct {
		name, task string
		matches    bool
	}{
		{"generated definition", finalTask, true},
		{"custom spec", strings.Replace(finalTask, `"spec":"`, `"spec":"custom `, 1), false},
		{"custom title", strings.Replace(finalTask, "Goal 전체 리뷰", "custom review", 1), false},
		{"custom allowed", strings.Replace(finalTask, `"touches":`, `"allowed":["core/"],"touches":`, 1), false},
		{"custom touches", strings.Replace(finalTask, `"core/store/"`, `"core/"`, 1), false},
		{"missing dependency", strings.Replace(finalTask, `["a","b"]`, `["a"]`, 1), false},
		{"different dependency", strings.Replace(finalTask, `["a","b"]`, `["a","other/t1"]`, 1), false},
		{"extra dependency", strings.Replace(finalTask, `["a","b"]`, `["a","b","other/t1"]`, 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			ctx := context.Background()
			addGoalText(t, s, `{"id":"other","title":"other","spec":"other","tasks":[{"id":"t1","title":"one","spec":"one","touches":["core/store/"]}]}`)
			card := strings.TrimSuffix(reviewCard, "]}") + "," + tc.task + "]}"
			addGoalText(t, s, card)
			same, err := s.DesignCardRegistered(ctx, []byte(reviewCard))
			designError(t, err, nil)
			if same != tc.matches {
				t.Fatalf("base card matched stored final Task: got %v, want %v", same, tc.matches)
			}
			// A card that actually declares this final Task must still match itself.
			same, err = s.DesignCardRegistered(ctx, []byte(card))
			designError(t, err, nil)
			if !same {
				t.Fatal("explicit final Task did not match its own registered card")
			}
		})
	}
}

func TestDesignRegisterProposalsExpire(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	eligible, _ := decisionProposal(t, s, "register")
	original, _ := readDesignChat(t, s, eligible)
	for _, state := range []string{"delete", "stale revision", "old proposal", "registered", "consumed", "consumed without marker", "pending", "error", "no run", "changed id"} {
		t.Run(state, func(t *testing.T) {
			action := "register"
			if state == "delete" {
				action = "delete"
			}
			chat, turn := decisionProposal(t, s, action)
			var err error
			switch state {
			case "stale revision":
				_, err = s.SaveDesignDraft(ctx, chat, original.Draft, at)
			case "old proposal":
				_, next, addErr := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "later"}, at)
				designError(t, addErr, nil)
				err = s.AnswerDesignTurn(ctx, next, 0, "later answer", DesignTurnMeta{}, at)
			case "registered":
				_, err = s.db.Exec(`UPDATE design_chats SET goal_id='g' WHERE id=?`, chat)
			case "consumed", "consumed without marker":
				// Seed an old UI confirmation; current decisions only delete.
				_, err = s.db.Exec(`INSERT INTO design_turns(chat_id,text,created_at,answer,answered_at) VALUES(?,?,?,?,?)`, chat, "등록 g r1", timestamp(at), designDecisionProcessing, timestamp(at))
				designError(t, err, nil)
				_, err = s.BeginDesignRegistration(ctx, chat, 1)
				designError(t, err, nil)
				if state == "consumed without marker" {
					_, err = s.db.Exec(`UPDATE design_chats SET registering_revision=NULL WHERE id=?`, chat)
				}
			case "pending":
				_, err = s.db.Exec(`UPDATE design_turns SET answer=NULL WHERE id=?`, turn)
			case "error":
				_, err = s.db.Exec(`UPDATE design_turns SET error='failed' WHERE id=?`, turn)
			case "no run":
				_, err = s.db.Exec(`UPDATE design_turns SET run_id=NULL WHERE id=?`, turn)
			case "changed id":
				_, err = s.db.Exec(`UPDATE design_chats SET draft='{"id":"different"}' WHERE id=?`, chat)
			}
			designError(t, err, nil)
			before, turns := readDesignChat(t, s, chat)
			for range 2 {
				designError(t, s.ExpireDesignRegisterProposals(ctx, at), nil)
				after, now := readDesignChat(t, s, chat)
				if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) {
					t.Fatal("ineligible chat changed", state, before, after)
				}
			}
		})
	}
	c, _ := readDesignChat(t, s, eligible)
	if c.Revision != original.Revision+1 || !reflect.DeepEqual(c.Draft, original.Draft) {
		t.Fatal("expiration changed content or wrong revision", original, c)
	}
	decisionRefused(t, s, eligible, "등록 g r1", ErrDesignDraftChanged)
}

func TestDesignRegisteredChatPending(t *testing.T) {
	s := newStore(t)
	ctx, at := context.Background(), designAt()
	chat, turn := reviewTurn(t, s, "review")
	designError(t, s.StopDesignTurn(ctx, chat, turn, at), nil)
	_, later, err := s.AddDesignTurn(ctx, chat, DesignTurnInput{Text: "new request during registration"}, at)
	designError(t, err, nil)
	other, otherTurn, err := s.AddDesignTurn(ctx, 0, DesignTurnInput{Text: "other chat"}, at)
	designError(t, err, nil)
	// A failure at the last write must roll back both the reply and registration.
	_, err = s.db.Exec(`CREATE TRIGGER reject_pending BEFORE UPDATE OF error ON design_turns WHEN NEW.error='` + designRegisteredMessage + `' BEGIN SELECT RAISE(ABORT,'pending failed'); END`)
	designError(t, err, nil)
	if err := s.FinishDesignReviewRegistration(ctx, chat, turn, 0, "g", "registered", DesignTurnMeta{}, at); err == nil {
		t.Fatal("pending write should fail")
	}
	c, turns := readDesignChat(t, s, chat)
	if c.GoalID != "" || turns[1].Error != DesignTurnStopped || turns[1].Answer != "" || turns[2].Error != "" {
		t.Fatal("partial registration", c, turns)
	}
	_, err = s.db.Exec(`DROP TRIGGER reject_pending`)
	designError(t, err, nil)
	designError(t, s.FinishDesignReviewRegistration(ctx, chat, turn, 0, "g", "registered", DesignTurnMeta{}, at), nil)
	c, turns = readDesignChat(t, s, chat)
	if c.GoalID != "g" || c.Pending || turns[2].ID != later || turns[2].Error != designRegisteredMessage || turns[2].Answer != "" || turns[2].AnsweredAt != at {
		t.Fatal(c, turns)
	}
	_, otherTurns := readDesignChat(t, s, other)
	if otherTurns[0].Error != "" || otherTurns[0].Answer != "" {
		t.Fatal("other chat changed", otherTurns)
	}
	t.Run("pending selection excludes registered chats", func(t *testing.T) {
		pending, err := s.PendingDesignTurn(ctx)
		designError(t, err, nil)
		if pending == nil || pending.ID != otherTurn {
			t.Fatal("did not select other chat", pending)
		}
		// Simulate a pending row left by an older process in a registered chat.
		_, err = s.db.Exec(`INSERT INTO design_turns(chat_id,text,created_at) VALUES(?,?,?)`, chat, "stray", timestamp(at))
		designError(t, err, nil)
		designError(t, s.AnswerDesignTurn(ctx, otherTurn, 0, "done", DesignTurnMeta{}, at), nil)
		pending, err = s.PendingDesignTurn(ctx)
		designError(t, err, nil)
		if pending != nil {
			t.Fatal("selected registered chat", pending)
		}
	})
}
