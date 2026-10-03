package studio

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"slices"
)

func validInvocationScope(s InvocationScope) bool {
	return s.Provider != "" && s.Principal != "" && s.Model != "" && s.Protocol != ""
}

func validateInvocationRequest(r InvocationRequest) error {
	if r.ID == "" || !validInvocationScope(r.Scope) {
		return ErrConflict
	}
	if r.RouteRevision == "" || r.CapabilityRevision == "" || len(r.Content) == 0 {
		return ErrConflict
	}
	if err := validateInvocationOutput(r); err != nil {
		return err
	}
	if err := validateInvocationTools(r.Tools); err != nil {
		return err
	}
	if err := validateInvocationHistory(r.Content); err != nil {
		return err
	}
	if err := validateInvocationRetrieval(r); err != nil {
		return err
	}
	for _, p := range r.Private {
		if p.Scope != r.Scope || p.Reference == "" {
			return ErrConflict
		}
	}
	return nil
}

func validateInvocationOutput(r InvocationRequest) error {
	if !slices.Contains([]string{"implementation_result", "findings_and_verdict", "revised_artifact", "token_assessment", "repair_proposal", "authoring_proposal"}, r.OutputContract) {
		return ErrConflict
	}
	if r.OutputContract == "authoring_proposal" && (len(r.Tools) != 0 || len(r.Private) != 0 || r.Session != "") {
		return ErrConflict
	}
	return nil
}

// Phase classifies assistant text only; it never changes Tool authority.
func validInvocationContentHeader(c InvocationContent) bool {
	if c.ID == "" || !slices.Contains([]string{"user", "assistant", "tool"}, c.Role) {
		return false
	}
	if c.Phase == "" {
		return true
	}
	return c.Kind == "text" && c.Role == "assistant" && (c.Phase == "commentary" || c.Phase == "final_answer")
}

func validateInvocationContent(c InvocationContent) error {
	if !validInvocationContentHeader(c) {
		return ErrConflict
	}
	switch c.Kind {
	case "text", InvocationContentRetrieval:
		if c.Call != nil || c.Result != nil {
			return ErrConflict
		}
		if c.Kind == InvocationContentRetrieval && c.Role != "user" {
			return ErrConflict
		}
	case "tool_call":
		if c.Call == nil || c.Result != nil || c.Text != "" || c.Role != "assistant" {
			return ErrConflict
		}
		return validateInvocationCall(*c.Call)
	case "tool_result":
		if !validInvocationResultContent(c) {
			return ErrConflict
		}
		return validateInvocationToolResult(*c.Result)
	default:
		return ErrConflict
	}
	return nil
}

func validInvocationResultContent(c InvocationContent) bool {
	return c.Result != nil && c.Call == nil && c.Text == "" && c.Role == "tool"
}

func validateInvocationToolResult(r InvocationToolResult) error {
	if r.Call == "" || r.Invocation == "" || r.Source == "" || r.EffectReceipt == "" {
		return ErrConflict
	}
	if err := validateToolResultText(r.Output, r.OutputEncoding); err != nil {
		return err
	}
	if !slices.Contains([]ToolStatus{ToolSucceeded, ToolFailed, ToolEffectUnknown}, r.Status) {
		return ErrConflict
	}
	if r.Projection != nil {
		return validateInvocationToolProjection(r)
	}
	return nil
}

func validateInvocationToolProjection(r InvocationToolResult) error {
	p := r.Projection
	if !validInvocationProjectionIdentity(r, *p) {
		return ErrConflict
	}
	raw, err := invocationToolResultBytes(r)
	if err != nil || !validInvocationProjectionBody(raw, *p) {
		return ErrConflict
	}
	return validateInvocationProjectionVisibility(*p)
}

func validInvocationProjectionIdentity(r InvocationToolResult, p InvocationToolProjection) bool {
	return p.OriginRun != "" && p.Invocation == r.Invocation && p.Call == r.Call && p.Receipt == r.EffectReceipt && p.OutputDigest != ([32]byte{}) && p.PublicDigest != ([32]byte{}) && p.VisibleDigest != ([32]byte{}) && p.OriginalSize == r.Size && p.Truncated == r.Truncated
}

func validInvocationProjectionBody(raw []byte, p InvocationToolProjection) bool {
	size := uint64(len(raw))
	return size <= p.OriginalSize && p.Truncated == (size < p.OriginalSize) && sha256.Sum256(raw) == p.VisibleDigest && (p.Truncated || p.VisibleDigest == p.OutputDigest)
}

