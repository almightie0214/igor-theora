package studio

import "encoding/json"

type codexSummaryPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func codexMetadataEvent(kind string) bool {
	return kind == "codex.response.metadata" || kind == "response.metadata" || kind == "responsesapi.websocket_timing"
}

// Pinned Codex client treats these as non-semantic telemetry. They cannot start
// a response, supply usage, authorize a Tool or extend a completed stream.
func (s *codexDecodeState) acceptMetadata(e codexEvent) error {
	if s.terminal {
		return ErrConflict
	}
	if s.response != "" && e.Response.ID != "" && e.Response.ID != s.response {
		return ErrConflict
	}
	return nil
}

// Summary events are auxiliary progress, not assistant output or Tool authority.
// The completed reasoning item's full body remains protected private evidence;
// known summary events must never erase it or enable unsupported private replay.
func (s *codexDecodeState) acceptReasoningSummary(e codexEvent) error {
	if s.active == nil || s.active.Type != "reasoning" || e.SummaryIndex == nil || *e.SummaryIndex < 0 {
		return ErrConflict
	}
	if e.Index != nil && *e.Index != len(s.items) {
		return ErrConflict
	}
	if e.ItemID != "" && e.ItemID != s.active.ID {
		return ErrConflict
	}
	if e.Type == "response.reasoning_summary_text.done" && e.ItemID == "" {
		return ErrConflict
	}
	switch e.Type {
	case "response.reasoning_summary_part.added", "response.reasoning_summary_part.done":
		if e.Part.Type != "summary_text" {
			return ErrUnavailable
		}
	}
	return nil
}

func (s *codexDecodeState) finishReasoningItem(id string, e codexEvent) error {
	index := uint64(len(s.items))
	private := CodexPrivateMaterial{
		Ref:              InvocationPrivateRef{Scope: s.request.Scope, Reference: id + "/private"},
		SourceInvocation: s.request.ID, OutputIndex: &index,
		ExactBody: append(json.RawMessage(nil), e.RawItem...),
	}
	if err := validateExactPrivateItem(private); err != nil {
		return err
	}
	s.out.Private = append(s.out.Private, private)
	return nil
}
