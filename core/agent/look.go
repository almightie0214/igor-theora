package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

type LookRequest struct {
	Path     string       `json:"path,omitempty"`
	URL      string       `json:"url,omitempty"`
	Evidence string       `json:"evidence,omitempty"`
	Image    *codex.Image `json:"-"`
	Width    int          `json:"width,omitempty"`
	Height   int          `json:"height,omitempty"`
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
	var values map[string]json.RawMessage
	if err := decodeArguments(raw, &values); err != nil {
		return args, err
	}
	count := 0
	for key, value := range values {
		if string(value) == "null" {
			return args, errors.New("look arguments must not be null")
		}
		switch key {
		case "path", "url", "evidence":
			count++
		case "width", "height":
		default:
			return args, fmt.Errorf("unknown look argument %q", key)
		}
	}
	if err := decodeArguments(raw, &args); err != nil {
		return args, err
	}
	if count != 1 || strings.TrimSpace(args.Path+args.URL+args.Evidence) == "" {
		return args, errors.New("look requires exactly one nonempty path, url or evidence")
	}
	return args, nil
}

func executeToolObserved(ctx context.Context, spec Spec, call codex.Item, rules *ruleState) (string, bool, batchStats) {
	if call.Name == "browser" {
		return browserTool(ctx, spec, call)
	}
	if call.Name == "read_url" {
		return readURLTool(ctx, spec, call.Arguments)
	}
	if call.Name == "read_goal_chat" {
		return readGoalChatTool(ctx, spec, call.Arguments)
	}
	if call.Name == "look" {
		return lookTool(ctx, spec, call.Arguments)
	}
	if spec.MCP != nil && strings.HasPrefix(call.Name, "mcp__") {
		return mcpLook(ctx, spec, call)
	}
	return executeTextTool(ctx, spec, call, rules)
}

func mcpLook(ctx context.Context, spec Spec, call codex.Item) (string, bool, batchStats) {
	var names []string
	var images []codex.Image
	var receive func(codex.Image) (string, error)
	if spec.Look != nil {
		receive = func(image codex.Image) (string, error) {
			name, checked, err := spec.Look(ctx, LookRequest{Image: &image})
			if err == nil {
				names = append(names, name)
				images = append(images, checked)
			}
			return name, err
		}
	}
	out := spec.MCP.call(ctx, call.Name, call.Arguments, receive)
	var stats batchStats
	if len(images) > 0 {
		stats.look = &codex.Item{Kind: "message", Role: "user", Text: lookHead + strings.Join(names, "\n"), Images: images}
	}
	return out, false, stats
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

const lookDeliveredText = "# Look delivered"

func (l *loop) recordMainResponse(req codex.Request, resp codex.Response, record cacheRecord, judged bool) error {
	value := storedResponse(resp, record, judged)
	for _, item := range req.Items {
		if pendingLook(item) {
			value.LookDelivered = resp.Status == "completed" && !resp.Refresh
			break
		}
	}
	if err := l.emit(ModelResponse, value); err != nil {
		return err
	}
	if value.LookDelivered {
		l.result.Conversation.Items = append(l.result.Conversation.Items, codex.Item{Kind: "message", Role: "user", Text: lookDeliveredText})
	}
	l.result.Conversation.Items = lookConversation(l.result.Conversation.Items)
	return nil
}

func responseConversationItems(payload []byte) ([]codex.Item, error) {
	items, err := modelEventItems(payload)
	if err != nil {
		return nil, err
	}
	var record responseRecord
	if err := json.Unmarshal(payload, &record); err != nil {
		return nil, err
	}
	if record.LookDelivered && record.Status == "completed" && !record.Refresh {
		items = append(items, codex.Item{Kind: "message", Role: "user", Text: lookDeliveredText})
	}
	return items, nil
}

// Both live and restored conversations consume recorded delivery markers, never request snapshots.
func lookConversation(items []codex.Item) []codex.Item {
	var next []codex.Item
	var pending []int
	for _, item := range items {
		if item.Kind == "message" && item.Role == "user" && item.Text == lookDeliveredText {
			for _, index := range pending {
				next[index].Images = nil
				next[index].Text = strings.TrimPrefix(next[index].Text, lookHead) + "을 보였다. 다시 보려면 look{evidence}를 부른다"
			}
			pending = nil
			continue
		}
		if pendingLook(item) {
			pending = append(pending, len(next))
		}
		next = append(next, item)
	}
	return next
}
