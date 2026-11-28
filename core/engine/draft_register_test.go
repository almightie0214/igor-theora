package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"testing/synctest"
)

func TestDraftRegister(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for _, mode := range []string{"success", "changed", "atomic", "duplicate", "update", "update-atomic", "completed", "gate-missing"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) { checkDraftRegistration(t, mode) }))
	}
	for _, mode := range []string{"console-first", "console-reset"} {
		t.Run(mode, fixtureBubble(func(t *testing.T) { checkDraftConsoleFirst(t, mode) }))
	}
	for _, after := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-write", true: "after-write"}[after], fixtureBubble(func(t *testing.T) { checkDraftReset(t, after) }))
	}
	t.Run("update-omitted-dep", fixtureBubble(checkDraftUpdateOmittedDep))
	t.Run("new-empty-tasks-rejected", fixtureBubble(checkDraftNewEmptyTasksRejected))
}

func checkDraftRegistration(t *testing.T, mode string) {
	f := newDesignFixture(t, nil)
	clearSelection(t, f)
	if mode == "gate-missing" {
		f.write("theora.gate.json", gateFile([]string{"theora-missing-gate-cmd"}))
		t.Setenv("PATH", t.TempDir())
	}
	card := draftGoal("draft")
	card["design"] = reviewDraftText
	updating := mode == "update" || mode == "completed" || mode == "update-atomic"
	if updating {
		card["tasks"] = append(card["tasks"].([]any), map[string]any{"title": "Second", "spec": "second work", "touches": []string{"core/"}})
	}
	if mode == "duplicate" {
		g, tasks, edges, err := graph.ParseGoalSpec([]byte(briefJSON(card)))
		designOK(t, err)
		g.Compare = true
		created, _, err := f.db.RegisterGoal(f.ctx, g, tasks, edges)
		designOK(t, err)
		card["id"] = created.ID
	}
	turn := requestDraftReview(t, f, 0, card)
	if updating {
		f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
		designOK(t, f.e.startDesigner(f.ctx))
		finishDesigner(t, f)
		if mode == "completed" {
			_, err := f.db.CloseGoal(f.ctx, "G-2", "finished", "human")
			designOK(t, err)
		}
		tasks, err := f.db.Tasks(f.ctx, "G-2")
		designOK(t, err)
		card["id"], card["title"] = "G-2", "Changed title"
		card["tasks"].([]any)[0].(map[string]any)["id"] = tasks[0].ID
		card["tasks"].([]any)[1].(map[string]any)["id"] = tasks[1].ID
		turn = requestDraftReview(t, f, turn.ChatID, card)
	}
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
		if mode == "changed" {
			_, _, err := f.db.SaveDesignTurnDraft(f.ctx, turn.ChatID, turn.ID, "D-1", []byte(briefJSON(card)), f.clock.Now())
			designOK(t, err)
		}
		return passReview(), nil
	})
	if strings.HasSuffix(mode, "atomic") {
		db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
		designOK(t, err)
		_, err = db.Exec("CREATE TRIGGER reject_draft_link BEFORE UPDATE OF registered_run ON design_drafts BEGIN SELECT RAISE(ABORT,'draft link rejected'); END")
		designOK(t, err)
		designOK(t, db.Close())
	}
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	if checkDraftRefusal(t, f, turn, mode) {
		return
	}
	checkDraftSuccess(t, f, turn, mode)
	_, _, err := f.db.AddDesignTurn(f.ctx, turn.ChatID, store.DesignTurnInput{Text: "keep talking"}, f.clock.Now())
	designOK(t, err)
}

