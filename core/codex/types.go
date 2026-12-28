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

	"github.com/almightie0214/igor-theora/core/lang"
)

type Tried struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Account  string `json:"account"`
	Usage    *Usage `json:"usage,omitempty"`
	FailureDetail
}

type Destination struct{ Provider, Model, Account string }

// Left is what answered last, and why it did not answer this request.
type Left struct {
	Destination
	Kind   string // as in FailureDetail
	Window string // the full quota window, when that is the reason
}

// Route keeps a turn's requests on the provider machine that holds the turn's
// prompt cache. The token is valid only at the destination that issued it.
type Route struct {
	Destination
	Token string
}

type StreamEvent struct {
	Text string
	// Restart marks a new attempt. Discard any text from earlier attempts.
	Restart bool
	// Part marks text that starts another message of the same turn, as a CLI agent writes between tool calls.
	Part bool
	// Retry tells of a wait before the request is sent again. Restart follows it.
	Retry *Retry
	// Thought tells that the model thinks or stopped thinking.
	Thought *Thought
}

// Thought holds the next piece of the thinking's summary, or all of it when Done.
// Many models send no summary, or only send it at the end.
type Thought struct {
	Text string
	Done bool
}

// Retry is the wait before one more try. Busy says the provider had too much to do; otherwise
// it could not be reached or the answer broke off.
type Retry struct {
	Busy bool      `json:"busy,omitzero"`
	At   time.Time `json:"at"`
	Try  int       `json:"try"`
	Of   int       `json:"of"`
}

// Stream runs synchronously on the response reader goroutine. A slow callback delays reads.
type Stream func(StreamEvent)

func (s Stream) Text(text string) {
	if s != nil && text != "" {
		s(StreamEvent{Text: text})
	}
}

// Thinking tells a stream of one stretch of thinking after another.
type Thinking struct {
	on   bool
	text string
}

// Add begins a stretch, with or without words, or adds words to the one that is on.
func (t *Thinking) Add(s Stream, text string) {
	if t.on && text == "" {
		return
	}
	t.on = true
	t.text += text
	if s != nil {
		s(StreamEvent{Thought: &Thought{Text: text}})
	}
}

// End ends the stretch, if one is on.
func (t *Thinking) End(s Stream) {
	if !t.on {
		return
	}
	text := t.text
	*t = Thinking{}
	if s != nil {
		s(StreamEvent{Thought: &Thought{Text: text, Done: true}})
	}
}

type Request struct {
	Destination                        Destination `json:"-"`
	Stream                             Stream      `json:"-"`
	Model, Effort, Instructions, RunID string
	ServiceTier                        string
	Items                              []Item
	Tools                              []ToolSpec
	// LongCache marks zero-based input item endings.
	LongCache []int
	Preferred Destination
	// Answered is what answered last, though the person may have chosen another model since.
	Answered          Destination `json:"-"`
	Route             Route       `json:"-"`
	DeveloperContract bool        `json:"-"`
	// Thoughts asks for a summary of the thinking, for a person to read.
	Thoughts bool `json:"-"`
	// ReadOnly leaves out the agents that run commands of their own: nothing may change by this request.
	ReadOnly bool
	// Once reports a transient failure instead of retrying it, for a request whose
	// failure only leaves something unknown.
	Once bool
}

type Item struct {
	ReasoningAccount                                  string `json:"-"`
	Kind, Role, Text, CallID, Name, Arguments, Output string
	Raw                                               json.RawMessage
	Images                                            []Image
	Files                                             []File
}

type Image struct {
	Mime string
	Data []byte
}

const (
	MimePDF  = "application/pdf"
	MimeText = "text/plain"
)

// File is a PDF or a UTF-8 text a person attached to a message.
type File struct {
	Name, Mime string
	Data       []byte
}

// Text is a text file as a provider reads it: its name, then its content.
func (f File) Text() string {
	return "[첨부 파일] " + f.Name + "\n" + string(f.Data)
}

// stored keeps the file whole, the part a transcript reads back.
func (f File) stored() map[string]any {
	if f.Mime == MimeText {
		return map[string]any{"type": "input_text", "filename": f.Name, "text": string(f.Data)}
	}
	return map[string]any{"type": "input_file", "filename": f.Name,
		"file_data": "data:" + f.Mime + ";base64," + base64.StdEncoding.EncodeToString(f.Data)}
}

