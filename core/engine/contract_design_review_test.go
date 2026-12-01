package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
	"maps"
	"strings"
	"testing"
	"testing/synctest"
)

func caseDesignReviewChanges(t *testing.T) {
	t.Run("read cards", fixtureBubble(checkDesignReadCardsReview))
	t.Run("changes", fixtureBubble(bubbleCaseDesignReviewChanges))
}

func caseDesignListReads(t *testing.T) {
	baseline := make(map[string]map[string]int64)
	for _, count := range []int{1, 10} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := designListFixture(t, count)
				read := installReadCounters(t, f, "goals", "tasks", "task_edges")
				for _, name := range []string{"review", "warnings", "goals"} {
					read()
					checkDesignListRead(t, f, name, count)
					got := read()
					t.Logf("%s with %d Goals: %v", name, count, got)
					if count == 1 {
						baseline[name] = got
					} else if !maps.Equal(got, baseline[name]) {
						t.Errorf("%s reads grew: one Goal %v, ten Goals %v", name, baseline[name], got)
					}
					if got["goals"] == 0 || got["tasks"] == 0 || name == "review" && got["task_edges"] == 0 {
						t.Fatalf("%s counters did not observe required tables: %v", name, got)
					}
				}
			})
		})
	}
}

func designListFixture(t *testing.T, count int) *fixture {
	tasks := []graph.Task{
		{ID: "T-1", Touches: []string{"elsewhere/"}, Allowed: []string{"core/engine/"}},
		{ID: "T-2", Touches: []string{"elsewhere/"}},
		{ID: "T-3"}, {ID: "T-4", Touches: []string{"core/engine/"}},
	}
	edges := []graph.Edge{{From: "T-4", To: "T-1"}, {From: "T-1", To: "T-2"}}
	f := newFixture(t, tasks, edges, "goals", "tasks", "task_edges")
	finishDesignTask(f, "G-1", "T-4", f.base)
	for i := 2; i <= count; i++ {
		rows := []graph.Task{
			{ID: "1", Title: "T-1", Spec: "Implement T-1", Status: graph.Pending, Touches: []string{"elsewhere/"}, Allowed: []string{"core/engine/"}},
			{ID: "2", Title: "T-2", Spec: "Implement T-2", Status: graph.Pending, Touches: []string{"elsewhere/"}},
			{ID: "3", Title: "T-3", Spec: "Implement T-3", Status: graph.Pending},
			{ID: "4", Title: "T-4", Spec: "Implement T-4", Status: graph.Pending, Touches: []string{"core/engine/"}},
		}
		deps := []graph.Edge{{From: "4", To: "1"}, {From: "1", To: "2"}}
		created, assigned, err := f.db.RegisterGoal(f.ctx, graph.Goal{Title: "Fixture", Spec: "Goal body"}, rows, deps)
		designOK(t, err)
		finishDesignTask(f, created.ID, assigned[3].ID, f.base)
	}
	return f
}

func checkDesignListRead(t *testing.T, f *fixture, name string, count int) {
	var out strings.Builder
	switch name {
	case "review":
		designOK(t, f.e.designReviewTasks(f.ctx, &out, []string{"core/engine/"}))
		requireText(t, out.String(), "Implement T-1", "Implement T-3", "deps [G-1/T-4]", "allowed [core/engine/]")
		if strings.Contains(out.String(), "Implement T-2") || strings.Contains(out.String(), "Implement T-4") {
			t.Fatal("review included a hidden or completed body", out.String())
		}
	case "warnings":
		edges := []graph.Edge{{GoalID: "", FromGoal: "G-1", From: "T-1", To: "1"}, {GoalID: "", FromGoal: "G-1", From: "T-999", To: "1"}}
		warning, err := f.e.designWarnings(f.ctx, 0, graph.Goal{}, nil, edges)
		designOK(t, err)
		if warning != "\nwarning: dependency G-1/T-999 is not registered" {
			t.Fatal(warning)
		}
	case "goals":
		_, err := f.e.designGoals(f.ctx, &out, "#", "")
		designOK(t, err)
		requireText(t, out.String(), "G-1 (Fixture)", fmt.Sprintf("G-%d (Fixture)", count), "T-4:done", "T-1:pending")
	}
}

func bubbleCaseDesignReviewChanges(t *testing.T) {

	f := newDesignFixture(t, nil)
	addReviewOpenTasks(t, f)
	rel := seedDesignRelated(t, f)
	chat := addReviewUserAttachment(t, f)
	turn := queueDesignReview(t, f, chat, &agent.DraftAction{Action: "register", Draft: "D-1", Revision: 1}, rel.done, rel.closed)
	other := draftGoal("other-draft")
	other["related_goals"] = []string{rel.unrelated}
	_, _, err := f.db.SaveDesignTurnDraft(f.ctx, chat, turn.ID, "", []byte(briefJSON(other)), f.clock.Now())
	designOK(t, err)
	before := designWorkSnapshot(t, f)
	packet := make(chan string, 1)
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		checkDesignReviewRequest(t, req)
		packet <- req.Items[0].Text
		return designReviewResponse(), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	text := awaitSignal(t, f.waitCtx, packet)
	checkReviewPacket(t, text)
	checkDesignRelatedSection(t, f, rel, designRelatedSection(text, "draft"), rel.done, rel.closed)
	if designWorkSnapshot(t, f) != before {
		t.Fatal("review context read changed registered work")
	}
	checkReviewQuestionAbsent(t, f, chat)
	checkDesignReviewChanges(t, f, turn)
	checkDesignReviewRun(t, f, turn.ChatID)
	checkDesignReviewUnregistered(t, f, turn.ChatID)
}

