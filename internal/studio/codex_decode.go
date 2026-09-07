package studio

import (
	"encoding/json"
	"fmt"
	"reflect"
)

type codexItem struct {
	ID        string             `json:"id"`
	Type      string             `json:"type"`
	Status    string             `json:"status"`
	CallID    string             `json:"call_id"`
	Name      string             `json:"name"`
	Arguments string             `json:"arguments"`
	Encrypted string             `json:"encrypted_content"`
	Summary   []codexSummaryPart `json:"summary"`
	Content   []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}
type codexResponse struct {
	ID     string          `json:"id"`
	Status string          `json:"status"`
	Output []codexItem     `json:"output"`
	Usage  json.RawMessage `json:"usage"`
}
type codexEvent struct {
	RawItem   json.RawMessage `json:"-"`
	Text      string          `json:"text"`
	Arguments string          `json:"arguments"`
	Part      struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"part"`
	Type         string        `json:"type"`
	Index        *int          `json:"output_index"`
	ContentIndex *int          `json:"content_index"`
	SummaryIndex *int          `json:"summary_index"`
	ItemID       string        `json:"item_id"`
	Delta        string        `json:"delta"`
	Item         codexItem     `json:"item"`
	Response     codexResponse `json:"response"`
}
type CodexDecodedInvocation struct {
	StreamFailure *CodexStreamFailure `json:",omitempty"`
	streamRead    *CodexStreamFailure
	HTTPError     *CodexHTTPError `json:",omitempty"`
	Events        []InvocationEvent
	Result        InvocationResult
	Mappings      []NativeCallMapping
	Private       []CodexPrivateMaterial
}
type codexDecodeState struct {
	request  InvocationRequest
	out      CodexDecodedInvocation
	response string
	items    []codexItem
	active   *codexItem
	partial  string
	hasDelta bool
	terminal bool
	mirror   codexMirrorState
}

func (s *codexDecodeState) emit(e InvocationEvent) {
	e.Version = InvocationVersion
	e.Invocation = s.request.ID
	e.Sequence = uint64(len(s.out.Events))
	e.ID = fmt.Sprintf("%s/event/%d", s.request.ID, e.Sequence)
	s.out.Events = append(s.out.Events, e)
}
func decodeCodexFrames(r InvocationRequest, frames []json.RawMessage) (CodexDecodedInvocation, error) {
	if _, _, err := CanonicalInvocationRequest(r); err != nil {
		return failedCodexDecode("request_validation", -1, nil, err)
	}
	if r.Scope.Provider != "openai" || !codexProtocol(r.Scope.Protocol) {
		return failedCodexDecode("request_validation", -1, nil, ErrUnavailable)
	}
	s := codexDecodeState{request: r}
	for index, raw := range frames {
		if string(raw) == "[DONE]" {
			if !s.terminal {
				return failedCodexDecode("terminal_marker", index, raw, ErrConflict)
			}
			continue
		}
		var e codexEvent
		if err := decodeCodexJSON(raw, &e); err != nil {
			return failedCodexDecode("event_json", index, raw, err)
		}
		var envelope struct {
			Item json.RawMessage `json:"item"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return failedCodexDecode("item_json", index, raw, ErrConflict)
		}
		e.RawItem = envelope.Item
		if err := s.apply(e); err != nil {
			return failedCodexDecode("event_apply", index, raw, err)
		}
	}
	if !s.terminal {
		return failedCodexDecode("missing_terminal", len(frames), nil, ErrConflict)
	}
	result, err := AssembleInvocation(r, s.out.Events)
	if err != nil {
		return failedCodexDecode("assemble", len(frames), nil, err)
	}
	if err = ValidateNativeCallMappings(r, result, s.out.Mappings); err != nil {
		return failedCodexDecode("mapping_validation", len(frames), nil, err)
	}
	s.out.Result = result
	return s.out, nil
}
func (s *codexDecodeState) apply(e codexEvent) error {
	if codexMetadataEvent(e.Type) {
		return s.acceptMetadata(e)
	}
	if s.terminal {
		return ErrConflict
	}
	if s.response == "" {
		return s.startResponse(e)
	}
	switch e.Type {
	case "response.in_progress":
		if e.Response.ID != s.response || e.Response.Status != "in_progress" {
			return ErrConflict
		}
	case "response.reasoning_summary_part.added", "response.reasoning_summary_part.done", "response.reasoning_summary_text.delta", "response.reasoning_summary_text.done":
		return s.acceptReasoningSummary(e)
	case "response.output_item.added":
		return s.addItem(e)
	case "response.content_part.added", "response.content_part.done", "response.output_text.done", "response.function_call_arguments.done":
		return s.checkMirror(e)
	case "response.output_text.delta", "response.function_call_arguments.delta":
		return s.delta(e)
	case "response.output_item.done":
		return s.finishItem(e)
	case "response.completed", "response.failed", "response.incomplete":
		return s.finish(e)
	default:
		return ErrUnavailable
	}
	return nil
}

