package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestLanguageNotice(t *testing.T) {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	designOK(t, lang.Save(home, "en"))
	t.Run("Telegram delivery", func(t *testing.T) { checkNoticeDelivery(t, home) })
	t.Run("analysis delivery", checkNoticeAnalysis)
	t.Run("ready inbox", checkNoticeReadyInbox)
	t.Run("old approval cards", func(t *testing.T) { checkNoticeApprovals(t, home) })
	for _, code := range []string{"ko", "en"} {
		t.Run("retro "+code, func(t *testing.T) { checkNoticeRetro(t, home, code) })
	}
}

func checkNoticeDelivery(t *testing.T, home string) {
	testHome(t)
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	_, blocking := telegramAsked(t, s)
	telegramEscalate(t, s)
	designOK(t, s.AppendEvent(t.Context(), blocking, "note", `{"maestro":"limit reached"}`, time.Now()))
	newRunRequest(t, s, graph.TaskRef{GoalID: "g", ID: "t"}, []string{"echo", "사용자 인자"}, "사용자 사유")
	assistantConsoleAsk(t, s, time.Now())
	at := time.Now()
	_, err := s.MergeQuota(t.Context(), "claude", store.Quota{Windows: []store.QuotaWindow{{Label: "1주 · 모델", UsedPercent: 20, ResetsAt: at.Add(time.Hour)}}}, at)
	designOK(t, err)
	added, err := s.AddBriefing(t.Context(), 42, 100, "사용자 질문", at.Add(-11*time.Minute))
	designOK(t, err)
	if !added {
		t.Fatal("briefing not admitted")
	}
	designOK(t, b.notify(t.Context(), s))
	b.accept(t.Context(), s, b.session, telegramUpdate{Message: &telegramMessage{ID: 101, Chat: telegramChat{ID: 42}, Text: "/status"}})
	b.accept(t.Context(), s, b.session, telegramUpdate{Message: &telegramMessage{ID: 102, Chat: telegramChat{ID: 42}, Text: "/help"}})
	for _, prefix := range []string{"❓", "🧭", "🔧", "🔐"} {
		if !telegramSent(api, prefix) {
			t.Fatalf("missing %s delivery: %v", prefix, api.sends)
		}
	}
	for _, sent := range api.sends {
		text := sent["text"].(string)
		for _, user := range []string{"사용자 인자", "사용자 사유", "사람 선택", "어느 쪽?\n질문 원문", "어느 쪽?", "외부 내용\n  확인"} {
			text = strings.ReplaceAll(text, user, "USER")
		}
		logNoKorean(t, text)
	}
	if !strings.Contains(api.sends[len(api.sends)-2]["text"].(string), "Inbox") {
		t.Fatal("status response missing", api.sends)
	}
	t.Run("running stage names", func(t *testing.T) {
		t.Cleanup(func() { designOK(t, lang.Save(home, "en")) })
		for _, tc := range []struct{ code, implementer, merger string }{
			{"ko", "구현자", "조율자"},
			{"en", "Implementer", "Maestro"},
		} {
			designOK(t, lang.Save(home, tc.code))
			b, s, _ := newTelegramTest(t)
			telegramBind(t, b, s)
			ref, _ := telegramAsked(t, s)
			transitionTask(t, s, ref, graph.Event{Kind: graph.Answer})
			transitionTask(t, s, ref, graph.Event{Kind: graph.AttemptStarted})
			seedRun(t, s, "implement", 2)
			goal, tasks, edges, err := graph.ParseGoalSpec([]byte(`{"id":"g2","title":"goal","spec":"spec","tasks":[{"id":"merge","title":"merge","spec":"spec","touches":["m.txt"]}]}`))
			designOK(t, err)
			designOK(t, s.AddGoal(t.Context(), goal, tasks, edges))
			mergeRef := graph.TaskRef{GoalID: "g2", ID: "merge"}
			transitionTask(t, s, mergeRef, graph.Event{Kind: graph.AttemptStarted})
			_, err = s.StartRun(t.Context(), store.Run{GoalID: "g2", TaskID: "merge", Attempt: 1, Round: 2, Stage: "merge", StartedAt: time.Now()})
			designOK(t, err)
			status, err := telegramStatus(t.Context(), s, b.project, time.Now())
			designOK(t, err)
			if consoleRoleName(tc.code, "implement") != tc.implementer || consoleRoleName(tc.code, "merge") != tc.merger ||
				!strings.Contains(status, tc.implementer+" r2") || !strings.Contains(status, tc.merger+" r2") || strings.Contains(status, " implement ") || strings.Contains(status, " merge ") {
				t.Fatal(status)
			}
		}
	})
	rows, err := s.UnsentBriefings(t.Context(), 42, at.Add(time.Hour))
	designOK(t, err)
	if len(rows) != 0 {
		t.Fatal("timeout not recorded", rows)
	}
	briefEngineState(t, b, true)
	for id := int64(201); id <= 203; id++ {
		_, err := s.AddBriefing(t.Context(), 42, id, "question", time.Now())
		designOK(t, err)
	}
	b.accept(t.Context(), s, b.session, telegramUpdate{Message: &telegramMessage{ID: 204, Chat: telegramChat{ID: 42}, Text: "another question", Reply: &telegramMessage{ID: 999}}})
	logNoKorean(t, api.sends[len(api.sends)-1]["text"].(string))
	data := consoleData{Engine: consoleRow{"state": "stopped", "stopped_at": "now", "stop_reason": "exit", "last_exit": 1, "restarts": 2}}
	consoleSystemInbox(&data)
	designOK(t, consoleRunRequestInbox(t.Context(), s, &data, []graph.Task{{GoalID: "g", ID: "t", Seq: 5, Title: "사용자 제목"}}, nil))
	for _, row := range data.Inbox {
		text := fmt.Sprint(row["title"], row["text"])
		text = strings.NewReplacer("사용자 제목", "USER", "사용자 사유", "USER").Replace(text)
		logNoKorean(t, text)
	}
}

