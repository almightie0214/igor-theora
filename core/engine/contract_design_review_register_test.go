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
