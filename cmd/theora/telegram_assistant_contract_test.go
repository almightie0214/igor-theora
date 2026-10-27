package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
	"net/http"
	"net/http/httptest"

	"strings"
	"testing"
	"time"
)

func TestTelegramChat(t *testing.T) {
	testHome(t)
	t.Run("InputAndDelete", telegramChatInput)
	t.Run("Approval", telegramChatApproval)
	t.Run("ApprovalNames", telegramChatApprovalNames)
	t.Run("ContextCommands", telegramChatContext)
	t.Run("ScopeDefaults", telegramChatScope)
	t.Run("Formatting", telegramChatFormatting)
	t.Run("FixedText", telegramChatFixedText)
	t.Run("FormattingRejected", telegramChatFormatRejected)
}

func telegramChatFormatting(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ctx, at := contractContext(t), time.Now()
	for i, row := range []struct{ raw, want string }{
		{"**원인** `a<b` & <x>", "<b>원인</b> <code>a&lt;b</code> &amp; &lt;x&gt;"},
		{"## 제목\n- 항목\n* 둘째", "<b>제목</b>\n• 항목\n• 둘째"},
		{"짝 없는 **와 `표시", "짝 없는 **와 `표시"},
		{"```**x**\n# 제목\n[글](https://e.x)```", "<pre>**x**\n# 제목\n[글](https://e.x)</pre>"},
		{"`**x** # 제목 [글](https://e.x)`", "<code>**x** # 제목 [글](https://e.x)</code>"},
		{"**`x` [글](https://e.x)**", "<b>`x` [글](https://e.x)</b>"},
		{"# `x` [글](https://e.x)", "<b>`x` [글](https://e.x)</b>"},
		{"[글](javascript:alert) [<글>](https://e.x/\"?a=1&b=2)", "[글](javascript:alert) <a href=\"https://e.x/&#34;?a=1&amp;b=2\">&lt;글&gt;</a>"},
		{"[글](https://e.x/a b) [글](https://e.x/a\t)", "[글](https://e.x/a b) [글](https://e.x/a\t)"},
		{"```미완성", "```미완성"},
	} {
		turn, err := s.AcceptAssistantTelegram(ctx, 42, int64(i+1), "질문", "", "sandbox", nil, at)
		designOK(t, err)
		designOK(t, s.AnswerDesignTurn(ctx, turn, 0, row.raw, store.DesignTurnMeta{}, at))
		designOK(t, b.notify(ctx, s))
		last := api.sends[len(api.sends)-1]
		if last["parse_mode"] != "HTML" || last["text"] != row.want {
			t.Fatal(row.raw, last, row.want)
		}
	}
	turn, err := s.AcceptAssistantTelegram(ctx, 42, 99, "긴 답", "", "sandbox", nil, at)
	designOK(t, err)
	designOK(t, s.AnswerDesignTurn(ctx, turn, 0, "```"+strings.Repeat("가", 4500)+"```", store.DesignTurnMeta{}, at))
	designOK(t, b.notify(ctx, s))
	last := api.sends[len(api.sends)-1]["text"].(string)
	if !strings.HasPrefix(last, "<pre>") || !strings.HasSuffix(last, "</pre>… 전체는 콘솔 대화 화면") {
		t.Fatal(last)
	}
}

