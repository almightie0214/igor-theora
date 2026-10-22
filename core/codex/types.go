// Package codex implements the Phase 1 OAuth and Responses protocol.
package codex

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Target is one entry of a role's model chain. ContextTokens is that model's
// own window; 0 means the window is unknown, not a small one.
type Target struct {
	Provider, Model, Effort, ServiceTier string
	ContextTokens                        int
}

// TargetAccount identifies a response for cache-cost comparisons.
type TargetAccount struct{ Provider, Model, Account string }

func (t TargetAccount) Changed(next TargetAccount) bool {
	return t.Provider != "" && t.Model != "" && t.Account != "" &&
		next.Provider != "" && next.Model != "" && next.Account != "" && t != next
}

func (r Response) Target() TargetAccount {
	return TargetAccount{Provider: r.Provider, Model: r.Model, Account: r.Account}
}

type Tried struct {
	Provider, Model, Account, ErrorCode string
	Usage                               Usage
}

// StreamObserver runs synchronously for one request, never on a shared Client.
type StreamObserver func(StreamEvent) error

// StreamEvent identifies an output within the current transport attempt.
// Consumers increment their request-local attempt number on each begin, including
// account/model switches. Item and Part are provider output/content indexes.
// Kind is text, summary (thinking summary), or arguments.
type StreamEvent struct {
	Op, Kind, Text, ItemID, CallID, Name string
	Item, Part                           int
	Target                               TargetAccount
}

// ErrStreamObserver is a local delivery failure, not a provider failure.
// Cause is intentionally not unwrapped into provider/auth retry classification.
type ErrStreamObserver struct{ Cause error }

func (e *ErrStreamObserver) Error() string { return "stream observer: " + e.Cause.Error() }

type Request struct {
	Observer StreamObserver `json:"-"`
	Fallback []Target       `json:"-"`
	Provider string         `json:"-"`
	// ContextTokens is the first target's window. NeedsWindow is the smallest
	// window that sends Items without a compaction of their own; 0 means the
	// conversation has no measure yet.
	ContextTokens                      int `json:"-"`
	NeedsWindow                        int `json:"-"`
	Model, Effort, Instructions, RunID string
	CacheKey                           string
	ServiceTier                        string
	OutputSchema                       json.RawMessage `json:",omitempty"`
	Items                              []Item
	Tools                              []ToolSpec
	CacheTTL                           string `json:"CacheTTL,omitempty"` // provider prompt cache time (§8.2)
	// MaxOutputTokens caps the output of a measured request; 0 omits it.
	MaxOutputTokens int `json:"MaxOutputTokens,omitempty"`
}

type Item struct {
	Kind, Role, Text, CallID, Name, Arguments, Output string
	Raw                                               json.RawMessage
	// Images are input parts of user messages only.
	Images []Image
}

type Image struct {
	Mime string
	Data []byte
}

type ToolSpec struct {
	Name, Description string
	Parameters        json.RawMessage
}

type Usage struct{ Input, Output, CachedInput int }

type Response struct {
	Provider, Model, Account string
	Tried                    []Tried
	Quota                    *Quota
	Items                    []Item
	Usage                    Usage
	Status, Error, ErrorCode string
	CacheTTL                 string `json:"CacheTTL,omitempty"` // cache time the request applied (§8.2)
}

var ErrProviderUnavailable = errors.New("provider_unavailable")

var ErrContextOverflow = errors.New("provider context window exceeded")

// cacheID defaults to the run id for callers without an attempt cache key.
func (r Request) cacheID() string {
	if r.CacheKey != "" {
		return r.CacheKey
	}
	return r.RunID
}

type ErrProviderRejected struct {
	Status int
	Body   string
	Cause  error
}

func (e *ErrProviderRejected) Unwrap() error { return e.Cause }

func (e *ErrProviderRejected) Error() string {
	return fmt.Sprintf("provider_rejected (HTTP %d): %s", e.Status, e.Body)
}

// ErrModelUnsupported is an HTTP 400 whose body says the model is not
// supported. Unwrap is ErrProviderUnavailable so admission backs off
// instead of pausing for authentication.
type ErrModelUnsupported struct {
	Status int
	Body   string
}

func (e *ErrModelUnsupported) Unwrap() error { return ErrProviderUnavailable }

// ErrWindowTooSmall is the chosen target's window refusing this request as it
// is. The chain order stays the priority, so no target switch happens.
type ErrWindowTooSmall struct {
	Provider, Model string
	ContextTokens   int
}

func (e *ErrWindowTooSmall) Error() string {
	return fmt.Sprintf("context window too small: %s/%s %d", e.Provider, e.Model, e.ContextTokens)
}

func (e *ErrModelUnsupported) Error() string {
	return fmt.Sprintf("model_unsupported (HTTP %d): %s", e.Status, e.Body)
}

// ErrCreditExhausted indicates an exhausted credit balance or spend limit.
type ErrCreditExhausted struct {
	Status int
	Body   string
}

func (e *ErrCreditExhausted) Unwrap() error { return ErrProviderUnavailable }

func (e *ErrCreditExhausted) Error() string {
	return fmt.Sprintf("credit_exhausted (HTTP %d): %s", e.Status, e.Body)
}

