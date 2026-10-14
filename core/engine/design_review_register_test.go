package engine

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func newReviewRegistration(t *testing.T) (*fixture, store.DesignTurn, []byte) {
	f := newDesignFixture(t, nil)
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "register", Goal: "draft", Revision: 1})
	chat, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil {
		t.Fatal(err)
	}
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
	return f, turn, chat.Draft
}

func addRegistrationCard(ctx context.Context, db *store.Store, card []byte) error {
	goal, tasks, edges, err := graph.ParseGoalSpec(card)
	if err != nil {
		return err
	}
	return db.AddGoal(ctx, goal, tasks, edges)
}

func TestDesignReviewRegisters(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"success", "warning", "error", "duplicate", "nil"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f, turn, card := newReviewRegistration(t)
			calls := 0
			if mode == "duplicate" {
				if err := addRegistrationCard(f.ctx, f.db, card); err != nil {
					t.Fatal(err)
				}
			}
			if mode != "nil" {
				f.e.deps.RegisterGoal = func(ctx context.Context, got []byte) (string, error) {
					calls++
					if !bytes.Equal(got, card) {
						t.Error("registered a different revision card")
					}
					run, err := f.db.LastRun(ctx, designRef(), "design_review")
					if err != nil || !strings.Contains(run.Result, `"verdict":"pass"`) {
						t.Error("PASS must be durable before registration", run, err)
					}
					if mode == "error" {
						return "", errors.New("registration failed")
					}
					if mode == "warning" {
						return "issue unavailable", addRegistrationCard(ctx, f.db, got)
					}
					return "", addRegistrationCard(ctx, f.db, got)
				}
			}
			if err := f.e.startDesigner(f.ctx); err != nil {
				t.Fatal(err)
			}
			finishDesigner(t, f)
			checkReviewRegistration(t, f, turn, card, mode)
			if err := f.e.resetDesigner(f.ctx); err != nil {
				t.Fatal(err)
			}
			if err := f.e.startDesigner(f.ctx); err != nil || f.e.designers[turn.ChatID] != nil || (mode != "nil" && calls != 1) || f.provider.count("/reviewer") != 1 {
				t.Fatal("unexpected retry", calls, err)
			}
		})
	}
}

func checkReviewRegistration(t *testing.T, f *fixture, turn store.DesignTurn, card []byte, mode string) {
	row := readDesignTurn(t, f, turn)
	want := map[string]string{
		"success":   "main에 설계를 발행한 뒤 Task를 시작합니다.",
		"warning":   "issue 경고로 대기합니다: issue unavailable",
		"error":     "Goal을 등록하지 못했습니다: registration failed 다시 등록을 요청하면 리뷰부터 다시 합니다.",
		"duplicate": "Goal을 등록하지 못했습니다:",
		"nil":       "엔진에 등록 기능이 없어 등록하지 않았습니다.",
	}[mode]
	if row.Error != "" || !strings.HasPrefix(row.Answer, "설계 리뷰 r1: PASS. Verified diff\n\n") || !strings.Contains(row.Answer, want) {
		t.Fatal(row)
	}
	chat, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
	success := mode == "success" || mode == "warning"
	if err != nil || chat.RegisteringRevision != nil || (chat.GoalID == "draft") != success || chat.Pending {
		t.Fatal(chat, err)
	}
	if success {
		same, err := f.db.DesignCardRegistered(f.ctx, card)
		if err != nil || !same || !strings.Contains(row.Answer, "Goal draft를 등록했습니다. [Goal 확인](/projects).") || chat.RegisteredAt.IsZero() {
			t.Fatal(same, row, err)
		}
	}
}