func checkNoticeAnalysis(t *testing.T) {
	testHome(t)
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	turn, _ := handoverNoticeStart(t, b, s)
	designOK(t, s.SaveTelegramMessage(t.Context(), store.TelegramMessage{Key: fmt.Sprintf("handover-told:%d", turn.ID), SentAt: time.Now()}))
	designOK(t, s.AnswerDesignTurn(t.Context(), turn.ID, 0, "분석 원문\n"+strings.Repeat("analysis ", 600), store.DesignTurnMeta{}, time.Now()))
	designOK(t, b.notify(t.Context(), s))
	found := false
	for _, sent := range api.sends {
		text := sent["text"].(string)
		logNoKorean(t, strings.NewReplacer("사람 선택", "USER", "분석 원문", "USER").Replace(text))
		if strings.HasPrefix(text, "🧭 T-5") {
			found = true
			if len([]rune(text)) != 4000 || !strings.Contains(text, "분석 원문") || !strings.Contains(strings.ToLower(text), "console") {
				t.Fatal("analysis lost authored text or console guidance", text)
			}
		}
	}
	if !found {
		t.Fatal("analysis not sent", api.sends)
	}
}

func checkNoticeReadyInbox(t *testing.T) {
	testHome(t)
	_, s := projectStore(t)
	consoleReadyDesign(t, s)
	data := consoleData{}
	designOK(t, consoleActionInbox(t.Context(), s, &data, nil, nil))
	if len(data.Inbox) != 1 || data.Inbox[0]["kind"] != "design_ready" {
		t.Fatal(data.Inbox)
	}
	text := data.Inbox[0]["text"].(string)
	title := data.Inbox[0]["title"].(string)
	logNoKorean(t, strings.ReplaceAll(text, title, "USER"))
}

func checkNoticeApprovals(t *testing.T, home string) {
	for _, kind := range []string{"task", "assistant"} {
		for _, word := range []string{"승인", "approve", "承認", "批准", "核准", "clipped"} {
			t.Run(kind+"/"+word, func(t *testing.T) { checkNoticeApproval(t, home, kind, word) })
		}
	}
}

