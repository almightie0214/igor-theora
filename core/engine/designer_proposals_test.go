package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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

func TestDesignReplyProposal(t *testing.T) {
	t.Parallel()
	t.Run("confirmation registers saved draft", testDesignProposalConfirmation)
	for _, mode := range []string{"register", "delete", "revision mismatch", "goal mismatch", "no draft", "none"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			turn := queueDesign(t, f, 0, "등록 또는 삭제")
			if mode != "no draft" {
				if _, err := f.db.SaveDesignDraft(f.ctx, turn.ChatID, []byte(briefJSON(draftGoal("draft"))), f.clock.Now()); err != nil {
					t.Fatal(err)
				}
			}
			before, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
			if err != nil {
				t.Fatal(err)
			}
			goals, err := f.db.Goals(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			a := proposalForMode(mode)
			f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
				args := map[string]any{"text": "제안 답"}
				if a != nil {
					args["draft_action"] = a
				}
				return response(toolCall("reply", args)), nil
			})
			f.tick()
			finishDesigner(t, f)
			checkProposalAnswer(t, f, turn, mode, a)
			checkProposalState(t, f, turn, before, goals)
		})
	}
}

func proposalForMode(mode string) *agent.DraftAction {
	a := &agent.DraftAction{Action: "register", Revision: 1, Goal: "draft"}
	switch mode {
	case "delete":
		a.Action = "delete"
	case "revision mismatch":
		a.Revision = 2
	case "goal mismatch":
		a.Goal = "other"
	case "none":
		return nil
	}
	return a
}

func checkProposalAnswer(t *testing.T, f *fixture, turn store.DesignTurn, mode string, a *agent.DraftAction) {
	row := readDesignTurn(t, f, turn)
	run, err := f.db.LastRun(f.ctx, designRef(), "design")
	if err != nil || run.Status != "succeeded" || row.Error != "" {
		t.Fatal(run, row, err)
	}
	var result agent.MaestroResult
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
		t.Fatal(err)
	}
	if result.Text != row.Answer {
		t.Fatal(result, row)
	}
	switch mode {
	case "register", "delete":
		if !reflect.DeepEqual(result.DraftAction, a) || row.DraftAction == nil {
			t.Fatal(result, row)
		}
		requireText(t, row.Answer, "제안 답", "새 설계 (draft)", "초안 r1", "제안이며", "확인 문구")
		if mode == "register" {
			requireText(t, row.Answer, "main", "설계를 발행한 뒤 Task", "issue", "대기", "`등록 draft r1`")
		} else {
			requireText(t, row.Answer, "초안만 비웁니다", "대화와 첨부는 유지", "`초안삭제 r1`")
		}
	default:
		checkAbsentProposal(t, row, result, mode)
	}
}

func checkAbsentProposal(t *testing.T, row store.DesignTurn, result agent.MaestroResult, mode string) {
	if result.DraftAction != nil || row.DraftAction != nil {
		t.Fatal(result, row)
	}
	if mode == "none" {
		if row.Answer != "제안 답" {
			t.Fatal(row)
		}
	} else {
		requireText(t, row.Answer, "일치하지 않습니다", "등록·삭제하지 않았습니다")
		if strings.Contains(row.Answer, "제안 답") {
			t.Fatal("unchecked model proposal retained", row)
		}
	}
}

func checkProposalState(t *testing.T, f *fixture, turn store.DesignTurn, before store.DesignChat, goals []graph.Goal) {
	after, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil || string(after.Draft) != string(before.Draft) || after.Revision != before.Revision || after.GoalID != "" || after.RegisteringRevision != nil {
		t.Fatal(after, err)
	}
	now, err := f.db.Goals(f.ctx)
	if err != nil || !reflect.DeepEqual(goals, now) {
		t.Fatal(now, err)
	}
}

func testDesignProposalConfirmation(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "저장하고 제안")
	f.provider.set("/designer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("save_draft", map[string]any{"design": "설계", "goal": draftGoal("draft")})), nil
		}
		return response(toolCall("reply", map[string]any{"text": "답", "draft_action": agent.DraftAction{Action: "register", Revision: 1, Goal: "draft"}})), nil
	})
	f.tick()
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.DraftAction == nil {
		t.Fatal(row)
	}
	decision, err := f.db.BeginDesignDecision(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "등록 draft r1"}, f.clock.Now())
	if err != nil || decision.Action != "register" || len(decision.Card) == 0 {
		t.Fatal(decision, err)
	}
	finishDesignProposalDecision(t, f, turn, decision)
}