func (s *codexDecodeState) startResponse(e codexEvent) error {
	if e.Type != "response.created" || e.Response.ID == "" || e.Response.Status != "in_progress" {
		return ErrConflict
	}
	s.response = e.Response.ID
	s.emit(InvocationEvent{Kind: "start"})
	return nil
}
func (s *codexDecodeState) addItem(e codexEvent) error {
	if s.active != nil || e.Index == nil || *e.Index != len(s.items) || e.Item.ID == "" {
		return ErrConflict
	}
	if !s.uniqueItem(e.Item) {
		return ErrConflict
	}
	switch e.Item.Type {
	case "message":
		if len(e.Item.Content) != 0 {
			return ErrConflict
		}
	case "function_call":
		if e.Item.CallID == "" || e.Item.Name == "" || e.Item.Arguments != "" {
			return ErrConflict
		}

	case "reasoning":
	default:
		return ErrUnavailable
	}
	s.active = &e.Item
	s.partial = ""
	s.hasDelta = false
	s.mirror = codexMirrorState{}
	return nil
}
func (s *codexDecodeState) uniqueItem(item codexItem) bool {
	for _, old := range s.items {
		if old.ID == item.ID || (item.CallID != "" && old.CallID == item.CallID) {
			return false
		}
	}
	return true
}
func (s *codexDecodeState) delta(e codexEvent) error {
	if !s.matchesActive(e) || e.ItemID != s.active.ID || e.Delta == "" || s.mirror.done {
		return ErrConflict
	}
	if e.Type == "response.output_text.delta" {
		if s.active.Type != "message" || e.ContentIndex == nil || *e.ContentIndex != 0 {
			return ErrUnavailable
		}
	} else if s.active.Type != "function_call" {
		return ErrConflict
	}
	s.partial += e.Delta
	s.hasDelta = true
	s.emit(InvocationEvent{Kind: "delta", Item: s.itemID(), Delta: e.Delta})
	return nil
}
func (s *codexDecodeState) matchesActive(e codexEvent) bool {
	return s.active != nil && e.Index != nil && *e.Index == len(s.items)
}
func (s *codexDecodeState) itemID() string {
	return fmt.Sprintf("%s/item/%d", s.request.ID, len(s.items))
}
func codexDoneIdentity(a, b codexItem) bool {
	return a.ID == b.ID && a.Type == b.Type && a.CallID == b.CallID && a.Name == b.Name && (b.Status == "completed" || b.Type == "reasoning")
}
func (s *codexDecodeState) finishItem(e codexEvent) error {
	if !s.matchesActive(e) {
		return ErrConflict
	}
	if !codexDoneIdentity(*s.active, e.Item) {
		return ErrConflict
	}
	c := InvocationContent{ID: s.itemID(), Role: "assistant"}
	switch e.Item.Type {
	case "message":
		if len(e.Item.Content) != 1 || e.Item.Content[0].Type != "output_text" {
			return ErrUnavailable
		}
		c.Kind = "text"
		c.Text = e.Item.Content[0].Text
	case "function_call":
		if err := s.finishToolCall(&c, e.Item); err != nil {
			return err
		}
	case "reasoning":
		if err := s.finishReasoningItem(c.ID, e); err != nil {
			return err
		}
	default:
		return ErrUnavailable
	}
	if c.Kind != "" {
		text := c.Text
		if c.Call != nil {
			text = string(c.Call.Arguments)
		}
		if (s.hasDelta || s.mirror.done) && text != s.partial {
			return ErrConflict
		}
		s.emit(InvocationEvent{Kind: "content", Content: &c})
	}
	s.items = append(s.items, e.Item)
	s.active = nil
	return nil
}
func codexOutputEqual(a, b []codexItem) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !reflect.DeepEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}
func (s *codexDecodeState) finish(e codexEvent) error {
	if e.Response.ID != s.response {
		return ErrConflict
	}
	if e.Type == "response.completed" {
		if s.active != nil || !codexOutputEqual(e.Response.Output, s.items) {
			return ErrConflict
		}
	}
	// Failure output may contain unfinished items. Only previously completed
	// content remains usable; deltas remain observations in the common evidence.
	reason := "failed"
	switch e.Type {
	case "response.completed":
		if e.Response.Status != "completed" {
			return ErrConflict
		}
		reason = "completed"
		if len(s.out.Mappings) > 0 {
			reason = "tool_calls"
		}
	case "response.failed":
		if e.Response.Status != "failed" {
			return ErrConflict
		}
	case "response.incomplete":
		if e.Response.Status != "incomplete" {
			return ErrConflict
		}
		reason = "unknown"
	}
	usage, err := decodeCodexUsage(e.Response.Usage)
	if err != nil {
		return err
	}
	s.emit(InvocationEvent{Kind: "usage", Usage: &usage})
	s.emit(InvocationEvent{Kind: "terminal", Terminal: &InvocationTerminal{Reason: reason, Delivery: "received", Effect: "ended", Evidence: s.response + "/" + e.Type}})
	s.terminal = true
	return nil
}
