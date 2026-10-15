package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestDesignRegisterRequestsReview(t *testing.T) {
	t.Parallel()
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
			a := proposalForMode(mode)
			f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
				args := map[string]any{"text": "제안 답"}
				if a != nil {
					args["draft_action"] = a
				}
				return response(toolCall("reply", args)), nil
			})
			runDesignRequest(t, f)
			checkProposalAnswer(t, f, turn, mode, a)
			_, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "register" {
				if len(turns) != 2 || turns[1].Kind != "review" || turns[1].Answer != "" || turns[1].Error != "" {
					t.Fatal(turns)
				}
				if _, err := f.db.BeginDesignDecision(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "등록 draft r1"}, f.clock.Now()); !errors.Is(err, store.ErrDesignTurnPending) {
					t.Fatal(err)
				}
			} else if len(turns) != 1 {
				t.Fatal("unexpected next turn", turns)
			}
		})
	}
	t.Run("transaction", testDesignRequestTransaction)
	t.Run("reset", testDesignRequestReset)
}

func TestDesignReviseProviderFailure(t *testing.T) {
	t.Parallel()
	for _, kind := range []graph.Failure{graph.ProviderUnavailable, graph.ProviderRejected} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			review := queueDesignReview(t, f, 0, proposalForMode("register"))
			f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
				return designReviewResponse(), nil
			})
			runDesignRequest(t, f)
			turn, err := f.db.PendingDesignTurn(f.ctx)
			if err != nil || turn == nil || turn.Kind != "revise" {
				t.Fatal(turn, err)
			}
			f.provider.set("/designer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					r := response(toolCall("list_dir", map[string]any{"path": "."}))
					r.Provider, r.Model = "codex", "designer"
					return r, nil
				}
				if kind == graph.ProviderRejected {
					return codex.Response{}, &codex.ErrProviderRejected{Status: 401, Body: "denied"}
				}
				return codex.Response{}, codex.ErrProviderUnavailable
			})
			runDesignRequest(t, f)
			run := checkDesignReviseFailed(t, f, *turn, kind)
			chat, turns, err := f.db.DesignChat(f.ctx, review.ChatID)
			if err != nil || chat.Pending || chat.GoalID != "" || len(turns) != 3 {
				t.Fatal(chat, turns, err)
			}
			if pending, err := f.db.PendingDesignTurn(f.ctx); err != nil || pending != nil {
				t.Fatal(pending, err)
			}
			checkDesignReviseAfterFailure(t, f, *turn, run, kind)
		})
	}
}

func checkDesignReviseFailed(t *testing.T, f *fixture, turn store.DesignTurn, kind graph.Failure) store.Run {
	run, err := f.db.LastRun(f.ctx, designRef(), "design")
	if err != nil || run.Status != "failed" || run.Failure != kind || run.FinishedAt.IsZero() {
		t.Fatal(run, err)
	}
	row := readDesignTurn(t, f, turn)
	if row.Error != fmt.Sprintf("설계자가 답하지 못했습니다 (%s).", kind) || row.Answer != "" || row.RunID != run.ID || row.AnsweredModel != "codex/designer" || row.Uncached != 3 || row.Output != 3 {
		t.Fatal(row, run)
	}
	return run
}

func checkDesignReviseAfterFailure(t *testing.T, f *fixture, turn store.DesignTurn, run store.Run, kind graph.Failure) {
	if kind == graph.ProviderRejected {
		if !f.e.authPaused {
			t.Fatal("auth not paused")
		}
		f.write(filepath.Join(".theora", "config", "codex-auth.json"), "new auth")
	}
	f.clock.advance(time.Minute)
	if !f.e.canStart() {
		t.Fatal("admission still paused")
	}
	f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "사용자에게 답했습니다"})), nil
	})
	f.tick()
	f.tick()
	last, err := f.db.LastRun(f.ctx, designRef(), "design")
	if err != nil || last.ID != run.ID || f.e.designers[turn.ChatID] != nil || f.provider.count("/designer") != 2 {
		t.Fatal("failed revise reran automatically", last, err)
	}
	user := queueDesign(t, f, turn.ChatID, "이렇게 고쳐 주세요")
	f.tick()
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, user); row.Answer != "사용자에게 답했습니다" || row.Error != "" || f.provider.count("/designer") != 3 {
		t.Fatal(row)
	}
	if row := readDesignTurn(t, f, turn); row.Error == "" || row.RunID != run.ID {
		t.Fatal("new input changed failed revise", row)
	}
}

