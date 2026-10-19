package engine

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func caseDesignReviewRegisters(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"success", "warning", "error", "duplicate", "nil"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f, turn, card := newReviewRegistration(t)
			calls := 0
			if mode == "duplicate" {
				designOK(t, addRegistrationCard(f.ctx, f.db, card))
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
			designOK(t, f.e.startDesigner(f.ctx))
			finishDesigner(t, f)
			checkReviewRegistration(t, f, turn, card, mode)
			checkRegistrationReset(t, mode)
			designOK(t, f.e.resetDesigner(f.ctx))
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
	if row.Error != "" || row.Answer != "설계 리뷰 r1: PASS. Verified diff" || !strings.Contains(row.Notice, want) {
		t.Fatal(row)
	}
	checkRegistrationContext(t, f, turn, row)
	chat, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
	success := mode == "success" || mode == "warning"
	if err != nil || chat.RegisteringRevision != nil || (chat.GoalID == "draft") != success || chat.Pending {
		t.Fatal(chat, err)
	}
	if success {
		same, err := f.db.DesignCardRegistered(f.ctx, card)
		if err != nil || !same || !strings.Contains(row.Notice, "Goal draft를 등록했습니다. [Goal 확인](/projects).") || chat.RegisteredAt.IsZero() {
			t.Fatal(same, row, err)
		}
	}
}

func checkReviewDelivery(t *testing.T, f *fixture, turn store.DesignTurn) {
	before, err := f.db.DesignDeliveries(f.ctx, turn.ChatID)
	designOK(t, err)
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
	designOK(t, err)
	defer other.Close()
	after, err := other.DesignDeliveries(f.ctx, turn.ChatID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("review projection changed on Open", before, after, err)
	}
}

func reviewRegistrationOwner(t *testing.T, f *fixture) int64 {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	defer db.Close()
	var owner sql.NullInt64
	designOK(t, db.QueryRow(`SELECT registering_turn_id FROM design_chats LIMIT 1`).Scan(&owner))
	return owner.Int64
}

func newReviewRegistration(t *testing.T) (*fixture, store.DesignTurn, []byte) {
	f := newDesignFixture(t, nil)
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "register", Goal: "draft", Revision: 1})
	chat, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
	designOK(t, err)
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

func checkRegistrationContext(t *testing.T, f *fixture, turn, row store.DesignTurn) {
	if row.DisplayAnswer() != row.Answer+"\n\n"+row.Notice {
		t.Fatal(row)
	}
	_, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
	designOK(t, err)
	packet, _, err := f.e.designPacket(f.ctx, turn, 166667)
	designOK(t, err)
	for _, text := range []string{packet + designConversationBlock(row), assistantConversation(turns, 0)} {
		requireText(t, text, row.Answer, "依頼した設計者の回答")
		if strings.Contains(text, row.Notice) || strings.Contains(text, "리뷰를 시작합니다") {
			t.Fatal("registration notice in context", text)
		}
	}
}

func checkRegistrationReset(t *testing.T, mode string) {
	f, turn, card := newReviewRegistration(t)
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design_review", StartedAt: f.clock.Now()})
	designOK(t, err)
	_, err = f.db.ClaimDesignQueue(f.ctx, turn.ChatID, turn.ID, 0, run, f.clock.Now())
	designOK(t, err)
	designOK(t, f.db.SetDesignRunResult(f.ctx, run, &designReviewResult{Goal: "draft", Revision: 1, Review: &agent.Review{Verdict: "pass", Summary: "Verified diff"}}, store.Usage{}))
	want := "등록 결과를 확인하지 못해"
	if mode == "success" || mode == "warning" {
		designOK(t, addRegistrationCard(f.ctx, f.db, card))
		want = "Goal draft 등록을 재시작 뒤 확인했습니다."
	}
	if mode == "warning" {
		designOK(t, f.db.StopDesignTurn(f.ctx, turn.ChatID, turn.ID, f.clock.Now()))
	}
	designOK(t, f.e.resetDesigner(f.ctx))
	if row := readDesignTurn(t, f, turn); row.Answer != "설계 리뷰 r1: PASS. Verified diff" || !strings.Contains(row.Notice, want) || row.Error != "" {
		t.Fatal(row)
	}
	checkReviewDelivery(t, f, turn)
}