func validateInvocationProjectionVisibility(p InvocationToolProjection) error {
	valid := p.Visibility == InvocationSourceExactOpen && p.ExactOpen != "" || p.Visibility == InvocationSourceInline && p.ExactOpen == ""
	if !valid {
		return ErrConflict
	}
	return nil
}

func invocationToolResultBytes(r InvocationToolResult) ([]byte, error) {
	if r.OutputEncoding == "" {
		return []byte(r.Output), nil
	}
	if r.OutputEncoding == "base64" {
		return base64.StdEncoding.Strict().DecodeString(r.Output)
	}
	return nil, ErrConflict
}

func validateInvocationTerminal(t InvocationTerminal) error {
	if !slices.Contains([]string{"completed", "tool_calls", "output_limit", "refused", "failed", "unknown"}, t.Reason) {
		return ErrConflict
	}
	if !slices.Contains([]string{"not_sent", "received", "unknown"}, t.Delivery) {
		return ErrConflict
	}
	if !slices.Contains([]string{"none", "ended", "unknown"}, t.Effect) || t.Evidence == "" {
		return ErrConflict
	}
	if t.Delivery == "not_sent" && t.Effect != "none" {
		return ErrConflict
	}
	if slices.Contains([]string{"completed", "tool_calls"}, t.Reason) && (t.Effect != "ended" || t.Delivery != "received") {
		return ErrConflict
	}
	return nil
}

func validateInvocationUsage(u InvocationUsage) error {
	for _, m := range []InvocationMeasure{u.Input, u.Output, u.CacheRead, u.CacheWrite, u.Reasoning} {
		if m.Value == nil && m.Unit == "" && m.Inclusion == "" && m.Source == "" {
			continue
		}
		if m.Unit != "tokens" || m.Source == "" {
			return ErrConflict
		}
		if !slices.Contains([]string{"unknown", "included_in_input", "included_in_output", "exclusive", "total"}, m.Inclusion) {
			return ErrConflict
		}
	}
	for _, m := range []InvocationMeasure{u.CacheRead, u.CacheWrite, u.Reasoning} {
		parent := InvocationMeasure{}
		if m.Inclusion == "included_in_input" {
			parent = u.Input
		}
		if m.Inclusion == "included_in_output" {
			parent = u.Output
		}
		if m.Value != nil && parent.Value != nil && *m.Value > *parent.Value {
			return ErrConflict
		}
	}
	return nil
}

// ValidateNativeCallMappings binds native identities to one invocation only.
func ValidateNativeCallMappings(r InvocationRequest, result InvocationResult, mappings []NativeCallMapping) error {
	expected, err := invocationMappingCalls(r, result)
	if err != nil {
		return err
	}
	calls, items, studio := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, m := range mappings {
		if m.Provider != r.Scope.Provider || m.Invocation != r.ID {
			return ErrConflict
		}
		if m.NativeCall == "" || m.NativeItem == "" || !expected[m.StudioCall] {
			return ErrConflict
		}
		if calls[m.NativeCall] || items[m.NativeItem] || studio[m.StudioCall] {
			return ErrConflict
		}
		calls[m.NativeCall], items[m.NativeItem], studio[m.StudioCall] = true, true, true
	}
	if len(studio) != len(expected) {
		return fmt.Errorf("missing native call mapping")
	}
	return validateCodexNativeNames(r, result, mappings)
}

// Collect only unique calls belonging to the exact result/request invocation.
func invocationMappingCalls(r InvocationRequest, result InvocationResult) (map[string]bool, error) {
	if result.Invocation != r.ID {
		return nil, ErrConflict
	}
	expected := map[string]bool{}
	for _, c := range result.Content {
		if c.Call == nil {
			continue
		}
		if c.Call.Invocation != r.ID || c.Call.ID == "" || expected[c.Call.ID] {
			return nil, ErrConflict
		}
		expected[c.Call.ID] = true
	}
	return expected, nil
}

func validateInvocationTools(tools []InvocationToolDefinition) error {
	names := map[string]bool{}
	for _, tool := range tools {
		if tool.Name == "" || names[tool.Name] {
			return ErrConflict
		}
		names[tool.Name] = true
		if _, err := canonicalJSONObject(tool.Schema); err != nil {
			return err
		}
	}
	return nil
}

func validateInvocationCall(c InvocationToolCall) error {
	if c.ID == "" || c.Invocation == "" || c.Name == "" {
		return ErrConflict
	}
	return nil
}