func TestDesignReviewSteer(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"steer", "queue"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f, turn, _ := newReviewRegistration(t)
			entered, release := make(chan string, 1), make(chan struct{}, 1)
			f.provider.set("/reviewer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
				if n > 0 {
					t.Error("reviewer continued past the input boundary", req.Items)
					return passReview(), nil
				}
				entered <- req.Items[0].Text
				select {
				case <-release:
					return response(toolCall("read_file", map[string]any{"path": "README.md"})), nil
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				}
			})
			calls := 0
			f.e.deps.RegisterGoal = func(context.Context, []byte) (string, error) { calls++; return "", nil }
			if err := f.e.startDesigner(f.ctx); err != nil {
				t.Fatal(err)
			}
			packet := <-entered
			input, err := f.db.AcceptDesignTurn(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "NEW-DIRECTION", Mode: mode, RequestID: mode}, f.clock.Now())
			if err != nil {
				t.Fatal(err)
			}
			release <- struct{}{}
			finishDesigner(t, f)
			if strings.Contains(packet, "NEW-DIRECTION") || calls != 0 || readDesignTurn(t, f, turn).Answer != store.DesignSteeredText {
				t.Fatal("review consumed steering or registered old card", packet, calls)
			}
			consumed := make(chan string, 1)
			f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				var text strings.Builder
				for _, item := range req.Items {
					text.WriteString(item.Text)
				}
				consumed <- text.String()
				return response(toolCall("reply", map[string]any{"text": "새 요청에 답함"})), nil
			})
			runDesignRequest(t, f)
			if !strings.Contains(<-consumed, "NEW-DIRECTION") || readDesignTurn(t, f, input.DesignTurn).Answer != "새 요청에 답함" {
				t.Fatal("new input was not delivered to designer")
			}
			if err := f.e.startDesigner(f.ctx); err != nil || f.e.designers[turn.ChatID] != nil || calls != 0 || f.provider.count("/reviewer") != 1 {
				t.Fatal("old review restarted", calls, err)
			}
		})
	}
}

func TestDesignReviewInputOrder(t *testing.T) {
	t.Parallel()
	t.Run("proposal waits for queue", testDesignProposalQueue)
	t.Run("source and consumed answers", testDesignReviewConsumed)
	for _, kind := range []string{"review", "revise"} {
		t.Run("queued before "+kind, func(t *testing.T) { testDesignAutomaticQueue(t, kind) })
	}
}

func testDesignAutomaticQueue(t *testing.T, kind string) {
	t.Parallel()
	f, turn, _ := newReviewRegistration(t)
	if kind == "revise" {
		f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return designReviewResponse(), nil })
		runDesignRequest(t, f)
		pending, err := f.db.PendingDesignTurn(f.ctx)
		if err != nil || pending == nil || pending.Kind != "revise" {
			t.Fatal(pending, err)
		}
		turn = *pending
	}
	input, err := f.db.AcceptDesignTurn(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "new intent first", Mode: "queue", RequestID: "queued"}, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if !strings.Contains(req.Items[0].Text, "new intent first") {
			t.Error("automatic work ran before input", req.Items)
		}
		return response(toolCall("reply", map[string]any{"text": "new intent processed"})), nil
	})
	runDesignRequest(t, f)
	if readDesignTurn(t, f, turn).Answer != store.DesignSteeredText || readDesignTurn(t, f, input.DesignTurn).Answer != "new intent processed" {
		t.Fatal("automatic work was not retired")
	}
	if err := f.e.startDesigner(f.ctx); err != nil || f.e.designers[turn.ChatID] != nil {
		t.Fatal("old automatic work revived", err)
	}
}

func testDesignProposalQueue(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "register")
	if _, err := f.db.SaveDesignDraft(f.ctx, turn.ChatID, []byte(briefJSON(draftGoal("draft"))), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		if _, err := f.db.AcceptDesignTurn(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "queued intent", Mode: "queue", RequestID: "queued"}, f.clock.Now()); err != nil {
			t.Error(err)
		}
		return response(toolCall("reply", map[string]any{"text": "register", "draft_action": proposalForMode("register")})), nil
	})
	runDesignRequest(t, f)
	_, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil || len(turns) != 2 || turns[0].Answer != store.DesignSteeredText || turns[0].DraftAction != nil || turns[1].Text != "queued intent" {
		t.Fatal(turns, err)
	}
}

