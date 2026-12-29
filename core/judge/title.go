package judge

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

var titleInstructions = lang.Load("title.md")

// Title names a conversation after its first message and how the answer starts. It is empty when no judge model wrote one.
func (c Checker) Title(ctx context.Context, words, answer string) (title string) {
	const wordLimit = 2000
	runes := []rune(words)
	raw, err := json.Marshal(map[string]string{"person": string(runes[:min(wordLimit, len(runes))]), "answer": answer})
	if err != nil {
		return ""
	}
	req := codex.Request{Instructions: strings.TrimSuffix(titleInstructions.Text(), "\n"), Items: []codex.Item{{Kind: "message", Role: "user", Text: string(raw)}}}
	c.first(ctx, true, func(t config.Target) error {
		resp, err := c.exchange(ctx, t, req)
		if err != nil {
			return err
		}
		title = titleIn(resp.Items)
		if title == "" {
			return lang.Errorf("제목 응답 형식 오류")
		}
		return nil
	})
	return title
}

// titleIn takes the first line written and drops what a model puts around a title.
func titleIn(items []codex.Item) string {
	for _, item := range items {
		if item.Kind != "message" {
			continue
		}
		line, _, _ := strings.Cut(strings.TrimSpace(item.Text), "\n")
		if runes := []rune(strings.Trim(line, " \t\r\"'“”‘’「」『』`*#.")); len(runes) > 0 {
			return string(runes[:min(40, len(runes))])
		}
	}
	return ""
}