func checkDraftSuccess(t *testing.T, f *fixture, turn store.DesignTurn, mode string) {
	row := readDesignTurn(t, f, turn)
	notice := "Goal G-2를 등록했습니다. 바로 시작합니다. [Goal 확인](/projects)."
	if mode == "update" {
		notice = "Goal G-2를 등록했습니다. [Goal 확인](/projects)."
	}
	if row.Error != "" || !strings.Contains(row.Answer, "PASS") || !strings.HasPrefix(row.Notice, notice) {
		t.Fatal(row)
	}
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	designOK(t, err)
	drafts, err := f.db.DesignDrafts(f.ctx, turn.ChatID)
	designOK(t, err)
	if len(drafts) != 1 || drafts[0].RegisteredRun != run.ID || drafts[0].GoalID != "G-2" || !strings.Contains(run.Result, `"verdict":"pass"`) {
		t.Fatal("Goal registration link missing", drafts, run)
	}
	goal, err := f.db.Goal(f.ctx, "G-2")
	designOK(t, err)
	if mode == "update" {
		tasks, err := f.db.Tasks(f.ctx, "G-2")
		designOK(t, err)
		if goal.Title != "Changed title" || len(tasks) != 3 {
			t.Fatal(goal, tasks)
		}
	}
	checkReviewDelivery(t, f, turn)
	checkRegistrationContext(t, f, turn, row)
}

func requestDraftReview(t *testing.T, f *fixture, chat int64, card map[string]any) store.DesignTurn {
	request := queueDesign(t, f, chat, "register draft")
	existingID := ""
	wantID, _ := card["id"].(string)
	wantTitle, _ := card["title"].(string)
	if chat != 0 {
		drafts, err := f.db.DesignDrafts(f.ctx, request.ChatID)
		designOK(t, err)
		for _, draft := range drafts {
			var body struct{ ID, Title string }
			if json.Unmarshal(draft.Body, &body) != nil {
				continue
			}
			if wantID != "" && (body.ID == wantID || draft.GoalID == wantID) || wantID == "" && wantTitle != "" && body.Title == wantTitle {
				existingID = draft.ID
				break
			}
		}
	}
	draftID, revision, err := f.db.SaveDesignTurnDraft(f.ctx, request.ChatID, request.ID, existingID, []byte(briefJSON(card)), f.clock.Now())
	designOK(t, err)
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	designOK(t, err)
	value := &agent.ReplyResult{Text: "依頼した設計者の回答", DraftAction: &agent.DraftAction{Action: "register", Draft: draftID, Revision: revision}}
	notice, err := f.e.designReplyProposal(f.ctx, request.ChatID, value)
	designOK(t, err)
	if value.DraftAction == nil {
		t.Fatal("proposal blocked", notice)
	}
	designOK(t, f.db.SetDesignRunResult(f.ctx, run, value))
	designOK(t, f.db.AnswerDesignTurnThen(f.ctx, request.ID, run, value.Text, store.DesignTurnMeta{Notice: notice}, f.clock.Now(), &store.DesignTurnNext{Kind: "review", Text: "review"}))
	designOK(t, f.db.FinishRun(f.ctx, run, "succeeded", "", briefJSON(value), f.clock.Now()))
	next, err := f.db.PendingDesignTurns(f.ctx)
	designOK(t, err)
	if len(next) == 0 || next[0].Kind != "review" {
		t.Fatal(next)
	}
	return next[0]
}

func checkDraftReset(t *testing.T, after bool) {
	f := newDesignFixture(t, nil)
	card := draftGoal("draft")
	card["design"] = reviewDraftText
	turn := requestDraftReview(t, f, 0, card)
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design_review", StartedAt: f.clock.Now()})
	designOK(t, err)
	_, err = f.db.ClaimDesignQueue(f.ctx, turn.ChatID, turn.ID, 0, run, f.clock.Now())
	designOK(t, err)
	value := &designReviewResult{Draft: "D-1", Revision: 1, Review: &agent.Review{Verdict: "pass", Summary: "Verified diff"}}
	designOK(t, f.db.SetDesignRunResult(f.ctx, run, value))
	if after {
		_, _, err := f.db.BeginDesignReviewRegistration(f.ctx, turn.ChatID, turn.ID, run, 1, "D-1", store.DesignTurnMeta{}, f.clock.Now())
		designOK(t, err)
	}
	// Matching content without this run's marker must not be treated as registration.
	if !after {
		g, tasks, edges, err := graph.ParseGoalSpec([]byte(briefJSON(card)))
		designOK(t, err)
		designOK(t, f.db.AddGoal(f.ctx, g, tasks, edges))
	}
	designOK(t, f.e.resetDesigner(f.ctx))
	row := readDesignTurn(t, f, turn)
	want := "등록 결과를 확인하지 못해"
	if after {
		want = "Goal G-2 등록을 재시작 뒤 확인했습니다."
	}
	if !strings.Contains(row.Notice, want) || row.Answer != "설계 검토 r1: PASS. Verified diff\n\n지적 없이 PASS" || row.Error != "" {
		t.Fatal(row)
	}
	checkReviewDelivery(t, f, turn)
}

