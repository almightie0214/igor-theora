package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"unicode/utf8"
)

const activeProjectionExcerptBytes = 2048

// projectActiveInvocation keeps P most stable, B stable for the Context View's
// lifetime, and existing H append-only and byte-stable until compaction. It
// bounds newly settled Tool bodies; per-invocation D and unresolved groups stay whole.
func projectActiveInvocation(r InvocationRequest, run AgentRunID, sources map[string]InvocationProjectionSource) (InvocationRequest, ContextObservation, error) {
	return projectActiveInvocationOrigins(r, run, map[AgentRunID]bool{run: true}, sources)
}

func projectActiveInvocationOrigins(r InvocationRequest, run AgentRunID, origins map[AgentRunID]bool, sources map[string]InvocationProjectionSource) (InvocationRequest, ContextObservation, error) {
	if run == "" || validateInvocationRequest(r) != nil {
		return InvocationRequest{}, ContextObservation{}, ErrConflict
	}
	projected, observation, err := composeActiveInvocation(r, run, sources)
	if err != nil {
		return InvocationRequest{}, ContextObservation{}, err
	}
	if err = validateActiveInvocationProjectionOrigins(r, projected, run, origins, sources, observation); err != nil {
		return InvocationRequest{}, ContextObservation{}, err
	}
	return projected, observation, nil
}

func validateActiveInvocationProjection(original, projected InvocationRequest, run AgentRunID, sources map[string]InvocationProjectionSource, observation ContextObservation) error {
	return validateActiveInvocationProjectionOrigins(original, projected, run, map[AgentRunID]bool{run: true}, sources, observation)
}

func validateActiveInvocationProjectionOrigins(original, projected InvocationRequest, run AgentRunID, origins map[AgentRunID]bool, sources map[string]InvocationProjectionSource, observation ContextObservation) error {
	if run == "" || validateInvocationRequest(original) != nil || validateInvocationRequest(projected) != nil {
		return ErrConflict
	}
	if len(original.Content) != len(projected.Content) {
		return ErrConflict
	}
	for i, got := range projected.Content {
		source := InvocationProjectionSource{}
		if got.Result != nil {
			source = sources[got.Result.Call]
		}
		if !validProjectedItemWithSourceOrigins(original.Content[i], got, run, origins, source) {
			return ErrConflict
		}
	}
	before, err := projectionObservation(original.Content, true)
	if err != nil {
		return err
	}
	after, err := projectionObservation(projected.Content, false)
	before.ProjectedPublicItems, before.ProjectedPublicBytes = after.ProjectedPublicItems, after.ProjectedPublicBytes
	if err != nil || !reflect.DeepEqual(before, observation) {
		return ErrConflict
	}
	return nil
}

func validProjectedItem(original, projected InvocationContent, run AgentRunID) bool {
	return validProjectedItemWithSource(original, projected, run, InvocationProjectionSource{})
}

func validProjectedItemWithSource(original, projected InvocationContent, run AgentRunID, source InvocationProjectionSource) bool {
	return validProjectedItemWithSourceOrigins(original, projected, run, map[AgentRunID]bool{run: true}, source)
}

func validProjectedItemWithSourceOrigins(original, projected InvocationContent, run AgentRunID, origins map[AgentRunID]bool, source InvocationProjectionSource) bool {
	if original.ID != projected.ID || original.Kind != projected.Kind || original.Role != projected.Role || original.Text != projected.Text || !reflect.DeepEqual(original.Call, projected.Call) || (original.Result == nil) != (projected.Result == nil) {
		return false
	}
	if original.Result == nil || projected.Result.Projection == nil {
		return reflect.DeepEqual(original.Result, projected.Result)
	}
	return validProjectedResult(*original.Result, *projected.Result, origins, source)
}

func validProjectedResult(want, got InvocationToolResult, origins map[AgentRunID]bool, expected InvocationProjectionSource) bool {
	source := got.Projection
	if !origins[source.OriginRun] || !sameProjectedResultIdentity(want, got) || source.Call != got.Call || source.Invocation != got.Invocation || source.Receipt != got.EffectReceipt || source.OriginalSize != got.Size {
		return false
	}
	if want.Projection != nil {
		return reflect.DeepEqual(want, got)
	}
	if expected.Call == "" {
		expected = InvocationProjectionSource{OriginRun: source.OriginRun, Invocation: source.Invocation, Call: source.Call, Receipt: source.Receipt, OutputDigest: source.OutputDigest, PublicDigest: source.PublicDigest, OriginalSize: source.OriginalSize}
	}
	raw, err := invocationToolResultBytes(want)
	if err != nil || sha256.Sum256(raw) != expected.PublicDigest || source.OutputDigest != expected.OutputDigest || source.PublicDigest != expected.PublicDigest || source.OriginalSize != expected.OriginalSize {
		return false
	}
	output, encoding := projectedResultExcerpt(raw, want.OutputEncoding)
	return got.Output == output && got.OutputEncoding == encoding
}

func sameProjectedResultIdentity(a, b InvocationToolResult) bool {
	return a.Call == b.Call && a.Invocation == b.Invocation && a.Status == b.Status && a.Source == b.Source && a.EffectReceipt == b.EffectReceipt && a.Size == b.Size
}