func telegramChatFixedText(t *testing.T) {
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ctx, at := t.Context(), time.Now()
	for i, row := range []struct{ answer, notice, failure, want string }{
		{"**답**", "`안내` & <x>", "", "<b>답</b>\n\n`안내` &amp; &lt;x&gt;"},
		{"", "**안내** & <x>", "", "**안내** &amp; &lt;x&gt;"},
		{"", "", "`오류` & <x>", "`오류` &amp; &lt;x&gt;"},
	} {
		turn, err := s.AcceptAssistantTelegram(ctx, 42, int64(i+1), "질문", "", "sandbox", nil, at)
		designOK(t, err)
		if row.failure != "" {
			designOK(t, s.FailDesignTurn(ctx, turn, 0, row.failure, store.DesignTurnMeta{}))
		} else {
			designOK(t, s.AnswerDesignTurn(ctx, turn, 0, row.answer, store.DesignTurnMeta{Notice: row.notice}, at))
		}
		designOK(t, b.notify(ctx, s))
		last := api.sends[len(api.sends)-1]
		if last["parse_mode"] != "HTML" || last["text"] != row.want {
			t.Fatal(last, row.want)
		}
	}
}

func telegramChatFormatRejected(t *testing.T) {
	for _, description := range []string{"Bad Request: can't parse entities: unsupported start tag", "Bad Request: chat not found"} {
		t.Run(description, func(t *testing.T) {
			b, s, _ := newTelegramTest(t)
			telegramBind(t, b, s)
			var sends []consoleRow
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var in consoleRow
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
					t.Error(err)
				}
				sends = append(sends, in)
				if len(sends) == 1 {
					w.WriteHeader(400)
					_ = json.NewEncoder(w).Encode(consoleRow{"ok": false, "error_code": 400, "description": description})
					return
				}
				fmt.Fprint(w, `{"ok":true,"result":{"message_id":1}}`)
			}))
			defer server.Close()
			b.base = server.URL
			ctx, at := contractContext(t), time.Now()
			turn, err := s.AcceptAssistantTelegram(ctx, 42, 1, "질문", "", "sandbox", nil, at)
			designOK(t, err)
			designOK(t, s.AnswerDesignTurn(ctx, turn, 0, "**원인** <x>", store.DesignTurnMeta{}, at))
			err = b.notify(ctx, s)
			format := strings.Contains(description, "can't parse entities")
			if format {
				designOK(t, err)
			} else if err == nil {
				t.Fatal("non-format rejection ignored")
			}
			if len(sends) != 1+boolCount(format) || sends[0]["parse_mode"] != "HTML" {
				t.Fatal(sends)
			}
			if format && (sends[1]["parse_mode"] != nil || sends[1]["text"] != "**원인** <x>") {
				t.Fatal(sends)
			}
		})
	}
}

func telegramChatScope(t *testing.T) {
	testHome(t)
	for _, first := range []string{"일반 글", "/compact", "/reset"} {
		t.Run(first, func(t *testing.T) {
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			ctx, at := context.Background(), time.Now()
			path := settingsFileIn("theora.json")
			folder, individual, next := t.TempDir(), t.TempDir(), t.TempDir()
			designOK(t, config.SaveAssistantSettings(path, "", "unrestricted", []string{folder}, 0.8, nil))
			m := &telegramMessage{ID: 1, Chat: telegramChat{ID: 42}, Text: first}
			b.accept(ctx, s, b.session, telegramUpdate{Message: m})
			chats, err := s.DesignChats(ctx)
			designOK(t, err)
			if len(chats) != 1 {
				t.Fatal(chats, api.sends)
			}
			chat := chats[0].ID
			check := func(id int64, mode, folder string) {
				room, _, err := s.DesignChat(ctx, id)
				designOK(t, err)
				if room.Mode != mode || len(room.Folders) != 1 || room.Folders[0] != folder {
					t.Fatal(room.Mode, room.Folders, mode, folder)
				}
			}
			check(chat, "unrestricted", folder)
			designOK(t, s.SetDesignChatScope(ctx, chat, "sandbox", []string{individual}, at))
			designOK(t, config.SaveAssistantSettings(path, "", "unrestricted", []string{next}, 0.8, nil))
			m.ID = 2
			b.accept(ctx, s, b.session, telegramUpdate{Message: m})
			check(chat, "sandbox", individual)
			designOK(t, s.DeleteDesignChat(ctx, chat))
			m.ID = 3
			b.accept(ctx, s, b.session, telegramUpdate{Message: m})
			chats, err = s.DesignChats(ctx)
			designOK(t, err)
			if len(chats) != 1 || chats[0].ID == chat {
				t.Fatal(chats, api.sends)
			}
			check(chats[0].ID, "unrestricted", next)
		})
	}
}