func checkDraftConsoleFirst(t *testing.T, mode string) {
	f := newDesignFixture(t, nil)
	chat, passRun := passedDraft(t, f)
	turn := queueDraftRegister(t, f, chat, 1)
	a, err := f.e.openDesignTurn(f.ctx, turn)
	designOK(t, err)
	_, err = f.db.ClaimDesignQueue(f.ctx, chat, turn.ID, 0, a.runID, f.clock.Now())
	designOK(t, err)
	meta, err := f.e.runDesignReview(f.ctx, a, turn)
	designOK(t, err)
	value := a.result.(*designReviewResult)
	if value.Reused != passRun {
		t.Fatal(value)
	}
	// Console commits after reuse was chosen, before this run publishes its result.
	_, _, err = f.db.RegisterReadyDesign(f.ctx, chat, "D-1", 1, f.clock.Now())
	designOK(t, err)
	// A visible change after console registration detects any second Goal write.
	card := draftGoal("G-2")
	card["title"], card["design"] = "Console wins", reviewDraftText
	_, err = f.db.UpdateGoal(f.ctx, []byte(briefJSON(map[string]any{"id": "G-2", "goal": map[string]any{"title": card["title"], "design": card["design"]}})), "human")
	designOK(t, err)
	designOK(t, f.db.SetDesignRunResult(f.ctx, a.runID, value))
	want := "r1은 이미 등록했습니다 (Goal G-2)."
	if mode == "console-reset" {
		f.e = New(f.deps)
		designOK(t, f.e.resetDesigner(f.ctx))
		want = "Goal G-2 등록을 재시작 뒤 확인했습니다."
	} else {
		designOK(t, f.e.finishDesignTurn(f.ctx, turn, a.runID, value, meta, nil))
		designOK(t, f.db.FinishRun(f.ctx, a.runID, "succeeded", "", briefJSON(value), f.clock.Now()))
	}
	row := readDesignTurn(t, f, turn)
	if row.Error != "" || !strings.Contains(row.Notice, want) || !strings.Contains(row.Answer, "재사용") {
		t.Fatal(row)
	}
	goal, err := f.db.Goal(f.ctx, "G-2")
	designOK(t, err)
	drafts, err := f.db.DesignDrafts(f.ctx, chat)
	designOK(t, err)
	if goal.Title != "Console wins" || drafts[0].RegisteredRun != passRun || f.provider.count("/reviewer") != 1 {
		t.Fatal("second registration wrote the Goal", goal, drafts)
	}
	checkReviewDelivery(t, f, turn)
}

func caseDesignRegisterReadFailure(t *testing.T) {
	synctest.Test(t, bubblecaseDesignRegisterReadFailure)
}

