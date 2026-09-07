package studio

import (
	"encoding/json"
	"strings"
)

func (s *codexDecodeState) finish(e codexEvent) error {
	fields := terminalObject(e.RawResponse)
	if e.Response.ID != s.response {
		return terminalFailure("terminal_id_mismatch", ErrConflict, terminalDifference(-1, -1, "id", terminalJSON(s.response), fields["id"]))
	}
	if e.Type == "response.completed" {
		if err := s.checkCompletedOutput(e, fields["output"]); err != nil {
			return err
		}
	}
	expected := strings.TrimPrefix(e.Type, "response.")
	compact := e.Type == "response.completed"
	if !(compact && terminalUnreported(fields["status"])) && e.Response.Status != expected {
		return terminalFailure("terminal_status_mismatch", ErrConflict, terminalDifference(-1, -1, "status", terminalJSON(expected), fields["status"]))
	}
	usage, err := decodeCodexUsage(e.Response.Usage)
	if err != nil {
		return terminalFailure("terminal_usage_invalid", err, nil)
	}
	reason := "failed"
	if e.Type == "response.incomplete" {
		reason = "unknown"
	}
	if e.Type == "response.completed" {
		reason = "completed"
		if len(s.out.Mappings) > 0 {
			reason = "tool_calls"
		}
	}
	s.emit(InvocationEvent{Kind: "usage", Usage: &usage})
	s.emit(InvocationEvent{Kind: "terminal", Terminal: &InvocationTerminal{Reason: reason, Delivery: "received", Effect: "ended", Evidence: s.response + "/" + e.Type}})
	s.terminal = true
	return nil
}

func (s *codexDecodeState) checkCompletedOutput(e codexEvent, raw json.RawMessage) error {
	if s.active != nil {
		return terminalFailure("terminal_output_mismatch", ErrConflict, terminalDifference(len(s.items), -1, "open_item", nil, terminalJSON(s.active.Type)))
	}
	// Codex compact terminal and Thrago's completed-item path use the validated
	// item.done stream, not a mandatory duplicate aggregate. Empty is allowed only
	// here, after every streamed item has completed; later assembly still validates.
	var actualRaw []json.RawMessage
	if (!terminalUnreported(raw) && json.Unmarshal(raw, &actualRaw) != nil) || len(actualRaw) != len(e.Response.Output) {
		return terminalFailure("terminal_output_mismatch", ErrConflict, terminalDifference(-1, -1, "output", terminalJSON(s.itemRaw), raw))
	}
	if len(actualRaw) == 0 {
		return nil
	}
	if len(e.Response.Output) != len(s.items) {
		return terminalFailure("terminal_output_mismatch", ErrConflict, terminalDifference(-1, -1, "output", terminalJSON(s.itemRaw), raw))
	}
	for i, actual := range e.Response.Output {
		if difference := compareTerminalItem(s.items[i], actual, s.itemRaw[i], actualRaw[i], i); difference != nil {
			return terminalFailure("terminal_output_mismatch", ErrConflict, difference)
		}
	}
	return nil
}

func terminalFailure(reason string, cause error, difference *CodexTerminalMismatch) error {
	return &codexProtocolError{reason: reason, cause: cause, terminal: difference}
}
