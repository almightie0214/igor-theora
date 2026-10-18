package main

import (
	"github.com/almightie0214/igor-theora/core/store"
	"strings"
	"testing"
)

func caseTelegramAssistantCards(t *testing.T) {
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