func TestDesignReviewRegisterStop(t *testing.T) {
	t.Parallel()
	for _, success := range []bool{false, true} {
		t.Run(map[bool]string{true: "success", false: "failure"}[success], func(t *testing.T) {
			t.Parallel()
			f, turn, _ := newReviewRegistration(t)
			entered, release := make(chan struct{}, 1), make(chan struct{})
			defer close(release)
			bodyContexts := make(chan context.Context, 1)
			f.e.deps.RegisterGoal = func(ctx context.Context, card []byte) (string, error) {
				bodyContexts <- ctx
				entered <- struct{}{}
				select {
				case <-ctx.Done():
					return "", ctx.Err()
				case <-release:
				}
				if !success {
					return "", errors.New("registration failed")
				}
				return "", addRegistrationCard(ctx, f.db, card)
			}
			if err := f.e.startDesigner(f.ctx); err != nil {
				t.Fatal(err)
			}
			awaitSignal(t, entered)
			bodyCtx := <-bodyContexts
			checkRegistrationLock(t, f, turn)
			if err := f.db.StopDesignTurn(f.ctx, turn.ChatID, turn.ID, f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			next := queueDesign(t, f, turn.ChatID, "바뀐 요청")
			if err := f.e.stopDesigner(f.ctx); err != nil {
				t.Fatal(err)
			}
			f.clock.advance(31 * time.Second) // Exhaust the original reply deadline, not registration's.
			if err := f.e.startDesigner(f.ctx); err != nil || bodyCtx.Err() != nil || f.provider.count("/designer") != 0 || readDesignTurn(t, f, next).RunID != 0 {
				t.Fatal("registration must retain the slot and uncancelled context", err, bodyCtx.Err())
			}
			release <- struct{}{}
			finishDesigner(t, f)
			row := readDesignTurn(t, f, turn)
			if row.Error != "" || row.Answer == "" {
				t.Fatal("registration result lost to stop", row)
			}
			run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
			if err != nil || run.Status != "succeeded" || run.Usage.Input != 5 {
				t.Fatal(run, err)
			}
			checkRegistrationNext(t, f, next, success)
		})
	}
}

func checkRegistrationLock(t *testing.T, f *fixture, turn store.DesignTurn) {
	chat, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil || chat.RegisteringRevision != nil || !chat.Pending {
		t.Fatal(chat, err)
	}
	if _, _, err := f.db.AddDesignTurn(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "blocked"}, f.clock.Now()); !errors.Is(err, store.ErrDesignTurnPending) {
		t.Fatal("pending review must lock input", err)
	}
}

func checkRegistrationNext(t *testing.T, f *fixture, next store.DesignTurn, success bool) {
	chat, _, err := f.db.DesignChat(f.ctx, next.ChatID)
	if err != nil || (chat.GoalID == "draft") != success {
		t.Fatal(chat, err)
	}
	if success {
		row := readDesignTurn(t, f, next)
		pending, err := f.db.PendingDesignTurn(f.ctx)
		if row.Error != "Goal이 등록되어 이 메시지는 처리하지 않았습니다. 바뀐 점은 Goal 화면이나 goal update로 반영하세요." || row.RunID != 0 || pending != nil || err != nil {
			t.Fatal(row, pending, err)
		}
	} else {
		f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
			return response(toolCall("reply", map[string]any{"text": "일반 설계 답"})), nil
		})
		if err := f.e.startDesigner(f.ctx); err != nil {
			t.Fatal(err)
		}
		finishDesigner(t, f)
		if row := readDesignTurn(t, f, next); row.Answer != "일반 설계 답" || row.RunID == 0 || row.Error != "" {
			t.Fatal(row)
		}
	}
}

