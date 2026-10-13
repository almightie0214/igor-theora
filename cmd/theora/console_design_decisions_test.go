package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

// Seed runs.result directly: proposal production belongs to the next Task.
func designProposed(t *testing.T, s *store.Store, card, action, state string) int64 {
	ctx, at := context.Background(), time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "proposal request", Attachments: []store.DesignAttachment{{Name: "notes.txt", Mime: "text/plain", Data: []byte("keep these notes")}}}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveDesignDraft(ctx, chat, []byte(card), at); err != nil {
		t.Fatal(err)
	}
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	result := fmt.Sprintf(`{"action":"reply","text":"proposal","draft_action":{"action":%q,"revision":1,"goal":"g"}}`, action)
	if state == "absent" {
		result = `{"action":"reply","text":"ordinary answer"}`
	}
	if err := s.FinishRun(ctx, run, "succeeded", "", result, store.Usage{}, at); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDesignTurnRun(ctx, turn, run); err != nil {
		t.Fatal(err)
	}
	finishDesignProposed(t, s, chat, turn, run, state, at)
	return chat
}

func finishDesignProposed(t *testing.T, s *store.Store, chat, turn, run int64, state string, at time.Time) {
	ctx := context.Background()
	var err error
	switch state {
	case "pending":
		return
	case "stopped", "lost answer":
		err = s.StopDesignTurn(ctx, chat, turn, at)
		if state == "lost answer" && err == nil {
			if err := s.AnswerDesignTurn(ctx, turn, run, "late proposal", store.DesignTurnMeta{}, at); err == nil {
				t.Fatal("late answer won")
			}
		}
	case "failed":
		err = s.FailDesignTurn(ctx, turn, run, "설계자가 답하지 못했습니다", store.DesignTurnMeta{})
	case "different run":
		other, startErr := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
		if startErr != nil {
			t.Fatal(startErr)
		}
		if err := s.FinishRun(ctx, other, "succeeded", "", `{}`, store.Usage{}, at); err != nil {
			t.Fatal(err)
		}
		err = s.AnswerDesignTurn(ctx, turn, other, "other answer", store.DesignTurnMeta{}, at)
	default:
		err = s.AnswerDesignTurn(ctx, turn, run, "proposal", store.DesignTurnMeta{}, at)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func designReopen(t *testing.T, dir string, s *store.Store) *store.Store {
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	opened, err := store.Open(filepath.Join(dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := opened.Close(); err != nil {
			t.Error(err)
		}
	})
	return opened
}

func designDecisionChat(t *testing.T, s *store.Store, chat int64) (store.DesignChat, []store.DesignTurn) {
	c, turns, err := s.DesignChat(context.Background(), chat)
	if err != nil {
		t.Fatal(err)
	}
	return c, turns
}

func designRefused(t *testing.T, h http.Handler, s *store.Store, chat int64, body string, code int) {
	before, turns := designDecisionChat(t, s, chat)
	designStatus(t, consolePost(h, "/design/send", body), code, "")
	after, now := designDecisionChat(t, s, chat)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) {
		t.Fatal("refusal changed chat or turns", before, after, turns, now)
	}
}

func TestConsoleDesignDecision(t *testing.T) {
	for _, action := range []string{"register", "delete"} {
		t.Run(action, func(t *testing.T) {
			dir, s, c, h := writeConsole(t)
			c.models = func(context.Context, string, string) (consoleModelList, error) {
				t.Error("confirmation queried models")
				return consoleModelList{}, errors.New("offline")
			}
			chat := designProposed(t, s, issueSpec, action, "answered")
			before, turns := designDecisionChat(t, s, chat)
			attachments, err := s.DesignAttachments(context.Background(), chat)
			if err != nil {
				t.Fatal(err)
			}
			text := "등록 g r1"
			if action == "delete" {
				text = "초안삭제 r1"
			}
			body := fmt.Sprintf(`{"chat":%d,"text":%q,"model":{"provider":"invalid","model":"offline","effort":"invalid"}}`, chat, " \n"+text+"\t ")
			designStatus(t, consolePost(h, "/design/send", body), 200, `"turn":`)
			s = designReopen(t, dir, s)
			after, now := designDecisionChat(t, s, chat)
			assertDesignDecisionTurn(t, s, before, turns, after, now)
			data, err := s.DesignAttachments(context.Background(), chat)
			if err != nil || !reflect.DeepEqual(attachments, data) {
				t.Fatal(data, err)
			}
			if action == "register" {
				assertDesignGoal(t, s, issueSpec)
				if after.GoalID != "g" || !strings.Contains(now[1].Answer, "[Goal 확인](/projects)") || !strings.Contains(now[1].Answer, "main") {
					t.Fatal(after, now)
				}
			} else {
				if len(after.Draft) != 0 || after.Revision != 2 || !strings.Contains(now[1].Answer, "삭제했습니다") {
					t.Fatal(after, now)
				}
				if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
					t.Fatal(err)
				}
			}
			designRefused(t, designFresh(dir, s), s, chat, fmt.Sprintf(`{"chat":%d,"text":%q}`, chat, text), 409)
		})
	}
	t.Run("ordinary conversation supersedes proposal", func(t *testing.T) {
		_, s, c, h := writeConsole(t)
		chat := designProposed(t, s, issueSpec, "register", "answered")
		before, _ := designDecisionChat(t, s, chat)
		wakes := 0
		c.wakeSettings = func(string) { wakes++ }
		designStatus(t, designPost(h, "/design/send", chat, 0, "등록하자"), 200, "")
		after, turns := designDecisionChat(t, s, chat)
		if !after.Pending || after.Revision != before.Revision || string(after.Draft) != string(before.Draft) || len(turns) != 2 || turns[1].Answer != "" || wakes != 1 {
			t.Fatal(after, turns, wakes)
		}
		designAnswered(t, s, turns[1].ID, false)
		designRefused(t, h, s, chat, fmt.Sprintf(`{"chat":%d,"text":"등록 g r1"}`, chat), 409)
	})
	t.Run("refusals", testDesignDecisionRefusals)
	t.Run("no chat proposal", func(t *testing.T) {
		_, s, _, h := writeConsole(t)
		designStatus(t, designPost(h, "/design/send", 0, 0, "등록 g r1"), 409, "제안이 없습니다")
		chats, err := s.DesignChats(context.Background())
		if err != nil || len(chats) != 0 {
			t.Fatal("confirmation created a chat", chats, err)
		}
	})
}

