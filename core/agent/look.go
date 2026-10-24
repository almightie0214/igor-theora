package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

type LookRequest struct {
	Path     string `json:"path,omitempty"`
	URL      string `json:"url,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
}

const lookHead = "# Look\n\n"

func lookSchema() codex.ToolSpec {
	return toolSchema("look", "View an image using exactly one of path, url or evidence. The returned evidence name can be used to view the same bytes again. Capture and path access depend on this run's callback.", "", map[string]any{
		"path": field("string"), "url": field("string"), "evidence": field("string"),
		"width": field("integer"), "height": field("integer"),
	})
}

func lookArguments(raw string) (LookRequest, error) {
	var args LookRequest
	if err := decodeArguments(raw, &args); err != nil {
		return args, err
	}
	var values map[string]json.RawMessage
	if err := decodeArguments(raw, &values); err != nil {
		return args, err
	}
	count := 0
	for key, value := range values {
		if string(value) == "null" {
			return args, errors.New("look arguments must not be null")
		}
		if key == "path" || key == "url" || key == "evidence" {
			count++
		}
	}
	if count != 1 || strings.TrimSpace(args.Path+args.URL+args.Evidence) == "" {
		return args, errors.New("look requires exactly one nonempty path, url or evidence")
	}
	return args, nil
}

func executeToolObserved(ctx context.Context, spec Spec, call codex.Item, rules *ruleState) (string, bool, batchStats) {
	if call.Name == "look" {
		return lookTool(ctx, spec, call.Arguments)
	}
	return executeTextTool(ctx, spec, call, rules)
}

func lookTool(ctx context.Context, spec Spec, raw string) (string, bool, batchStats) {
	if spec.Look == nil {
		return "tool_denied: look is unavailable", true, batchStats{}
	}
	args, err := lookArguments(raw)
	if err != nil {
		return "tool_error: " + err.Error(), false, batchStats{}
	}
	// The engine owns evidence names, access boundaries and image validation (§7.3).
	name, image, err := spec.Look(ctx, args)
	if err != nil {
		out, denied := toolFailure("look", err)
		return out, denied, batchStats{}
	}
	return name, false, batchStats{look: &codex.Item{Kind: "message", Role: "user", Text: lookHead + name, Images: []codex.Image{image}}}
}

func pendingLook(item codex.Item) bool {
	return item.Kind == "message" && item.Role == "user" && strings.HasPrefix(item.Text, lookHead) && len(item.Images) > 0
}

func (l *loop) clearLookImages(status string, err error) {
	if err != nil || status != "completed" {
		return
	}
	// Requests and cache comparisons must retain the exact input that was sent.
	items := append([]codex.Item(nil), l.result.Conversation.Items...)
	for index, item := range items {
		if pendingLook(item) {
			items[index].Images = nil
			items[index].Text = strings.TrimPrefix(item.Text, lookHead) + "을 보였다. 다시 보려면 look{evidence}를 부른다"
		}
	}
	l.result.Conversation.Items = items
}
