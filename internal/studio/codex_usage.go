package studio

import "encoding/json"

func decodeCodexUsage(raw json.RawMessage) (InvocationUsage, error) {
	var wire struct {
		Input        *uint64 `json:"input_tokens"`
		Output       *uint64 `json:"output_tokens"`
		InputDetails struct {
			Cached *uint64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
		OutputDetails struct {
			Reasoning *uint64 `json:"reasoning_tokens"`
		} `json:"output_tokens_details"`
	}
	if len(raw) != 0 && string(raw) != "null" {
		if err := decodeCodexJSON(raw, &wire); err != nil {
			return InvocationUsage{}, err
		}
	}
	measure := func(value *uint64, inclusion, field string) InvocationMeasure {
		return InvocationMeasure{Value: value, Unit: "tokens", Inclusion: inclusion, Source: CodexProfileRevision + "/response.usage/" + field}
	}
	u := InvocationUsage{
		Input: measure(wire.Input, "total", "input_tokens"), Output: measure(wire.Output, "total", "output_tokens"),
		CacheRead:  measure(wire.InputDetails.Cached, "included_in_input", "input_tokens_details.cached_tokens"),
		CacheWrite: measure(nil, "unknown", "unreported_cache_write"),
		Reasoning:  measure(wire.OutputDetails.Reasoning, "included_in_output", "output_tokens_details.reasoning_tokens"),
	}
	return u, validateInvocationUsage(u)
}