// sent is the part a Responses endpoint receives: a PDF whole, text as words.
// Whether the endpoint reads a PDF is its own answer to the request.
func (f File) sent() map[string]any {
	if f.Mime == MimePDF {
		return f.stored()
	}
	return map[string]any{"type": "input_text", "text": f.Text()}
}

type ToolSpec struct {
	Builtin           string `json:",omitempty"`
	Name, Description string
	Parameters        json.RawMessage
}

type Usage struct {
	Input, Output, CachedInput, CacheWrite5m, CacheWrite1h, CacheWrite int
	Known                                                              UsageKnown
}

// A false field means the producer did not observe that field.
type UsageKnown struct {
	Input, CachedInput, Output, CacheWrite5m, CacheWrite1h, CacheWrite bool
}

// ResponseTiming uses the local clock, including time spent retrying the request.
// A missing stream milestone is unknown, never a zero-duration measurement.
type ResponseTiming struct {
	Start       time.Time `json:"start,omitzero"`
	FirstOutput time.Time `json:"first_output,omitzero"`
	FirstTool   time.Time `json:"first_tool,omitzero"`
	End         time.Time `json:"end,omitzero"`
}
type Response struct {
	ExternalRevision         string         `json:"external_revision,omitempty"`
	ExternalSession          string         `json:"external_session,omitempty"`
	ResponseID               string         `json:"-"`
	Timing                   ResponseTiming `json:"timing,omitzero"`
	ReasoningTokens          *int           `json:"reasoning_tokens,omitempty"`
	AuthRevision             string         `json:"-"`
	Provider, Model, Account string
	Tried                    []Tried
	Left                     *Left `json:"-"`
	Quota                    *Quota
	Items                    []Item
	Usage                    Usage
	Status, Error, ErrorCode string
	Served                   []string            `json:"Served,omitempty"`
	ModelHeaders             map[string][]string `json:"ModelHeaders,omitempty"`
	Effort, ServiceTier      string
	Route                    string `json:"-"`
}

func (r *Response) recordServed(model string) {
	if model != "" && !slices.Contains(r.Served, model) {
		r.Served = append(r.Served, model)
	}
}

var ErrProviderUnavailable = errors.New("provider_unavailable")

var ErrContextOverflow = errors.New("provider context window exceeded")

func (r Request) cacheID() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(r.RunID)))
}

type ErrProviderRejected struct {
	Status int
	Body   string
	Cause  error `json:"-"`
	// Internal request identity; never serialized or included in Error.
	AuthRevision string `json:"-"`
}

func rejectionText(body string) *lang.Text {
	for _, line := range []*lang.Text{
		lang.Textf("키가 거부됨"), lang.Textf("CLI 계정 접근이 거부되었습니다"), lang.Textf("CLI 로그인이 필요합니다"),
		lang.Textf("Claude Code 로그인이 필요합니다"), lang.Textf("Codex에서 ChatGPT 구독 계정으로 로그인하세요"),
	} {
		if line.Error() == body {
			return line
		}
	}
	return lang.Textf("%s", body)
}

func (e *ErrProviderRejected) Unwrap() error {
	if e.Cause != nil {
		return e.Cause
	}
	return rejectionText(e.Body)
}
func (e *ErrProviderRejected) Error() string {
	return fmt.Sprintf("provider_rejected (HTTP %d): %s", e.Status, e.Body)
}

type ErrRequestRejected struct {
	Status int
	Body   string
}

func (e *ErrRequestRejected) Unwrap() error {
	for _, line := range []*lang.Text{lang.Textf("그림 입력 미지원"), lang.Textf("PDF 입력 미지원"), lang.Textf("Codex PDF 입력 미지원")} {
		if e.Body == line.Error() {
			return line
		}
	}
	return nil
}

func (e *ErrRequestRejected) Error() string {
	return fmt.Sprintf("request_rejected (HTTP %d): %s", e.Status, e.Body)
}

// Unsupported models should back off admission instead of pausing for authentication.
type ErrModelUnsupported struct {
	Status int
	Body   string
}

