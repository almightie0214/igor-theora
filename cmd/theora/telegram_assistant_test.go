package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

func enableTelegramAssistant(t *testing.T, b *telegramBot) string {
	path := filepath.Join(b.project, ".theora", "config", "theora.json")
	if err := config.SaveAssistantSettings(path, true, "sandbox", nil, 0.8, nil); err != nil {
		t.Fatal(err)
	}
	return path
}

func sendAssistantText(b *telegramBot, s *store.Store, id int64, text string, reply *telegramMessage) {
	b.accept(b.ctx, s, b.session, telegramUpdate{ID: id, Message: &telegramMessage{ID: id, Chat: telegramChat{ID: 42}, Text: text, Reply: reply}})
}

func TestTelegramAssistantTurn(t *testing.T) {
	for _, mode := range []string{"ready", "running", "stopped", "missing key"} {
		t.Run(mode, func(t *testing.T) {
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			enableTelegramAssistant(t, b)
			chat, err := s.AssistantChat(b.ctx, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			var release chan struct{}
			var ticks <-chan struct{}
			if mode == "running" {
				_, err := s.AcceptDesignTurn(b.ctx, chat, store.DesignTurnInput{Text: "console running"}, time.Now())
				if err != nil {
					t.Fatal(err)
				}
				release = make(chan struct{})
				started := make(chan struct{}, 1)
				ticks = startAssistantTelegramEngine(t, b, s, release, started)
				awaitSignal(t, started)
			}
			if mode == "missing key" {
				_, err := s.AcceptDesignTurn(b.ctx, chat, store.DesignTurnInput{Text: "first", Mode: "queue", RequestID: "tg:42:1"}, time.Now())
				if err != nil {
					t.Fatal(err)
				}
			}
			console := admitAssistantTelegramInputs(t, b, s, api, chat, mode)
			if release != nil {
				close(release)
			} else {
				ticks = startAssistantTelegramEngine(t, b, s, nil, nil)
			}
			awaitAssistantAnswers(t, b, s, chat, ticks)
			checkAssistantTelegramAnswers(t, b, s, api, chat, console.ID, mode)
		})
	}
}

func startAssistantTelegramEngine(t *testing.T, b *telegramBot, s *store.Store, release <-chan struct{}, started chan<- struct{}) <-chan struct{} {
	dir := b.project
	gitTest(t, dir, "init", "-b", "main")
	writeTestFile(t, filepath.Join(dir, ".gitignore"), ".theora/\n")
	gitTest(t, dir, "add", ".gitignore")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "fixture")
	repo, err := gitops.Open(b.ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	roles := filepath.Join(dir, ".theora", "roles")
	for _, name := range []string{"agent.md", "tools.md"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "roles", "assistant", name))
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(roles, "assistant", name), string(data))
	}
	provider := tellScript(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		if started != nil {
			select {
			case started <- struct{}{}:
			default:
			}
		}
		if release != nil {
			select {
			case <-release:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			}
		}
		return codex.Response{Provider: req.Provider, Model: req.Model, Status: "completed", Items: []codex.Item{{Kind: "function_call", Name: "reply", CallID: "answer", Arguments: `{"text":"비서 답"}`}}}, nil
	})
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	role := engine.Role{Provider: "codex", Model: "fixture", ContextTokens: 166667}
	ticks := make(chan struct{}, 128)
	e := engine.New(engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: provider, Clock: wakeClock{}, Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role, Designer: role}, ProjectPath: dir, Branch: "main", RoleContractsDir: roles, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Revision: func() string { return "" }, AfterTick: func() { ticks <- struct{}{} }})
	runChatEngine(t, e)
	return ticks
}

func awaitAssistantAnswers(t *testing.T, b *telegramBot, s *store.Store, chat int64, ticks <-chan struct{}) {
	for {
		awaitSignal(t, ticks)
		_, turns, err := s.DesignChat(b.ctx, chat)
		if err != nil {
			t.Fatal(err)
		}
		done := true
		for _, turn := range turns {
			if turn.Answer == "" && turn.Error == "" {
				done = false
			}
			if turn.Error != "" && turn.Error != store.DesignTurnStopped {
				t.Fatal(turn)
			}
		}
		if done {
			checkAssistantTelegramOrder(t, turns)
			return
		}
	}
}

