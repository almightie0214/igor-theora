package studio

import (
	"crypto/sha256"
	"fmt"
	"reflect"
	"unicode/utf8"
)

const activeProjectionExcerptBytes = 2048

// projectActiveInvocation bounds settled Tool bodies without changing their
// public order or fixed request contract. Unresolved response groups stay whole.
func projectActiveInvocation(r InvocationRequest, run AgentRunID, sources map[string]InvocationProjectionSource) (InvocationRequest, ContextObservation, error) {
	if run == "" || validateInvocationRequest(r) != nil {
		return InvocationRequest{}, ContextObservation{}, ErrConflict
	}
	projected, observation, err := composeActiveInvocation(r, run, sources)
	if err != nil {
		return InvocationRequest{}, ContextObservation{}, err
	}
	if err = validateActiveInvocationProjection(r, projected, run, observation); err != nil {
		return InvocationRequest{}, ContextObservation{}, err
	}
	return projected, observation, nil
}

func validateActiveInvocationProjection(original, projected InvocationRequest, run AgentRunID, observation ContextObservation) error {
	if run == "" || len(original.Content) != len(projected.Content) || validateInvocationRequest(original) != nil || validateInvocationRequest(projected) != nil {
		return ErrConflict
	}
	sources := make(map[string]InvocationProjectionSource)
	for i := range projected.Content {
		want, got := original.Content[i], projected.Content[i]
		if want.ID != got.ID || want.Kind != got.Kind || want.Role != got.Role || want.Text != got.Text || !reflect.DeepEqual(want.Call, got.Call) || (want.Result == nil) != (got.Result == nil) {
			return ErrConflict
		}
		if got.Result == nil {
			continue
		}
		if got.Result.Projection == nil {
			if !reflect.DeepEqual(want.Result, got.Result) {
				return ErrConflict
			}
			continue
		}
		p := got.Result.Projection
		if p.OriginRun != run || want.Result.Call != got.Result.Call || want.Result.Invocation != got.Result.Invocation || want.Result.Status != got.Result.Status || want.Result.Source != got.Result.Source || want.Result.EffectReceipt != got.Result.EffectReceipt || want.Result.Size != got.Result.Size {
			return ErrConflict
		}
		sources[p.Call] = InvocationProjectionSource{OriginRun: p.OriginRun, Invocation: p.Invocation, Call: p.Call, Receipt: p.Receipt, OutputDigest: p.OutputDigest, OriginalSize: p.OriginalSize, ExactOpen: p.Visibility == InvocationSourceExactOpen}
	}
	expected, expectedObservation, err := composeActiveInvocation(original, run, sources)
	if err != nil || !reflect.DeepEqual(expected, projected) || !reflect.DeepEqual(expectedObservation, observation) {
		return ErrConflict
	}
	return nil
}

func composeActiveInvocation(r InvocationRequest, run AgentRunID, sources map[string]InvocationProjectionSource) (InvocationRequest, ContextObservation, error) {
	unresolved := unresolvedInvocationGroups(r.Content)
	before, err := projectionObservation(r.Content, true)
	if err != nil {
		return InvocationRequest{}, ContextObservation{}, err
	}
	projected := r
	projected.Content = append([]InvocationContent(nil), r.Content...)
	used := make(map[string]bool, len(sources))
	for i, item := range projected.Content {
		if item.Result == nil {
			continue
		}
		source, ok := sources[item.Result.Call]
		if !ok {
			raw, e := invocationToolResultBytes(*item.Result)
			if e != nil || (!unresolved[item.Result.Invocation] && len(raw) > activeProjectionExcerptBytes) {
				return InvocationRequest{}, ContextObservation{}, ErrConflict
			}
			continue
		}
		used[item.Result.Call] = true
		if err = validateProjectionSource(run, *item.Result, source); err != nil {
			return InvocationRequest{}, ContextObservation{}, err
		}
		if unresolved[item.Result.Invocation] {
			continue
		}
		value, e := projectInvocationToolResult(*item.Result, source)
		if e != nil {
			return InvocationRequest{}, ContextObservation{}, e
		}
		projected.Content[i].Result = &value
	}
	if len(used) != len(sources) {
		return InvocationRequest{}, ContextObservation{}, ErrConflict
	}
	after, err := projectionObservation(projected.Content, false)
	before.ProjectedPublicItems, before.ProjectedPublicBytes = after.ProjectedPublicItems, after.ProjectedPublicBytes
	return projected, before, err
}

