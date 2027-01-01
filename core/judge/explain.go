package judge

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Deed is a call that a person is asked about, for a model to say in plain words what it does. What it does shows in Call
// and Scripts alone: what was said about it may only tell what it is for.
type Deed struct {
	Call         any      `json:"call"`
	Scripts      []Script `json:"scripts,omitempty"`
	Conversation []Word   `json:"conversation,omitempty"`
	Said         string   `json:"said,omitempty"` // what the model that wants it said right before
}

// Script is a file that a command runs.
type Script struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

// Explained says what a call does to somebody who does not read code.
type Explained struct {
	Ask     string `json:"ask"`     // the question whether it may
	Does    string `json:"does"`    // and what for
	Changes string `json:"changes"` // empty for nothing
	Loses   string `json:"loses"`
}

const explainTool = "submit_explanation"

var explainInstructions = lang.Load("explain.md")

// Explain has a model write what a call does, one apart from the conversation that wants it: whoever asks for leave could
// leave out what is dangerous.
func (c Checker) Explain(ctx context.Context, deed Deed) (out Explained, err error) {
	raw, err := json.Marshal(deed)
	if err != nil {
		return out, err
	}
	text := func(description string) map[string]string {
		return map[string]string{"type": "string", "description": description}
	}
	schema, err := json.Marshal(map[string]any{"type": "object", "additionalProperties": false, "required": []string{"ask", "does", "changes", "loses"}, "properties": map[string]any{
		"ask": text(lang.Say("허락할지 묻는 한 문장")), "does": text(lang.Say("무엇을 왜 하는지")),
		"changes": text(lang.Say("바뀌거나 새로 생기는 것. 없으면 빈 글")), "loses": text(lang.Say("지워지거나 덮어써져 사라지는 것. 없으면 빈 글"))}})
	if err != nil {
		return out, err
	}
	req := codex.Request{Instructions: strings.TrimSuffix(explainInstructions.Text(), "\n"), Items: []codex.Item{{Kind: "message", Role: "user", Text: string(raw)}},
		Tools: []codex.ToolSpec{{Name: explainTool, Description: lang.Say("허락 카드에 적을 쉬운 설명을 낸다."), Parameters: schema}}}
	_, err = c.first(ctx, true, func(t config.Target) error {
		resp, err := c.exchange(ctx, t, req)
		if err != nil {
			return err
		}
		out, err = explainedIn(resp.Items)
		return err
	})
	if out.Ask != "" {
		err = nil // What failed before the one that answered is of no use to the person here.
	}
	return out, err
}

func explainedIn(items []codex.Item) (out Explained, err error) {
	for _, item := range items {
		if item.Kind != "function_call" || item.Name != explainTool {
			continue
		}
		if json.Unmarshal([]byte(item.Arguments), &out) != nil || strings.TrimSpace(out.Ask) == "" {
			break
		}
		for _, text := range []*string{&out.Ask, &out.Does, &out.Changes, &out.Loses} {
			*text = strings.Join(strings.Fields(*text), " ")
		}
		return out, nil
	}
	return Explained{}, lang.Errorf("설명 응답 형식 오류")
}