func telegramChatInput(t *testing.T) {
	testHome(t)
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ctx, at := context.Background(), time.Now()
	// No assistant settings: ordinary text must still reach the conversation.
	writeTestFile(t, settingsFileIn("theora.json"), `{"roles":{"reviewer":{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}}}`)
	m := &telegramMessage{ID: 1, Chat: telegramChat{ID: 42}, Text: "첫 글"}
	b.accept(ctx, s, b.session, telegramUpdate{Message: m})
	chat, err := s.TelegramChat(ctx, "sandbox", nil, at)
	designOK(t, err)
	room, turns, err := s.DesignChat(ctx, chat)
	designOK(t, err)
	if room.Kind != "telegram" || room.Title != "Telegram" || len(turns) != 1 || turns[0].Text != m.Text {
		t.Fatal(room, turns, api.sends)
	}
	first := turns[0].ID
	m.ID, m.Text = 2, "다음 글"
	b.accept(ctx, s, b.session, telegramUpdate{Message: m})
	b.accept(ctx, s, b.session, telegramUpdate{Message: m})
	deliveries, err := s.DesignDeliveries(ctx, chat)
	designOK(t, err)
	if len(deliveries) != 2 || deliveries[1].Delivery != "queued" || deliveries[1].RequestID != "tg:42:2" {
		t.Fatal(deliveries)
	}
	designOK(t, s.AnswerDesignTurn(ctx, first, 0, "Telegram 답", store.DesignTurnMeta{}, at))
	designOK(t, b.notify(ctx, s))
	designOK(t, b.notify(ctx, s))
	if len(api.sends) != 1 || api.sends[0]["text"] != "Telegram 답" {
		t.Fatal(api.sends)
	}
	if sent, err := s.HasTelegramMessage(ctx, fmt.Sprintf("assistant-out:%d", first)); err != nil || !sent {
		t.Fatal(sent, err)
	}
	t.Run("Deleted", func(t *testing.T) {
		designOK(t, s.DeleteDesignChat(ctx, chat))
		m.ID, m.Text = 3, "새 글"
		b.accept(ctx, s, b.session, telegramUpdate{Message: m})
		chats, err := s.DesignChats(ctx)
		designOK(t, err)
		if len(chats) != 1 || chats[0].ID == chat || chats[0].Kind != "telegram" {
			t.Fatal(chats)
		}
		_, turns, err := s.DesignChat(ctx, chats[0].ID)
		designOK(t, err)
		if len(turns) != 1 || turns[0].Text != "새 글" {
			t.Fatal(turns)
		}
	})
}

func telegramChatPlainCard(t *testing.T, card consoleRow) {
	if card["parse_mode"] != nil {
		t.Fatal("approval must remain plain text", card)
	}
}

