package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func newDesignFixture(t *testing.T, tasks []graph.Task) *fixture {
	f := newBriefFixture(t, tasks)
	f.write(".theora/roles/designer/agent.md", strings.Repeat("Discuss designs and save drafts before replying. ", 100))
	f.deps.Roles.Designer = Role{Provider: "codex", Model: "designer", ContextTokens: 166667}
	f.e = New(f.deps)
	return f
}

func queueDesign(t *testing.T, f *fixture, chat int64, text string) store.DesignTurn {
	_, id, err := f.db.AddDesignTurn(f.ctx, chat, store.DesignTurnInput{Text: text}, f.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	rows, err := f.db.DesignChats(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range rows {
		_, turns, err := f.db.DesignChat(f.ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, turn := range turns {
			if turn.ID == id {
				return turn
			}
		}
	}
	t.Fatal("turn missing")
	return store.DesignTurn{}
}

func finishDesigner(t *testing.T, f *fixture) {
	if len(f.e.designers) != 1 {
		t.Fatal("expected one design job", len(f.e.designers))
	}
	for chat := range f.e.designers {
		finishDesignerChat(t, f, chat)
	}
}

func finishDesignerChat(t *testing.T, f *fixture, chat int64) {
	slot := f.e.designers[chat]
	if slot == nil {
		t.Fatal("design job missing", chat)
	}
	err := waitDesigner(t, f, slot)
	// Put it back so collection exercises the same lifecycle as Tick.
	slot.done <- err
	err = collectBackground(&slot)
	delete(f.e.designers, chat)
	if err != nil {
		t.Fatal(err)
	}
}

// Designer jobs report progress through the fixture log and provider requests.
func waitDesigner(t *testing.T, f *fixture, slot *backgroundJob) error {
	if err := waitProgress(func() bool { return len(slot.done) > 0 }, f.progress, func() {}, nil, waitWindow, 10*time.Minute); err != nil {
		t.Fatalf("designer did not finish (%v); logs=%s", err, f.log.String())
	}
	return <-slot.done
}

func readDesignTurn(t *testing.T, f *fixture, turn store.DesignTurn) store.DesignTurn {
	_, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range turns {
		if row.ID == turn.ID {
			return row
		}
	}
	t.Fatal("turn missing")
	return store.DesignTurn{}
}

func TestDesignTurnRunLinkedAtStart(t *testing.T) {
	t.Parallel()
	for _, interrupted := range []bool{false, true} {
		t.Run(fmt.Sprint(interrupted), func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			turn := queueDesign(t, f, 0, "진행 상황")
			entered, release := make(chan struct{}, 1), make(chan struct{})
			f.provider.set("/designer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
				entered <- struct{}{}
				select {
				case <-ctx.Done():
					return codex.Response{}, ctx.Err()
				case <-release:
					return response(toolCall("reply", map[string]any{"text": "답"})), nil
				}
			})
			f.tick()
			awaitSignal(t, entered)
			id := f.e.designers[turn.ChatID].runID
			row := readDesignTurn(t, f, turn)
			run, err := f.db.LastRun(f.ctx, designRef(), "design")
			if err != nil || row.RunID != id || row.Answer != "" || run.Status != "running" {
				t.Fatal(row, run, err)
			}
			if interrupted {
				f.e.designers[turn.ChatID].cancel()
				finishDesigner(t, f)
				run, err = f.db.LastRun(f.ctx, designRef(), "design")
				if err != nil || run.Status != "interrupted" {
					t.Fatal(run, err)
				}
				f.tick()
				awaitSignal(t, entered)
				next := f.e.designers[turn.ChatID].runID
				if row = readDesignTurn(t, f, turn); next == id || row.RunID != next || row.Answer != "" || row.Error != "" {
					t.Fatal(row, id, next)
				}
				id = next
			}
			close(release)
			finishDesigner(t, f)
			if row = readDesignTurn(t, f, turn); row.RunID != id || row.Answer != "답" {
				t.Fatal(row, id)
			}
		})
	}
}

func TestEngineStartsDesignRun(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	first := queueDesign(t, f, 0, "첫 설계 메시지")
	entered, release := make(chan struct{}, 1), make(chan struct{})
	f.provider.set("/designer", func(ctx context.Context, req codex.Request, n int) (codex.Response, error) {
		entered <- struct{}{}
		if n == 0 {
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		}
		return response(toolCall("reply", map[string]any{"text": "답했습니다"})), nil
	})
	f.tick()
	awaitSignal(t, entered)
	f.tick()
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || len(runs) != 1 {
		t.Fatal(runs, err)
	}
	r := runs[0]
	checkDesignAdmission(t, f, r, first.ChatID)
	close(release)
	finishDesigner(t, f)
	if _, err := os.Stat(r.Worktree); !os.IsNotExist(err) {
		t.Fatal("worktree not removed", err)
	}
	if row := readDesignTurn(t, f, first); row.Answer == "" {
		t.Fatal(row)
	}
	second := queueDesign(t, f, first.ChatID, "두 번째 메시지")
	if row := readDesignTurn(t, f, second); row.Answer != "" || row.RunID != 0 {
		t.Fatal(row)
	}
	f.tick()
	finishDesigner(t, f)
	runs, err = f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || len(runs) != 2 || runs[1].Round != 2 {
		t.Fatal(runs, err)
	}
	if row := readDesignTurn(t, f, second); row.Answer == "" || row.RunID != runs[1].ID {
		t.Fatal(row)
	}
}

func TestRebuildPendingStartsDesignTurn(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, []graph.Task{
		{ID: "t1", Touches: []string{"t1.txt"}},
		{ID: "t2", Touches: []string{"t2.txt"}},
		{ID: "t3", Touches: []string{"t3.txt"}},
	})
	a := stagedBuild(f, "gate", 1, 0)
	f.e.deps.Limits.MaxParallelTasks = 3
	blockForMaestro(f, "t3")
	f.transition("t2", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	if !f.e.canStart() || f.task("t2").Status != graph.ReadyStatus || automaticMaestro(f.task("t3"), f.runs("t3")) == nil {
		t.Fatal("admission conditions are not enabled")
	}
	first := queueDesign(t, f, 0, "교체 대기 중 설계")
	entered, release := make(chan struct{}, 1), make(chan struct{})
	f.provider.set("/designer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		entered <- struct{}{}
		select {
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		case <-release:
			return response(toolCall("reply", map[string]any{"text": "답했습니다"})), nil
		}
	})
	f.tick()
	awaitSignal(t, entered)
	checkPendingDesignAdmission(t, f, a, first)
	if len(f.runs("t2")) != 0 || len(runsAt(f.runs("t3"), "maestro")) != 0 {
		t.Fatal("waiting admitted Task or Maestro work")
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	delete(f.e.active, taskKey{"g1", "t1"})
	a.job = nil
	// Only the blocked designer now prevents switching.
	f.tick()
	close(release)
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, first); row.Answer != "답했습니다" {
		t.Fatal(row)
	}
	second := queueDesign(t, f, first.ChatID, "교체가 먼저인 다음 턴")
	err := f.e.Tick(f.ctx)
	if next, ok := err.(*ErrRestartInto); !ok || next.Binary != "ready" {
		t.Fatal("completed design did not allow switch", err)
	}
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || len(runs) != 1 {
		t.Fatal("switch admitted another design run", runs, err)
	}
	if row := readDesignTurn(t, f, second); row.RunID != 0 {
		t.Fatal("switch admitted the second turn", row)
	}
}

