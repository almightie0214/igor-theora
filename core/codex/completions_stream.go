package codex

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
)

type completionDelta struct {
	Content          string               `json:"content"`
	ReasoningContent string               `json:"reasoning_content"`
	Reasoning        string               `json:"reasoning"`
	ToolCalls        []completionToolCall `json:"tool_calls"`
}

type completionToolCall struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type completionChunk struct {
	Model   json.RawMessage `json:"model"`
	Choices []struct {
		Delta        completionDelta `json:"delta"`
		FinishReason *string         `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens        *int `json:"prompt_tokens"`
		CompletionTokens    *int `json:"completion_tokens"`
		PromptTokensDetails struct {
			CachedTokens *int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type completionCall struct {
	id, name, arguments string
}

// [DONE] is the only terminal frame, so a stream that stops earlier is broken even when it carried text or a finish reason.
func decodeCompletions(r io.Reader, observer StreamObserver) (Response, error) {
	result := Response{Usage: Usage{Known: &UsageKnown{}}}
	var body strings.Builder
	calls := make(map[int]*completionCall)
	finished := false
	err := Frames(r, func(_, data string) (bool, error) {
		if strings.TrimSpace(data) == "[DONE]" {
			if !finished {
				return false, fmt.Errorf("stream ended without finish_reason: %w", ErrStreamBroken)
			}
			return true, nil
		}
		var chunk completionChunk
		if json.Unmarshal([]byte(data), &chunk) != nil {
			return false, fmt.Errorf("invalid Chat Completions chunk JSON: %w", ErrProviderUnavailable)
		}
		var model string
		if json.Unmarshal(chunk.Model, &model) == nil {
			result.recordServed(model)
		}
		if chunk.Usage != nil {
			result.Usage.observe(chunk.Usage.PromptTokens, chunk.Usage.CompletionTokens, chunk.Usage.PromptTokensDetails.CachedTokens)
		}
		if chunk.Error != nil && chunk.Error.Message != "" {
			result.Status, result.Error, result.ErrorCode = "failed", chunk.Error.Message, chunk.Error.Code
			return true, nil
		}
		if len(chunk.Choices) == 0 {
			return false, nil
		}
		choice := chunk.Choices[0]
		if err := applyCompletionDelta(observer, &body, calls, choice.Delta); err != nil {
			return false, err
		}
		if choice.FinishReason != nil {
			finished = true
			applyCompletionFinish(&result, *choice.FinishReason)
		}
		return false, nil
	})
	result.Items = completionItems(body.String(), calls)
	return result, err
}

func applyCompletionDelta(observer StreamObserver, body *strings.Builder, calls map[int]*completionCall, delta completionDelta) error {
	// Thinking reaches the progress display only; Chat Completions cannot send it back.
	if thought := delta.ReasoningContent + delta.Reasoning; thought != "" {
		if err := observe(observer, StreamEvent{Op: "append", Kind: "summary", Item: 0, Text: thought}); err != nil {
			return err
		}
	}
	if delta.Content != "" {
		body.WriteString(delta.Content)
		if err := observe(observer, StreamEvent{Op: "append", Kind: "text", Item: 1, Text: delta.Content}); err != nil {
			return err
		}
	}
	for _, part := range delta.ToolCalls {
		call := calls[part.Index]
		if call == nil {
			call = &completionCall{id: part.ID, name: part.Function.Name}
			calls[part.Index] = call
		}
		call.arguments += part.Function.Arguments
		if part.Function.Arguments == "" {
			continue
		}
		fragment := StreamEvent{Op: "append", Kind: "arguments", Item: 2 + part.Index,
			ItemID: call.id, CallID: call.id, Name: call.name, Text: part.Function.Arguments}
		if err := observe(observer, fragment); err != nil {
			return err
		}
	}
	return nil
}

func applyCompletionFinish(result *Response, reason string) {
	switch reason {
	case "stop", "tool_calls":
		result.Status = "completed"
	case "length":
		result.Status = "incomplete"
	case "content_filter":
		result.Status, result.Error = "failed", "content_filter"
	}
}

func completionItems(text string, calls map[int]*completionCall) []Item {
	var items []Item
	if text != "" {
		items = append(items, Item{Kind: "message", Role: "assistant", Text: text})
	}
	indexes := make([]int, 0, len(calls))
	for index := range calls {
		indexes = append(indexes, index)
	}
	slices.Sort(indexes)
	for _, index := range indexes {
		call := calls[index]
		arguments := call.arguments
		if arguments == "" {
			arguments = "{}"
		}
		items = append(items, Item{Kind: "function_call", CallID: call.id, Name: call.name, Arguments: arguments})
	}
	return items
}
