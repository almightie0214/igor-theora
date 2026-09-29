package studio

import (
	"slices"
	"strings"
)

type privateHistoryProof struct {
	cursor   int
	mappings map[string]NativeCallMapping
}

// A source namespace belongs to its stored output/Tool receipts. A subsequence
// alone cannot authenticate extra caller entries claiming that source.
func (p *privateHistoryProof) requireSource(r InvocationRequest, source *InvocationDispatchEvidence, owned []InvocationContent, run AgentRunID) error {
	expected := map[string]InvocationContent{}
	for _, item := range owned {
		expected[item.ID] = item
	}
	for _, item := range r.Content {
		if !claimsPrivateSource(item, source.Request.ID) {
			continue
		}
		want, ok := expected[item.ID]
		if !ok || !validProjectedItem(want, item, run) {
			return ErrConflict
		}
	}
	for _, item := range owned {
		if err := requirePrivateHistoryItem(r.Content, item, run, &p.cursor); err != nil {
			return err
		}
	}
	for _, mapping := range source.Mappings {
		if _, duplicate := p.mappings[mapping.StudioCall]; duplicate {
			return ErrConflict
		}
		p.mappings[mapping.StudioCall] = mapping
	}
	return nil
}

func privateSourceRetained(r InvocationRequest, source string) bool {
	return slices.ContainsFunc(r.Content, func(item InvocationContent) bool { return claimsPrivateSource(item, source) })
}

func retainedNativeMappings(content []InvocationContent, mappings []NativeCallMapping) []NativeCallMapping {
	calls := make(map[string]bool)
	for _, item := range content {
		if item.Call != nil {
			calls[item.Call.ID] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(mappings), func(mapping NativeCallMapping) bool { return !calls[mapping.StudioCall] })
}

func claimsPrivateSource(item InvocationContent, source string) bool {
	return strings.HasPrefix(item.ID, source+"/item/") || (item.Call != nil && item.Call.Invocation == source) || (item.Result != nil && item.Result.Invocation == source)
}

// All consumed native identities must equal owner-held evidence, not merely be
// nonempty/unique strings supplied alongside authentic private bytes.
func (p *privateHistoryProof) requireMappings(r InvocationRequest, provided []NativeCallMapping) error {
	if len(provided) != len(p.mappings) {
		return ErrConflict
	}
	seen := map[string]bool{}
	for _, mapping := range provided {
		want, ok := p.mappings[mapping.StudioCall]
		if !ok || mapping != want || seen[mapping.StudioCall] {
			return ErrConflict
		}
		seen[mapping.StudioCall] = true
	}
	for _, item := range r.Content {
		if item.Call == nil {
			continue
		}
		want, ok := p.mappings[item.Call.ID]
		if !ok || want.Invocation != item.Call.Invocation {
			return ErrConflict
		}
	}
	return nil
}