func checkPendingDesignAdmission(t *testing.T, f *fixture, a *attemptState, turn store.DesignTurn) {
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || len(runs) != 1 {
		t.Fatal(runs, err)
	}
	r := runs[0]
	if r.Stage != "design" || r.Attempt != 0 || r.Round != 1 || r.Worktree != f.e.designTree(turn.ChatID) || r.Status != "running" {
		t.Fatal(r)
	}
	if row := readDesignTurn(t, f, turn); row.RunID != r.ID {
		t.Fatal(row)
	}
	if len(f.e.active) != 1 || f.e.active[taskKey{"g1", "t1"}] != a.job {
		t.Fatal("design changed Task slots", f.e.active)
	}
	waiting := f.e.waitingRuns()
	want := map[int64]bool{a.runID: true, r.ID: true}
	for _, id := range waiting {
		delete(want, id)
	}
	if len(waiting) != 2 || len(want) != 0 {
		t.Fatal("waiting runs missing gate or design", waiting)
	}
}

func checkDesignAdmission(t *testing.T, f *fixture, r store.Run, chat int64) {
	if r.GoalID != store.DesignGoal || r.TaskID != store.DesignTask || r.Stage != "design" || r.Attempt != 0 || r.Round != 1 || r.BaseCommit != f.base || r.Worktree != f.e.designTree(chat) {
		t.Fatal(r)
	}
	if len(f.e.active) != 0 {
		t.Fatal("design consumed a slot")
	}
	if _, err := os.Stat(r.Worktree); err != nil {
		t.Fatal(err)
	}
	if !f.e.readWorkersActive() || len(f.e.waitingRuns()) != 1 || f.e.waitingRuns()[0] != r.ID {
		t.Fatal("design missing from rebuild wait")
	}
}