func telegramChatApproval(t *testing.T) {
	testHome(t)
	for _, tc := range []struct{ name, state, text, want, reply string }{
		{"allow", "", "승인", "allow", "Theora 승인 결정 기록: 승인"},
		{"deny", "", "거부", "deny", "Theora 승인 결정 기록: 거부"},
		{"closed", "closed", "승인", "closed", "만료됨"},
		{"decided", "deny", "승인", "deny", "이미 처리됨"},
		{"closed old title", "closed", "승인", "closed", "만료됨"},
		{"decided truncated", "deny", "승인", "deny", "이미 처리됨"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			ctx, at := context.Background(), time.Now()
			chat, _, run := assistantConsoleAsk(t, s, at.Add(-11*time.Minute))
			room, _, err := s.DesignChat(ctx, chat)
			designOK(t, err)
			if room.Kind != "" {
				t.Fatal(room)
			}
			designOK(t, b.notify(ctx, s))
			designOK(t, b.notify(ctx, s))
			telegramChatPlainCard(t, api.sends[0])
			if len(api.sends) != 2 || api.sends[0]["reply_markup"] == nil {
				t.Fatal(api.sends)
			}
			card := api.sends[0]["text"].(string)
			if !strings.HasPrefix(card, "🔐 Theora 승인 요청\n") || !strings.Contains(card, "항상") {
				t.Fatal(card)
			}
			if tc.state != "" {
				by := "human"
				if tc.state == "closed" {
					by = "engine"
				}
				_, err := s.DecideAssistantAsk(ctx, run, 1, tc.state, by, at)
				designOK(t, err)
			}
			switch tc.name {
			case "closed old title":
				card = strings.Replace(card, "🔐 Theora 승인 요청\n", "🔐 비서 승인 요청 (10분)\n", 1)
			case "decided truncated":
				card = telegramAssistantConsole
			}
			m := &telegramMessage{ID: 10, Chat: telegramChat{ID: 42}, Text: tc.text, Reply: &telegramMessage{ID: 1, Text: card}}
			if tc.state == "" {
				m.Text = "나중에"
				b.accept(ctx, s, b.session, telegramUpdate{Message: m})
				decision, err := s.AssistantDecision(ctx, run, 1)
				designOK(t, err)
				if decision != "" {
					t.Fatal(decision)
				}
				m.Text = tc.text
			}
			b.accept(ctx, s, b.session, telegramUpdate{Message: m})
			decision, err := s.AssistantDecision(ctx, run, 1)
			designOK(t, err)
			if decision != tc.want || api.sends[len(api.sends)-1]["text"] != tc.reply {
				t.Fatal(tc, decision, api.sends)
			}
			pending, err := s.PendingBriefing(ctx, at)
			designOK(t, err)
			if pending != nil {
				t.Fatal(pending)
			}
		})
	}
}

func telegramNoticeNames(t *testing.T) {
	for _, name := range []string{"", "코리스"} {
		t.Run(name, func(t *testing.T) {
			testHome(t)
			b, s, api := newTelegramTest(t)
			telegramBind(t, b, s)
			designOK(t, config.SaveAssistantSettings(settingsPath(), name, "sandbox", nil, 0.8, nil))
			assistantConsoleAsk(t, s, time.Now())
			designOK(t, b.notify(t.Context(), s))
			want := name
			if want == "" {
				want = "Theora"
			}
			blocked := api.sends[1]["text"].(string)
			if blocked != "⚠ "+want+": 주입 의심 내용을 표시해 넘겼습니다: <img src=x>" {
				t.Fatal(blocked)
			}
			b.accept(t.Context(), s, b.session, telegramUpdate{Message: &telegramMessage{ID: 10, Chat: telegramChat{ID: 42}, Text: "/help"}})
			help := api.sends[len(api.sends)-1]["text"].(string)
			if !strings.Contains(help, "넘김 처리·"+want+" 답 메시지에 답장하면 해당 대화로 이어집니다") {
				t.Fatal(help)
			}
		})
	}
}

func telegramNoticeSettings(t *testing.T) {
	b, s, _ := newTelegramTest(t)
	ctx, at := t.Context(), time.Now()
	ref := seedTask(t, s)
	task, err := s.Task(ctx, ref)
	designOK(t, err)
	turn, err := s.AcceptAssistantTelegram(ctx, 42, 1, "質問", "", "sandbox", nil, at)
	designOK(t, err)
	designOK(t, s.AnswerDesignTurn(ctx, turn, 0, "stored answer", store.DesignTurnMeta{}, at))
	writeTestFile(t, projectConfigPath(b.project), `{"project":{"branch":""}}`)
	notices, err := telegramAssistantNotices(ctx, s, b.project, 42, at)
	designOK(t, err)
	if len(notices) != 1 || notices[0].text != "stored answer" {
		t.Fatal("stored output required a profile", notices)
	}
	handover, err := telegramHandoverNotice(ctx, s, task, false, b.project)
	designOK(t, err)
	if len(handover) != 0 {
		t.Fatal(handover)
	}
	assistantConsoleAsk(t, s, at)
	if _, err := telegramAssistantNotices(ctx, s, b.project, 42, at); err == nil || !strings.Contains(err.Error(), "project.branch") {
		t.Fatal("named notices must return the settings error", err)
	}
}