func bubblecaseDesignRegisterReadFailure(t *testing.T) {

	f := newDesignFixture(t, nil)
	chat, passRun := passedDraft(t, f)
	turn := queueDraftRegister(t, f, chat, 1)
	// Corrupt the saved PASS after admission so the reuse readiness query fails, not the earlier proposal validation or draft read.
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	designOK(t, err)
	var saved string
	designOK(t, db.QueryRowContext(f.ctx, `SELECT result FROM runs WHERE id=?`, passRun).Scan(&saved))
	defer func() {
		_, err := db.ExecContext(f.waitCtx, `UPDATE runs SET result=? WHERE id=?`, saved, passRun)
		designOK(t, err)
		designOK(t, db.Close())
	}()
	_, err = db.ExecContext(f.ctx, `UPDATE runs SET result='not json' WHERE id=?`, passRun)
	designOK(t, err)
	if _, err := f.db.DesignReady(f.ctx); err == nil {
		t.Fatal("readiness query did not fail")
	}
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	row := readDesignTurn(t, f, turn)
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	designOK(t, err)
	if row.Error != "검토자가 답하지 못했습니다 (internal_error)." || row.Answer != "" || run.Status != "failed" || run.Failure != graph.InternalError {
		t.Fatal("read failure did not close the review", row, run)
	}
	if f.provider.count("/reviewer") != 1 {
		t.Fatal("read failure called the reviewer")
	}
	checkDesignReviewUnregistered(t, f, chat)
	pending, err := f.db.PendingDesignTurns(f.ctx)
	if err != nil || len(pending) != 0 {
		t.Fatal("failed review remained executable", pending, err)
	}
}

func TestDraftReviewHistory(t *testing.T) { synctest.Test(t, bubbleTestDraftReviewHistory) }

func bubbleTestDraftReviewHistory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	f := newDesignFixture(t, nil)
	card := draftGoal("a")
	card["design"] = reviewDraftText
	turn := requestDraftReview(t, f, 0, card)
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return designReviewResponse(), nil })
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	next, err := f.db.PendingDesignTurns(f.ctx)
	designOK(t, err)
	designOK(t, f.db.StopDesignTurn(f.ctx, next[0].ChatID, next[0].ID, f.clock.Now()))
	card = draftGoal("b")
	card["design"] = "B design"
	other := requestDraftReview(t, f, turn.ChatID, card)
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if strings.Contains(req.Items[0].Text, "# Prior findings") || !strings.Contains(req.Items[0].Text, "초안 D-2 r1") || !strings.Contains(req.Items[0].Text, "B design") {
			t.Error(req.Items[0].Text)
		}
		return passReview(), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, other); row.Error != "" || !strings.Contains(row.Notice, "Goal G-2를 등록했습니다") {
		t.Fatal(row)
	}
	drafts, err := f.db.DesignDrafts(f.ctx, turn.ChatID)
	designOK(t, err)
	data, _ := json.Marshal(drafts)
	if len(drafts) != 2 || drafts[0].GoalID != "" || drafts[1].GoalID != "G-2" {
		t.Fatal(string(data))
	}
	card = draftGoal("a")
	card["design"] = "A revised design"
	last := requestDraftReview(t, f, turn.ChatID, card)
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if !strings.Contains(req.Items[0].Text, "# Prior findings") {
			t.Error("A lost its findings", req.Items)
		}
		r := response(toolCall("submit_review", agent.Review{Verdict: "pass", Summary: "Verified changes", Findings: []agent.Finding{}, Prior: []agent.PriorFinding{{Finding: 1, Resolved: true, Reason: "fixed result"}, {Finding: 2, Resolved: true, Reason: "added explanation"}}}))
		r.Provider, r.Model = req.Provider, req.Model
		return r, nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	if row := readDesignTurn(t, f, last); row.Error != "" || !strings.Contains(row.Notice, "Goal G-3를 등록했습니다") {
		t.Fatal(row)
	}
	drafts, err = f.db.DesignDrafts(f.ctx, turn.ChatID)
	designOK(t, err)
	if drafts[0].GoalID != "G-3" || drafts[0].Revision != 2 || drafts[1].GoalID != "G-2" || drafts[1].Revision != 1 {
		t.Fatal(drafts)
	}
}