func (e *ErrModelUnsupported) Unwrap() []error {
	line := lang.Textf("Claude Code 모델을 사용할 수 없습니다")
	if e.Body == line.Error() {
		return []error{ErrProviderUnavailable, line}
	}
	return []error{ErrProviderUnavailable}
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

// A usage stop, including a 429 with a window at 100% or above or a usage_limit_reached body; Quota holds the response windows.
// The account layer also returns it when no target remains; Quota then holds only the last selection's blocking windows.
type ErrQuotaReached struct {
	Quota Quota
	Body  string
}

func (e *ErrQuotaReached) Unwrap() []error {
	for _, line := range []*lang.Text{lang.Textf("CLI 구독 한도 소진"), lang.Textf("Claude Code 구독 한도 소진")} {
		if e.Body == line.Error() {
			return []error{ErrProviderUnavailable, line}
		}
	}
	return []error{ErrProviderUnavailable}
}

func (e *ErrQuotaReached) Error() string {
	return fmt.Sprintf("quota_reached: %s", e.Body)
}

type ErrWebSearchUnsupported struct{ Provider string }

func (e *ErrWebSearchUnsupported) Error() string { return e.Unwrap().Error() }
func (e *ErrWebSearchUnsupported) Unwrap() error {
	return lang.Errorf("웹 검색이 없는 provider: %s", e.Provider)
}

func (r Request) CheckBuiltin(provider string) error {
	for _, tool := range r.Tools {
		if tool.Builtin == "" {
			continue
		}
		if provider != "openai" && provider != "codex" {
			return &ErrWebSearchUnsupported{Provider: provider}
		}
		if tool.Builtin != "web_search" {
			return lang.Errorf("알 수 없는 내장 도구: %s", tool.Builtin)
		}
	}
	return nil
}

func (i Item) MarshalJSON() ([]byte, error) {
	if len(i.Raw) != 0 && (i.Kind == "web_search_call" || i.Kind == "message") {
		return i.Raw, nil
	}
	switch i.Kind {
	case "reasoning":
		if !json.Valid(i.Raw) {
			return nil, errors.New("invalid reasoning JSON")
		}
		return i.Raw, nil
	case "message":
		return json.Marshal(i.messageBody(File.stored, false))
	case "function_call":
		return json.Marshal(map[string]string{"type": i.Kind, "call_id": i.CallID, "name": i.Name, "arguments": i.Arguments})
	case "function_call_output":
		return json.Marshal(map[string]string{"type": i.Kind, "call_id": i.CallID, "output": i.Output})
	default:
		return nil, errors.New("unsupported request item kind")
	}
}

func (i Item) messageBody(file func(File) map[string]any, breakpoint bool) map[string]any {
	kind := "input_text"
	if i.Role == "assistant" {
		kind = "output_text"
	}
	content := []map[string]any{{"type": kind, "text": i.Text}}
	if i.Role == "user" {
		for _, image := range i.Images {
			content = append(content, map[string]any{"type": "input_image",
				"image_url": "data:" + image.Mime + ";base64," + base64.StdEncoding.EncodeToString(image.Data)})
		}
		for _, f := range i.Files {
			content = append(content, file(f))
		}
	}
	if breakpoint {
		content[len(content)-1]["prompt_cache_breakpoint"] = map[string]string{"mode": "explicit"}
	}
	return map[string]any{"type": i.Kind, "role": i.Role, "content": content}
}

// contentPart is one part of a message as a Responses request or a transcript holds it.
type contentPart struct {
	Type, Text  string
	Annotations []json.RawMessage
	ImageURL    string `json:"image_url"`
	Filename    string `json:"filename"`
	FileData    string `json:"file_data"`
}

// attach takes a part of a person's message that is an image or a file and reports whether it was one.
func (i *Item) attach(part contentPart) (bool, error) {
	switch {
	case part.Type == "input_image":
		mime, data, err := decodeDataURL(part.ImageURL)
		if err != nil {
			return false, err
		}
		i.Images = append(i.Images, Image{Mime: mime, Data: data})
	case part.Type == "input_file":
		mime, data, err := decodeDataURL(part.FileData)
		if err != nil {
			return false, err
		}
		i.Files = append(i.Files, File{Name: part.Filename, Mime: mime, Data: data})
	case part.Type == "input_text" && part.Filename != "":
		i.Files = append(i.Files, File{Name: part.Filename, Mime: MimeText, Data: []byte(part.Text)})
	default:
		return false, nil
	}
	return true, nil
}

func (i *Item) UnmarshalJSON(raw []byte) error {
	var v struct {
		Type      string        `json:"type"`
		Role      string        `json:"role"`
		CallID    string        `json:"call_id"`
		Name      string        `json:"name"`
		Arguments string        `json:"arguments"`
		Output    string        `json:"output"`
		Content   []contentPart `json:"content"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return errors.New("invalid response item JSON")
	}
	*i = Item{Kind: v.Type, Role: v.Role, CallID: v.CallID, Name: v.Name, Arguments: v.Arguments, Output: v.Output}
	var text strings.Builder
	for _, part := range v.Content {
		if i.Kind == "message" && i.Role == "user" {
			attached, err := i.attach(part)
			if err != nil {
				return err
			}
			if attached {
				continue
			}
		}
		text.WriteString(part.Text)
		if i.Role == "assistant" && len(part.Annotations) != 0 {
			i.Raw = slices.Clone(raw)
		}
	}
	i.Text = text.String()
	if i.Kind == "web_search_call" {
		i.Raw = slices.Clone(raw)
	}
	if i.Kind == "reasoning" || i.Kind == "thinking" || i.Kind == "redacted_thinking" {
		i.Kind = "reasoning"
		i.Raw = append(json.RawMessage(nil), raw...)
	}
	return nil
}

// decodeDataURL reads the base64 data URL of an attached image or file.
func decodeDataURL(url string) (mime string, data []byte, err error) {
	mime, encoded, ok := strings.Cut(url, ";base64,")
	if !ok || !strings.HasPrefix(mime, "data:") || len(mime) == len("data:") {
		return "", nil, errors.New("invalid input attachment data URL")
	}
	data, err = base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", nil, fmt.Errorf("decode input attachment base64: %w", err)
	}
	return strings.TrimPrefix(mime, "data:"), data, nil
}

// responsesInput is the items as a Responses endpoint receives them: a message
// with files in their sent form, every other item in its stored form.
func responsesInput(items []Item) []any {
	input := make([]any, len(items))
	for n, item := range items {
		if item.Kind == "message" && len(item.Files) > 0 {
			input[n] = item.messageBody(File.sent, false)
		} else {
			input[n] = item
		}
	}
	return input
}

func responsesBody(req Request, endpoint string) ([]byte, error) {
	include := endpoint == "openai" || endpoint == "chatgpt"
	if err := req.CheckBuiltin(req.Destination.Provider); err != nil {
		return nil, err
	}
	includes := []string{"reasoning.encrypted_content"}
	toolList := make([]any, 0, len(req.Tools))
	for _, tool := range req.Tools {
		if tool.Builtin != "" {
			toolList = append(toolList, map[string]string{"type": tool.Builtin})
			includes = append(includes, "web_search_call.action.sources")
			continue
		}
		toolList = append(toolList, map[string]any{"type": "function", "name": tool.Name,
			"description": tool.Description, "parameters": tool.Parameters, "strict": false})
	}
	input := responsesInput(req.Items)
	body := map[string]any{"model": req.Model, "instructions": req.Instructions,
		"input": input, "tools": toolList, "parallel_tool_calls": true,
		"prompt_cache_key": req.cacheID(),
		"store":            false, "stream": true}
	// A model whose list names no effort takes no reasoning settings.
	if req.Effort != "" {
		body["reasoning"] = map[string]string{"effort": req.Effort, "summary": "auto"}
	}
	// OpenAI always sends tool_choice; xAI rejects it when no tools are supplied.
	if include || len(req.Tools) > 0 {
		body["tool_choice"] = "auto"
	}
	if include {
		body["include"] = includes
		if req.ServiceTier != "" && req.ServiceTier != "default" {
			body["service_tier"] = req.ServiceTier
		}
	}
	switch endpoint {
	case "openai":
		openAICache(req, input, body)
	case "coral":
		ttl, _ := cacheKept(endpoint, req.Model)
		body["prompt_cache_options"] = map[string]string{"ttl": ttl}
	}
	return json.Marshal(body)
}