func assertDesignDecisionTurn(t *testing.T, s *store.Store, before store.DesignChat, turns []store.DesignTurn, after store.DesignChat, now []store.DesignTurn) {
	if len(now) != 2 || !reflect.DeepEqual(turns, now[:1]) || before.Title != after.Title || after.Pending || after.RegisteringRevision != nil {
		t.Fatal("decision changed conversation or left a lock", after, now)
	}
	if now[1].RunID != 0 || now[1].Model != "" || now[1].Answer == "" || now[1].AnsweredAt.IsZero() {
		t.Fatal("confirmation is not a completed run-free turn", now[1])
	}
	pending, err := s.PendingDesignTurn(context.Background())
	if err != nil || pending != nil {
		t.Fatal("confirmation queued designer", pending, err)
	}
}

func testDesignDecisionRefusals(t *testing.T) {
	for _, state := range []string{"answered", "absent", "pending", "stopped", "failed", "lost answer", "different run", "stale draft"} {
		t.Run(state, func(t *testing.T) {
			_, s, c, h := writeConsole(t)
			c.models = func(context.Context, string, string) (consoleModelList, error) {
				t.Error("refusal queried models")
				return consoleModelList{}, nil
			}
			chat := designProposed(t, s, issueSpec, "register", state)
			if state == "stale draft" {
				if _, err := s.SaveDesignDraft(context.Background(), chat, []byte(issueSpec), time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			texts := []string{"등록 g r1"}
			if state == "answered" {
				texts = []string{"등록 other r1", "등록 g r2", "등록 g r01", "등록  g r1", "초안삭제 r1"}
			}
			for _, text := range texts {
				body := fmt.Sprintf(`{"chat":%d,"text":%q,"model":{"provider":"bad","model":"m","effort":"bad"}}`, chat, text)
				designRefused(t, h, s, chat, body, 409)
			}
			body := fmt.Sprintf(`{"chat":%d,"text":"등록 g r1","attachments":[{"name":"x","mime":"text/plain","data":"eA=="}]}`, chat)
			designRefused(t, h, s, chat, body, 400)
		})
	}
}

func TestConsoleDesignDecisionLocks(t *testing.T) {
	_, s, c, h := writeConsole(t)
	card := strings.Replace(issueSpec, "Design", "Confirmed design", 1)
	chat := designProposed(t, s, card, "register", "answered")
	entered, release := make(chan struct{}), make(chan struct{})
	c.issues.host = &issueHost{onCreate: func() { close(entered); <-release }}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- designPost(h, "/design/send", chat, 0, "등록 g r1") }()
	defer func() {
		close(release)
		select {
		case r := <-done:
			designStatus(t, r, 200, `"goal":"g"`)
			assertDesignGoal(t, s, card)
		case <-time.After(5 * time.Second):
			t.Error("registration did not finish")
		}
	}()
	awaitSignal(t, entered)
	before, turns := designDecisionChat(t, s, chat)
	if before.RegisteringRevision == nil || *before.RegisteringRevision != 1 || len(turns) != 2 || turns[1].RunID != 0 || turns[1].Answer != "Goal 등록을 처리하고 있습니다." {
		t.Fatal(before, turns)
	}
	for _, text := range []string{"등록 g r1", "new message", "초안삭제 r1"} {
		designRefused(t, h, s, chat, fmt.Sprintf(`{"chat":%d,"text":%q}`, chat, text), 409)
	}
	designStatus(t, designPost(h, "/design/send", chat, 0, "등록 g r1"), 409, "등록하는 중")
	if _, err := s.SaveDesignDraft(context.Background(), chat, []byte(strings.Replace(card, "Confirmed", "changed", 1)), time.Now()); !errors.Is(err, store.ErrDesignRegistering) {
		t.Fatal(err)
	}
	if _, err := s.BeginDesignDecision(context.Background(), chat, store.DesignTurnInput{Text: "초안삭제 r1"}, time.Now()); !errors.Is(err, store.ErrDesignRegistering) {
		t.Fatal(err)
	}
	after, now := designDecisionChat(t, s, chat)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) {
		t.Fatal("locked operations mutated confirmation")
	}
}