func TestEngineStartsDesignRunAlongsideReads(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, []graph.Task{{ID: "t1", Touches: []string{"t1"}}, {ID: "t2", Touches: []string{"t2"}}})
	f.deps.Limits.MaxParallelTasks = 1
	f.e = New(f.deps)
	f.transition("t1", graph.Event{Kind: graph.DependenciesDone, AllDependenciesDone: true})
	f.transition("t1", graph.Event{Kind: graph.AttemptStarted})
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: "g1", TaskID: "t1", Attempt: 1, Stage: "implement", StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, id, "failed", graph.NeedsInput, `{}`, store.Usage{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	f.transition("t1", graph.Event{Kind: graph.AttemptFailed, Failure: graph.NeedsInput, Question: "Which?", MaxAttempts: 3})
	signals := []chan struct{}{}
	for _, key := range []string{"/designer", "/briefer", "t1/maestro", "t2/implementer"} {
		ch := make(chan struct{}, 1)
		signals = append(signals, ch)
		f.provider.set(key, func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
			ch <- struct{}{}
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		})
	}
	turn := queueDesign(t, f, 0, "설계")
	queueBrief(t, f)
	f.tick()
	for _, ch := range signals {
		awaitSignal(t, ch)
	}
	if f.e.designers[turn.ChatID] == nil || f.e.brief == nil || f.e.maestro == nil || len(f.e.active) != 1 {
		t.Fatal("slot-free concurrent admission failed")
	}
	if err := f.e.stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.e.designers[turn.ChatID] != nil {
		t.Fatal("stop did not collect designer")
	}
	if row := readDesignTurn(t, f, turn); row.Answer != "" || row.Error != "" {
		t.Fatal(row)
	}
	if _, err := os.Stat(f.e.designTree(turn.ChatID)); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestDesignRunReplyAnswers(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "도와주세요")
	f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "무엇을 설계할까요?"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	if row.Answer != "무엇을 설계할까요?" || row.RunID == 0 || row.AnsweredAt.IsZero() {
		t.Fatal(row)
	}
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || len(runs) != 1 || runs[0].ID != row.RunID || runs[0].Status != "succeeded" {
		t.Fatal(runs, err)
	}
	requireText(t, runs[0].Result, `"action":"reply"`, row.Answer)
	awaitSignal(t, f.e.wake)
}

func draftGoal(id string, deps ...string) map[string]any {
	if deps == nil {
		deps = []string{}
	}
	return map[string]any{"id": id, "title": "새 설계", "spec": "작업 목표", "tasks": []any{map[string]any{"id": "build", "title": "구현", "spec": "구현한다", "deps": deps, "touches": []string{"core/engine/designer.go"}, "allowed": []string{"core/engine/"}}}}
}