func telegramChatApprovalNames(t *testing.T) {
	for _, rule := range []bool{false, true} {
		for _, kind := range []string{"named", "renamed", "old", "bad prefix", "missing footer", "long", "unlinked"} {
			t.Run(fmt.Sprintf("%t/%s", rule, kind), func(t *testing.T) {
				telegramChatApprovalName(t, rule, kind)
			})
		}
	}
}

func telegramChatApprovalName(t *testing.T, rule bool, kind string) {
	testHome(t)
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ctx, at := t.Context(), time.Now()
	designOK(t, config.SaveAssistantSettings(settingsPath(), "코리스", "sandbox", nil, 0.8, nil))
	_, _, run := assistantConsoleAsk(t, s, at)
	ask := store.AssistantAsk{Seq: 2, At: at, Kind: "run", Argv: []string{"echo", "hello"}}
	if rule {
		ask.Rule = &store.AssistantRule{Kind: "run", Target: []string{"echo"}, Action: "allow"}
	}
	if kind == "long" {
		ask.Reason = strings.Repeat("긴", 4000)
	}
	assistantNote(t, s, run, map[string]any{"assistant_ask": ask}, at)
	designOK(t, b.notify(ctx, s))
	card := api.sends[1]["text"].(string)
	if !strings.HasPrefix(card, "🔐 코리스 승인 요청") {
		t.Fatal(card)
	}
	card = telegramChatSentCard(card, kind)
	if kind == "renamed" {
		designOK(t, config.SaveAssistantSettings(settingsPath(), "다른이름", "sandbox", nil, 0.8, nil))
	}
	message := int64(2)
	if kind == "unlinked" {
		message = 999
	}
	text, handled := b.assistantReply(ctx, s, b.project, &telegramMessage{Text: "거부", Chat: telegramChat{ID: 42}, Reply: &telegramMessage{ID: message, Text: card}})
	decision, err := s.AssistantDecision(ctx, run, 2)
	designOK(t, err)
	valid := map[string]bool{"named": true, "renamed": true, "old": true}[kind]
	if (decision == "deny") != valid || handled != (kind != "unlinked") {
		t.Fatal(kind, decision, handled, text)
	}
	name := "코리스"
	if kind == "renamed" {
		name = "다른이름"
	}
	if valid && text != name+" 승인 결정 기록: 거부" {
		t.Fatal(text)
	}
	if !valid && handled && text != "콘솔에서 결정하세요" {
		t.Fatal(text)
	}
}

func telegramChatSentCard(card, kind string) string {
	switch kind {
	case "old":
		card = strings.Replace(card, "코리스", "비서", 1)
	case "bad prefix":
		card = strings.Replace(card, "🔐 ", "🔧 ", 1)
	case "missing footer":
		card = strings.Split(card, "\n")[0]
	}
	return card
}

