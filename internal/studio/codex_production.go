package studio

import "slices"

const NativeTools Capability = "tool_call"

func codexProtocol(revision string) bool {
	return revision == CodexProtocol
}

func codexImplemented(required []Capability) bool {
	seen := map[Capability]bool{}
	for _, c := range required {
		if seen[c] || !slices.Contains([]Capability{Text, NativeTools}, c) {
			return false
		}
		seen[c] = true
	}
	return true
}

func mergeCodexRequirements(lists ...[]Capability) []Capability {
	var out []Capability
	for _, list := range lists {
		for _, c := range list {
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

func codexRequestOptions(r InvocationRequest) error {
	if r.Budget.MaxOutputTokens != nil || r.Budget.MonetaryCap != nil {
		return ErrUnavailable
	}
	if r.CapabilityRevision != CodexProtocol || !validKey(r.Effort) || !codexImplemented(r.Required) {
		return ErrUnavailable
	}
	if r.LocalReserveTokens == 0 {
		return ErrUnavailable
	}
	if r.Tier == "default" {
		return ErrUnavailable
	} // use explicit empty tier for wire omission
	return nil
}