func testDesignReviewConsumed(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	first, err := f.db.AcceptDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "QUESTION-INPUT", AcceptsChoices: true}, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	queued := waitingDesign(t, f, first.ChatID, "NEVER-DELIVERED", []store.DesignAttachment{{Name: "private.txt", Mime: "text/plain", Data: []byte("private")}})
	request := waitingDesign(t, f, first.ChatID, "REGISTER-REQUEST", nil)
	if _, err := f.db.SaveDesignDraft(f.ctx, first.ChatID, []byte(briefJSON(draftGoal("draft"))), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	// The choice producer is still dormant at this intermediate Task; use its
	// existing terminal-result seam, then consume the real stored answer path.
	finishChoice(t, f, first.DesignTurn, &agent.MaestroResult{Action: "reply", Text: "choose", Decision: designerChoice()})
	d := readDesignDelivery(t, f, queued)
	if _, err := f.db.CancelDesignQueue(f.ctx, first.ChatID, queued.ID, d.EditVersion, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.AnswerDesignChoice(f.ctx, first.ChatID, first.ID, "", store.DesignTurnInput{Text: "USER-CHOICE", RequestID: "choice"}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "choice consumed"})), nil
	})
	runDesignRequest(t, f)
	// This older queued request executes after the higher-id choice answer.
	f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "SOURCE-REPLY", "draft_action": proposalForMode("register")})), nil
	})
	runDesignRequest(t, f)
	pending, err := f.db.PendingDesignTurn(f.ctx)
	if err != nil || pending == nil || pending.Kind != "review" || readDesignTurn(t, f, request).Answer == "" {
		t.Fatal(pending, err)
	}
	turn := *pending
	insertReviewNeighbour(t, f, &turn)
	packet := make(chan string, 1)
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet <- req.Items[0].Text
		return designReviewResponse(), nil
	})
	runDesignRequest(t, f)
	var got string
	select {
	case got = <-packet:
	default:
		t.Fatal("reviewer was not called", readDesignTurn(t, f, turn))
	}
	checkConsumedReviewPacket(t, got)
	if readDesignTurn(t, f, turn).Error != "" || f.provider.count("/reviewer") != 1 {
		t.Fatal("review did not use explicit source")
	}
}

func checkConsumedReviewPacket(t *testing.T, got string) {
	for _, want := range []string{"QUESTION-INPUT", "USER-CHOICE", "# Question", "SOURCE-REPLY", "REGISTER-REQUEST"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s: %s", want, got)
		}
	}
	for _, absent := range []string{"NEVER-DELIVERED", "private.txt", "UNRELATED-NEIGHBOUR"} {
		if strings.Contains(got, absent) {
			t.Errorf("included %s", absent)
		}
	}
}

