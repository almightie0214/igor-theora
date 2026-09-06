package studio

import (
	"encoding/json"
	"fmt"
)

const ChatEndpoint = "https://api.openai.com/v1/chat/completions"

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatInput carries a portable text history; no provider session or credentials.
// The caller must perform serialized context admission and reserve before dispatch.
type ChatInput struct {
	Model           string
	Required        []Capability
	Messages        []ChatMessage
	MaxOutputTokens int
}

// EncodeChat is pure: it neither sends HTTP nor authorizes dispatch.
func EncodeChat(input ChatInput) ([]byte, error) {
	spec, err := ResolveModel("openai", input.Model, input.Required)
	if err != nil {
		return nil, err
	}
	if input.MaxOutputTokens <= 0 || input.MaxOutputTokens > spec.MaxOutputTokens || len(input.Messages) == 0 {
		return nil, fmt.Errorf("invalid output limit or empty history")
	}
	for _, message := range input.Messages {
		if message.Content == "" || (message.Role != "system" && message.Role != "user" && message.Role != "assistant") {
			return nil, fmt.Errorf("unsupported chat message")
		}
	}
	body, err := json.Marshal(struct {
		Model     string        `json:"model"`
		Messages  []ChatMessage `json:"messages"`
		MaxTokens int           `json:"max_completion_tokens"`
		Stream    bool          `json:"stream"`
		Store     bool          `json:"store"`
		N         int           `json:"n"`
	}{input.Model, input.Messages, input.MaxOutputTokens, false, false, 1})
	if err != nil {
		return nil, err
	}
	_, err = MeasureContext(input, body)
	return body, err
}

type ChatOutcome string

const (
	Completed            ChatOutcome = "completed"
	OutputLimit          ChatOutcome = "output_limit"
	Refused              ChatOutcome = "refused"
	InvalidRequest       ChatOutcome = "invalid_request"
	AuthenticationFailed ChatOutcome = "authentication_failed"
	RateLimited          ChatOutcome = "rate_limited"
	ProviderFailure      ChatOutcome = "provider_failure"
	EffectUnknown        ChatOutcome = "effect_unknown"
	ProtocolUnknown      ChatOutcome = "protocol_unknown"
)

type ChatUsage struct {
	InputTokens  int64 `json:"prompt_tokens"`
	OutputTokens int64 `json:"completion_tokens"`
	TotalTokens  int64 `json:"total_tokens"`
}

type ChatOutput struct {
	ResponseID string
	Model      string
	Text       string
	Outcome    ChatOutcome
	Usage      ChatUsage
}

// DecodeChat accepts one complete non-streaming response. Errors never prove
// remote completion and never authorize retry or reservation release.
func DecodeChat(status int, body []byte, expectedModel string) (ChatOutput, error) {
	if _, err := ResolveModel("openai", expectedModel, nil); err != nil {
		return ChatOutput{}, err
	}
	if status != 200 {
		return ChatOutput{Outcome: classifyChatError(status, body)}, nil
	}
	var response struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		Model   string `json:"model"`
		Choices []struct {
			Index   int    `json:"index"`
			Finish  string `json:"finish_reason"`
			Message struct {
				Role         string          `json:"role"`
				Content      *string         `json:"content"`
				Refusal      *string         `json:"refusal"`
				ToolCalls    json.RawMessage `json:"tool_calls"`
				FunctionCall json.RawMessage `json:"function_call"`
			} `json:"message"`
		} `json:"choices"`
		Usage *chatWireUsage `json:"usage"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return ChatOutput{Outcome: ProtocolUnknown}, fmt.Errorf("malformed chat response")
	}
	if !validChatIdentity(response.ID, response.Object, response.Model, expectedModel, len(response.Choices)) {
		return ChatOutput{Outcome: ProtocolUnknown}, fmt.Errorf("invalid chat response identity or choices")
	}
	choice := response.Choices[0]
	if choice.Index != 0 || choice.Message.Role != "assistant" || hasPayload(choice.Message.ToolCalls) || hasPayload(choice.Message.FunctionCall) {
		return ChatOutput{Outcome: ProtocolUnknown}, fmt.Errorf("unsupported chat response message")
	}
	outcome, err := chatFinish(choice.Finish)
	if err != nil {
		return ChatOutput{Outcome: ProtocolUnknown}, err
	}
	if choice.Message.Refusal != nil {
		outcome = Refused
	}
	if choice.Message.Content == nil && outcome != Refused {
		return ChatOutput{Outcome: ProtocolUnknown}, fmt.Errorf("missing chat content")
	}
	usage, err := decodeChatUsage(response.Usage)
	if err != nil {
		return ChatOutput{Outcome: ProtocolUnknown}, err
	}
	output := ChatOutput{ResponseID: response.ID, Model: response.Model, Outcome: outcome, Usage: usage}
	if choice.Message.Content != nil {
		output.Text = *choice.Message.Content
	}
	return output, nil
}

type chatWireUsage struct {
	Input  *int64 `json:"prompt_tokens"`
	Output *int64 `json:"completion_tokens"`
	Total  *int64 `json:"total_tokens"`
}

func decodeChatUsage(usage *chatWireUsage) (ChatUsage, error) {
	if usage == nil || usage.Input == nil || usage.Output == nil || usage.Total == nil {
		return ChatUsage{}, fmt.Errorf("missing chat usage")
	}
	if *usage.Input < 0 || *usage.Output < 0 || *usage.Total < *usage.Input || *usage.Total-*usage.Input != *usage.Output {
		return ChatUsage{}, fmt.Errorf("invalid chat usage")
	}
	return ChatUsage{*usage.Input, *usage.Output, *usage.Total}, nil
}

func validChatIdentity(id, object, model, expected string, choices int) bool {
	return id != "" && object == "chat.completion" && model == expected && choices == 1
}

func hasPayload(raw json.RawMessage) bool {
	return len(raw) != 0 && string(raw) != "null"
}

func chatFinish(reason string) (ChatOutcome, error) {
	switch reason {
	case "stop":
		return Completed, nil
	case "length":
		return OutputLimit, nil
	case "content_filter":
		return Refused, nil
	default:
		return ProtocolUnknown, fmt.Errorf("unsupported chat finish reason")
	}
}

func classifyChatStatus(status int) ChatOutcome {
	switch {
	case status == 401 || status == 403:
		return AuthenticationFailed
	case status == 429:
		return RateLimited
	case status == 408:
		return EffectUnknown
	case status >= 500 && status <= 599:
		return ProviderFailure
	case status >= 400 && status <= 499:
		return InvalidRequest
	default:
		return EffectUnknown
	}
}