func assistantTelegramAsk(t *testing.T, b *telegramBot, s *store.Store, ask store.AssistantAsk) (int64, int64, int64) {
	chat, err := s.AssistantChat(b.ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.AcceptDesignTurn(b.ctx, chat, store.DesignTurnInput{Text: "do work"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.StartRun(b.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetDesignTurnRun(b.ctx, turn.ID, run); err != nil {
		t.Fatal(err)
	}
	ask.Seq = 1
	if ask.At.IsZero() {
		ask.At = time.Now()
	}
	raw, err := json.Marshal(map[string]any{"assistant_ask": ask})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(b.ctx, run, "note", string(raw), time.Now()); err != nil {
		t.Fatal(err)
	}
	return chat, turn.ID, run
}

func sentAssistantAsk(t *testing.T, b *telegramBot, s *store.Store, api *telegramFixture) *telegramMessage {
	for i := 0; i < 2; i++ {
		if err := b.notify(b.ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if len(api.sends) != 1 {
		t.Fatal(api.sends)
	}
	return &telegramMessage{ID: 1, Text: api.sends[0]["text"].(string)}
}

func TestTelegramAssistantApprove(t *testing.T) {
	for _, mode := range []string{"승인", "항상", "거부", "decided", "expired", "stopped", "long", "missing text", "other", "empty", "save failure", "no rule"} {
		t.Run(mode, func(t *testing.T) {
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			path := enableTelegramAssistant(t, b)
			ask := store.AssistantAsk{Kind: "run", Argv: []string{"custom", "command"}, Cwd: b.project, Outside: true, Reason: "확인", Rule: &store.AssistantRule{Kind: "run", Target: []string{"custom", "command"}, Outside: true, Action: "allow"}}
			if mode == "long" {
				ask.Argv = append(ask.Argv, strings.Repeat("한", 4001))
			}
			if mode == "no rule" {
				ask.Rule = nil
			}
			chat, turn, run := assistantTelegramAsk(t, b, s, ask)
			original := sentAssistantAsk(t, b, s, api)
			text, want, decision := mode, "비서 "+mode+"을 기록했습니다", map[string]string{"승인": "allow", "항상": "always", "거부": "deny"}[mode]
			text, want, decision = prepareAssistantTelegramDecision(t, b, s, path, mode, chat, turn, run, original)
			sendAssistantText(b, s, 100, text, original)
			if got := api.sends[len(api.sends)-1]["text"]; got != want {
				t.Fatal(got, want)
			}
			got, err := s.AssistantDecision(b.ctx, run, 1)
			if err != nil || got != decision {
				t.Fatal(got, decision, err)
			}
			checkAssistantTelegramRules(t, b, s, api, path, mode, original)
		})
	}
}

func TestTelegramAssistantBlocked(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	_, _, run := assistantTelegramAsk(t, b, s, store.AssistantAsk{Kind: "write", Tool: "delete_file", Path: "file"})
	for _, source := range []string{"read_file", "mcp.fetch"} {
		raw, _ := json.Marshal(map[string]any{"assistant_blocked": map[string]string{"source": source, "text": "PRIVATE BLOCKED CONTENT"}})
		if err := s.AppendEvent(b.ctx, run, "note", string(raw), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := b.notify(b.ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	var blocked int
	for _, sent := range api.sends {
		text := sent["text"].(string)
		if strings.Contains(text, "PRIVATE") {
			t.Fatal(text)
		}
		if strings.HasPrefix(text, "⚠ 비서가 주입 의심 내용을 막았습니다: ") {
			blocked++
		}
	}
	if blocked != 2 {
		t.Fatal(api.sends)
	}
}

func TestTelegramAssistantTimedOut(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	path := enableTelegramAssistant(t, b)
	ask := store.AssistantAsk{Kind: "run", At: time.Now().Add(-11 * time.Minute), Argv: []string{"custom", "command"}, Rule: &store.AssistantRule{Kind: "run", Target: []string{"custom", "command"}, Action: "allow"}}
	_, _, run := assistantTelegramAsk(t, b, s, ask)
	// Simulate a card delivered before its deadline, with the reply arriving late.
	key := fmt.Sprintf("assistant-ask:%d:1", run)
	if err := s.SaveTelegramMessage(b.ctx, store.TelegramMessage{Key: key, ChatID: 42, MessageID: 7, SentAt: ask.At}); err != nil {
		t.Fatal(err)
	}
	if err := b.notify(b.ctx, s); err != nil {
		t.Fatal(err)
	}
	if len(api.sends) != 0 {
		t.Fatal("expired card sent", api.sends)
	}
	sendAssistantText(b, s, 100, "항상", &telegramMessage{ID: 7, Text: telegramAssistantCard(ask)})
	if len(api.sends) != 1 || api.sends[0]["text"] != "만료됨" {
		t.Fatal(api.sends)
	}
	decision, err := s.AssistantDecision(b.ctx, run, 1)
	if err != nil || decision != "" {
		t.Fatal(decision, err)
	}
	cfg, err := config.Load(path)
	if err != nil || len(cfg.Assistant.Rules) != 2 {
		t.Fatal(cfg, err)
	}
	for _, ids := range [][2]int64{{99, 7}, {42, 0}} {
		_, _, found, err := s.TelegramAssistantAsk(b.ctx, ids[0], ids[1])
		if err != nil || found {
			t.Fatal(found, err)
		}
	}
}

func TestTelegramAssistantBurst(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	enableTelegramAssistant(t, b)
	sendAssistantText(b, s, 1, "first", nil)
	sendAssistantText(b, s, 2, "second", nil)
	chat, err := s.AssistantChat(b.ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ds, err := s.DesignDeliveries(b.ctx, chat)
	if err != nil || len(ds) != 2 {
		t.Fatal(ds, err)
	}
	if ds[0].Delivery != "ready" || ds[1].Delivery != "queued" {
		t.Fatal(ds)
	}
	ticks := startAssistantTelegramEngine(t, b, s, nil, nil)
	awaitAssistantAnswers(t, b, s, chat, ticks)
	checkAssistantTelegramAnswers(t, b, s, api, chat, 0, "ready")
}

func checkAssistantTelegramOrder(t *testing.T, turns []store.DesignTurn) {
	var last int64
	for _, turn := range turns {
		if turn.Answer == "" {
			continue
		}
		if turn.RunID <= last {
			t.Fatal("inputs ran out of order", turns)
		}
		last = turn.RunID
	}
}

func TestTelegramAssistantCards(t *testing.T) {
	for _, tc := range []struct {
		ask   store.AssistantAsk
		parts []string
	}{
		{store.AssistantAsk{Kind: "run", Argv: []string{"custom", "argument with space"}, Cwd: "chosen cwd", Reason: "reason", Outside: true}, []string{`["custom","argument with space"]`, "cwd: chosen cwd", "reason", "샌드박스 밖"}},
		{store.AssistantAsk{Kind: "send", Tool: "mcp.mail", Input: `{"to":"person","token":"[redacted]"}`, Reason: "메일"}, []string{"mcp.mail", `"to":"person"`, "[redacted]", "메일"}},
		{store.AssistantAsk{Kind: "write", Tool: "write_file", Path: "path", Bytes: 5, Preview: "hello", Outside: true}, []string{"만들기", "path", "5 바이트", "hello", "샌드박스 밖"}},
		{store.AssistantAsk{Kind: "write", Tool: "write_file", Exists: true}, []string{"덮어쓰기"}},
		{store.AssistantAsk{Kind: "write", Tool: "edit_file", Old: "before", New: "after"}, []string{"고치기", "old: before", "new: after"}},
		{store.AssistantAsk{Kind: "write", Tool: "delete_file"}, []string{"지우기"}},
	} {
		text := telegramAssistantCard(tc.ask)
		for _, part := range tc.parts {
			if !strings.Contains(text, part) {
				t.Fatal(text, part)
			}
		}
		if !strings.HasSuffix(text, "\n"+telegramRunInstructions) || strings.Contains(text, "항상") {
			t.Fatal(text)
		}
	}
}

func TestTelegramAssistantLongAnswerAndEmptyInput(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	enableTelegramAssistant(t, b)
	sendAssistantText(b, s, 1, "", nil)
	if len(api.sends) != 1 || api.sends[0]["text"] != "글로 보내 주세요" {
		t.Fatal(api.sends)
	}
	sendAssistantText(b, s, 3, strings.Repeat("x", 32769), nil)
	if api.sends[len(api.sends)-1]["text"] != "비서에게 전달하지 못했습니다" {
		t.Fatal(api.sends)
	}
	turn, err := s.AcceptAssistantTelegram(b.ctx, 42, 2, "long answer", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.StartRun(b.ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AnswerDesignTurn(b.ctx, turn, run, strings.Repeat("한", 4001), store.DesignTurnMeta{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := b.notify(b.ctx, s); err != nil {
		t.Fatal(err)
	}
	text := api.sends[len(api.sends)-1]["text"].(string)
	if len([]rune(text)) != 4000 || !strings.HasSuffix(text, "… 전체는 콘솔 비서 화면") {
		t.Fatal(text)
	}
}

func admitAssistantTelegramInputs(t *testing.T, b *telegramBot, s *store.Store, api *telegramFixture, chat int64, mode string) store.DesignDelivery {
	sendAssistantText(b, s, 1, "first", nil)
	// A console queue input may arrive between two Telegram inputs.
	console, err := s.AcceptDesignTurn(b.ctx, chat, store.DesignTurnInput{Text: "console between", Mode: "queue", RequestID: "console:between"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	sendAssistantText(b, s, 2, "second", nil)
	sendAssistantText(b, s, 1, "first", nil)
	_, turns, err := s.DesignChat(b.ctx, chat)
	want := 3
	if mode == "running" {
		want++
	}
	if err != nil || len(turns) != want || len(api.sends) != 0 {
		t.Fatal(turns, api.sends, err)
	}
	if mode == "stopped" {
		if err := s.StopDesignTurn(b.ctx, chat, turns[0].ID, time.Now()); err != nil {
			t.Fatal(err)
		}
		sendAssistantText(b, s, 1, "first", nil)
		pending, err := s.PendingDesignTurn(b.ctx)
		if err != nil || pending != nil {
			t.Fatal("retry unpaused", pending, err)
		}
		sendAssistantText(b, s, 3, "third", nil)
	}
	return console
}

func checkAssistantTelegramAnswers(t *testing.T, b *telegramBot, s *store.Store, api *telegramFixture, chat, console int64, mode string) {
	for i := 0; i < 2; i++ {
		if err := b.notify(b.ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if len(api.sends) != 2 && mode != "stopped" || mode == "stopped" && len(api.sends) != 3 {
		t.Fatal(api.sends)
	}
	_, turns, err := s.DesignChat(b.ctx, chat)
	if err != nil {
		t.Fatal(err)
	}
	for _, turn := range turns {
		if turn.ID == console && turn.Answer == "" {
			t.Fatal("console input did not run", turns)
		}
		key, err := s.HasTelegramMessage(b.ctx, fmt.Sprintf("assistant-in:%d", turn.ID))
		if err != nil {
			t.Fatal(err)
		}
		if key {
			out, err := s.HasTelegramMessage(b.ctx, fmt.Sprintf("assistant-out:%d", turn.ID))
			if err != nil || !out {
				t.Fatal(turn, out, err)
			}
		}
	}
}

func prepareAssistantTelegramDecision(t *testing.T, b *telegramBot, s *store.Store, path, mode string, chat, turn, run int64, original *telegramMessage) (text, want, decision string) {
	text, want, decision = mode, "비서 "+mode+"을 기록했습니다", map[string]string{"승인": "allow", "항상": "always", "거부": "deny"}[mode]
	switch mode {
	case "decided":
		_, err := s.DecideAssistantAsk(b.ctx, run, 1, "deny", "human", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		text, want, decision = "항상", "이미 처리됨", "deny"
	case "expired":
		if err := s.FinishRun(b.ctx, run, "succeeded", "", `{}`, store.Usage{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		text, want = "항상", "만료됨"
	case "stopped":
		if err := s.StopDesignTurn(b.ctx, chat, turn, time.Now()); err != nil {
			t.Fatal(err)
		}
		text, want = "항상", "만료됨"
	case "long", "missing text":
		if mode == "long" && original.Text != telegramAssistantConsole {
			t.Fatal(original)
		}
		if mode == "missing text" {
			original.Text = ""
		}
		text, want = "승인", "콘솔에서 결정하세요"
	case "save failure":
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		text, want, decision = "항상", "허용했지만 규칙 저장 실패", "always"
	}
	choices := map[string][2]string{
		"other":   {"/status", "끝줄의 선택지로 답장하세요"},
		"empty":   {"", "글로 보내 주세요"},
		"no rule": {"항상", "비서 결정 저장 실패"},
	}
	if choice, ok := choices[mode]; ok {
		text, want = choice[0], choice[1]
	}
	return
}

func checkAssistantTelegramRules(t *testing.T, b *telegramBot, s *store.Store, api *telegramFixture, path, mode string, original *telegramMessage) {
	if mode == "항상" {
		sendAssistantText(b, s, 101, "항상", original)
		if api.sends[len(api.sends)-1]["text"] != "이미 처리됨" {
			t.Fatal(api.sends)
		}
	}
	if mode != "save failure" {
		cfg, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		wantRules := 2
		if mode == "항상" {
			wantRules++
		}
		if len(cfg.Assistant.Rules) != wantRules {
			t.Fatal(cfg.Assistant.Rules)
		}
		if mode == "항상" {
			rule := cfg.Assistant.Rules[2]
			if rule.Kind != "run" || strings.Join(rule.Target, " ") != "custom command" || !rule.Outside || rule.Action != "allow" {
				t.Fatal(rule)
			}
		}
	}
}