func telegramChatContext(t *testing.T) {
	testHome(t)
	b, s, api := newTelegramTest(t)
	telegramBind(t, b, s)
	ctx, at := context.Background(), time.Now()
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{ID: 1, Chat: telegramChat{ID: 42}, Text: "기억해"}})
	chat, err := s.TelegramChat(ctx, "sandbox", nil, at)
	designOK(t, err)
	_, turns, err := s.DesignChat(ctx, chat)
	designOK(t, err)
	if len(turns) != 1 {
		t.Fatal(turns, api.sends)
	}
	first := turns[0].ID
	designOK(t, s.AnswerDesignTurn(ctx, first, 0, "기억", store.DesignTurnMeta{}, at))
	for i := 0; i < 2; i++ {
		b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{ID: 2, Chat: telegramChat{ID: 42}, Text: "/compact"}})
	}
	_, turns, err = s.DesignChat(ctx, chat)
	designOK(t, err)
	if len(turns) != 2 || turns[1].Kind != "compact" || turns[1].Model == "" {
		t.Fatal(turns, api.sends)
	}
	compact := turns[1].ID
	// Completes the checkpoint at the store boundary; summarization and the five-field merge belong to ChatCheckpoint.
	designOK(t, s.CompactDesignChat(ctx, chat, `{"decisions":["기억"]}`, []int64{first}, true, at))
	designOK(t, s.AnswerDesignTurn(ctx, compact, 0, "압축했습니다 (1턴)", store.DesignTurnMeta{}, at))
	designOK(t, b.notify(ctx, s))
	if len(api.sends) != 2 || api.sends[1]["text"] != "압축했습니다 (1턴)" {
		t.Fatal(api.sends)
	}
	b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{ID: 3, Chat: telegramChat{ID: 42}, Text: "/reset"}})
	room, turns, err := s.DesignChat(ctx, chat)
	designOK(t, err)
	if room.Checkpoint != "" || room.CheckpointTainted || len(turns) != 2 || turns[0].CompactedAt.IsZero() || turns[1].CompactedAt.IsZero() {
		t.Fatal(room, turns)
	}
	if api.sends[len(api.sends)-1]["text"] != "대화 문맥을 초기화했습니다" {
		t.Fatal(api.sends)
	}
	t.Run("Help", func(t *testing.T) {
		b.accept(ctx, s, b.session, telegramUpdate{Message: &telegramMessage{ID: 4, Chat: telegramChat{ID: 42}, Text: "/help"}})
		help := api.sends[len(api.sends)-1]["text"].(string)
		if !strings.Contains(help, "/compact") || !strings.Contains(help, "/reset") {
			t.Fatal(help)
		}
	})
}

func caseTelegramAssistantCards(t *testing.T) {
	testHome(t)
	project, s, _, h := assistantConsole(t)
	ctx, at := context.Background(), time.Now()
	chat, err := s.TelegramChat(ctx, "sandbox", nil, at)
	designOK(t, err)
	for i, tc := range []struct{ answer, notice string }{
		{"", store.DesignSteeredText},
		{"모델 답", "r1 설계 리뷰를 시작합니다."},
		{"모델 답", "초안삭제 r1"},
		{"설계 리뷰 r1: PASS. 요약", "Goal을 등록하지 못했습니다: failure"},
	} {
		answer, notice := tc.answer, tc.notice
		id, err := s.AcceptAssistantTelegram(ctx, 42, int64(i+1), "사용자", "", "sandbox", nil, at)
		designOK(t, err)
		designOK(t, s.AnswerDesignTurn(ctx, id, 0, answer, store.DesignTurnMeta{Notice: notice}, at))
		notices, err := telegramAssistantNotices(ctx, s, project, 42, at)
		designOK(t, err)
		want := notice
		if answer != "" {
			want = answer + "\n\n" + want
		}
		// Telegram input belongs to the Telegram conversation only.
		row := designRead(t, h, fmt.Sprintf("/api/design/%d", chat))["turns"].([]any)[i].(map[string]any)
		if _, exists := row["notice"]; exists || row["answer"] != want {
			t.Fatal(row)
		}
		if len(notices) != i+1 || notices[i].text != want {
			t.Fatal(notices)
		}
	}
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
		text := telegramAssistantCard(tc.ask, "Theora")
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