func TestDesignRunSavesDraft(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "초안")
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		chat, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
		if err != nil {
			t.Error(err)
		}
		switch n {
		case 0:
			return response(toolCall("save_draft", map[string]any{"design": "설계 원문", "goal": map[string]any{"id": "bad"}})), nil
		case 1:
			requireText(t, briefJSON(req.Items), "tool_error:")
			if chat.Revision != 0 || len(chat.Draft) != 0 {
				t.Error(chat)
			}
			return response(toolCall("save_draft", map[string]any{"design": "설계 원문", "goal": draftGoal("g1", "absent/build")})), nil
		case 2:
			requireText(t, briefJSON(req.Items), "saved revision 1: g1 tasks 1 edges 1", "warning: Goal g1 is already registered", "warning: dependency absent/build is not registered")
			if chat.Revision != 1 {
				t.Error(chat)
			}
			goal := draftGoal("new-goal")
			goal["design"] = nil
			return response(toolCall("save_draft", map[string]any{"design": "replacement", "goal": goal})), nil
		default:
			requireText(t, briefJSON(req.Items), "tool_error: design at $.design: goal must not contain design")
			if chat.Revision != 1 {
				t.Error(chat)
			}
			return response(toolCall("reply", map[string]any{"text": "초안을 저장했습니다"})), nil
		}
	})
	f.tick()
	finishDesigner(t, f)
	chat, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil || chat.Revision != 1 {
		t.Fatal(chat, err)
	}
	goal, tasks, edges, err := graph.ParseGoalSpec(chat.Draft)
	if err != nil || goal.Design != "설계 원문" || goal.ID != "g1" || len(tasks) != 1 || len(edges) != 1 {
		t.Fatal(goal, tasks, edges, err)
	}
}

func TestDesignPacketConversation(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, oneTask())
	first := queueDesign(t, f, 0, "처음 사용자")
	if err := f.db.AnswerDesignTurn(f.ctx, first.ID, seedDesignPosition(t, f, first), "처음 답", store.DesignTurnMeta{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	next := queueDesign(t, f, first.ChatID, "다음 사용자")
	if err := f.db.FailDesignTurn(f.ctx, next.ID, seedDesignPosition(t, f, next), "실패한 턴", store.DesignTurnMeta{}); err != nil {
		t.Fatal(err)
	}
	card := []byte(briefJSON(draftGoal("draft")))
	if _, err := f.db.SaveDesignDraft(f.ctx, first.ChatID, card, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	current := queueDesign(t, f, first.ChatID, "현재 질문")
	seedDesignPosition(t, f, current)
	packet, _, err := f.e.designPacket(f.ctx, current, f.deps.Roles.Designer.ContextTokens)
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, packet, "# Chat", "등록 전", "# Conversation", "처음 사용자", "처음 답", "다음 사용자", "실패한 턴", "# Draft", "revision 1", string(card), "# Goals", "g1 (Fixture) — t1:pending", "# Message\n현재 질문", "# Finish")
	if strings.Contains(packet, "theora-designer") {
		t.Fatal("reserved Goal in packet")
	}
	if err := f.db.AnswerDesignTurn(f.ctx, current.ID, 0, "이번 답", store.DesignTurnMeta{}, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		turn := queueDesign(t, f, first.ChatID, fmt.Sprintf("큰 턴 %d", i))
		answer := fmt.Sprintf("큰 답 %d ", i) + strings.Repeat("가", 45000)
		if err := f.db.AnswerDesignTurn(f.ctx, turn.ID, seedDesignPosition(t, f, turn), answer, store.DesignTurnMeta{}, f.clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	current = queueDesign(t, f, first.ChatID, "마지막 메시지")
	seedDesignPosition(t, f, current)
	packet, _, err = f.e.designPacket(f.ctx, current, f.deps.Roles.Designer.ContextTokens)
	if err != nil {
		t.Fatal(err)
	}
	requireText(t, packet, "처음 사용자", "처음 답", "(중간 4턴 생략)", "큰 턴 2", "큰 턴 5", "큰 답 5", "# Message\n마지막 메시지")
	if strings.Contains(packet, "큰 턴 0") || strings.Contains(packet, "큰 턴 1") {
		t.Fatal("middle turns not omitted")
	}
	conversation := strings.Split(strings.Split(packet, "# Conversation\n")[1], "\n# Draft")[0]
	if utf8.RuneCountInString(conversation) > 200000 {
		t.Fatal("conversation exceeded character limit")
	}
}

func TestDesignPacketGoals(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	for i := 0; i < 41; i++ {
		id := fmt.Sprintf("listed-%02d", i)
		goal := graph.Goal{ID: id, Title: id, Spec: "registered goal"}
		tasks := []graph.Task{{GoalID: id, ID: "build", Title: "build", Spec: "build", Status: graph.Pending}}
		if err := f.db.AddGoal(f.ctx, goal, tasks, nil); err != nil {
			t.Fatal(err)
		}
	}
	turn := queueDesign(t, f, 0, "Goal 목록")
	packet, _, err := f.e.designPacket(f.ctx, turn, f.deps.Roles.Designer.ContextTokens)
	if err != nil {
		t.Fatal(err)
	}
	goals := strings.Split(strings.Split(packet, "# Goals\n")[1], "\n# Message")[0]
	if strings.Count(goals, "G-") != 40 || strings.Contains(goals, "listed-00") || strings.Contains(goals, "theora-") {
		t.Fatal(goals)
	}
	if strings.Index(goals, "listed-40") > strings.Index(goals, "listed-39") {
		t.Fatal("Goals not newest first", goals)
	}
	requireText(t, goals, "listed-40 (listed-40) — build:pending", "listed-01")
}

func TestDesignRunKeepsDraftOnFailure(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "초안 유지")
	f.e.deps.Limits.MaxTotalTokens = 7
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("save_draft", map[string]any{"design": "남아 있는 설계", "goal": draftGoal("saved-goal")})), nil
		}
		requireText(t, briefJSON(req.Items), "saved revision 1")
		return response(toolCall("list_dir", map[string]any{"path": "."})), nil
	})
	f.tick()
	finishDesigner(t, f)
	chat, _, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil || chat.Revision != 1 {
		t.Fatal(chat, err)
	}
	requireText(t, string(chat.Draft), "남아 있는 설계", "saved-goal")
	if row := readDesignTurn(t, f, turn); row.Error != designBudgetLine || row.RunID == 0 {
		t.Fatal(row)
	}
	queueDesign(t, f, turn.ChatID, "이어서 논의")
}