func projectedResultExcerpt(raw []byte, encoding string) (string, string) {
	excerpt := raw[:min(len(raw), activeProjectionExcerptBytes)]
	if encoding == "" {
		for len(excerpt) > 0 && !utf8.Valid(excerpt) {
			excerpt = excerpt[:len(excerpt)-1]
		}
	}
	return toolResultText(excerpt)
}

func composeActiveInvocation(r InvocationRequest, run AgentRunID, sources map[string]InvocationProjectionSource) (InvocationRequest, ContextObservation, error) {
	unresolved := unresolvedInvocationGroups(r.Content)
	before, err := projectionObservation(r.Content, true)
	if err != nil {
		return InvocationRequest{}, ContextObservation{}, err
	}
	projected := r
	projected.Content = append([]InvocationContent(nil), r.Content...)
	for i, item := range projected.Content {
		if item.Result == nil || item.Result.Projection != nil {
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
	after, err := projectionObservation(projected.Content, false)
	before.ProjectedPublicItems, before.ProjectedPublicBytes = after.ProjectedPublicItems, after.ProjectedPublicBytes
	return projected, before, err
}

func (s *Store) projectActiveContext(ctx context.Context, lane LaneRef, run AgentRunID, request InvocationRequest) (InvocationRequest, ContextObservation, error) {
	manifest, err := s.Manifest(ctx, lane, run)
	if err != nil {
		return InvocationRequest{}, ContextObservation{}, err
	}
	exactOpen, err := s.toolSourceAvailable(ctx, manifest, true)
	if err != nil {
		return InvocationRequest{}, ContextObservation{}, err
	}
	origins := map[AgentRunID]bool{run: true}
	for _, item := range request.Content {
		if item.Result == nil || item.Result.Projection == nil || item.Result.Projection.OriginRun == run {
			continue
		}
		if err = s.authorizeContinuationProjection(ctx, manifest, *item.Result); err != nil {
			return InvocationRequest{}, ContextObservation{}, err
		}
		origins[item.Result.Projection.OriginRun] = true
	}
	sources := make(map[string]InvocationProjectionSource)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		for _, item := range request.Content {
			if item.Result == nil || item.Result.Projection != nil || !settledToolStatus(item.Result.Status) || sources[item.Result.Call].Call != "" {
				continue
			}
			evidence, err := loadStoredToolEvidence(ctx, tx, run, item.Result.Call)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if evidence.result.Invocation != item.Result.Invocation || evidence.result.Status != item.Result.Status || uint64(len(evidence.body)) != item.Result.Size {
				return ErrConflict
			}
			sources[item.Result.Call] = InvocationProjectionSource{
				OriginRun: run, Invocation: item.Result.Invocation, Call: item.Result.Call,
				Receipt: item.Result.EffectReceipt, OutputDigest: sha256.Sum256(evidence.body), PublicDigest: sha256.Sum256(evidence.result.Output),
				OriginalSize: uint64(len(evidence.body)), ExactOpen: exactOpen,
			}
		}
		return nil
	})
	if err != nil {
		return InvocationRequest{}, ContextObservation{}, err
	}
	return projectActiveInvocationOrigins(request, run, origins, sources)
}

func invocationContentBytes(item InvocationContent) (uint64, error) {
	bytes := uint64(len(item.Text))
	if item.Call != nil {
		bytes += uint64(len(item.Call.Arguments))
	}
	if item.Result != nil {
		raw, err := invocationToolResultBytes(*item.Result)
		if err != nil {
			return 0, err
		}
		bytes += uint64(len(raw))
	}
	return bytes, nil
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
		exactOpen = fmt.Sprintf("source.read origin_run=%s source=%s (bounded offset/limit)", source.OriginRun, r.Source)
	}
	r.Projection = &InvocationToolProjection{OriginRun: source.OriginRun, Invocation: source.Invocation, Call: source.Call, Receipt: source.Receipt, OutputDigest: source.OutputDigest, PublicDigest: source.PublicDigest, VisibleDigest: sha256.Sum256(excerpt), OriginalSize: source.OriginalSize, Truncated: r.Truncated, Visibility: visibility, ExactOpen: exactOpen}
	return r, validateInvocationToolResult(r)
}

func validateProjectionSource(run AgentRunID, r InvocationToolResult, source InvocationProjectionSource) error {
	if source.OriginRun != run || source.Invocation != r.Invocation || source.Call != r.Call || source.Receipt != r.EffectReceipt || source.OutputDigest == ([32]byte{}) || source.PublicDigest == ([32]byte{}) || source.OriginalSize != r.Size {
		return ErrConflict
	}
	raw, err := invocationToolResultBytes(r)
	if err != nil || uint64(len(raw)) > source.OriginalSize || sha256.Sum256(raw) != source.PublicDigest {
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
	for _, item := range content {
		if item.Result != nil {
			if _, ok := calls[item.Result.Call]; !ok {
				unresolved[item.Result.Invocation] = true
			}
		}
	}
	return unresolved
}

func projectionObservation(content []InvocationContent, before bool) (ContextObservation, error) {
	observation := ContextObservation{ProjectionSource: "decoded_public_content_bytes"}
	var bytes uint64
	for _, item := range content {
		itemBytes, err := invocationContentBytes(item)
		if err != nil {
			return ContextObservation{}, err
		}
		bytes += itemBytes
	}
	if before {
		observation.PreProjectionPublicItems, observation.PreProjectionPublicBytes = len(content), bytes
	} else {
		observation.ProjectedPublicItems, observation.ProjectedPublicBytes = len(content), bytes
	}
	return observation, nil
}