func TestConsoleDesignDecisionErrors(t *testing.T) {
	for _, outcome := range []string{"duplicate", "invalid spec", "issue warning", "disconnect", "disconnect after insert"} {
		t.Run(outcome, func(t *testing.T) {
			dir, s, c, h := writeConsole(t)
			card, code, want, goalID := issueSpec, 200, "등록했습니다", "g"
			switch outcome {
			case "duplicate":
				designStatus(t, consolePost(h, "/goal/add", issueSpec), 200, "")
				code, want, goalID = 409, "이미 같은 id의 Goal g", ""
			case "invalid spec":
				card = strings.Replace(issueSpec, `"touches"`, `"deps":["absent/t"],"touches"`, 1)
				code, want, goalID = 400, "missing_dependency", ""
			case "issue warning":
				c.issues.host = &issueHost{failures: 5}
				want = "theora goal issue g"
			case "disconnect":
				code, want, goalID = 500, "context canceled", ""
			}
			chat := designProposed(t, s, card, "register", "answered")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if outcome == "disconnect" {
				c.issues.host = &issueHost{onCreate: cancel}
			}
			if outcome == "disconnect after insert" {
				calls := 0
				c.now = func() time.Time {
					calls++
					if calls == 2 {
						// The second timestamp is requested when writing the final
						// decision, after the common registration body inserted g.
						cancel()
					}
					return time.Date(2026, 10, 14, 0, 0, calls, 0, time.UTC)
				}
			}
			req := httptest.NewRequest("POST", "http://localhost:1234/design/send", strings.NewReader(fmt.Sprintf(`{"chat":%d,"text":"등록 g r1"}`, chat))).WithContext(ctx)
			req.Header.Set("Content-Type", "application/json")
			r := httptest.NewRecorder()
			h.ServeHTTP(r, req)
			designStatus(t, r, code, "")
			if strings.HasPrefix(outcome, "disconnect") && ctx.Err() == nil {
				t.Fatal("disconnect did not cancel the request")
			}
			if c.designRegistering[chat] {
				t.Fatal("in-memory lock remains")
			}
			s = designReopen(t, dir, s)
			assertDesignDecisionOutcome(t, dir, s, chat, outcome, goalID, want)
		})
	}
	t.Run("left marker", testDesignDecisionMarker)
}

