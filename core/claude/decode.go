package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"github.com/almightie0214/igor-theora/core/codex"
)

// MessageUsage is shared by Messages API responses and Claude Code receipts.
type MessageUsage struct {
	Input         *int `json:"input_tokens"`
	Read          *int `json:"cache_read_input_tokens"`
	Creation      *int `json:"cache_creation_input_tokens"`
	Output        *int `json:"output_tokens"`
	CacheCreation struct {
		FiveMinutes *int `json:"ephemeral_5m_input_tokens"`
		OneHour     *int `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

func (u *MessageUsage) Merge(next MessageUsage) {
	if next.Input != nil {
		u.Input = next.Input
	}
	if next.Read != nil {
		u.Read = next.Read
	}
	if next.Creation != nil {
		u.Creation = next.Creation
	}
	if next.Output != nil {
		u.Output = next.Output
	}
	if next.CacheCreation.FiveMinutes != nil {
		u.CacheCreation.FiveMinutes = next.CacheCreation.FiveMinutes
	}
	if next.CacheCreation.OneHour != nil {
		u.CacheCreation.OneHour = next.CacheCreation.OneHour
	}
}

func (u MessageUsage) Normalized() codex.Usage {
	total := u.Creation
	if total == nil && u.CacheCreation.FiveMinutes != nil && u.CacheCreation.OneHour != nil {
		value := *u.CacheCreation.FiveMinutes + *u.CacheCreation.OneHour
		total = &value
	}
	return codex.Usage{
		Input:       tokenCount(u.Input) + tokenCount(u.Read) + tokenCount(total),
		CachedInput: tokenCount(u.Read), Output: tokenCount(u.Output),
		CacheWrite:   tokenCount(total),
		CacheWrite5m: tokenCount(u.CacheCreation.FiveMinutes),
		CacheWrite1h: tokenCount(u.CacheCreation.OneHour),
		Known: codex.UsageKnown{
			Input:       u.Input != nil && u.Read != nil && total != nil,
			CachedInput: u.Read != nil, Output: u.Output != nil,
			CacheWrite:   total != nil,
			CacheWrite5m: u.CacheCreation.FiveMinutes != nil,
			CacheWrite1h: u.CacheCreation.OneHour != nil,
		},
	}
}

func tokenCount(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

type contentBlock struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Text      string `json:"text"`
	Thinking  string `json:"thinking"`
	Signature string `json:"signature"`
	Data      string `json:"data"`
	Arguments string
}

func (b *contentBlock) streamText(stream codex.Stream, text string) {
	if b.Type == "text" {
		stream.Text(text)
	}
}

// begin tells the stream what the block opens with. A thinking block often opens empty.
func (b *contentBlock) begin(thinking *codex.Thinking, stream codex.Stream) {
	switch b.Type {
	case "text":
		stream.Text(b.Text)
	case "thinking", "redacted_thinking":
		thinking.Add(stream, b.Thinking)
	}
}

func (b *contentBlock) item() (codex.Item, bool) {
	switch b.Type {
	case "text":
		return codex.Item{Kind: "message", Role: "assistant", Text: b.Text}, b.Text != ""
	case "tool_use":
		args := b.Arguments
		if args == "" {
			args = "{}"
		}
		return codex.Item{Kind: "function_call", CallID: b.ID, Name: b.Name, Arguments: args}, true
	case "thinking":
		if b.Signature == "" {
			return codex.Item{}, false
		}
		raw, _ := json.Marshal(map[string]string{"type": "thinking", "thinking": b.Thinking, "signature": b.Signature})
		return codex.Item{Kind: "reasoning", Raw: raw}, true
	case "redacted_thinking":
		raw, _ := json.Marshal(map[string]string{"type": "redacted_thinking", "data": b.Data})
		return codex.Item{Kind: "reasoning", Raw: raw}, true
	}
	return codex.Item{}, false
}

type messageEvent struct {
	Index   int `json:"index"`
	Message struct {
		Model json.RawMessage `json:"model"`
		Usage MessageUsage    `json:"usage"`
	} `json:"message"`
	Block contentBlock `json:"content_block"`
	Delta struct {
		Type       string `json:"type"`
		Text       string `json:"text"`
		JSON       string `json:"partial_json"`
		Thinking   string `json:"thinking"`
		Signature  string `json:"signature"`
		StopReason string `json:"stop_reason"`
	} `json:"delta"`
	Usage MessageUsage `json:"usage"`
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// Attempt boundaries come from the shared client; blocks stay request-local.
func decodeMessages(r io.Reader, stream codex.Stream) (codex.Response, error) {
	var result codex.Response
	var usage MessageUsage
	blocks := make(map[int]*contentBlock)
	var thinking codex.Thinking
	err := codex.Frames(r, func(name, data string) (bool, error) {
		return applyMessageEvent(&result, &usage, blocks, &thinking, name, data, stream)
	})
	result.Usage = usage.Normalized()
	return result, err
}

func applyMessageEvent(result *codex.Response, usage *MessageUsage, blocks map[int]*contentBlock, thinking *codex.Thinking, name, data string, stream codex.Stream) (bool, error) {
	switch name {
	case "message_start", "content_block_start", "content_block_delta", "content_block_stop", "message_delta", "message_stop", "error":
	default:
		return false, nil
	}
	var event messageEvent
	if json.Unmarshal([]byte(data), &event) != nil {
		return false, fmt.Errorf("invalid Messages event JSON: %w", codex.ErrProviderUnavailable)
	}
	switch name {
	case "message_start":
		applyMessageStart(result, usage, event)
	case "content_block_start":
		blocks[event.Index] = &event.Block
		event.Block.begin(thinking, stream)
	case "content_block_delta":
		if block := blocks[event.Index]; block != nil {
			applyBlockDelta(block, event, thinking, stream)
		}
	case "content_block_stop":
		if block := blocks[event.Index]; block != nil {
			if item, ok := block.item(); ok {
				result.Items = append(result.Items, item)
			}
			thinking.End(stream)
			delete(blocks, event.Index)
		}
	case "message_delta":
		usage.Merge(event.Usage)
		applyStopReason(result, event.Delta.StopReason)
	case "message_stop":
		return true, nil
	case "error":
		if event.Error.Type == "overloaded_error" || event.Error.Type == "api_error" {
			// Provider messages may contain credentials; return only the sentinel.
			return true, codex.ErrProviderUnavailable
		}
		result.Status, result.Error = "failed", event.Error.Message
		return true, nil
	}
	return false, nil
}

func applyMessageStart(result *codex.Response, usage *MessageUsage, event messageEvent) {
	var model string
	if json.Unmarshal(event.Message.Model, &model) == nil && model != "" && !slices.Contains(result.Served, model) {
		result.Served = append(result.Served, model)
	}
	usage.Merge(event.Message.Usage)
}

func applyBlockDelta(block *contentBlock, event messageEvent, thinking *codex.Thinking, stream codex.Stream) {
	switch event.Delta.Type {
	case "text_delta":
		block.Text += event.Delta.Text
		block.streamText(stream, event.Delta.Text)
	case "input_json_delta":
		block.Arguments += event.Delta.JSON
	case "thinking_delta":
		block.Thinking += event.Delta.Thinking
		thinking.Add(stream, event.Delta.Thinking)
	case "signature_delta":
		block.Signature += event.Delta.Signature
	}
}

func applyStopReason(result *codex.Response, reason string) {
	switch reason {
	case "end_turn", "tool_use", "stop_sequence":
		result.Status = "completed"
	case "max_tokens":
		result.Status = "incomplete"
	case "refusal":
		result.Status, result.Error = "failed", "refusal"
	}
}
