package studio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

func encodeCodexInput(r InvocationRequest, mappings map[string]NativeCallMapping, names map[string]string, private []CodexPrivateMaterial) (any, error) {
	if r.PrivateContinuationPolicy == CodexProtectedPrivatePolicy {
		return encodeProtectedCodexInput(r, mappings, names, private)
	}
	input := []any{}
	for _, content := range r.Content {
		item, err := encodeCodexContent(content, mappings, names)
		if err != nil {
			return nil, err
		}
		input = append(input, item)
	}
	material, err := encodeCodexPrivate(r, private)
	if err != nil {
		return nil, err
	}
	return append(input, material...), nil
}

// Private JSON is validated then spliced verbatim; encoding/json would otherwise
// compact/escape RawMessage bytes. The empty-policy body path stays unchanged.
func marshalCodexEnvelope(fields map[string]any) ([]byte, error) {
	input, exact := fields["input"].(json.RawMessage)
	if !exact {
		return json.Marshal(fields)
	}
	delete(fields, "input")
	other, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	body := append([]byte(`{"input":`), input...)
	body = append(body, ',')
	return append(body, other[1:]...), nil
}

func encodeProtectedCodexInput(r InvocationRequest, mappings map[string]NativeCallMapping, names map[string]string, private []CodexPrivateMaterial) (json.RawMessage, error) {
	if err := validatePrivateReplayMaterial(r, private); err != nil {
		return nil, err
	}
	items := [][]byte{}
	next := 0
	for _, content := range r.Content {
		for next < len(private) {
			before, err := privateBeforeContent(private[next], content)
			if err != nil {
				return nil, err
			}
			if !before {
				break
			}
			items = append(items, private[next].ExactBody)
			next++
		}
		item, err := encodeCodexContent(content, mappings, names)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		items = append(items, raw)
	}
	if next != len(private) {
		return nil, ErrConflict
	}
	return append(append([]byte{'['}, bytes.Join(items, []byte{','})...), ']'), nil
}

func privateBeforeContent(p CodexPrivateMaterial, c InvocationContent) (bool, error) {
	if c.Result != nil && c.Result.Invocation == p.SourceInvocation {
		return true, nil
	}
	index, ok := codexOutputIndex(p.SourceInvocation, c.ID)
	if !ok {
		return false, nil
	}
	if index == *p.OutputIndex {
		return false, ErrConflict
	}
	return index > *p.OutputIndex, nil
}

func codexOutputIndex(invocation, id string) (uint64, bool) {
	suffix, ok := strings.CutPrefix(id, invocation+"/item/")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(suffix, 10, 64)
	return n, err == nil && n < MaxCodexEvents && suffix == strconv.FormatUint(n, 10)
}

func validatePrivateReplayMaterial(r InvocationRequest, private []CodexPrivateMaterial) error {
	if len(r.Private) != len(private) {
		return ErrConflict
	}
	seen := map[string]bool{}
	lastSource := ""
	var lastIndex uint64
	for i, p := range private {
		if p.Ref != r.Private[i] || p.Ref.Scope != r.Scope {
			return ErrConflict
		}
		if err := validateExactPrivateItem(p); err != nil {
			return err
		}
		if p.SourceInvocation == lastSource {
			if *p.OutputIndex <= lastIndex {
				return ErrConflict
			}
		} else if seen[p.SourceInvocation] {
			return ErrConflict
		}
		seen[p.SourceInvocation] = true
		lastSource = p.SourceInvocation
		lastIndex = *p.OutputIndex
	}
	return nil
}

func validateExactPrivateItem(p CodexPrivateMaterial) error {
	if p.SourceInvocation == "" || p.OutputIndex == nil || *p.OutputIndex >= MaxCodexEvents || len(p.Body) != 0 || len(p.ExactBody) > MaxCodexFrameBytes {
		return ErrConflict
	}
	if p.Ref.Reference != fmt.Sprintf("%s/item/%d/private", p.SourceInvocation, *p.OutputIndex) {
		return ErrConflict
	}
	var fields map[string]json.RawMessage
	if err := decodeCodexJSON(p.ExactBody, &fields); err != nil {
		return err
	}
	for key := range fields {
		if !slices.Contains([]string{"type", "id", "summary", "content", "encrypted_content", "status", "internal_chat_message_metadata_passthrough"}, key) {
			return ErrUnavailable
		}
	}
	var item codexItem
	if err := decodeCodexJSON(p.ExactBody, &item); err != nil {
		return err
	}
	return validateReplayReasoningItem(item, fields)
}

func validateReplayReasoningItem(item codexItem, fields map[string]json.RawMessage) error {
	if item.Type != "reasoning" || item.ID == "" || item.Summary == nil {
		return ErrConflict
	}
	if _, present := fields["status"]; present && !slices.Contains([]string{"in_progress", "completed", "incomplete"}, item.Status) {
		return ErrConflict
	}
	for _, part := range item.Summary {
		if part.Type != "summary_text" {
			return ErrUnavailable
		}
	}
	for _, part := range item.Content {
		if part.Type != "reasoning_text" {
			return ErrUnavailable
		}
	}
	return nil
}