func assertDesignDecisionOutcome(t *testing.T, dir string, s *store.Store, chat int64, outcome, goalID, want string) {
	stored, turns := designDecisionChat(t, s, chat)
	if stored.RegisteringRevision != nil || stored.GoalID != goalID || len(turns) != 2 || !strings.Contains(turns[1].Answer, want) || turns[1].RunID != 0 || stored.Pending {
		t.Fatal(stored, turns)
	}
	if outcome == "issue warning" {
		g, err := s.Goal(context.Background(), "g")
		if err != nil || !goalIssueWait(g) || !strings.Contains(turns[1].Answer, "대기") {
			t.Fatal(g, err, turns)
		}
	}
	fresh := designFresh(dir, s)
	designRefused(t, fresh, s, chat, fmt.Sprintf(`{"chat":%d,"text":"등록 g r1"}`, chat), 409)
	if outcome == "invalid spec" || outcome == "disconnect" {
		if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
			t.Fatal("failed decision retried", err)
		}
	}
}

func testDesignDecisionMarker(t *testing.T) {
	for _, goalExists := range []bool{false, true} {
		t.Run(fmt.Sprint(goalExists), func(t *testing.T) {
			dir, s, _, h := writeConsole(t)
			chat := designProposed(t, s, issueSpec, "register", "answered")
			if _, err := s.BeginDesignDecision(context.Background(), chat, store.DesignTurnInput{Text: "등록 g r1"}, time.Now()); err != nil {
				t.Fatal(err)
			}
			if goalExists {
				designStatus(t, consolePost(h, "/goal/add", issueSpec), 200, "")
			}
			s = designReopen(t, dir, s)
			stored, turns := designDecisionChat(t, s, chat)
			if stored.RegisteringRevision == nil || turns[1].Answer != "Goal 등록을 처리하고 있습니다." {
				t.Fatal(stored, turns)
			}
			h = designFresh(dir, s)
			designStatus(t, designPost(h, "/design/send", chat, 0, "등록 g r1"), 409, "제안이 없습니다")
			s = designReopen(t, dir, s)
			stored, turns = designDecisionChat(t, s, chat)
			if stored.RegisteringRevision != nil || stored.GoalID != "" || len(turns) != 2 || !strings.Contains(turns[1].Answer, "등록 결과를 확인하지 못했습니다") || !strings.Contains(turns[1].Answer, "Goal 목록") {
				t.Fatal(stored, turns)
			}
			g, err := s.Goal(context.Background(), "g")
			if goalExists {
				if err != nil || g.Design != "Design" {
					t.Fatal(g, err)
				}
			} else if !errors.Is(err, store.ErrGoalNotFound) {
				t.Fatal("stale decision registered automatically", g, err)
			}
			designStatus(t, designPost(designFresh(dir, s), "/design/send", chat, 0, "새 제안 요청"), 200, "")
		})
	}
}

func testDesignDecisionAPI(t *testing.T) {
	for _, state := range []string{"answered", "absent", "pending", "stopped", "failed", "lost answer", "different run"} {
		t.Run(state, func(t *testing.T) {
			_, s, _, h := writeConsole(t)
			chat := designProposed(t, s, issueSpec, "register", state)
			before, turns := designDecisionChat(t, s, chat)
			value := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))
			row := value["turns"].([]any)[0].(map[string]any)
			action, exposed := row["draft_action"]
			if exposed != (state == "answered") {
				t.Fatal(state, row)
			}
			if exposed && !reflect.DeepEqual(action, map[string]any{"action": "register", "revision": float64(1), "goal": "g"}) {
				t.Fatal(action)
			}
			after, now := designDecisionChat(t, s, chat)
			if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(turns, now) || after.RegisteringRevision != nil || after.GoalID != "" || after.Revision != 1 || string(after.Draft) != issueSpec {
				t.Fatal("proposal or API mutated draft", after, now)
			}
			if _, err := s.Goal(context.Background(), "g"); !errors.Is(err, store.ErrGoalNotFound) {
				t.Fatal(err)
			}
			if state == "answered" {
				designStatus(t, designPost(h, "/design/send", chat, 0, "등록 g r1"), 200, `"goal":"g"`)
				assertDesignGoal(t, s, issueSpec)
			}
		})
	}
}
