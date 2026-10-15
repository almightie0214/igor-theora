package engine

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
	checkReviewDelivery(t, f, turn)
	if owner := reviewRegistrationOwner(t, f); owner != 0 {
		t.Fatal("registration retained lock", owner)
	}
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

// Both live PASS publication and restart result confirmation must close delivery
// durably, rather than relying on Open to repair the terminal projection.
func checkReviewDelivery(t *testing.T, f *fixture, turn store.DesignTurn) {
	before, err := f.db.DesignDeliveries(f.ctx, turn.ChatID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range before {
		if d.ID == turn.ID {
			found = true
			if d.Delivery != "done" || d.Answer == "" || d.AnsweredAt.IsZero() {
				t.Fatalf("completed review before Open: %+v", d)
			}
		}
	}
	if !found {
		t.Fatal("review missing", before)
	}
	other, err := store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	after, err := other.DesignDeliveries(f.ctx, turn.ChatID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("review projection changed on Open", before, after, err)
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
			if err := f.db.StopDesignTurn(f.ctx, turn.ChatID, turn.ID, f.clock.Now()); !errors.Is(err, store.ErrDesignRegistering) {
				t.Fatal(err)
			}
			if err := f.e.stopDesigner(f.ctx); err != nil {
				t.Fatal(err)
			}
			f.clock.advance(31 * time.Second) // Exhaust the original reply deadline, not registration's.
			if err := f.e.startDesigner(f.ctx); err != nil || bodyCtx.Err() != nil || f.provider.count("/designer") != 0 {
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
			if !success {
				next := queueDesign(t, f, turn.ChatID, "바뀐 요청")
				checkRegistrationNext(t, f, next, false)
			}
		})
	}
}

func reviewRegistrationOwner(t *testing.T, f *fixture) int64 {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var owner sql.NullInt64
	if err := db.QueryRow(`SELECT registering_turn_id FROM design_chats LIMIT 1`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	return owner.Int64
}

func checkRegistrationLock(t *testing.T, f *fixture, turn store.DesignTurn) {
	if owner := reviewRegistrationOwner(t, f); owner != turn.ID {
		t.Fatal("registration body did not own the durable lock", owner)
	}
	chat, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil || chat.RegisteringRevision != nil || !chat.Pending {
		t.Fatal(chat, err)
	}
	if _, _, err := f.db.AddDesignTurn(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "blocked"}, f.clock.Now()); !errors.Is(err, store.ErrDesignRegistering) {
		t.Fatal("registration must lock input", err)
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
				next = oldRegistrationInput(t, f, turn)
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

// Model persisted rows from an old UI, not an admission bypass in current code.
func oldRegistrationInput(t *testing.T, f *fixture, turn store.DesignTurn) store.DesignTurn {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE design_turns SET error=?,answered_at=? WHERE id=?`, store.DesignTurnStopped, f.clock.Now().Format(time.RFC3339Nano), turn.ID); err != nil {
		t.Fatal(err)
	}
	res, err := db.Exec(`INSERT INTO design_turns(chat_id,text,created_at) VALUES(?,'다음 메시지',?)`, turn.ChatID, f.clock.Now().Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return store.DesignTurn{ID: id, ChatID: turn.ChatID}
}

func checkRegistrationReset(t *testing.T, f *fixture, turn store.DesignTurn, mode string) {
	checkReviewDelivery(t, f, turn)
	if owner := reviewRegistrationOwner(t, f); owner != 0 {
		t.Fatal("reset retained registration lock", owner)
	}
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

func TestDesignRegisterAfterRestart(t *testing.T) {
	t.Parallel()
	for _, unknown := range []bool{false, true} {
		t.Run(map[bool]string{true: "unknown source", false: "pass before admission"}[unknown], func(t *testing.T) {
			t.Parallel()
			f, turn, card := newReviewRegistration(t)
			stageDesignPass(t, f, turn)
			if unknown {
				clearReviewSource(t, f, turn)
				if err := addRegistrationCard(f.ctx, f.db, card); err != nil {
					t.Fatal(err)
				}
			} else if _, err := f.db.AcceptDesignTurn(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "queued after PASS", Mode: "queue", RequestID: "after-pass"}, f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			calls := 0
			f.deps.RegisterGoal = func(context.Context, []byte) (string, error) { calls++; return "", nil }
			reopenDesignQueue(t, f)
			chat, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
			if err != nil || chat.GoalID != "" {
				t.Fatal("unknown external outcome became registered", chat, err)
			}
			row := readDesignTurn(t, f, turn)
			if unknown && row.Error == "" {
				t.Fatal("unknown source not blocked", row)
			}
			if !unknown && !strings.Contains(row.Answer, "등록 결과를 확인하지 못해") {
				t.Fatal(row)
			}
			f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
				return response(toolCall("reply", map[string]any{"text": "new intent processed"})), nil
			})
			if unknown {
				if err := f.e.startDesigner(f.ctx); err != nil || len(f.e.designers) != 0 {
					t.Fatal("unknown source selected", err)
				}
			} else {
				runDesignRequest(t, f)
			}
			if calls != 0 || f.provider.count("/reviewer") != 0 {
				t.Fatal("restart duplicated external registration or review", calls)
			}
		})
	}
}

func stageDesignPass(t *testing.T, f *fixture, turn store.DesignTurn) {
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design_review", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetDesignTurnRun(f.ctx, turn.ID, run); err != nil {
		t.Fatal(err)
	}
	value := &designReviewResult{Revision: 1, Goal: "draft", Review: &agent.Review{Verdict: "pass", Summary: "saved"}}
	if err := f.db.SetDesignRunResult(f.ctx, run, value, store.Usage{}); err != nil {
		t.Fatal(err)
	}
}

func clearReviewSource(t *testing.T, f *fixture, turn store.DesignTurn) {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE design_turns SET source_turn_id=NULL WHERE id=?`, turn.ID); err != nil {
		t.Fatal(err)
	}
	// Same-chat adjacency has the wrong kind, so the old-format source is unknown.
	if _, err := db.Exec(`UPDATE design_turns SET kind='review' WHERE id=(SELECT MIN(id) FROM design_turns WHERE chat_id=?)`, turn.ChatID); err != nil {
		t.Fatal(err)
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
