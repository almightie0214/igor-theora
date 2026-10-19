package main

import (
	"context"
	"fmt"
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
	"time"
)

func caseTelegramAssistantCards(t *testing.T) {
	_, s, _, h := assistantConsole(t)
	ctx, at := context.Background(), time.Now()
	chat, err := s.AssistantChat(ctx, at)
	designOK(t, err)
	for i, tc := range []struct{ answer, notice string }{
		{"", store.DesignSteeredText},
		{"모델 답", "r1 설계 리뷰를 시작합니다."},
		{"모델 답", "초안삭제 r1"},
		{"설계 리뷰 r1: PASS. 요약", "Goal을 등록하지 못했습니다: failure"},
	} {
		answer, notice := tc.answer, tc.notice
		id, err := s.AcceptAssistantTelegram(ctx, 42, int64(i+1), "사용자", "", at)
		designOK(t, err)
		designOK(t, s.AnswerDesignTurn(ctx, id, 0, answer, store.DesignTurnMeta{Notice: notice}, at))
		notices, err := telegramAssistantNotices(ctx, s, 42, at)
		designOK(t, err)
		want := notice
		if answer != "" {
			want = answer + "\n\n" + want
		}
		for _, path := range []string{"/api/assistant", fmt.Sprintf("/api/design/%d", chat)} {
			row := designRead(t, h, path)["turns"].([]any)[i].(map[string]any)
			if _, exists := row["notice"]; exists || row["answer"] != want {
				t.Fatal(row)
			}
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