// ErrAccountExhausted is a 429 that will not succeed until Until.
// A zero Until means the reset time was absent or invalid.
// Unwrap is ErrProviderUnavailable so a caller with no other account
// classifies the run the same way as a retry limit.
type ErrAccountExhausted struct {
	Until time.Time
	Body  string
}

func (e *ErrAccountExhausted) Unwrap() error { return ErrProviderUnavailable }

func (e *ErrAccountExhausted) Error() string {
	return fmt.Sprintf("account_exhausted until %s: %s", e.Until.UTC().Format(time.RFC3339), e.Body)
}

// ErrQuotaReached is a 429 caused by usage: a header window at 100% or a
// Codex usage_limit_reached body. Quota holds the windows that 429 reported.
type ErrQuotaReached struct {
	Quota Quota
	Body  string
}

func (e *ErrQuotaReached) Unwrap() error { return ErrProviderUnavailable }

func (e *ErrQuotaReached) Error() string {
	return fmt.Sprintf("quota_reached: %s", e.Body)
}

func (i Item) MarshalJSON() ([]byte, error) {
	switch i.Kind {
	case "reasoning":
		if !json.Valid(i.Raw) {
			return nil, errors.New("invalid reasoning JSON")
		}
		return i.Raw, nil
	case "message":
		kind := "input_text"
		if i.Role == "assistant" {
			kind = "output_text"
		}
		content := []any{map[string]string{"type": kind, "text": i.Text}}
		if i.Role == "user" {
			for _, image := range i.Images {
				content = append(content, map[string]string{"type": "input_image",
					"image_url": "data:" + image.Mime + ";base64," + base64.StdEncoding.EncodeToString(image.Data)})
			}
		}
		return json.Marshal(map[string]any{"type": i.Kind, "role": i.Role, "content": content})
	case "function_call":
		return json.Marshal(map[string]string{"type": i.Kind, "call_id": i.CallID, "name": i.Name, "arguments": i.Arguments})
	case "function_call_output":
		return json.Marshal(map[string]string{"type": i.Kind, "call_id": i.CallID, "output": i.Output})
	default:
		return nil, errors.New("unsupported request item kind")
	}
}

func (i *Item) UnmarshalJSON(raw []byte) error {
	var v struct {
		Type      string `json:"type"`
		Role      string `json:"role"`
		CallID    string `json:"call_id"`
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
		Output    string `json:"output"`
		Content   []struct {
			Type, Text string
			ImageURL   string `json:"image_url"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return errors.New("invalid response item JSON")
	}
	*i = Item{Kind: v.Type, Role: v.Role, CallID: v.CallID, Name: v.Name, Arguments: v.Arguments, Output: v.Output}
	var text strings.Builder
	for _, part := range v.Content {
		if i.Kind == "message" && i.Role == "user" && part.Type == "input_image" {
			image, err := decodeImage(part.ImageURL)
			if err != nil {
				return err
			}
			i.Images = append(i.Images, image)
		} else {
			text.WriteString(part.Text)
		}
	}
	i.Text = text.String()
	if i.Kind == "reasoning" {
		i.Raw = append(json.RawMessage(nil), raw...)
	}
	return nil
}

func decodeImage(url string) (Image, error) {
	mime, data, ok := strings.Cut(url, ";base64,")
	if !ok || !strings.HasPrefix(mime, "data:") || len(mime) == len("data:") {
		return Image{}, errors.New("invalid input image data URL")
	}
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return Image{}, fmt.Errorf("decode input image base64: %w", err)
	}
	return Image{Mime: strings.TrimPrefix(mime, "data:"), Data: decoded}, nil
}

func requestBody(req Request) ([]byte, error) {
	return responsesBody(req, true)
}

func responsesBody(req Request, include bool) ([]byte, error) {
	toolList := make([]any, 0, len(req.Tools))
	for _, tool := range req.Tools {
		toolList = append(toolList, map[string]any{"type": "function", "name": tool.Name,
			"description": tool.Description, "parameters": tool.Parameters, "strict": false})
	}
	items := req.Items
	if items == nil {
		items = []Item{}
	}
	body := map[string]any{"model": req.Model, "instructions": req.Instructions,
		"input": items, "tools": toolList, "parallel_tool_calls": true,
		"prompt_cache_key": req.cacheID(),
		"reasoning":        map[string]string{"effort": req.Effort, "summary": "auto"},
		"store":            false, "stream": true}
	if req.MaxOutputTokens > 0 {
		body["max_output_tokens"] = req.MaxOutputTokens
	}
	// Codex always sends tool_choice; xAI rejects it when no tools are supplied.
	if include || len(req.Tools) > 0 {
		body["tool_choice"] = "auto"
	}
	if include {
		body["include"] = []string{"reasoning.encrypted_content"}
		if req.ServiceTier != "" && req.ServiceTier != "default" {
			body["service_tier"] = req.ServiceTier
		}
	}
	// Empty schema keeps the current body: no text key for Codex or xAI.
	if len(req.OutputSchema) > 0 {
		body["text"] = map[string]any{"format": map[string]any{
			"type": "json_schema", "name": "output", "schema": req.OutputSchema, "strict": true,
		}}
	}
	return json.Marshal(body)
}