func checkNoticeApproval(t *testing.T, home, kind, word string) {
	sentCode := "ko"
	if word == "批准" {
		sentCode = "en"
	} else if word == "核准" {
		sentCode = "ja"
	}
	designOK(t, lang.Save(home, sentCode))
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	var seq, run int64
	ref := graph.TaskRef{GoalID: "g", ID: "t"}
	if kind == "task" {
		telegramGateBlocked(t, s)
		reason := "reason"
		if word == "clipped" {
			reason = strings.Repeat("x", 4100)
		}
		seq = newRunRequest(t, s, ref, []string{"echo", "hello"}, reason).Seq
	} else {
		_, _, run = assistantConsoleAsk(t, s, time.Now())
	}
	designOK(t, b.notify(t.Context(), s))
	card, message := noticeApprovalCard(t, api, kind)
	if word == "clipped" && kind == "assistant" {
		card = telegramAssistantConsole
	}
	designOK(t, lang.Save(home, "en"))
	reply := word
	if word == "clipped" {
		reply = "approve"
	}
	b.accept(t.Context(), s, b.session, telegramUpdate{Message: &telegramMessage{ID: 200, Chat: telegramChat{ID: 42}, Text: reply, Reply: &telegramMessage{ID: message, Text: card}}})
	approved := false
	if kind == "task" {
		requests, err := s.RunRequests(t.Context(), ref)
		designOK(t, err)
		for _, request := range requests {
			if request.Seq == seq {
				approved = request.Approval != nil && *request.Approval
			}
		}
	} else {
		decision, err := s.AssistantDecision(t.Context(), run, 1)
		designOK(t, err)
		approved = decision == "allow"
	}
	if approved != (word != "clipped") {
		t.Fatal("wrong approval outcome", approved, api.sends)
	}
	response := api.sends[len(api.sends)-1]["text"].(string)
	logNoKorean(t, strings.ReplaceAll(response, word, "USER"))
	if word == "clipped" && !strings.Contains(strings.ToLower(response), "console") {
		t.Fatal("clipped card did not direct to console", response)
	}
}

func noticeApprovalCard(t *testing.T, api *telegramFixture, kind string) (string, int64) {
	var card string
	var message int64
	for i, sent := range api.sends {
		text := sent["text"].(string)
		if kind == "task" && strings.HasPrefix(text, "🔧") || kind == "assistant" && strings.HasPrefix(text, "🔐") {
			card, message = text, int64(i+1)
		}
	}
	if card == "" {
		t.Fatal("approval card missing", api.sends)
	}
	return card, message
}

func checkNoticeRetro(t *testing.T, home, code string) {
	designOK(t, lang.Save(home, code))
	project, s := projectStore(t)
	at := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	result := `{"cards":[{"title":"Card","problem":"Problem text","improvement":"Improve","effect":"Effect","proposal":"Proposal"}],"metrics":{"values":{}}}`
	run, err := s.StartRun(t.Context(), store.Run{GoalID: store.RetroGoal, TaskID: store.RetroTask, Stage: "retro", StartedAt: at})
	designOK(t, err)
	designOK(t, s.FinishRun(t.Context(), run, "succeeded", "", result, store.Usage{}, at))
	id := fmt.Sprintf("R%d.1", run)
	chat := noticeRegisteredChat(t, s, id, at)
	_, err = s.CloseGoal(t.Context(), "g", "test", "human")
	designOK(t, err)
	_, update, err := s.AddDesignTurn(t.Context(), 0, store.DesignTurnInput{Text: "Update the card", Model: `{"provider":"codex","model":"test","context_tokens":200000}`}, at)
	designOK(t, err)
	path := filepath.Join(project, ".theora", "retro", "cards", id+".md")
	provider := &noticeCardProvider{id: id, path: path, home: home, next: map[string]string{"ko": "en", "en": "ko"}[code], body: "# Card\n**" + lang.Text(code, "문제") + ".** Updated problem\n"}
	noticeRunEngine(t, s, project, provider, at, func() bool {
		turn, err := s.DesignTurn(t.Context(), update)
		return err == nil && turn.Complete()
	})
	if !strings.HasPrefix(provider.outputs["valid"], "updated ") || !strings.Contains(provider.outputs["invalid"], "tool_error") {
		turn, _ := s.DesignTurn(t.Context(), update)
		t.Fatal("UpdateCard outcomes", provider.calls, provider.outputs, turn.Error, turn.Answer)
	}
	if !strings.Contains(provider.created, "**"+lang.Text(code, "문제")+".** Problem text") {
		t.Fatal("new card labels not localized", provider.created)
	}
	if code == "en" {
		logNoKorean(t, provider.created)
	}
	cards, err := engine.ReadRetroCards(project, nil)
	designOK(t, err)
	if len(cards) != 1 || cards[0].Status != "adopted" || cards[0].Goal != "g" || cards[0].Body != provider.body {
		t.Fatal("card body or adoption lost", cards, chat)
	}
	// The adopted card is hidden; reopen only this fixture to inspect the inbox reader.
	writeTestFile(t, path, strings.Replace(string(cards[0].Source), "status: adopted", "status: open", 1))
	data := consoleData{}
	designOK(t, consoleRetroInbox(&data, project, ""))
	if len(data.Inbox) != 1 || data.Inbox[0]["text"] != "Updated problem" {
		t.Fatal("problem not read across language switch", data.Inbox)
	}
}