func checkDesignReviewChanges(t *testing.T, f *fixture, turn store.DesignTurn) {
	row := readDesignTurn(t, f, turn)
	body := "1. [blocking] design.md:12 — 結果を 訂正\n   - **규칙**: 設計は ユーザーの決定に従う\n   - **근거**: ユーザーの決定と 異なる 確認した 内容\n   - **경위**: この設計で 実装する\n   - **제안**: 決定に 従う\n2. [minor] card.json — 説明を追加\n   - **근거**: 情報が不足\n\n**검토 요약**: 直してください"
	if row.Answer != "설계 검토 r1: 수정 요청 — blocking 1, minor 1\n\n"+body || row.Error != "" || row.AnsweredModel != "codex/reviewer" || row.ContextWindow != 166667 {
		t.Fatal(row)
	}
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	designOK(t, err)
	next, err := f.db.PendingDesignTurns(f.ctx)
	if err != nil || len(next) == 0 || next[0].Kind != "revise" || next[0].Text != designRevisePrompt("register", 1, run.ID, body) {
		t.Fatal(next, err)
	}
}

func caseDesignReviewChangesPriorTable(t *testing.T) {
	synctest.Test(t, bubbleCaseDesignReviewChangesPriorTable)
}

func bubbleCaseDesignReviewChangesPriorTable(t *testing.T) {
	f := newDesignFixture(t, nil)
	chat := seedDesignTablePrior(t, f)
	prior := queueDesignReview(t, f, chat, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 3})
	storeDesignTableRound(t, f, prior, designReviewResult{Draft: "D-1", Revision: 3, Review: &agent.Review{Verdict: "changes_requested", Findings: []agent.Finding{
		{Severity: "blocking", Summary: "조건|가정\r\n수정"}, {Severity: "blocking", Summary: "새 예외"}, {Severity: "minor", Summary: "설명 보완"}, {Severity: "blocking", Summary: "남은 조건"},
	}}}, true)
	seedDesignOtherRounds(t, f, chat)
	turn := queueDesignReview(t, f, chat, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 4})
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		requireText(t, requestText(req), "# Prior findings", "조건|가정", "남은 조건", "Prior findings and dispositions", "증상만 막음")
		return response(toolCall("submit_review", agent.Review{
			Verdict: "changes_requested", Summary: "재검토 결과",
			Findings: []agent.Finding{{Severity: "blocking", File: "design.md", Summary: "재지적", Rule: "결정 준수", Reason: "위반 잔존", Trigger: "설계대로 구현", Reraises: 4}},
			Prior: []agent.PriorFinding{
				{Finding: 3, Resolved: true, Reason: "설명\r보완"},
				{Finding: 1, Resolved: true, Reason: "방식|변경\r\n완료"},
				{Finding: 4, Resolved: false, Reason: "여전히|위반\n남음"},
				{Finding: 2, Resolved: true, Reason: "예외\n추가"},
			},
		})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	body := "1. [blocking] design.md — 재지적\n" +
		"   - **규칙**: 결정 준수\n   - **근거**: 위반 잔존\n   - **경위**: 설계대로 구현\n\n" +
		"**이전 지적 판정**\n\n" +
		"| 지적 | 심각도 | 내용 | 대응 | 결과 |\n| --- | --- | --- | --- | --- |\n" +
		"| r3-1 | blocking | 조건\\|가정 수정 | 방식\\|변경 완료 | 해결 |\n" +
		"| r3-2 | blocking | 새 예외 | 예외 추가 | 해결 |\n" +
		"| r3-3 | minor | 설명 보완 | 설명 보완 | 해결 |\n" +
		"| r3-4 | blocking | 남은 조건 | 여전히\\|위반 남음 | 미해결 (r4-1 재지적) |\n\n" +
		"**검토 요약**: 재검토 결과"
	row := readDesignTurn(t, f, turn)
	if row.Answer != "설계 검토 r4: 수정 요청 — blocking 1, minor 0\n\n"+body || row.Error != "" {
		t.Fatal(row)
	}
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	designOK(t, err)
	next, err := f.db.PendingDesignTurns(f.ctx)
	if err != nil || len(next) == 0 || next[0].Kind != "revise" || next[0].Text != designRevisePrompt("review", 4, run.ID, body) {
		t.Fatal(next, err)
	}
	checkDesignReviewUnregistered(t, f, chat)
}

func checkDesignReviewRun(t *testing.T, f *fixture, chat int64) {
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	if err != nil || run.Attempt != 0 || run.Round != 1 || run.Status != "succeeded" || run.BaseCommit != f.base || run.Worktree != "" || runUsage(t, f, run.ID).Input != 5 {
		t.Fatal(run, err)
	}
	var result designReviewResult
	if err := json.Unmarshal([]byte(run.Result), &result); err != nil || result.Revision != 1 || result.Draft != "D-1" || result.Review == nil || len(result.Review.Findings) != 2 {
		t.Fatal(result, err)
	}
}

func checkDesignReviewUnregistered(t *testing.T, f *fixture, chatID int64) {
	chat, _, err := f.db.DesignChat(f.ctx, chatID)
	if err != nil || chat.GoalID != "" || chat.RegisteringRevision != nil {
		t.Fatal(chat, err)
	}
	if _, err := f.db.Goal(f.ctx, "draft"); !errors.Is(err, store.ErrGoalNotFound) {
		t.Fatal(err)
	}
}

func addReviewUserAttachment(t *testing.T, f *fixture) int64 {
	chat, turn, err := f.db.AddDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "最初の決定", Model: `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`, AcceptsChoices: true, Attachments: []store.DesignAttachment{{Name: "decision.txt", Mime: "text/plain", Data: []byte("PRIVATE-ATTACHMENT-BODY")}}}, f.clock.Now())
	designOK(t, err)
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	designOK(t, err)
	card := []byte(`{"questions":[{"title":"실행 방식을 고릅니다","description":"질문 설명","options":[{"id":"a","label":"차례대로 진행"},{"id":"b","label":"먼저 물어보기"}],"recommended":"a"}]}`)
	designOK(t, f.db.AnswerDesignTurn(f.ctx, turn, run, "OLD-DESIGNER-ANSWER", store.DesignTurnMeta{Decision: card}, f.clock.Now()))
	designOK(t, f.db.FinishRun(f.ctx, run, "succeeded", "", "null", f.clock.Now()))
	answer, err := f.db.AnswerDesignChoice(f.ctx, chat, turn, []store.DesignAnswer{{OptionID: "a"}}, store.DesignTurnInput{RequestID: "review-choice"}, f.clock.Now())
	designOK(t, err)
	run, err = f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	designOK(t, err)
	designOK(t, f.db.AnswerDesignTurn(f.ctx, answer.ID, run, "CHOICE-DESIGNER-ANSWER", store.DesignTurnMeta{}, f.clock.Now()))
	designOK(t, f.db.FinishRun(f.ctx, run, "succeeded", "", "null", f.clock.Now()))
	return chat
}