func TestDesignReviewRegisterReset(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"same", "pending", "absent", "different", "dependency"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f, turn, _ := newReviewRegistration(t)
			entered, release := make(chan struct{}, 1), make(chan struct{})
			defer close(release)
			calls := 0
			f.e.deps.RegisterGoal = func(ctx context.Context, card []byte) (string, error) {
				calls++
				if mode == "dependency" {
					other := draftGoal("other")
					if err := addRegistrationCard(ctx, f.db, []byte(briefJSON(other))); err != nil {
						return "", err
					}
					changed := draftGoal("draft", "other/build")
					changed["design"] = reviewDraftText
					card = []byte(briefJSON(changed))
				}
				if mode == "different" {
					card = bytes.Replace(card, []byte("구현한다"), []byte("다른 작업"), 1)
				}
				if mode != "absent" {
					if err := addRegistrationCard(ctx, f.db, card); err != nil {
						return "", err
					}
				}
				entered <- struct{}{}
				<-release
				return "", nil
			}
			if err := f.e.startDesigner(f.ctx); err != nil {
				t.Fatal(err)
			}
			awaitSignal(t, entered)
			// Exercise both pending reviews and stops with new input during registration.
			var next store.DesignTurn
			if mode != "pending" {
				if err := f.db.StopDesignTurn(f.ctx, turn.ChatID, turn.ID, f.clock.Now()); err != nil {
					t.Fatal(err)
				}
				next = queueDesign(t, f, turn.ChatID, "다음 메시지")
			}
			reopenDesignProposal(t, f, release) // Close DB before old worker can finalize; reopen and reset.
			checkRegistrationReset(t, f, turn, mode)
			if err := f.e.resetDesigner(f.ctx); err != nil {
				t.Fatal(err)
			}
			if mode != "pending" {
				checkRegistrationNext(t, f, next, mode == "same")
			} else if err := f.e.startDesigner(f.ctx); err != nil || f.e.designers[turn.ChatID] != nil {
				t.Fatal("reset started a completed review", err)
			}
			if calls != 1 || f.provider.count("/reviewer") != 1 {
				t.Fatal("reset reran registration or review")
			}
		})
	}
}

func checkRegistrationReset(t *testing.T, f *fixture, turn store.DesignTurn, mode string) {
	row := readDesignTurn(t, f, turn)
	want := "등록 결과를 확인하지 못해 등록하지 않은 것으로 봅니다. 다시 등록을 요청하세요."
	if mode == "same" || mode == "pending" {
		want = "Goal draft 등록을 재시작 뒤 확인했습니다. [Goal 확인](/projects)."
	}
	if row.Answer != want || row.Error != "" {
		t.Fatal(row)
	}
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	if err != nil || run.Status != "interrupted" || !strings.Contains(run.Result, `"verdict":"pass"`) {
		t.Fatal(run, err)
	}
}

func TestDesignReviewPassStopped(t *testing.T) {
	t.Parallel()
	f, turn, _ := newReviewRegistration(t)
	entered, release := make(chan struct{}, 1), make(chan struct{})
	defer close(release)
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		entered <- struct{}{}
		<-release
		return passReview(), nil
	})
	calls := 0
	f.e.deps.RegisterGoal = func(context.Context, []byte) (string, error) { calls++; return "", nil }
	if err := f.e.startDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, entered)
	if err := f.db.StopDesignTurn(f.ctx, turn.ChatID, turn.ID, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	// Return PASS before Tick cancels the provider; the stored stop must win.
	release <- struct{}{}
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, turn); calls != 0 || row.Answer != "" || row.Error != store.DesignTurnStopped {
		t.Fatal("stopped review reached registration", calls, row)
	}
}

func TestDesignReviewRegistrationDeadline(t *testing.T) {
	t.Parallel()
	f, turn, _ := newReviewRegistration(t)
	entered := make(chan struct{}, 1)
	f.e.deps.RegisterGoal = func(ctx context.Context, _ []byte) (string, error) {
		entered <- struct{}{}
		<-ctx.Done()
		return "", ctx.Err()
	}
	if err := f.e.startDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, entered)
	f.clock.advance(5 * time.Minute)
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if !strings.Contains(row.Answer, "Goal을 등록하지 못했습니다:") || !strings.Contains(row.Answer, "다시 등록을 요청하면 리뷰부터 다시 합니다.") {
		t.Fatal(row)
	}
}