func checkDraftRefusal(t *testing.T, f *fixture, turn store.DesignTurn, mode string) bool {
	row := readDesignTurn(t, f, turn)
	if mode == "gate-missing" {
		checkDraftGateRefusal(t, f, turn)
		return true
	}
	if strings.HasSuffix(mode, "atomic") {
		checkDraftAtomic(t, f, turn, mode)
		return true
	}
	if mode == "changed" {
		if row.Error == "" || row.Notice == "" {
			t.Fatal(row)
		}
		if _, err := f.db.Goal(f.ctx, "G-2"); !errors.Is(err, store.ErrGoalNotFound) {
			t.Fatal(err)
		}
		return true
	}
	if mode == "duplicate" || mode == "completed" {
		if row.Notice == "" {
			t.Fatal(row)
		}
		if mode == "completed" {
			goal, err := f.db.Goal(f.ctx, "G-2")
			designOK(t, err)
			if !strings.Contains(row.Notice, "goal_completed") || goal.Title == "Changed title" {
				t.Fatal(row, goal)
			}
		}
		drafts, err := f.db.DesignDrafts(f.ctx, turn.ChatID)
		designOK(t, err)
		if mode == "duplicate" && drafts[0].RegisteredRun != 0 {
			t.Fatal(drafts)
		}
		return true
	}
	return false
}

func checkDraftGateRefusal(t *testing.T, f *fixture, turn store.DesignTurn) {
	row := readDesignTurn(t, f, turn)
	if row.Error != "" || !strings.Contains(row.Answer, "PASS") {
		t.Fatal("review did not pass", row)
	}
	requireText(t, row.Notice, "Goal을 등록하지 못했습니다:", "theora-missing-gate-cmd", "등록 전에 gate를 고친다")
	checkDesignReviewUnregistered(t, f, turn.ChatID)
	drafts, err := f.db.DesignDrafts(f.ctx, turn.ChatID)
	designOK(t, err)
	if len(drafts) != 1 || drafts[0].RegisteredRun != 0 || drafts[0].GoalID != "" {
		t.Fatal("refused gate left registration markers", drafts)
	}
	selections, err := f.db.TaskSelections(f.ctx)
	designOK(t, err)
	for key, state := range selections {
		if state.Selected {
			t.Fatal("refused gate selected execution", key, state)
		}
	}
}

func checkDraftAtomic(t *testing.T, f *fixture, turn store.DesignTurn, mode string) {
	row := readDesignTurn(t, f, turn)
	if !strings.Contains(row.Notice, "draft link rejected") {
		t.Fatal(row)
	}
	goal, err := f.db.Goal(f.ctx, "G-2")
	if mode == "atomic" && !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatal("partial Goal", goal, err)
	}
	if mode == "update-atomic" && (err != nil || goal.Title == "Changed title") {
		t.Fatal("partial update", goal, err)
	}
	drafts, err := f.db.DesignDrafts(f.ctx, turn.ChatID)
	designOK(t, err)
	if drafts[0].RegisteredRun == row.RunID {
		t.Fatal("partial link", drafts)
	}
}

func TestDraftNumberLifecycle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	synctest.Test(t, bubbleTestDraftNumberLifecycle)
}

func bubbleTestDraftNumberLifecycle(t *testing.T) {
	f := newDesignFixture(t, nil)
	clearSelection(t, f)
	chat, _, err := f.db.AddDesignTurn(f.ctx, 0, store.DesignTurnInput{
		Text: "두 초안을 만들고 D-1을 검토해 주세요", AcceptsChoices: true,
		Model: `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`,
	}, f.clock.Now())
	designOK(t, err)
	outputs := runDraftLifecycleCreate(t, f)
	checkDraftLifecycleOutputs(t, outputs)
	drafts, err := f.db.DesignDrafts(f.ctx, chat)
	designOK(t, err)
	if len(drafts) != 2 || drafts[0].ID != "D-1" || drafts[0].Seq != 1 || drafts[0].Revision != 2 || drafts[1].ID != "D-2" || drafts[1].Seq != 2 || drafts[1].Revision != 1 {
		t.Fatalf("drafts after create/edit = %+v", drafts)
	}
	reviewD1 := reviewDraftLifecycleTurn(t, f, "초안 D-1 r2", "첫 번째 수정본")
	checkRegisterCardPending(t, f, reviewD1, true)
	_, _, err = f.db.AddDesignTurn(f.ctx, chat, store.DesignTurnInput{
		Text: "D-2도 검토해 주세요", AcceptsChoices: true,
		Model: `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`,
	}, f.clock.Now())
	designOK(t, err)
	f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "D-2 검토 요청", "draft_action": &agent.DraftAction{Action: "review", Draft: "D-2", Revision: 1}})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	reviewD2 := reviewDraftLifecycleTurn(t, f, "초안 D-2 r1", "둘째 설계 본문")
	rowD2 := readDesignTurn(t, f, reviewD2)
	cardD2, err := agent.ParseDesignChoice(rowD2.Decision)
	designOK(t, err)
	if cardD2.Kind != "register" || len(cardD2.Questions) != 1 || !strings.Contains(cardD2.Questions[0].Title, "D-2") {
		t.Fatalf("D-2 register card = %+v", cardD2)
	}
	checkDraftLifecycleRegistrations(t, f, chat, reviewD2.ID)
}

