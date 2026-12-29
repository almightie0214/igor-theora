package judge

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

var commitInstructions = lang.Load("commit.md")

// CommitWork is what a commit message is written from.
type CommitWork struct {
	Changes []string `json:"changes"`
	Patch   string   `json:"patch"`
	Recent  []string `json:"recent_titles"`
	Rules   string   `json:"rules,omitempty"`
	Last    string   `json:"last_message,omitempty"`
}

var pullInstructions = lang.Load("pull.md")

// PullWork is what the words of a pull request are written from.
type PullWork struct {
	Commits []string `json:"commits"`
	Changes []string `json:"changes"`
	Patch   string   `json:"patch"`
	Rules   string   `json:"rules,omitempty"`
}

func (c Checker) CommitMessage(ctx context.Context, work CommitWork) (string, error) {
	return c.write(ctx, strings.TrimSuffix(commitInstructions.Text(), "\n"), work)
}

// PullWords writes a title, and after an empty line the rest.
func (c Checker) PullWords(ctx context.Context, work PullWork) (string, error) {
	return c.write(ctx, strings.TrimSuffix(pullInstructions.Text(), "\n"), work)
}

// write has the first judge model that can write a text.
func (c Checker) write(ctx context.Context, instructions string, work any) (message string, err error) {
	raw, err := json.Marshal(work)
	if err != nil {
		return "", err
	}
	req := codex.Request{Instructions: instructions, Items: []codex.Item{{Kind: "message", Role: "user", Text: string(raw)}}}
	_, failure := c.first(ctx, true, func(t config.Target) error {
		resp, err := c.exchange(ctx, t, req)
		if err != nil {
			return err
		}
		for _, item := range resp.Items {
			if item.Kind == "message" && message == "" {
				message = unfenced(item.Text)
			}
		}
		if message == "" {
			return lang.Errorf("빈 답")
		}
		return nil
	})
	if message == "" {
		return "", failure
	}
	return message, nil
}

// unfenced takes away the code block that some models put around a text.
func unfenced(text string) string {
	text = strings.TrimSpace(text)
	if inner, ok := strings.CutPrefix(text, "```"); ok {
		if inner, ok = strings.CutSuffix(inner, "```"); ok {
			_, inner, _ = strings.Cut(inner, "\n")
			return strings.TrimSpace(inner)
		}
	}
	return text
}