func TestDesignRunFailureWritesError(t *testing.T) {
	t.Parallel()
	for _, kind := range []graph.Failure{graph.BudgetExhausted, graph.NoProgress, graph.ProviderUnavailable, graph.ProviderRejected} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			turn := queueDesign(t, f, 0, "질문")
			if kind == graph.BudgetExhausted {
				f.e.deps.Limits.MaxTotalTokens = 1
			}
			f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
				if kind == graph.ProviderUnavailable {
					return codex.Response{}, codex.ErrProviderUnavailable
				}
				if kind == graph.ProviderRejected {
					return codex.Response{Status: "failed", Error: "rejected"}, nil
				}
				return response(toolCall("list_dir", map[string]any{"path": "."})), nil
			})
			f.tick()
			finishDesigner(t, f)
			checkDesignFailure(t, f, turn, kind)
		})
	}
}

func checkDesignFailure(t *testing.T, f *fixture, turn store.DesignTurn, kind graph.Failure) {
	row := readDesignTurn(t, f, turn)
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || len(runs) != 1 || runs[0].Failure != kind {
		t.Fatal(runs, err)
	}
	if kind == graph.BudgetExhausted || kind == graph.NoProgress {
		want := designBudgetLine
		if kind == graph.NoProgress {
			want = "설계자가 답하지 못했습니다 (no_progress)."
		}
		if row.Error != want || row.RunID != runs[0].ID || row.Uncached != runs[0].Usage.Input-runs[0].Usage.CachedInput || row.Output != runs[0].Usage.Output || row.Uncached == 0 || row.Output == 0 {
			t.Fatal(row, runs)
		}
	} else {
		checkDesignRetry(t, f, turn, kind)
	}
}

func checkDesignRetry(t *testing.T, f *fixture, turn store.DesignTurn, kind graph.Failure) {
	row := readDesignTurn(t, f, turn)
	pending, err := f.db.PendingDesignTurn(f.ctx)
	if err != nil || pending == nil || pending.ID != turn.ID || row.Error != "" {
		t.Fatal(row, pending, err)
	}
	if kind == graph.ProviderRejected {
		if !f.e.authPaused {
			t.Fatal("auth not paused")
		}
		return
	}
	f.clock.advance(time.Minute)
	f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "다시 답했습니다"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	if row = readDesignTurn(t, f, turn); row.Answer != "다시 답했습니다" {
		t.Fatal(row)
	}
}