func noticeRegisteredChat(t *testing.T, s *store.Store, id string, at time.Time) int64 {
	ctx := t.Context()
	chat, turn, err := s.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "retro 카드 " + id + "를 상담하자"}, at)
	designOK(t, err)
	_, err = s.SaveDesignDraft(ctx, chat, []byte(issueSpec), at)
	designOK(t, err)
	designOK(t, s.AnswerDesignTurnThen(ctx, turn, 0, "review", store.DesignTurnMeta{}, at, &store.DesignTurnNext{Kind: "review", Text: "review g"}))
	pending, err := s.PendingDesignTurn(ctx)
	designOK(t, err)
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design_review", StartedAt: at})
	designOK(t, err)
	designOK(t, s.SetDesignTurnRun(ctx, pending.ID, run))
	designOK(t, s.FinishRun(ctx, run, "succeeded", "", `{"revision":1,"goal":"g","review":{"verdict":"pass","summary":"ready"}}`, store.Usage{}, at))
	designOK(t, s.AnswerDesignTurn(ctx, pending.ID, run, "PASS", store.DesignTurnMeta{}, at))
	_, err = s.RegisterReadyDesign(ctx, chat, "g", 1, at)
	designOK(t, err)
	goal, err := s.Goal(ctx, "g")
	designOK(t, err)
	designOK(t, s.SetGoalDesignPublished(ctx, "g", goal.Design, store.DesignHash(goal.Design)))
	return chat
}

func noticeRunEngine(t *testing.T, s *store.Store, project string, provider *noticeCardProvider, at time.Time, done func() bool) {
	cfg, err := config.Load(projectConfigPath(project))
	designOK(t, err)
	roles := filepath.Join(project, ".theora", "roles")
	writeTestFile(t, filepath.Join(roles, "designer", "agent.md"), strings.Repeat("Update cards then reply. ", 200))
	writeTestFile(t, filepath.Join(roles, "designer", "tools.md"), "Use update_card and reply.")
	role := engine.Role{Provider: "codex", Model: "test", ContextTokens: 200000}
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	var logs bytes.Buffer
	e := engine.New(engine.Deps{Store: s, ProjectPath: project, Branch: "main", RoleContractsDir: roles, Git: chatWriteGit{dir: project}, Provider: provider, Judge: &chatWriteJudge{}, Clock: chatWriteClock{at: at}, Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role, Briefer: role}, Revision: func() string { return "" }, Logger: slog.New(slog.NewTextHandler(&logs, nil)), AfterTick: func() {
		if done() {
			cancel()
		}
	}})
	if err := e.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("engine run", err, logs.String())
	}
	if provider.calls == 0 {
		t.Fatal("provider was never called", logs.String())
	}
}

type noticeCardProvider struct {
	id, body, path, home, next, created string
	calls                               int
	outputs                             map[string]string
}

func (p *noticeCardProvider) Complete(_ context.Context, req codex.Request) (codex.Response, error) {
	p.calls++
	if p.calls == 1 {
		data, err := os.ReadFile(p.path)
		if err != nil {
			return codex.Response{}, err
		}
		p.created = string(data)
		if err := lang.Save(p.home, p.next); err != nil {
			return codex.Response{}, err
		}
		items := []codex.Item{}
		for _, tc := range []struct{ call, body string }{{"valid", p.body}, {"invalid", "# Card\nNo problem label\n"}} {
			args, _ := json.Marshal(map[string]string{"id": p.id, "body": tc.body})
			items = append(items, codex.Item{Kind: "function_call", Name: "update_card", CallID: tc.call, Arguments: string(args)})
		}
		return codex.Response{Status: "completed", Provider: req.Provider, Model: req.Model, Items: items}, nil
	}
	p.outputs = map[string]string{}
	for _, item := range req.Items {
		if item.Kind == "function_call_output" {
			p.outputs[item.CallID] = item.Output
		}
	}
	return codex.Response{Status: "completed", Provider: req.Provider, Model: req.Model, Items: []codex.Item{{Kind: "function_call", Name: "reply", CallID: "reply", Arguments: `{"text":"done"}`}}}, nil
}
