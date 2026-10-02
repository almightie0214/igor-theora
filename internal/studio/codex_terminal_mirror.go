package studio

import (
	"crypto/sha256"
	"encoding/json"
)

// Fixed field names, indices and JSON-value sizes/hashes only; never raw values.
type CodexTerminalField struct {
	State  string
	Bytes  int
	SHA256 *[32]byte `json:",omitempty"`
}
type CodexTerminalMismatch struct {
	OutputIndex, PartIndex int
	Field                  string
	Expected, Actual       CodexTerminalField
}

func terminalJSON(value any) json.RawMessage { raw, _ := json.Marshal(value); return raw }
func terminalObject(raw json.RawMessage) map[string]json.RawMessage {
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	return fields
}
func terminalObservation(raw json.RawMessage) CodexTerminalField {
	if len(raw) == 0 {
		return CodexTerminalField{State: "missing"}
	}
	state := "present"
	if string(raw) == "null" {
		state = "null"
	}
	hash := sha256.Sum256(raw)
	return CodexTerminalField{State: state, Bytes: len(raw), SHA256: &hash}
}
func terminalDifference(index, part int, field string, expected, actual json.RawMessage) *CodexTerminalMismatch {
	return &CodexTerminalMismatch{index, part, field, terminalObservation(expected), terminalObservation(actual)}
}

// Missing/null roles are unreported; explicit roles must authorize assistant output.
func codexAssistantRole(item codexItem) bool {
	return item.Role == nil || *item.Role == "assistant"
}

type terminalCheck struct {
	field string
	equal bool
}

func compareTerminalItem(want, got codexItem, wantRaw, gotRaw json.RawMessage, index int) *CodexTerminalMismatch {
	a, b := terminalObject(wantRaw), terminalObject(gotRaw)
	checks := []terminalCheck{{"type", want.Type == got.Type}, {"id", want.ID == got.ID}}
	checks = append(checks, publicTerminalChecks(want, got, b)...)
	for _, check := range checks {
		if !check.equal {
			return terminalDifference(index, -1, check.field, a[check.field], b[check.field])
		}
	}
	if want.Type == "message" {
		return compareTerminalText(want, got, a["content"], b["content"], index)
	}
	return nil
}

func publicTerminalChecks(want, got codexItem, actual map[string]json.RawMessage) []terminalCheck {
	// Reasoning payload and summary in the duplicate aggregate are not replay
	// authority. The original item.done bytes are retained without replacement.
	if want.Type == "reasoning" {
		return nil
	}
	status := want.Status == got.Status
	if terminalUnreported(actual["status"]) {
		status = true
	}
	checks := []terminalCheck{{"status", status}}
	if want.Type == "message" {
		checks = append(checks, terminalCheck{"role", codexAssistantRole(got)}, terminalCheck{"phase", terminalUnreported(actual["phase"]) || want.Phase == got.Phase})
	}
	if want.Type == "function_call" {
		checks = append(checks, terminalCheck{"call_id", want.CallID == got.CallID}, terminalCheck{"name", want.Name == got.Name}, terminalCheck{"arguments", want.Arguments == got.Arguments})
	}
	return checks
}

func compareTerminalText(want, got codexItem, wantRaw, gotRaw json.RawMessage, index int) *CodexTerminalMismatch {
	if len(want.Content) != len(got.Content) {
		return terminalDifference(index, -1, "content", wantRaw, gotRaw)
	}
	var a, b []json.RawMessage
	if json.Unmarshal(wantRaw, &a) != nil || json.Unmarshal(gotRaw, &b) != nil || len(a) != len(want.Content) || len(b) != len(got.Content) {
		return terminalDifference(index, -1, "content", wantRaw, gotRaw)
	}
	for i, part := range want.Content {
		left, right := terminalObject(a[i]), terminalObject(b[i])
		if part.Type != got.Content[i].Type {
			return terminalDifference(index, i, "content.type", left["type"], right["type"])
		}
		if part.Text != got.Content[i].Text {
			return terminalDifference(index, i, "content.text", left["text"], right["text"])
		}
	}
	return nil
}

func terminalUnreported(raw json.RawMessage) bool {
	return len(raw) == 0 || string(raw) == "null"
}