func TestDesignRunTurnCap(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"tokens", "duration", "smaller"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newDesignFixture(t, nil)
			turn := queueDesign(t, f, 0, "상한")
			f.e.deps.Limits.RunTimeout = time.Hour
			a := &attemptState{task: graph.Task{GoalID: store.DesignGoal, ID: store.DesignTask}, stage: "design"}
			if mode == "smaller" {
				f.e.deps.Limits.MaxTotalTokens = 100
				f.e.deps.Limits.MaxRunDuration = time.Minute
			}
			spec, err := f.e.designSpec(f.ctx, a, turn, "packet")
			if err != nil {
				t.Fatal(err)
			}
			tokens, duration := 300000, 30*time.Minute
			if mode == "smaller" {
				tokens, duration = 100, time.Minute
			}
			if spec.Limits.MaxTotalTokens != tokens || spec.Limits.MaxRunDuration != duration {
				t.Fatal(spec.Limits)
			}
			f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
				r := response(toolCall("list_dir", map[string]any{"path": "."}))
				if mode == "duration" {
					f.clock.advance(31 * time.Minute)
				} else {
					r.Usage.Input = tokens + 10
				}
				return r, nil
			})
			f.tick()
			finishDesigner(t, f)
			if row := readDesignTurn(t, f, turn); row.Error != designBudgetLine {
				t.Fatal(row)
			}
		})
	}
}

func TestDesignRunsClosedAtStart(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	turn := queueDesign(t, f, 0, "재시작")
	path := f.e.designTree(turn.ChatID)
	if err := f.git.AddWorktree(f.ctx, path, "", f.base); err != nil {
		t.Fatal(err)
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", Round: 1, Worktree: path, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("old worktree remains", err)
	}
	if row := readDesignTurn(t, f, turn); row.Error != "" || row.Answer != "" {
		t.Fatal(row)
	}
	f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "새 run 답"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	runs, err := f.db.Runs(f.ctx, designRef(), nil)
	if err != nil || len(runs) != 2 {
		t.Fatal(runs, err)
	}
	checkDesignRestartRuns(t, runs, id)
	if row := readDesignTurn(t, f, turn); row.Answer != "새 run 답" || row.RunID != runs[1].ID {
		t.Fatal(row)
	}
}

func checkDesignRestartRuns(t *testing.T, runs []store.Run, id int64) {
	if runs[0].ID != id || runs[0].Status != "interrupted" || runs[0].Failure != graph.Interrupted || runs[1].Round != 2 || runs[1].Status != "succeeded" {
		t.Fatal(runs)
	}
}

func TestDesignRunUsesRepositoryContract(t *testing.T) {
	t.Parallel()
	f := newDesignFixture(t, nil)
	// Resolve from the package's working directory; no operational state is read.
	roles, err := filepath.Abs(filepath.Join("..", "..", "roles"))
	if err != nil {
		t.Fatal(err)
	}
	contract, err := os.ReadFile(filepath.Join(roles, "designer", "agent.md"))
	if err != nil {
		t.Fatal(err)
	}
	// This test exercises the Theora source when no project role overrides it.
	if err := os.RemoveAll(filepath.Join(f.dir, ".theora", "roles", "designer")); err != nil {
		t.Fatal(err)
	}
	f.deps.RoleContractsDir = roles
	f.e = New(f.deps)
	turn := queueDesign(t, f, 0, "저장소 계약")
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n != 0 {
			t.Error("unexpected extra request", n)
		}
		requireText(t, req.Instructions, string(contract), "# Skills", "grill:", "sketch-review:")
		if strings.Contains(req.Instructions, "brainstorm:") {
			t.Error("obsolete skill in designer instructions")
		}
		if len(req.Tools) == 0 || req.Tools[len(req.Tools)-1].Name != "skill" {
			t.Error(req.Tools)
		}
		return response(toolCall("reply", map[string]any{"text": "계약을 읽었습니다"})), nil
	})
	f.tick()
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, turn); row.Answer != "계약을 읽었습니다" || row.Error != "" {
		t.Fatal(row)
	}
}
