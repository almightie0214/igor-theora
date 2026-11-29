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
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestLanguageNotice(t *testing.T) {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	designOK(t, lang.Save(home, "en"))
	t.Run("inbox language", checkNoticeDelivery)
	t.Run("running stage names", checkNoticeRoleNames)
	t.Run("ready inbox", checkNoticeReadyInbox)
	t.Run("stalled inbox", checkNoticeStalledInbox)
	for _, code := range []string{"ko", "en"} {
		t.Run("retro "+code, func(t *testing.T) { checkNoticeRetro(t, home, code) })
	}
}

func checkNoticeDelivery(t *testing.T) {
	data := consoleData{Engine: consoleRow{"state": "stopped", "stopped_at": "now", "stop_reason": "exit", "last_exit": 1, "restarts": 2}}
	consoleSystemInbox(&data)
	if len(data.Inbox) != 1 || data.Inbox[0]["kind"] != "engine_stopped" {
		t.Fatal("missing engine notice", data.Inbox)
	}
	for _, row := range data.Inbox {
		logNoKorean(t, fmt.Sprint(row["title"], row["text"]))
	}
}

func checkNoticeRoleNames(t *testing.T) {
	for _, tc := range []struct{ code, implementer, merger string }{
		{"ko", "구현자", "조율자"},
		{"en", "Implementer", "Maestro"},
	} {
		if got := consoleRoleName(tc.code, "implement"); got != tc.implementer {
			t.Fatalf("%s implement: %q, want %q", tc.code, got, tc.implementer)
		}
		if got := consoleRoleName(tc.code, "advisor"); got != lang.Text(tc.code, "검토자") {
			t.Fatalf("%s advisor: %q", tc.code, got)
		}
		if got := consoleRoleName(tc.code, "merge"); got != tc.merger {
			t.Fatalf("%s merge: %q, want %q", tc.code, got, tc.merger)
		}
	}
}

func checkNoticeReadyInbox(t *testing.T) {
	testHome(t)
	_, s := projectStore(t)
	consoleReadyDesign(t, s)
	data := consoleData{}
	designOK(t, consoleActionInbox(t.Context(), s, &data, nil))
	if len(data.Inbox) != 1 || data.Inbox[0]["kind"] != "design_ready" {
		t.Fatal(data.Inbox)
	}
	text := data.Inbox[0]["text"].(string)
	title := data.Inbox[0]["title"].(string)
	logNoKorean(t, strings.ReplaceAll(text, title, "USER"))
}

func checkNoticeStalledInbox(t *testing.T) {
	testHome(t)
	_, s := projectStore(t)
	at := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	consoleStalledDesign(t, s, 0, []string{"r1-1 → r2-1 → r3-1"}, at)
	data := consoleData{}
	designOK(t, consoleActionInbox(t.Context(), s, &data, nil))
	if len(data.Inbox) != 1 || data.Inbox[0]["kind"] != "design_stalled" {
		t.Fatal(data.Inbox)
	}
	text := data.Inbox[0]["text"].(string)
	title := data.Inbox[0]["title"].(string)
	if strings.Contains(text, "%!") || !strings.Contains(text, "r1") || !strings.Contains(text, "r1-1 → r2-1 → r3-1") {
		t.Fatalf("unexpected stalled text: %q", text)
	}
	logNoKorean(t, strings.ReplaceAll(text, title, "USER"))
	for _, language := range lang.Languages() {
		if language.Code == "ko" {
			continue
		}
		label := lang.Text(language.Code, "검토 멈춤")
		if label == "" || label == "검토 멈춤" {
			t.Fatalf("%s missing stalled label: %q", language.Code, label)
		}
		logNoKorean(t, label)
		msg := fmt.Sprintf(lang.Text(language.Code, "대화 %s의 설계 검토 r%d에서 같은 지적이 두 번 연달아 해결되지 않아(%s) 자동 수정을 멈췄습니다."), "USER", 3, "r1-1 → r2-1 → r3-1")
		if strings.Contains(msg, "%!") || !strings.Contains(msg, "USER") || !strings.Contains(msg, "r3") || !strings.Contains(msg, "r1-1 → r2-1 → r3-1") {
			t.Fatalf("%s invalid stalled text: %q", language.Code, msg)
		}
		logNoKorean(t, msg)
	}
}

func checkNoticeRetro(t *testing.T, home, code string) {
	designOK(t, lang.Save(home, code))
	project, s := projectStore(t)
	at := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	result := `{"cards":[{"title":"Card","problem":"Problem text","improvement":"Improve","effect":"Effect","proposal":"Proposal"}],"metrics":{"values":{}}}`
	run, err := s.StartRun(t.Context(), store.Run{GoalID: store.RetroGoal, TaskID: store.RetroTask, Stage: "retro", StartedAt: at})
	designOK(t, err)
	designOK(t, s.FinishRun(t.Context(), run, "succeeded", "", result, at))
	id := fmt.Sprintf("R%d.1", run)
	chat := noticeRegisteredChat(t, s, id, at)
	_, err = s.CloseGoal(t.Context(), "G-1", "test", "human")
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
	if len(cards) != 1 || cards[0].Status != "adopted" || cards[0].Goal != "G-1" || cards[0].Body != provider.body {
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
	_, _, err = s.SaveDesignTurnDraft(ctx, chat, turn, "", []byte(issueSpec), at)
	designOK(t, err)
	designOK(t, s.AnswerDesignTurnThen(ctx, turn, 0, "review", store.DesignTurnMeta{}, at, &store.DesignTurnNext{Kind: "review", Text: "review D-1"}))
	pending, err := s.PendingDesignTurns(ctx)
	designOK(t, err)
	run, err := s.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design_review", StartedAt: at})
	designOK(t, err)
	_, err = s.ClaimDesignQueue(ctx, chat, pending[0].ID, 0, run, at)
	designOK(t, err)
	designOK(t, s.FinishRun(ctx, run, "succeeded", "", `{"revision":1,"draft":"D-1","review":{"verdict":"pass","summary":"ready"}}`, at))
	designOK(t, s.AnswerDesignTurn(ctx, pending[0].ID, run, "PASS", store.DesignTurnMeta{}, at))
	_, _, err = s.RegisterReadyDesign(ctx, chat, "D-1", 1, at)
	designOK(t, err)
	return chat
}

func noticeRunEngine(t *testing.T, s *store.Store, project string, provider *noticeCardProvider, at time.Time, done func() bool) {
	cfg, err := config.Load(projectConfigPath(project))
	designOK(t, err)
	roles := filepath.Join(project, ".theora", "roles")
	writeTestFile(t, filepath.Join(roles, "AGENTS.md"), "Common harness instructions.")
	writeTestFile(t, filepath.Join(roles, "designer", "agent.md"), strings.Repeat("Update cards then reply. ", 200))
	writeTestFile(t, filepath.Join(roles, "designer", "tools.md"), "Use update_card and reply.")
	role := engine.Role{Provider: "codex", Model: "test", ContextTokens: 200000}
	ctx, cancel := context.WithCancel(contractContext(t))
	defer cancel()
	var logs bytes.Buffer
	e := engine.New(engine.Deps{Store: s, ProjectPath: project, Branch: "main", RoleContractsDir: roles, HarnessContract: filepath.Join(roles, "AGENTS.md"), Git: chatWriteGit{dir: project}, Provider: provider, Judge: &chatWriteJudge{}, Clock: chatWriteClock{at: at}, Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: role}, Revision: func() string { return "" }, Logger: slog.New(slog.NewTextHandler(&logs, nil)), AfterTick: func() {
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
