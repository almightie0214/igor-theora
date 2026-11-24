package codex

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ContextTokens 0 means the window is unknown, not a small one.
type Target struct {
	Provider, Model, Effort, ServiceTier string
	ContextTokens                        int
}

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

type Skipped struct {
	Provider string    `json:"provider"`
	Model    string    `json:"model"`
	Account  string    `json:"account,omitempty"`
	Reason   string    `json:"reason"`
	Window   string    `json:"window,omitempty"`
	ResetsAt time.Time `json:"resets_at,omitzero"`
}

// Runs synchronously for one request, never on a shared Client.
type StreamObserver func(StreamEvent) error

// Consumers increment their request-local attempt number on each begin, including account or model switches.
type StreamEvent struct {
	Op, Kind, Text, ItemID, CallID, Name string
	Item, Part                           int
	Target                               TargetAccount
}

// A local delivery failure, not a provider failure; Cause is not unwrapped into provider or auth retry classification.
type ErrStreamObserver struct{ Cause error }

func (e *ErrStreamObserver) Error() string { return "stream observer: " + e.Cause.Error() }

type CLIContext struct {
	Dir         string
	Paths       map[string]string
	IdleTimeout time.Duration
	Tool        StreamObserver
}

type Request struct {
	CLI      *CLIContext    `json:"-"`
	Observer StreamObserver `json:"-"`
	Fallback []Target       `json:"-"`
	Provider string         `json:"-"`
	// ContextTokens is the first target's window. NeedsWindow is the smallest window that sends Items without their own compaction; 0 means no measure yet.
	ContextTokens                      int `json:"-"`
	NeedsWindow                        int `json:"-"`
	Model, Effort, Instructions, RunID string
	CacheKey                           string
	ServiceTier                        string
	OutputSchema                       json.RawMessage `json:",omitempty"`
	Items                              []Item
	Tools                              []ToolSpec
	CacheTTL                           string `json:"CacheTTL,omitempty"`
	Refresh                            bool   `json:"Refresh,omitempty"`
	MaxOutputTokens                    int    `json:"MaxOutputTokens,omitempty"`
}

type Item struct {
	Kind, Role, Text, CallID, Name, Arguments, Output string
	Raw                                               json.RawMessage
	Images                                            []Image
}

type Image struct {
	Mime string
	Data []byte
}

type ToolSpec struct {
	Name, Description string
	Parameters        json.RawMessage
}

type Usage struct {
	Input, Output, CachedInput, CacheWrite5m, CacheWrite1h int
	Known                                                  UsageKnown
}

type RequestUsage struct {
	Model  string
	Usage  Usage
	Failed bool
}

func ReportedInput(requests []RequestUsage) int {
	var input int
	for _, request := range requests {
		if request.Usage.Known.Input {
			input += request.Usage.Input
		}
	}
	return input
}

// A false field means the producer did not observe that field.
type UsageKnown struct {
	Input, CachedInput, Output, CacheWrite5m, CacheWrite1h bool
}

type Response struct {
	AuthRevision             string `json:"-"`
	Provider, Model, Account string
	Tried                    []Tried
	Skipped                  []Skipped `json:"Skipped,omitempty"`
	Quota                    *Quota
	Items                    []Item
	Usage                    Usage
	Status, Error, ErrorCode string
	Served                   []string            `json:"Served,omitempty"`
	ModelHeaders             map[string][]string `json:"ModelHeaders,omitempty"`
	CacheTTL                 string              `json:"CacheTTL,omitempty"`
	Refresh                  bool                `json:"Refresh,omitempty"`
	Agent                    bool                `json:"Agent,omitempty"`
	Effort, ServiceTier      string
}

func (r *Response) recordServed(model string) {
	if model != "" && !slices.Contains(r.Served, model) {
		r.Served = append(r.Served, model)
	}
}

var ErrProviderUnavailable = errors.New("provider_unavailable")

var ErrContextOverflow = errors.New("provider context window exceeded")

var ErrRefreshSkipped = errors.New("cache refresh skipped")

func (r Request) cacheID() string {
	id := r.CacheKey
	if id == "" {
		id = r.RunID
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(id)))
}

type ErrProviderRejected struct {
	Status int
	Body   string
	Cause  error
	// Internal request identity; never serialized or included in Error.
	AuthRevision string `json:"-"`
}

func (e *ErrProviderRejected) Unwrap() error { return e.Cause }

func (e *ErrProviderRejected) Error() string {
	return fmt.Sprintf("provider_rejected (HTTP %d): %s", e.Status, e.Body)
}

type ErrRequestRejected struct {
	Status int
	Body   string
}

func (e *ErrRequestRejected) Error() string {
	return fmt.Sprintf("request_rejected (HTTP %d): %s", e.Status, e.Body)
}

// Unsupported models should back off admission instead of pausing for authentication.
type ErrModelUnsupported struct {
	Status int
	Body   string
}

func (e *ErrModelUnsupported) Unwrap() error { return ErrProviderUnavailable }

// The chain order stays the priority, so no target switch happens.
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

type ErrCreditExhausted struct {
	Status int
	Body   string
}

func (e *ErrCreditExhausted) Unwrap() error { return ErrProviderUnavailable }

func (e *ErrCreditExhausted) Error() string {
	return fmt.Sprintf("credit_exhausted (HTTP %d): %s", e.Status, e.Body)
}

// A zero Until means the reset time was absent or invalid.
// With no other account, exhaustion should be classified like a retry limit.
type ErrAccountExhausted struct {
	Until time.Time
	Body  string
}

func (e *ErrAccountExhausted) Unwrap() error { return ErrProviderUnavailable }

func (e *ErrAccountExhausted) Error() string {
	return fmt.Sprintf("account_exhausted until %s: %s", e.Until.UTC().Format(time.RFC3339), e.Body)
}

// A usage stop, including a 429 with a window at 100% or above or a usage_limit_reached body; Quota holds the response windows.
// The account layer also returns it when no target remains; Quota then holds only the last selection's blocking windows.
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
	} else if req.Refresh {
		body["max_output_tokens"] = 16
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
	if len(req.OutputSchema) > 0 {
		body["text"] = map[string]any{"format": map[string]any{
			"type": "json_schema", "name": "output", "schema": req.OutputSchema, "strict": true,
		}}
	}
	return json.Marshal(body)
}