func runDraftLifecycleCreate(t *testing.T, f *fixture) []string {
	var all []string
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			for i := len(req.Items) - 1; i >= 0; i-- {
				if req.Items[i].Kind == "function_call_output" {
					all = append(all, req.Items[i].Output)
					break
				}
			}
		}
		calls := []map[string]any{
			{"design": "첫 번째 원문", "goal": draftGoal("goal-a")},
			{"design": "둘째 설계 본문", "goal": draftGoal("goal-b")},
			{"edits": []any{map[string]string{"old": "원문", "new": "누락"}}},
			{"id": "goal-a", "edits": []any{map[string]string{"old": "원문", "new": "거부"}}},
			{"id": "D-9", "edits": []any{map[string]string{"old": "원문", "new": "없음"}}},
			{"id": "D-1", "edits": []any{map[string]string{"old": "첫 번째 원문", "new": "첫 번째 수정본"}}},
		}
		if n < len(calls) {
			return response(toolCall("save_draft", calls[n])), nil
		}
		return response(toolCall("reply", map[string]any{"text": "D-1 검토 요청", "draft_action": &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 2}})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	return all
}

func checkDraftLifecycleOutputs(t *testing.T, outputs []string) {
	if len(outputs) != 6 {
		t.Fatalf("save_draft outputs = %v", outputs)
	}
	if !strings.HasPrefix(outputs[0], "saved D-1 revision 1: goal-a") || !strings.HasPrefix(outputs[1], "saved D-2 revision 1: goal-b") {
		t.Fatalf("create outputs = %v", outputs[:2])
	}
	for i := 2; i <= 4; i++ {
		if !strings.HasPrefix(outputs[i], "tool_error:") {
			t.Fatalf("invalid save %d accepted: %q", i, outputs[i])
		}
	}
	if !strings.HasPrefix(outputs[5], "saved D-1 revision 2: goal-a") {
		t.Fatalf("edit output = %q", outputs[5])
	}
}

func reviewDraftLifecycleTurn(t *testing.T, f *fixture, header, body string) store.DesignTurn {
	pending, err := f.db.PendingDesignTurns(f.ctx)
	designOK(t, err)
	if len(pending) != 1 || pending[0].Kind != "review" {
		t.Fatalf("pending review = %+v", pending)
	}
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, header, body)
		return passReview(), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	return pending[0]
}

func checkDraftLifecycleRegistrations(t *testing.T, f *fixture, chat, d2ReviewTurn int64) {
	ready, err := f.db.DesignReady(f.ctx)
	designOK(t, err)
	if len(ready) != 2 || ready[0].ID != "D-1" || ready[0].Revision != 2 || ready[1].ID != "D-2" || ready[1].Revision != 1 {
		t.Fatalf("ready drafts = %+v", ready)
	}
	checkDraftLifecycleCardRegister(t, f, chat, d2ReviewTurn)
	checkDraftLifecycleButtonRegister(t, f, chat)
	drafts, err := f.db.DesignDrafts(f.ctx, chat)
	designOK(t, err)
	if len(drafts) != 2 || drafts[0].GoalID != "G-3" || drafts[0].RegisteredRevision != 2 || drafts[1].GoalID != "G-2" || drafts[1].RegisteredRevision != 1 {
		t.Fatalf("registered drafts = %+v", drafts)
	}
	ready, err = f.db.DesignReady(f.ctx)
	designOK(t, err)
	if len(ready) != 0 {
		t.Fatalf("remaining ready drafts = %+v", ready)
	}
}

