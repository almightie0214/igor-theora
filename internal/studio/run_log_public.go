package studio

// RunLogPublicObservation is the complete provider-facing public allowlist.
// Canonical events, raw frames, Tool bodies, reasoning and diagnostics must not
// be embedded in this DTO.
type RunLogPublicObservation struct {
	Constituent string `json:"constituent"`
	Invocation  string `json:"invocation"`
	Sequence    uint64 `json:"sequence"`
	Target      string `json:"target"`
	TargetID    string `json:"target_id"`
	Kind        string `json:"kind"`
	Text        string `json:"text,omitempty"`
	Name        string `json:"name,omitempty"`
	Status      string `json:"status,omitempty"`
}

type RunLogPublicSink func([]RunLogPublicObservation) error

type codexPublicProjection struct {
	request     InvocationRequest
	staged      []RunLogPublicObservation
	stagedBytes int
	textBytes   map[string]int
	callSeen    bool
}

func newCodexPublicProjection(r InvocationRequest) codexPublicProjection {
	return codexPublicProjection{request: r, textBytes: map[string]int{}}
}

func (p *codexPublicProjection) project(frame codexEvent, events []InvocationEvent) ([]RunLogPublicObservation, error) {
	if p.request.OutputContract == "token_assessment" {
		return nil, nil
	}
	var out []RunLogPublicObservation
	for _, event := range events {
		if err := p.projectEvent(frame, event, &out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (p *codexPublicProjection) projectEvent(frame codexEvent, event InvocationEvent, out *[]RunLogPublicObservation) error {
	switch {
	case frame.Type == "response.output_text.delta" && event.Kind == "delta":
		p.textBytes[event.Item] += len(event.Delta)
		return p.appendText(out, publicTextObservation(event, event.Delta))
	case frame.Type == "response.output_item.done" && event.Kind == "content" && event.Content != nil:
		return p.projectContent(frame, event, out)
	case event.Kind == "terminal" && event.Terminal != nil:
		if !p.callSeen {
			p.staged, p.stagedBytes = nil, 0
		}
		*out = append(*out, publicTerminalObservation(event))
	}
	return nil
}

func (p *codexPublicProjection) projectContent(frame codexEvent, event InvocationEvent, out *[]RunLogPublicObservation) error {
	content := event.Content
	switch content.Kind {
	case "text":
		if seen := p.textBytes[content.ID]; seen < len(content.Text) {
			if err := p.appendText(out, publicTextObservation(event, content.Text[seen:])); err != nil {
				return err
			}
		}
		return p.appendText(out, publicItemObservation(event))
	case "tool_call":
		if !p.publicCall(frame, *content.Call) {
			return nil
		}
		p.callSeen = true
		*out = append(*out, p.staged...)
		p.staged, p.stagedBytes = nil, 0
		*out = append(*out, publicCallObservation(event))
	}
	return nil
}

func (p *codexPublicProjection) publicCall(frame codexEvent, call InvocationToolCall) bool {
	if frame.Item.CallID == "" {
		return false
	}
	if _, err := codexCanonicalToolName(p.request, frame.Item.Name); err != nil {
		return false
	}
	_, err := decodeNativeTool(call)
	return err == nil
}

func (p *codexPublicProjection) appendText(out *[]RunLogPublicObservation, observation RunLogPublicObservation) error {
	if p.callSeen {
		*out = append(*out, observation)
		return nil
	}
	p.stagedBytes += len(observation.Text)
	if p.stagedBytes > MaxCodexFrameBytes {
		return ErrConflict
	}
	p.staged = append(p.staged, observation)
	return nil
}

func publicTextObservation(event InvocationEvent, text string) RunLogPublicObservation {
	return RunLogPublicObservation{Constituent: event.ID + "/text", Invocation: event.Invocation, Sequence: event.Sequence, Target: "item", TargetID: event.Item, Kind: "text_append", Text: text}
}

func publicItemObservation(event InvocationEvent) RunLogPublicObservation {
	return RunLogPublicObservation{Constituent: event.ID + "/complete", Invocation: event.Invocation, Sequence: event.Sequence, Target: "item", TargetID: event.Content.ID, Kind: "item_complete"}
}

func publicCallObservation(event InvocationEvent) RunLogPublicObservation {
	return RunLogPublicObservation{Constituent: event.ID + "/call", Invocation: event.Invocation, Sequence: event.Sequence, Target: "call", TargetID: event.Content.Call.ID, Kind: "call", Name: event.Content.Call.Name}
}

func publicTerminalObservation(event InvocationEvent) RunLogPublicObservation {
	return RunLogPublicObservation{Constituent: event.ID + "/terminal", Invocation: event.Invocation, Sequence: event.Sequence, Target: "dispatch", TargetID: event.Invocation, Kind: "terminal", Status: event.Terminal.Reason}
}
