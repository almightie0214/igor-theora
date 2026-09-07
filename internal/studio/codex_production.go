package studio

import "slices"

// V1 remains readable for reconciliation; V2 is an explicit new-route opt-in.
// Neither revision enables Bridge NodeRun composition by itself.
const CodexProductionRevision = "codex-oauth-profile-v2"
const CodexEstimatedContextPolicy = "codex-serialized-estimate-v1"
const CodexLocalReserveContextPolicy = "codex-serialized-local-reserve-v1"
const NativeTools Capability = "tool_call"

func codexProtocol(revision string) bool {
	return revision == CodexProfileRevision || revision == CodexProductionRevision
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
	if r.Scope.Protocol == CodexProfileRevision {
		if !codexLegacyOptions(r) {
			return ErrUnavailable
		}
		return nil
	}
	if r.CapabilityRevision != CodexProductionRevision || !validKey(r.Effort) || !codexImplemented(r.Required) {
		return ErrUnavailable
	}
	if !validCodexContextPolicy(r.ContextPolicy, r.LocalReserveTokens) {
		return ErrUnavailable
	}
	if !validCodexToolNamePolicy(r.ToolNamePolicy) {
		return ErrUnavailable
	}
	if !codexPrivateRequestAllowed(r) {
		return ErrUnavailable
	}
	if r.Tier == "default" {
		return ErrUnavailable
	} // use explicit empty tier for wire omission
	return nil
}

func codexLegacyOptions(r InvocationRequest) bool {
	return r.Effort == "" && r.Tier == "" && r.ContextPolicy == "" && r.LocalReserveTokens == 0 && r.ToolNamePolicy == "" && r.PrivateContinuationPolicy == "" && len(r.Required) == 0
}

func validCodexContextPolicy(policy string, reserve uint64) bool {
	switch policy {
	case CodexEstimatedContextPolicy:
		return reserve == 0
	case CodexLocalReserveContextPolicy:
		return reserve > 0
	default:
		return false
	}
}