func checkDraftLifecycleCardRegister(t *testing.T, f *fixture, chat, d2ReviewTurn int64) {
	_, err := f.db.AnswerDesignChoice(f.ctx, chat, d2ReviewTurn, []store.DesignAnswer{{OptionID: "go"}}, store.DesignTurnInput{RequestID: "reg-d2"}, f.clock.Now())
	designOK(t, err)
	if _, err := f.db.Goal(f.ctx, "G-2"); err != nil {
		t.Fatalf("G-2 missing: %v", err)
	}
	if _, err := f.db.AnswerDesignChoice(f.ctx, chat, d2ReviewTurn, []store.DesignAnswer{{OptionID: "go"}}, store.DesignTurnInput{RequestID: "reg-d2-dup"}, f.clock.Now()); !errors.Is(err, store.ErrDesignChoiceStale) {
		t.Fatalf("duplicate card registration = %v", err)
	}
	if _, _, err := f.db.RegisterReadyDesign(f.ctx, chat, "D-2", 1, f.clock.Now()); !errors.Is(err, store.ErrDesignNotReady) {
		t.Fatalf("duplicate D-2 button registration = %v", err)
	}
}

func checkDraftLifecycleButtonRegister(t *testing.T, f *fixture, chat int64) {
	goalID, _, err := f.db.RegisterReadyDesign(f.ctx, chat, "D-1", 2, f.clock.Now())
	designOK(t, err)
	if goalID != "G-3" {
		t.Fatalf("D-1 goalID = %q", goalID)
	}
	if _, err := f.db.Goal(f.ctx, "G-3"); err != nil {
		t.Fatalf("G-3 missing: %v", err)
	}
	if _, _, err := f.db.RegisterReadyDesign(f.ctx, chat, "D-1", 2, f.clock.Now()); !errors.Is(err, store.ErrDesignNotReady) {
		t.Fatalf("duplicate D-1 button registration = %v", err)
	}
}

func checkDraftUpdateOmittedDep(t *testing.T) {
	f := newDesignFixture(t, nil)
	clearSelection(t, f)
	g, ts, es, err := graph.ParseNewGoalSpec([]byte(`{"title":"목표","spec":"s","tasks":[{"title":"기존 작업","spec":"s","touches":["core/a.go"]}]}`))
	designOK(t, err)
	created, assigned, err := f.db.RegisterGoal(f.ctx, g, ts, es)
	designOK(t, err)
	turn := queueDesign(t, f, 0, created.ID+"에 "+assigned[0].ID+" 선행 신규 작업을 추가해 주세요")
	outputs := runDraftOmittedDepFlow(t, f, created.ID, assigned[0].ID)
	checkDraftOmittedDepOutputs(t, outputs, created.ID)
	checkDraftOmittedDepRegistered(t, f, turn.ChatID, created.ID, assigned[0].ID)
}

func runDraftOmittedDepFlow(t *testing.T, f *fixture, goalID, baseTaskID string) []string {
	t.Helper()
	var outputs []string
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			for i := len(req.Items) - 1; i >= 0; i-- {
				if req.Items[i].Kind == "function_call_output" {
					outputs = append(outputs, req.Items[i].Output)
					break
				}
			}
		}
		calls := []map[string]any{
			{
				"design": "초기 설계",
				"goal": map[string]any{
					"id": goalID, "title": "목표", "spec": "s",
					"tasks": []any{map[string]any{"title": "추가 작업", "spec": "s", "touches": []string{"core/b.go"}, "deps": []string{"T-99"}}},
				},
			},
			{
				"id": "D-1", "design": "수정 설계 본문",
				"goal": map[string]any{
					"id": goalID, "title": "목표", "spec": "s",
					"tasks": []any{map[string]any{"title": "추가 작업", "spec": "s", "touches": []string{"core/b.go"}, "deps": []string{baseTaskID}}},
				},
			},
			{
				"id":    "D-1",
				"edits": []any{map[string]string{"old": "수정 설계 본문", "new": "검토용 설계 본문"}},
			},
		}
		if n < len(calls) {
			return response(toolCall("save_draft", calls[n])), nil
		}
		return response(toolCall("reply", map[string]any{
			"text":         "등록 요청",
			"draft_action": &agent.DraftAction{Action: "register", Draft: "D-1", Revision: 3},
		})), nil
	})
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "초안 D-1 r3", "검토용 설계 본문", `"`+baseTaskID+`"`)
		return passReview(), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	return outputs
}