func addReviewOpenTasks(t *testing.T, f *fixture) {
	for i := 0; i < 42; i++ {
		title := fmt.Sprintf("open-%d", i)
		tasks := []graph.Task{{ID: "1", Title: "独立作業", Spec: "NONOVERLAP-SPEC", Touches: []string{"elsewhere/"}, Allowed: []string{"elsewhere/"}}}
		var edges []graph.Edge
		if i == 1 {
			tasks[0].Allowed, tasks[0].Spec = []string{"core/eng"}, "NAME-PREFIX-SPEC"
		}
		if i == 0 {
			tasks = []graph.Task{
				{ID: "1", Title: "競合作業", Spec: "OVERLAP-SPEC", Touches: []string{"elsewhere/"}, Allowed: []string{`core\engine\`}},
				{ID: "2", Title: "全体作業", Spec: "EMPTY-TOUCHES-SPEC"},
			}
			edges = []graph.Edge{{From: "1", To: "2"}}
		}
		for j := range tasks {
			tasks[j].Status = graph.Pending
		}
		designOK(t, f.db.AddGoal(f.ctx, graph.Goal{Title: title, Spec: "goal"}, tasks, edges))
	}
}

func checkDesignReviewRequest(t *testing.T, req codex.Request) {
	if req.Model != "reviewer" || req.Provider != "codex" {
		t.Error(req.Model, req.Provider)
	}
	names := make(map[string]bool)
	for _, tool := range req.Tools {
		names[tool.Name] = true
	}
	if !names["submit_review"] || names["reply"] || names["save_draft"] || names["write_file"] {
		t.Error(names)
	}
}

func checkReviewPacket(t *testing.T, packet string) {
	checkReviewWidth(t, packet, 1, "width: tasks 1 chain 1 start 1 review-deps 0")
	last := -1
	for _, heading := range []string{"# Design review\n", "# Graph width\n", "# Design\n", "# Goal card\n", "# Open tasks\n", "# User messages\n", "# Designer reply\n"} {
		at := strings.Index(packet, heading)
		if at <= last {
			t.Fatalf("heading %q missing or out of order: %s", heading, packet)
		}
		last = at
	}
	for _, text := range []string{reviewDraftText, "초안 D-1 r1, main ", "REVIEW-PROTOCOL 0절", "open-0", "open-41", "touches [elsewhere/]", `allowed [core\engine\]`, "deps [G-2/T-1]", "OVERLAP-SPEC", "NAME-PREFIX-SPEC", "EMPTY-TOUCHES-SPEC", "T-3", "最初の決定", "decision.txt", "登録してください", "依頼した設計者の回答"} {
		if !strings.Contains(packet, text) {
			t.Errorf("packet missing %q", text)
		}
	}
	for _, text := range []string{"NONOVERLAP-SPEC", "engine review text", "# Prior findings", "PRIVATE-ATTACHMENT-BODY", "OLD-DESIGNER-ANSWER", "검토를 시작합니다"} {
		if strings.Contains(packet, text) {
			t.Errorf("packet contains %q", text)
		}
	}
	_, messages, _ := strings.Cut(packet, "# User messages\n")
	messages, _, _ = strings.Cut(messages, "\n# Designer reply")
	if !strings.Contains(messages, "\n실행 방식을 고릅니다: 차례대로 진행\n") {
		t.Fatal("answer text missing from its user message", messages)
	}
	if strings.Contains(messages, "질문:") {
		t.Fatal("answer kept a separate source question prefix", messages)
	}
	_, card, _ := strings.Cut(packet, "# Goal card\n")
	card, _, _ = strings.Cut(card, "\n# Open tasks")
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(card), &fields); err != nil || fields["design"] != nil || fields["id"] != nil || string(fields["title"]) != `"draft"` {
		t.Fatal(card, err)
	}
}

func checkReviewWidth(t *testing.T, packet string, revision int64, line string) {
	_, section, _ := strings.Cut(packet, "# Graph width\n")
	section, _, _ = strings.Cut(section, "\n# Design\n")
	want := fmt.Sprintf("초안 D-1 r%d (엔진 계산)\n%s\n", revision, line)
	if section != want {
		t.Errorf("graph width section = %q, want %q", section, want)
	}
}

func checkReviewQuestionAbsent(t *testing.T, f *fixture, chatID int64) {
	chat, turns, err := f.db.DesignChat(f.ctx, chatID)
	designOK(t, err)
	deliveries, err := f.db.DesignDeliveries(f.ctx, chatID)
	designOK(t, err)
	question, answer := turns[0], turns[1]
	want := "\n" + answer.Text + "\n"
	for _, raw := range []json.RawMessage{nil, []byte(`{"title":`)} {
		question.Decision = raw
		history := []store.DesignTurn{answer}
		if raw != nil {
			history = append(history, question)
		}
		packet, err := f.e.designReviewPacket(f.ctx, &attemptState{base: f.base}, chat, history, deliveries, store.DesignTurn{}, nil)
		designOK(t, err)
		_, messages, _ := strings.Cut(packet, "# User messages\n")
		messages, _, _ = strings.Cut(messages, "\n# Designer reply")
		if !strings.Contains(messages, want) {
			t.Fatal("answer text did not reach the packet unchanged", messages)
		}
	}
}

func caseDesignReviewLateReply(t *testing.T) { synctest.Test(t, bubbleCaseDesignReviewLateReply) }

func bubbleCaseDesignReviewLateReply(t *testing.T) {

	f := newDesignFixture(t, nil)
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "register", Draft: "D-1", Revision: 1})
	entered, release := make(chan struct{}, 1), make(chan struct{})
	defer close(release)
	f.provider.set("/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		entered <- struct{}{}
		select {
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		case <-release:
			return designReviewResponse(), nil
		}
	})
	designOK(t, f.e.startDesigner(f.ctx))
	awaitSignal(t, f.waitCtx, entered)
	designOK(t, f.db.StopDesignTurn(f.ctx, turn.ChatID, turn.ID, f.clock.Now()))

	release <- struct{}{}
	finishDesigner(t, f)
	checkReviewFailure(t, f, turn, "stop")
}

const reviewDraftText = "# 結果\n保存した設計の原文\n"

func queueDesignReview(t *testing.T, f *fixture, chat int64, proposal *agent.DraftAction, related ...string) store.DesignTurn {
	return queueDesignReviewInput(t, f, queueDesign(t, f, chat, "登録してください"), proposal, related...)
}

func queueDesignReviewInput(t *testing.T, f *fixture, request store.DesignTurn, proposal *agent.DraftAction, related ...string) store.DesignTurn {
	card := draftGoal("draft")
	card["design"] = reviewDraftText
	if related != nil {
		card["related_goals"] = related
	}
	draftID := ""
	if proposal != nil && proposal.Draft != "" {
		drafts, err := f.db.DesignDrafts(f.ctx, request.ChatID)
		designOK(t, err)
		for _, d := range drafts {
			if d.ID == proposal.Draft {
				draftID = d.ID
				break
			}
		}
	}
	if _, _, err := f.db.SaveDesignTurnDraft(f.ctx, request.ChatID, request.ID, draftID, []byte(briefJSON(card)), f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", Round: int(request.ID), StartedAt: f.clock.Now()})
	designOK(t, err)
	value := &agent.ReplyResult{Text: "依頼した設計者の回答", DraftAction: proposal}
	notice, err := f.e.designReplyProposal(f.ctx, request.ChatID, value)
	designOK(t, err)
	designOK(t, f.db.SetDesignRunResult(f.ctx, id, value))
	designOK(t, f.db.AnswerDesignTurnThen(f.ctx, request.ID, id, value.Text, store.DesignTurnMeta{Notice: notice}, f.clock.Now(), &store.DesignTurnNext{Kind: "review", Text: "engine review text"}))
	designOK(t, f.db.FinishRun(f.ctx, id, "succeeded", "", briefJSON(value), f.clock.Now()))
	turn, err := f.db.PendingDesignTurns(f.ctx)
	if err != nil || len(turn) == 0 || turn[0].Kind != "review" {
		t.Fatal(turn, err)
	}
	return turn[0]
}

func designReviewResponse() codex.Response {
	r := response(toolCall("submit_review", agent.Review{
		Verdict: "changes_requested", Summary: "直してください", Prior: []agent.PriorFinding{},
		Findings: []agent.Finding{
			{Severity: "blocking", File: "design.md", Line: 12, Summary: "結果を\r\n訂正", Reason: "ユーザーの決定と\r\n異なる\n確認した\r内容", Trigger: "この設計で\n実装する", Rule: "設計は\rユーザーの決定に従う", Fix: "決定に\r従う"},
			{Severity: "minor", File: "card.json", Summary: "説明を追加", Reason: "情報が不足"},
		},
	}))
	r.Provider, r.Model = "codex", "reviewer"
	return r
}

func checkReviewFailure(t *testing.T, f *fixture, turn store.DesignTurn, mode string) {
	row := readDesignTurn(t, f, turn)
	expected := map[string]string{
		"missing":     "검토할 초안 r1이 지금 초안과 달라 검토하지 않았습니다.",
		"revision":    "검토할 초안 r2이 지금 초안과 달라 검토하지 않았습니다.",
		"goal":        "검토할 초안 r1이 지금 초안과 달라 검토하지 않았습니다.",
		"failure":     "검토자가 답하지 못했습니다 (internal_error).",
		"unavailable": "검토자가 답하지 못했습니다 (provider_unavailable).",
		"rejected":    "검토자가 답하지 못했습니다 (provider_rejected).",
		"budget":      "검토가 한도를 넘어 끊겼습니다. 다시 등록을 요청하면 검토를 새로 합니다.",
		"stop":        store.DesignTurnStopped,
	}[mode]
	if row.Error != expected || row.Answer != "" {
		t.Fatal(mode, row)
	}
	chat, turns, err := f.db.DesignChat(f.ctx, turn.ChatID)
	if err != nil || len(turns) != 2 || chat.GoalID != "" || chat.Pending {
		t.Fatal(chat, turns, err)
	}
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	status := "failed"
	if mode == "stop" {
		status = "interrupted"
	}
	if err != nil || run.Status != status {
		t.Fatal(run, err)
	}
	if mode == "missing" || mode == "revision" || mode == "goal" {
		if f.provider.count("/reviewer") != 0 {
			t.Fatal("invalid proposal reached reviewer")
		}
	}
	if mode == "rejected" {
		checkDesignReviewAuth(t, f, run)
	}
}

func caseDesignReviewStopsAtPass(t *testing.T) {
	t.Run("registered revision", caseDesignRegisteredContext)
	t.Run("review stops at pass", caseDesignReviewPassLeaf)
}

func caseDesignReviewPassLeaf(t *testing.T) { synctest.Test(t, bubbleCaseDesignReviewPassLeaf) }

func bubbleCaseDesignReviewPassLeaf(t *testing.T) {
	f := newDesignFixture(t, nil)
	rel := seedDesignRelated(t, f)
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1}, rel.done)
	f.provider.set("/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			checkReviewWidth(t, req.Items[0].Text, 1, "width: tasks 1 chain 1 start 1 review-deps 0")
			checkDesignRelatedSection(t, f, rel, designRelatedSection(req.Items[0].Text, "draft"), rel.done)
			return designReviewResponse(), nil
		}
		checkReviewWidth(t, req.Items[0].Text, 2, "warning: width: tasks 3 chain 3 start 1 review-deps 0")
		checkDesignRelatedSection(t, f, rel, designRelatedSection(req.Items[0].Text, "draft"), rel.closed)
		requireText(t, req.Items[0].Text, "초안 D-1 r2", "# Prior findings", "revised design\nwidth: tasks 3 chain 1 start 3 review-deps 0")
		return response(toolCall("submit_review", agent.Review{Verdict: "pass", Summary: "Verified diff", Findings: []agent.Finding{}, Prior: []agent.PriorFinding{
			{Finding: 1, Resolved: true, Reason: "결과 수정"},
			{Finding: 2, Resolved: true, Reason: "설명 추가"},
		}})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	for _, action := range []string{"review", "register"} {
		value := &agent.ReplyResult{DraftAction: &agent.DraftAction{Action: action, Draft: "D-1", Revision: 1}}
		notice, err := f.e.designReplyProposal(f.ctx, turn.ChatID, value)
		if err != nil || value.DraftAction != nil || !strings.Contains(notice, "바뀌지 않아 다시 검토하지 않습니다") {
			t.Fatal(value, notice, err)
		}
	}
	f.provider.set("/designer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		requireText(t, req.Items[0].Text, "반영한 판본은 draft_action review으로 다시 제안한다.")
		if n == 0 {
			checkDesignRelatedSection(t, f, rel, designRelatedSection(req.Items[len(req.Items)-1].Text, "draft"), rel.done)
			card := draftGoal("draft")
			card["related_goals"] = []string{rel.closed}
			card["tasks"] = append(card["tasks"].([]any),
				map[string]any{"title": "선행을 쓴다", "spec": "build 계약을 쓴다", "deps": []string{"1"}, "touches": []string{"second.go"}},
				map[string]any{"title": "후속을 쓴다", "spec": "second 계약을 쓴다", "deps": []string{"2"}, "touches": []string{"third.go"}})
			return response(toolCall("save_draft", map[string]any{"id": "D-1", "design": "revised design\nwidth: tasks 3 chain 1 start 3 review-deps 0", "goal": card})), nil
		}
		return response(toolCall("reply", map[string]any{"text": "지적 1, 2를 고쳤습니다.", "draft_action": &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 2}})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	next, err := f.db.PendingDesignTurns(f.ctx)
	if err != nil || len(next) == 0 || next[0].Kind != "review" {
		t.Fatal(next, err)
	}
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	checkDesignPassOnly(t, f, next[0], 2)
	if f.provider.count("/reviewer") != 2 {
		t.Fatal("review/revise/review did not finish", f.provider.count("/reviewer"))
	}
}

func caseDesignRegisteredContext(t *testing.T) {
	for _, name := range []string{"changed", "omitted", "cleared"} {
		bubble := func(t *testing.T) {
			f := newDesignFixture(t, nil)
			rel := seedDesignRelated(t, f)
			card := draftGoal("draft")
			card["related_goals"] = []string{rel.done, rel.closed}
			registered := registerContextDraft(t, f, 0, card)
			regDrafts, err := f.db.DesignDrafts(f.ctx, registered.ChatID)
			designOK(t, err)
			regID := regDrafts[0].GoalID
			card = draftGoal(regID)
			want := []string{rel.done, rel.closed}
			if name == "changed" {
				card["related_goals"], want = []string{rel.closed}, []string{rel.closed}
			} else if name == "cleared" {
				card["related_goals"], want = []string{}, nil
			}
			turn := requestDraftReview(t, f, registered.ChatID, card)
			before := designWorkSnapshot(t, f)
			requests := make(chan codex.Request, 1)
			f.provider.set("/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				requests <- req
				return designReviewResponse(), nil
			})
			designOK(t, f.e.startDesigner(f.ctx))
			finishDesigner(t, f)
			checkDesignRelatedSection(t, f, rel, designRelatedSection(awaitSignal(t, f.waitCtx, requests).Items[0].Text, regID), want...)
			f.provider.set("/designer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
				requests <- req
				return designAnswer(req, "revision context read"), nil
			})
			next, err := f.db.PendingDesignTurns(f.ctx)
			designOK(t, err)
			if len(next) == 0 || next[0].Kind != "revise" || next[0].ChatID != turn.ChatID {
				t.Fatal("review did not request revision", next)
			}
			designOK(t, f.e.startDesigner(f.ctx))
			finishDesigner(t, f)
			req := awaitSignal(t, f.waitCtx, requests)
			text := req.Items[len(req.Items)-1].Text
			requireText(t, text, "# Review findings", "## D-1 revision 2\n"+briefJSON(card)+"\n")
			checkDesignRelatedSection(t, f, rel, designRelatedSection(text, regID), want...)
			drafts, err := f.db.DesignDrafts(f.ctx, turn.ChatID)
			designOK(t, err)
			if len(drafts) != 1 || drafts[0].GoalID != regID || drafts[0].Revision != 2 || drafts[0].RegisteredRevision != 1 || drafts[0].RegisteredRun != readDesignTurn(t, f, registered).RunID {
				t.Fatal("candidate read changed registration history", drafts)
			}
			if readDesignTurn(t, f, next[0]).Answer != "revision context read" || designWorkSnapshot(t, f) != before {
				t.Fatal("revision context read changed registered work")
			}
		}
		t.Run(name, func(t *testing.T) { synctest.Test(t, bubble) })
	}
}

func checkDesignPassOnly(t *testing.T, f *fixture, turn store.DesignTurn, revision int64) {
	row := readDesignTurn(t, f, turn)
	if !strings.HasPrefix(row.Answer, fmt.Sprintf("설계 검토 r%d: PASS. Verified diff\n\n", revision)) || row.Notice != fmt.Sprintf("r%d은 등록 준비가 됐습니다. 등록 요청 전에는 등록하지 않습니다.", revision) || row.Error != "" {
		t.Fatal(row)
	}
	checkDesignReviewUnregistered(t, f, turn.ChatID)
	drafts, err := f.db.DesignDrafts(f.ctx, turn.ChatID)
	if err != nil || len(drafts) != 1 || drafts[0].GoalID != "" || drafts[0].RegisteredRun != 0 || drafts[0].Revision != revision {
		t.Fatal(drafts, err)
	}
	next, err := f.db.PendingDesignTurns(f.ctx)
	if err != nil || len(next) != 0 {
		t.Fatal("PASS must end automatic work", next, err)
	}
	checkReviewDelivery(t, f, turn)
}

func caseDesignChoiceAction(t *testing.T) {
	for _, action := range []string{"review", "register"} {
		bubble := func(t *testing.T) {

			f := newDesignFixture(t, nil)
			answer := designConsentAnswer(t, f)
			f.provider.set("/designer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
				if n == 0 {
					return response(toolCall("save_draft", map[string]any{"design": reviewDraftText, "goal": draftGoal("draft")})), nil
				}
				return response(toolCall("reply", map[string]any{"text": "초안을 저장했습니다.", "draft_action": &agent.DraftAction{Action: action, Draft: "D-1", Revision: 1}})), nil
			})
			designOK(t, f.e.startDesigner(f.ctx))
			finishDesigner(t, f)
			next, err := f.db.PendingDesignTurns(f.ctx)
			designOK(t, err)
			row := readDesignTurn(t, f, answer.DesignTurn)
			if action == "register" {
				if row.Error == "" || len(next) != 0 || f.provider.count("/reviewer") != 0 {
					t.Fatal("card answer authorized registration", row, next)
				}
				checkDesignReviewUnregistered(t, f, answer.ChatID)
				return
			}
			if row.Error != "" || len(next) == 0 || next[0].Kind != "review" || row.DraftAction == nil || row.DraftAction.Action != "review" {
				t.Fatal("card answer did not request review", row, next)
			}
			f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
			designOK(t, f.e.startDesigner(f.ctx))
			finishDesigner(t, f)
			checkDesignPassOnly(t, f, next[0], 1)
			if f.provider.count("/reviewer") != 1 {
				t.Fatal("answer source did not reach independent review")
			}
		}
		t.Run(action, func(t *testing.T) { synctest.Test(t, bubble) })
	}
}

func designConsentAnswer(t *testing.T, f *fixture) store.DesignDelivery {
	chat, turn, err := f.db.AddDesignTurn(f.ctx, 0, store.DesignTurnInput{Text: "설계해 주세요", AcceptsChoices: true, Model: `{"provider":"codex","model":"designer","effort":"high","context_tokens":166667}`}, f.clock.Now())
	designOK(t, err)
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
	designOK(t, err)
	card := []byte(`{"questions":[{"title":"이 내용으로 설계하겠습니다.","options":[{"id":"yes","label":"동의"},{"id":"no","label":"수정"}],"recommended":"yes"}]}`)
	designOK(t, f.db.AnswerDesignTurn(f.ctx, turn, run, "결과와 확인 방법", store.DesignTurnMeta{Decision: card}, f.clock.Now()))
	designOK(t, f.db.FinishRun(f.ctx, run, "succeeded", "", "null", f.clock.Now()))
	answer, err := f.db.AnswerDesignChoice(f.ctx, chat, turn, []store.DesignAnswer{{OptionID: "yes"}}, store.DesignTurnInput{RequestID: "consent", AcceptsChoices: true}, f.clock.Now())
	designOK(t, err)
	return answer
}

func caseDesignReviewReset(t *testing.T) { synctest.Test(t, bubbleCaseDesignReviewReset) }

func bubbleCaseDesignReviewReset(t *testing.T) {

	f := newDesignFixture(t, nil)
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1})
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design_review", StartedAt: f.clock.Now()})
	designOK(t, err)
	_, err = f.db.ClaimDesignQueue(f.ctx, turn.ChatID, turn.ID, 0, run, f.clock.Now())
	designOK(t, err)
	value := &designReviewResult{Draft: "D-1", Revision: 1, Review: &agent.Review{Verdict: "pass", Summary: "Verified diff"}}
	designOK(t, f.db.SetDesignRunResult(f.ctx, run, value))
	f.e = New(f.deps)
	designOK(t, f.e.resetDesigner(f.ctx))
	checkDesignPassOnly(t, f, turn, 1)
	requireText(t, readDesignTurn(t, f, turn).Answer, "\n\n지적 없이 PASS")
	if f.provider.requestCount() != 0 {
		t.Fatal("interrupted PASS must not call a model")
	}
}

func caseDesignReviewTable(t *testing.T) {
	for _, mode := range []string{"review", "register", "reset", "unjudged"} {
		bubble := func(t *testing.T) {

			f := newDesignFixture(t, nil)
			chat := seedDesignTable(t, f)
			action := "review"
			if mode == "register" {
				action = mode
			}
			turn := queueDesignReview(t, f, chat, &agent.DraftAction{Action: action, Draft: "D-1", Revision: 4})
			review := &agent.Review{Verdict: "pass", Summary: "검토 완료", Findings: []agent.Finding{{Severity: "minor", File: "design.md", Summary: "남은 minor", Reason: "후속 설명"}}, Prior: []agent.PriorFinding{{Finding: 1, Resolved: true, Reason: "방식 변경"}}}
			if mode == "reset" || mode == "unjudged" {
				if mode == "unjudged" {
					review.Prior = nil // Stored human-started review without prior judgments.
				}
				storeDesignTableRound(t, f, turn, designReviewResult{Draft: "D-1", Revision: 4, Review: review}, false)
				f.e = New(f.deps)
				designOK(t, f.e.resetDesigner(f.ctx))
			} else {
				f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) {
					return response(toolCall("submit_review", review)), nil
				})
				designOK(t, f.e.startDesigner(f.ctx))
				finishDesigner(t, f)
			}
			row := readDesignTurn(t, f, turn)
			requireText(t, row.Answer, "설계 검토 r4: PASS. 검토 완료\n\n| 지적 | 심각도 | 내용 | 대응 | 결과 |",
				"| r2-1 | blocking | 방식\\|가정 수정 | 방식\\|변경 완료 | 해결 |",
				"| r2-2 | blocking | 예외 | 예외 추가 | 해결 |",
				"| r2-3 | minor | 옛 지적 | 옛 판단 | 해결 |",
				"| r2-4 | blocking | 남은 위반 | 같은 위반이 남음 | 미해결 (r3-1 재지적) |",
				"| r4-1 | minor | 남은 minor | 후속 설명 | 미해결 (PASS minor) |")
			want := "| r3-1 | blocking | 재지적 | 방식 변경 | 해결 |"
			if mode == "unjudged" {
				want = "| r3-1 | blocking | 재지적 | 다음 검토가 판정하지 않음 |  |"
			}
			requireText(t, row.Answer, want)
			if row.Error != "" || strings.Count(row.Answer, "\n| r") != 6 || strings.Contains(row.Answer, "범위 밖") {
				t.Fatal(row)
			}
			for _, line := range strings.Split(row.Answer, "\n") {
				if !strings.HasPrefix(line, "| r") {
					continue
				}
				if cells := designTableCells(strings.Trim(line, "|")); len(cells) != 5 {
					t.Fatalf("table row split into %d cells: %q", len(cells), line)
				}
			}
			if mode == "register" {
				requireText(t, row.Notice, "Goal G-2를 등록했습니다")
			} else {
				checkDesignReviewUnregistered(t, f, chat)
				requireText(t, row.Notice, "r4은 등록 준비가 됐습니다")
			}
		}
		t.Run(mode, func(t *testing.T) { synctest.Test(t, bubble) })
	}
}

func caseDesignRegisterPassed(t *testing.T) {
	for _, changed := range []bool{false, true} {
		bubble := func(t *testing.T) {

			f := newDesignFixture(t, nil)
			chat, passRun := passedDraft(t, f)
			revision := int64(1)
			if changed {
				card := draftGoal("draft")
				card["design"] = "Changed design"
				var err error
				_, revision, err = seedIdleDesignDraft(t, f, chat, "D-1", []byte(briefJSON(card)))
				designOK(t, err)
			}
			turn := queueDraftRegister(t, f, chat, revision)
			designOK(t, f.e.startDesigner(f.ctx))
			finishDesigner(t, f)
			row := readDesignTurn(t, f, turn)
			run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
			designOK(t, err)
			var value designReviewResult
			designOK(t, json.Unmarshal([]byte(run.Result), &value))
			wantCalls := 1
			if changed {
				wantCalls = 2
			} else if value.Reused != passRun || runUsage(t, f, run.ID) != (store.Usage{}) || row.Answer != fmt.Sprintf("설계 검토 r1: PASS (run %d 재사용).", passRun) {
				t.Fatal("PASS was not reused without tokens", row, run)
			}
			if f.provider.count("/reviewer") != wantCalls || row.Error != "" || !strings.Contains(row.Notice, "Goal G-2를 등록했습니다") {
				t.Fatal(row, f.provider.count("/reviewer"))
			}
			goal, err := f.db.Goal(f.ctx, "G-2")
			designOK(t, err)
			if goal.Design == "" || value.Revision != revision {
				t.Fatal(goal, value)
			}
			drafts, err := f.db.DesignDrafts(f.ctx, chat)
			designOK(t, err)
			if len(drafts) != 1 || drafts[0].RegisteredRun != run.ID || drafts[0].RegisteredRevision != revision {
				t.Fatal("registration bypassed the current review run", drafts, run)
			}
			checkReviewDelivery(t, f, turn)
		}
		t.Run(map[bool]string{false: "ready", true: "changed"}[changed], func(t *testing.T) { synctest.Test(t, bubble) })
	}
}

func seedDesignTablePrior(t *testing.T, f *fixture) int64 {
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1})
	storeDesignTableRound(t, f, turn, designReviewResult{Draft: "D-1", Revision: 1, Review: &agent.Review{Verdict: "pass", Findings: []agent.Finding{{Severity: "minor", Summary: "범위 밖 이전 PASS"}}}}, true)
	turn = queueDesignReview(t, f, turn.ChatID, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 2})
	first := &agent.Review{Verdict: "changes_requested", Findings: []agent.Finding{
		{Severity: "blocking", Summary: "방식|가정\r\n수정"}, {Severity: "blocking", Summary: "예외"}, {Severity: "minor", Summary: "옛 지적"}, {Severity: "blocking", Summary: "남은 위반"},
	}}
	storeDesignTableRound(t, f, turn, designReviewResult{Draft: "D-1", Revision: 2, Review: first}, true)
	seedDesignOtherRounds(t, f, turn.ChatID)
	return turn.ChatID
}

// A different draft, another chat and a reused PASS must not break this cycle.
func seedDesignOtherRounds(t *testing.T, f *fixture, chat int64) {
	for _, entry := range []struct {
		draft  string
		chat   int64
		reused int64
	}{{"D-2", chat, 0}, {"D-1", 0, 0}, {"D-1", chat, 42}} {
		request := queueDesign(t, f, entry.chat, "stored review")
		run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: f.clock.Now()})
		designOK(t, err)
		designOK(t, f.db.AnswerDesignTurnThen(f.ctx, request.ID, run, "review", store.DesignTurnMeta{}, f.clock.Now(), &store.DesignTurnNext{Kind: "review", Text: "review"}))
		designOK(t, f.db.FinishRun(f.ctx, run, "succeeded", "", "null", f.clock.Now()))
		next, err := f.db.PendingDesignTurns(f.ctx)
		designOK(t, err)
		storeDesignTableRound(t, f, next[0], designReviewResult{Draft: entry.draft, Revision: 9, Reused: entry.reused, Review: &agent.Review{Verdict: "pass", Findings: []agent.Finding{{Summary: "범위 밖"}}}}, true)
	}
}

func seedDesignTable(t *testing.T, f *fixture) int64 {
	chat := seedDesignTablePrior(t, f)
	turn := queueDesignReview(t, f, chat, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 3})
	second := &agent.Review{Verdict: "changes_requested", Findings: []agent.Finding{{Severity: "blocking", Summary: "재지적", Reraises: 4}}, Prior: []agent.PriorFinding{
		{Finding: 3, Resolved: true, Reason: "옛 판단"}, {Finding: 1, Resolved: true, Reason: "방식|변경\n완료"},
		{Finding: 4, Resolved: false, Reason: "같은 위반이 남음"}, {Finding: 2, Resolved: true, Reason: "예외 추가"},
	}}
	storeDesignTableRound(t, f, turn, designReviewResult{Draft: "D-1", Revision: 3, Review: second}, true)
	return turn.ChatID
}

// Splits on unescaped pipes, so a cell written with `\|` stays one column when the renderer honors the escape.
func designTableCells(row string) []string {
	var cells []string
	var cell strings.Builder
	for i := 0; i < len(row); i++ {
		if row[i] == '\\' && i+1 < len(row) && row[i+1] == '|' {
			cell.WriteByte('|')
			i++
			continue
		}
		if row[i] == '|' {
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
			continue
		}
		cell.WriteByte(row[i])
	}
	return append(cells, strings.TrimSpace(cell.String()))
}

func storeDesignTableRound(t *testing.T, f *fixture, turn store.DesignTurn, value designReviewResult, done bool) {
	run, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design_review", StartedAt: f.clock.Now()})
	designOK(t, err)
	_, err = f.db.ClaimDesignQueue(f.ctx, turn.ChatID, turn.ID, 0, run, f.clock.Now())
	designOK(t, err)
	designOK(t, f.db.SetDesignRunResult(f.ctx, run, value))
	if done {
		designOK(t, f.db.AnswerDesignTurn(f.ctx, turn.ID, run, "stored review", store.DesignTurnMeta{}, f.clock.Now()))
		designOK(t, f.db.FinishRun(f.ctx, run, "succeeded", "", briefJSON(value), f.clock.Now()))
	}
}

func passedDraft(t *testing.T, f *fixture) (int64, int64) {
	turn := queueDesignReview(t, f, 0, &agent.DraftAction{Action: "review", Draft: "D-1", Revision: 1})
	f.provider.set("/reviewer", func(context.Context, codex.Request, int) (codex.Response, error) { return passReview(), nil })
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	checkDesignPassOnly(t, f, turn, 1)
	run, err := f.db.LastRun(f.ctx, designRef(), "design_review")
	designOK(t, err)
	return turn.ChatID, run.ID
}

func queueDraftRegister(t *testing.T, f *fixture, chat, revision int64) store.DesignTurn {
	request := queueDesign(t, f, chat, "등록해 주세요")
	f.provider.set("/designer", func(context.Context, codex.Request, int) (codex.Response, error) {
		return response(toolCall("reply", map[string]any{"text": "등록합니다.", "draft_action": &agent.DraftAction{Action: "register", Draft: "D-1", Revision: revision}})), nil
	})
	designOK(t, f.e.startDesigner(f.ctx))
	finishDesigner(t, f)
	row := readDesignTurn(t, f, request)
	if revision == 1 && !strings.Contains(row.Notice, "검토 PASS한 판본이라 다시 검토하지 않고 등록합니다") {
		t.Fatal(row)
	}
	next, err := f.db.PendingDesignTurns(f.ctx)
	designOK(t, err)
	if len(next) == 0 || next[0].Kind != "review" {
		t.Fatal(next)
	}
	return next[0]
}

func checkDesignReviewAuth(t *testing.T, f *fixture, run store.Run) {
	if !f.e.authPaused || f.e.authStage != "design_review" || f.e.authRole().Model != "reviewer" {
		t.Fatal("wrong auth role")
	}

	f.e.providerMu.Lock()
	f.e.authPaused = false
	f.e.deps.Roles.Reviewer.Provider = "review-auth"
	f.e.pauseAuth("design", run.ID+1, "design_review", errors.New("rejection"))
	provider := f.e.authProvider
	f.e.providerMu.Unlock()
	if provider != "review-auth" {
		t.Fatal(provider)
	}
}

func finishDesignTask(f *fixture, goal, id, head string) {
	for _, event := range []graph.Event{{Kind: graph.DependenciesDone, AllDependenciesDone: true}, {Kind: graph.AttemptStarted}, {Kind: graph.AttemptMerged, Commit: head}} {
		task := reviewTask(f, goal, id)
		if event.Kind == graph.DependenciesDone && task.Status == graph.ReadyStatus {
			continue
		}
		tr, err := graph.Next(task, event)
		if err != nil {
			f.t.Fatal(err)
		}
		if err := f.db.ApplyTransition(f.ctx, ref(task), tr, f.clock.Now()); err != nil {
			f.t.Fatal(err)
		}
	}
	idRun, err := f.db.StartRun(f.ctx, store.Run{GoalID: goal, TaskID: id, Attempt: 1, Round: 1, Stage: "merge", StartedAt: f.clock.Now()})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.FinishRun(f.ctx, idRun, "succeeded", "", `{"expected_old":"`+f.base+`","new":"`+head+`"}`, f.clock.Now()); err != nil {
		f.t.Fatal(err)
	}
}