func insertReviewNeighbour(t *testing.T, f *fixture, turn *store.DesignTurn) {
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id := turn.ID
	if _, err := db.Exec(`UPDATE design_turns SET id=? WHERE id=?`, id+2, id); err != nil {
		t.Fatal(err)
	}
	turn.ID += 2
	if _, err := db.Exec(`INSERT INTO design_turns(id,chat_id,text,answer,created_at) VALUES(?,?,'UNRELATED-NEIGHBOUR','not a model turn',?)`, id+1, turn.ChatID, f.clock.Now().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
}

func runDesignRequest(t *testing.T, f *fixture) {
	if err := f.e.startDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
	finishDesigner(t, f)
}

func testDesignRequestTransaction(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "등록")
	if _, err := f.db.SaveDesignDraft(f.ctx, turn.ChatID, []byte(briefJSON(draftGoal("draft"))), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER reject_review_turn BEFORE INSERT ON design_turns WHEN NEW.kind='review' BEGIN SELECT RAISE(ABORT,'review insert failed'); END`); err != nil {
		t.Fatal(err)
	}
	f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "제안 답", "draft_action": proposalForMode("register")})), nil
	})
	if err := f.e.startDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
	awaitDesignerError(t, f)
	_, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil || len(turns) != 1 || turns[0].Answer != "" || turns[0].DraftAction != nil {
		t.Fatal("reply published without next turn", turns, err)
	}
}

func testDesignRequestReset(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "옛 등록 제안")
	card := []byte(briefJSON(draftGoal("draft")))
	if _, err := f.db.SaveDesignDraft(f.ctx, turn.ChatID, card, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	value := &agent.MaestroResult{Text: "등록 draft r1", DraftAction: proposalForMode("register")}
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", briefJSON(value), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.db.AnswerDesignTurn(f.ctx, turn.ID, id, value.Text, store.DesignTurnMeta{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := f.e.resetDesigner(f.ctx); err != nil {
			t.Fatal(err)
		}
		chat, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
		if err != nil || chat.Revision != 2 || string(chat.Draft) != string(card) || len(turns) != 1 {
			t.Fatal(chat, turns, err)
		}
		if _, err := f.db.BeginDesignDecision(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "등록 draft r1"}, f.clock.Now()); !errors.Is(err, store.ErrDesignDraftChanged) {
			t.Fatal(err)
		}
	}
}

func TestDesignReviewSameRevision(t *testing.T) {
	t.Parallel()
	t.Run("latest result", testDesignRequestLatest)
	for _, revised := range []bool{false, true} {
		t.Run(fmt.Sprint(revised), func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			turn := queueDesignReview(t, f, 0, proposalForMode("register"))
			f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return designReviewResponse(), nil })
			runDesignRequest(t, f)
			f.provider.set("/designer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
				if revised && n == 0 {
					return response(toolCall("save_draft", map[string]any{"design": "새 판본", "goal": draftGoal("draft")})), nil
				}
				revision := int64(1)
				if revised {
					revision = 2
				}
				return response(toolCall("reply", map[string]any{"text": "답", "draft_action": agent.DraftAction{Action: "register", Goal: "draft", Revision: revision}})), nil
			})
			runDesignRequest(t, f)
			chat, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
			if err != nil || chat.GoalID != "" || f.provider.count("/reviewer") != 1 {
				t.Fatal(chat, err)
			}
			last := turns[len(turns)-1]
			if revised {
				if chat.Revision != 2 || last.Kind != "review" || turns[len(turns)-2].DraftAction == nil {
					t.Fatal(chat, turns)
				}
			} else {
				if last.Kind != "revise" || last.DraftAction != nil || chat.Pending || last.Answer != "답\n\n초안 r1은 이미 리뷰 지적을 받았고 바뀌지 않아 다시 리뷰하지 않습니다. 지적을 고치거나 결정을 알려 주세요." {
					t.Fatal(chat, turns)
				}
				if _, err := f.db.BeginDesignDecision(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "등록 draft r1"}, f.clock.Now()); !errors.Is(err, store.ErrDesignProposalAbsent) {
					t.Fatal(err)
				}
			}
		})
	}
}

func testDesignRequestLatest(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesignReview(t, f, 0, proposalForMode("register"))
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return designReviewResponse(), nil })
	runDesignRequest(t, f)
	revise, err := f.db.PendingDesignTurn(f.ctx)
	if err != nil || revise == nil {
		t.Fatal(revise, err)
	}
	// Seed a second historical request on the same revision. The latest PASS
	// failed to register; an older changes_requested must not block a new review.
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", Round: 2, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	value := &agent.MaestroResult{Text: "두 번째 요청", DraftAction: proposalForMode("register")}
	if err := f.db.FinishRun(f.ctx, id, "succeeded", "", briefJSON(value), store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.db.AnswerDesignTurnThen(f.ctx, revise.ID, id, value.Text, store.DesignTurnMeta{}, f.clock.Now(), &store.DesignTurnNext{Kind: "review", Text: "리뷰 요청"}); err != nil {
		t.Fatal(err)
	}
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(1, 2), nil })
	f.e.deps.RegisterGoal = func(context.Context, []byte) (string, error) { return "", errors.New("등록 실패") }
	runDesignRequest(t, f)
	request := queueDesign(t, f, turn.ChatID, "다시 등록하자")
	f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "제안 답", "draft_action": proposalForMode("register")})), nil
	})
	runDesignRequest(t, f)
	checkProposalAnswer(t, f, request, "register", proposalForMode("register"))
	next, err := f.db.PendingDesignTurn(f.ctx)
	if err != nil || next == nil || next.Kind != "review" || f.provider.count("/reviewer") != 2 {
		t.Fatal(next, err)
	}
}

func TestDesignReviseContinues(t *testing.T) {
	t.Parallel()
	for _, fresh := range []bool{false, true} {
		t.Run(fmt.Sprint(fresh), func(t *testing.T) {
			t.Parallel()
			testDesignReviseContinues(t, fresh)
		})
	}
}

func testDesignReviseContinues(t *testing.T, fresh bool) {
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "저장하고 등록하자")
	requests := make(chan codex.Request, 4)
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requests <- req
		r := response(toolCall("reply", map[string]any{"text": "설계자 제안", "draft_action": agent.DraftAction{Action: "register", Goal: "draft", Revision: int64(n/2 + 1)}}))
		if n%2 == 0 {
			r = response(toolCall("save_draft", map[string]any{"design": fmt.Sprintf("설계 판본 %d", n/2+1), "goal": draftGoal("draft")}))
		}
		r.Provider, r.Model = req.Provider, req.Model
		return r, nil
	})
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return designReviewResponse(), nil
		}
		requireText(t, req.Items[0].Text, "설계 판본 2", "# Prior findings", "結果を訂正", "설계자 제안")
		return passReview(1, 2), nil
	})
	runDesignRequest(t, f)
	<-requests
	last := <-requests
	first := readDesignTurn(t, f, turn)
	runDesignRequest(t, f)
	revise, err := f.db.PendingDesignTurn(f.ctx)
	if err != nil || revise == nil || revise.Kind != "revise" {
		t.Fatal(revise, err)
	}
	checkDesignReviewChanges(t, f, store.DesignTurn{ID: revise.ID - 1, ChatID: turn.ChatID})
	if fresh {
		// Provider changes now continue; an empty latest conversation snapshot
		// still forces a fresh packet while keeping the revise assertions intact.
		designEvent(t, f, first.RunID, agent.ModelRequest, codex.Request{})
	}
	runDesignRequest(t, f)
	next := <-requests
	<-requests
	checkDesignReviseRequest(t, f, *revise, first, last, next, fresh)
	checkDesignReviewPacketTitles(t, f, turn.ChatID)
	calls := 0
	f.e.deps.RegisterGoal = func(ctx context.Context, card []byte) (string, error) {
		calls++
		return "", addRegistrationCard(ctx, f.db, card)
	}
	runDesignRequest(t, f)
	chat, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
	goal, goalErr := f.db.Goal(f.ctx, "draft")
	if err != nil || goalErr != nil || chat.GoalID != "draft" || chat.Revision != 2 || goal.Design != "설계 판본 2" || calls != 1 || len(turns) != 4 || !strings.Contains(turns[3].Answer, "설계 리뷰 r2: PASS.") {
		t.Fatal(chat, turns, goal, calls, err, goalErr)
	}
}

func checkDesignReviseRequest(t *testing.T, f *fixture, revise, first store.DesignTurn, last, next codex.Request, fresh bool) {
	priorID := first.RunID
	if fresh {
		priorID = 0
		if len(next.Items) != 1 {
			t.Fatal("expected a fresh packet", next.Items)
		}
		requireText(t, next.Items[0].Text, "## 설계 리뷰 요청 ", "## 리뷰 결과 ", "# Message\n"+revise.Text+"\n")
	} else {
		if len(next.Items) <= len(last.Items) || briefJSON(next.Items[:len(last.Items)]) != briefJSON(last.Items) {
			t.Fatalf("revise lost designer request prefix: lengths %d/%d, logs=%s", len(next.Items), len(last.Items), f.log.String())
		}
		requireText(t, next.Items[len(next.Items)-1].Text, "## Message\n"+revise.Text+"\n")
	}
	if strings.Contains(next.Items[0].Text, "# Design review\n") {
		t.Fatal("revise consumed reviewer conversation", next.Items)
	}
	row := readDesignTurn(t, f, revise)
	events, err := f.db.Events(f.ctx, row.RunID)
	if err != nil || continuedNote(events) != priorID || row.DraftAction == nil || row.DraftAction.Revision != 2 {
		t.Fatal(row, events, err)
	}
}

func checkDesignReviewPacketTitles(t *testing.T, f *fixture, chat int64) {
	next, err := f.db.PendingDesignTurn(f.ctx)
	if err != nil || next == nil || next.ChatID != chat {
		t.Fatal(next, err)
	}
	seedDesignPosition(t, f, *next)
	packet, _, err := f.e.designPacket(f.ctx, *next, 166667)
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, packet, "## 설계 리뷰 요청 ", "## 리뷰 결과 ", "## 리뷰 지적 ", "## 설계자 ", "# Review findings")
}