func checkDraftOmittedDepOutputs(t *testing.T, outputs []string, goalID string) {
	t.Helper()
	if len(outputs) != 3 {
		t.Fatalf("save_draft outputs = %v", outputs)
	}
	if !strings.Contains(outputs[0], "warning: dependency "+goalID+"/T-99 is not registered") {
		t.Fatalf("missing unregistered omitted dep warning: %q", outputs[0])
	}
	if strings.Contains(outputs[1], "is not registered") || !strings.HasPrefix(outputs[1], "saved D-1 revision 2:") {
		t.Fatalf("unexpected revision 2 output: %q", outputs[1])
	}
	if !strings.HasPrefix(outputs[2], "saved D-1 revision 3:") {
		t.Fatalf("unexpected revision 3 output: %q", outputs[2])
	}
}

func checkDraftOmittedDepRegistered(t *testing.T, f *fixture, chat int64, goalID, baseTaskID string) {
	t.Helper()
	tasks, err := f.db.Tasks(f.ctx, goalID)
	designOK(t, err)
	if len(tasks) != 3 || tasks[0].ID != baseTaskID || !tasks[2].GoalReview {
		t.Fatalf("tasks after omitted-dep registration: %+v", tasks)
	}
	edges, err := f.db.Edges(f.ctx, goalID)
	designOK(t, err)
	found := false
	for _, edge := range edges {
		if edge.FromGoal == goalID && edge.From == baseTaskID && edge.To == tasks[1].ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing edge %s/%s -> %s/%s in %+v", goalID, baseTaskID, goalID, tasks[1].ID, edges)
	}
	drafts, err := f.db.DesignDrafts(f.ctx, chat)
	designOK(t, err)
	if len(drafts) != 1 || drafts[0].GoalID != goalID || drafts[0].RegisteredRevision != 3 {
		t.Fatalf("registered draft = %+v", drafts)
	}
}

func checkDraftNewEmptyTasksRejected(t *testing.T) {
	f := newDesignFixture(t, nil)
	clearSelection(t, f)
	turn := queueDesign(t, f, 0, "빈 Task 초안을 저장해 주세요")
	var outputs []string
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n > 0 {
			for i := len(req.Items) - 1; i >= 0; i-- {
				if req.Items[i].Kind == "function_call_output" {
					outputs = append(outputs, req.Items[i].Output)
					break
				}
			}
		}
		calls := []map[string]any{
			{"design": "설계", "goal": map[string]any{"title": "새 목표", "spec": "구현할 결과", "tasks": []any{}}},
			{"design": "설계", "goal": map[string]any{"title": "새 목표", "spec": "구현할 결과"}},
		}
		if n < len(calls) {
			return response(toolCall("save_draft", calls[n])), nil
		}
		return response(toolCall("reply", map[string]any{"text": "거부됨"})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	if len(outputs) != 2 {
		t.Fatalf("save_draft outputs = %v", outputs)
	}
	for i, out := range outputs {
		if !strings.HasPrefix(out, "tool_error:") || !strings.Contains(out, "tasks_required") {
			t.Fatalf("empty-tasks save_draft[%d] = %q, want tasks_required tool_error", i, out)
		}
	}
	drafts, err := f.db.DesignDrafts(f.ctx, turn.ChatID)
	designOK(t, err)
	if len(drafts) != 0 {
		t.Fatalf("rejected empty-tasks draft was persisted: %+v", drafts)
	}
}