func projectInvocationToolResult(r InvocationToolResult, source InvocationProjectionSource) (InvocationToolResult, error) {
	raw, err := invocationToolResultBytes(r)
	if err != nil {
		return InvocationToolResult{}, err
	}
	excerpt := raw[:min(len(raw), activeProjectionExcerptBytes)]
	if r.OutputEncoding == "" {
		for len(excerpt) > 0 && !utf8.Valid(excerpt) {
			excerpt = excerpt[:len(excerpt)-1]
		}
	}
	r.Output, r.OutputEncoding = toolResultText(excerpt)
	r.Size = source.OriginalSize
	r.Truncated = uint64(len(excerpt)) < source.OriginalSize
	visibility, exactOpen := InvocationSourceInline, ""
	if source.ExactOpen {
		visibility = InvocationSourceExactOpen
		exactOpen = fmt.Sprintf("source.read Run=%s Source=%s (bounded Offset/Limit)", source.OriginRun, r.Source)
	}
	r.Projection = &InvocationToolProjection{OriginRun: source.OriginRun, Invocation: source.Invocation, Call: source.Call, Receipt: source.Receipt, OutputDigest: source.OutputDigest, OriginalSize: source.OriginalSize, Truncated: r.Truncated, Visibility: visibility, ExactOpen: exactOpen}
	return r, validateInvocationToolResult(r)
}

func validateProjectionSource(run AgentRunID, r InvocationToolResult, source InvocationProjectionSource) error {
	if source.OriginRun != run || source.Invocation != r.Invocation || source.Call != r.Call || source.Receipt != r.EffectReceipt || source.OutputDigest == ([32]byte{}) || source.OriginalSize != r.Size {
		return ErrConflict
	}
	raw, err := invocationToolResultBytes(r)
	if err != nil || uint64(len(raw)) > source.OriginalSize {
		return ErrConflict
	}
	if !r.Truncated && (uint64(len(raw)) != source.OriginalSize || sha256.Sum256(raw) != source.OutputDigest) {
		return ErrConflict
	}
	return nil
}

func unresolvedInvocationGroups(content []InvocationContent) map[string]bool {
	calls, results := map[string]string{}, map[string]bool{}
	unresolved := map[string]bool{}
	for _, item := range content {
		if item.Call != nil {
			calls[item.Call.ID] = item.Call.Invocation
		}
		if item.Result != nil {
			results[item.Result.Call] = true
			if item.Result.Status == ToolEffectUnknown {
				unresolved[item.Result.Invocation] = true
			}
		}
	}
	for call, invocation := range calls {
		if !results[call] {
			unresolved[invocation] = true
		}
	}
	return unresolved
}

func projectionObservation(content []InvocationContent, before bool) (ContextObservation, error) {
	observation := ContextObservation{ProjectionSource: "decoded_public_content_bytes"}
	var bytes uint64
	for _, item := range content {
		bytes += uint64(len(item.Text))
		if item.Call != nil {
			bytes += uint64(len(item.Call.Arguments))
		}
		if item.Result != nil {
			raw, err := invocationToolResultBytes(*item.Result)
			if err != nil {
				return ContextObservation{}, err
			}
			if before && item.Result.Size > uint64(len(raw)) {
				bytes += item.Result.Size
				continue
			}
			bytes += uint64(len(raw))
		}
	}
	if before {
		observation.PreProjectionPublicItems, observation.PreProjectionPublicBytes = len(content), bytes
	} else {
		observation.ProjectedPublicItems, observation.ProjectedPublicBytes = len(content), bytes
	}
	return observation, nil
}