func finishDesignProposalDecision(t *testing.T, f *fixture, turn store.DesignTurn, decision store.DesignDecision) {
	goal, tasks, edges, err := graph.ParseGoalSpec(decision.Card)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.AddGoal(f.ctx, goal, tasks, edges); err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishDesignDecision(f.ctx, turn.ChatID, decision.TurnID, goal.ID, "Goal을 등록했습니다", f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	registered, err := f.db.Goal(f.ctx, "draft")
	if err != nil || registered.Design != "설계" {
		t.Fatal(registered, err)
	}
	c, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil || c.GoalID != "draft" || turns[len(turns)-1].RunID != 0 {
		t.Fatal(c, turns, err)
	}
}

func TestDesignProposalDuringCleanup(t *testing.T) {
	t.Parallel()
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprint(restart), func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			turn := queueDesign(t, f, 0, "제안")
			card := draftGoal("draft")
			card["design"] = "설계"
			if _, err := f.db.SaveDesignDraft(f.ctx, turn.ChatID, []byte(briefJSON(card)), f.clock.Now()); err != nil {
				t.Fatal(err)
			}
			entered, release := make(chan struct{}, 1), make(chan struct{})
			defer close(release)
			f.e.deps.Git = designTreeGit{Git: f.git, entered: entered, release: release}
			f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
				return response(toolCall("reply", map[string]any{"text": "제안 답", "draft_action": proposalForMode("register")})), nil
			})
			f.tick()
			awaitSignal(t, entered)
			row, run := checkOpenDesignProposal(t, f, turn)
			if restart {
				reopenDesignProposal(t, f, release)
				after, err := f.db.LastRun(f.ctx, designRef(), "design")
				if err != nil || after.Status != "interrupted" || after.Result != run.Result || after.Usage != run.Usage || !reflect.DeepEqual(readDesignTurn(t, f, turn), row) {
					t.Fatal("reset lost published result", after, row, err)
				}
			}
			decision, err := f.db.BeginDesignDecision(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "등록 draft r1"}, f.clock.Now())
			if err != nil || decision.Action != "register" || len(decision.Card) == 0 {
				t.Fatal("published confirmation refused", decision, err)
			}
			if _, err := f.db.BeginDesignDecision(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "등록 draft r1"}, f.clock.Now()); !errors.Is(err, store.ErrDesignRegistering) {
				t.Fatal("confirmation consumed twice", err)
			}
			finishDesignProposalDecision(t, f, turn, decision)
			if !restart {
				release <- struct{}{}
				finishDesigner(t, f)
				checkProposalAnswer(t, f, turn, "register", proposalForMode("register"))
			}
			if f.provider.count("/designer") != 1 {
				t.Fatal("confirmation or reset ran designer")
			}
		})
	}
}

func checkOpenDesignProposal(t *testing.T, f *fixture, turn store.DesignTurn) (store.DesignTurn, store.Run) {
	row := readDesignTurn(t, f, turn)
	run, err := f.db.LastRun(f.ctx, designRef(), "design")
	if err != nil || run.Status != "running" || !run.FinishedAt.IsZero() || row.DraftAction == nil || row.Answer == "" || row.Error != "" {
		t.Fatal("reply exposed without durable proposal or run closed early", row, run, err)
	}
	if run.Usage != (store.Usage{Input: 5, Output: 3, CachedInput: 2}) {
		t.Fatal("usage not durable before cleanup", run)
	}
	var result agent.MaestroResult
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil || result.Text != row.Answer {
		t.Fatal("durable reply differs from turn", result, row, err)
	}
	if err := f.db.StopDesignTurn(f.ctx, turn.ChatID, turn.ID, f.clock.Now()); !errors.Is(err, store.ErrDesignTurnNotPending) {
		t.Fatal("reply did not win against stop", err)
	}
	return row, run
}

func reopenDesignProposal(t *testing.T, f *fixture, release chan struct{}) {
	// Drop the old worker's database while cleanup is held, so it cannot record
	// closeStage. This leaves exactly the on-disk state of an exit after reply.
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	f.cancel()
	release <- struct{}{}
	awaitDesignerError(t, f)
	var err error
	f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	f.ctx, f.cancel = context.WithCancel(context.Background())
	t.Cleanup(f.cancel)
	f.deps.Store = f.db
	f.e = New(f.deps)
	if err := f.e.resetDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
}

func awaitDesignerError(t *testing.T, f *fixture) {
	select {
	case err := <-f.e.designer.done:
		if err == nil {
			t.Fatal("expected database write failure")
		}
		f.e.designer = nil
	case <-time.After(10 * time.Second):
		t.Fatal("designer timed out")
	}
}

func TestDesignProposalResultWriteFailure(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "제안")
	if _, err := f.db.SaveDesignDraft(f.ctx, turn.ChatID, []byte(briefJSON(draftGoal("draft"))), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER reject_design_result BEFORE UPDATE OF result ON runs WHEN NEW.status='running' BEGIN SELECT RAISE(ABORT,'result write failed'); END`); err != nil {
		t.Fatal(err)
	}
	f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "제안", "draft_action": proposalForMode("register")})), nil
	})
	f.tick()
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.Answer != "" || row.Error == "" || row.DraftAction != nil {
		t.Fatal("reply published after result write failed", row)
	}
	if _, err := f.db.BeginDesignDecision(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "등록 draft r1"}, f.clock.Now()); !errors.Is(err, store.ErrDesignProposalAbsent) {
		t.Fatal(err)
	}
}
