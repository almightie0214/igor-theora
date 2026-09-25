package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"
)

const (
	activeProjectionExcerptBytes = 2048
	activeProjectionDynamicBytes = 64 * 1024
)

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
	if run == "" || validateInvocationRequest(original) != nil || validateInvocationRequest(projected) != nil {
		return ErrConflict
	}
	next := 0
	for _, got := range projected.Content {
		for next < len(original.Content) && original.Content[next].ID != got.ID {
			next++
		}
		if next == len(original.Content) || !validProjectedItem(original.Content[next], got, run) {
			return ErrConflict
		}
		next++
	}
	selected, err := selectActiveInvocationContent(projected.Content)
	if err != nil || !reflect.DeepEqual(selected, projected.Content) {
		return ErrConflict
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
	if original.ID != projected.ID || original.Kind != projected.Kind || original.Role != projected.Role || original.Text != projected.Text || !reflect.DeepEqual(original.Call, projected.Call) || (original.Result == nil) != (projected.Result == nil) {
		return false
	}
	if original.Result == nil || projected.Result.Projection == nil {
		return reflect.DeepEqual(original.Result, projected.Result)
	}
	return validProjectedResult(*original.Result, *projected.Result, run)
}

func validProjectedResult(want, got InvocationToolResult, run AgentRunID) bool {
	source := got.Projection
	if source.OriginRun != run || !sameProjectedResultIdentity(want, got) || source.Call != got.Call || source.Invocation != got.Invocation || source.Receipt != got.EffectReceipt || source.OriginalSize != got.Size {
		return false
	}
	if want.Projection != nil {
		return reflect.DeepEqual(want, got)
	}
	raw, err := invocationToolResultBytes(want)
	if err != nil || sha256.Sum256(raw) != source.OutputDigest {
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
	projected.Content, err = selectActiveInvocationContent(projected.Content)
	if err != nil {
		return InvocationRequest{}, ContextObservation{}, err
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
	sources := make(map[string]InvocationProjectionSource)
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, lane, run); err != nil {
			return err
		}
		for _, item := range request.Content {
			if item.Result == nil || !settledToolStatus(item.Result.Status) || sources[item.Result.Call].Call != "" {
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
				Receipt: item.Result.EffectReceipt, OutputDigest: sha256.Sum256(evidence.body),
				OriginalSize: uint64(len(evidence.body)), ExactOpen: exactOpen,
			}
		}
		return nil
	})
	if err != nil {
		return InvocationRequest{}, ContextObservation{}, err
	}
	return projectActiveInvocation(request, run, sources)
}

type activeProjectionSegment struct {
	invocation string
	indexes    []int
	bytes      uint64
	required   bool
}

func selectActiveInvocationContent(content []InvocationContent) ([]InvocationContent, error) {
	segments, membership := activeProjectionSegments(content)
	requiredCalls, err := activeWorkRequiredCalls(content)
	if err != nil {
		return nil, err
	}
	if err = measureActiveProjectionSegments(content, segments, requiredCalls); err != nil {
		return nil, err
	}
	selected, err := selectProjectionSegments(segments)
	if err != nil {
		return nil, err
	}
	out := make([]InvocationContent, 0, len(content))
	for i, item := range content {
		if selected[membership[i]] {
			out = append(out, item)
		}
	}
	return out, nil
}

func measureActiveProjectionSegments(content []InvocationContent, segments []activeProjectionSegment, requiredCalls map[string]bool) error {
	unresolved := unresolvedInvocationGroups(content)
	latestSettled := -1
	for i := range segments {
		segment := &segments[i]
		for _, index := range segment.indexes {
			item := content[index]
			bytes, err := invocationContentBytes(item)
			if err != nil {
				return err
			}
			segment.bytes += bytes
			segment.required = segment.required || protectedProjectionItem(item)
			if item.Call != nil && requiredCalls[item.Call.ID] {
				segment.required = true
			}
		}
		if segment.invocation != "" {
			if unresolved[segment.invocation] {
				segment.required = true
			} else {
				latestSettled = i
			}
		}
	}
	if latestSettled >= 0 {
		segments[latestSettled].required = true
	}
	return nil
}

func selectProjectionSegments(segments []activeProjectionSegment) ([]bool, error) {
	selected := make([]bool, len(segments))
	var used uint64
	for i, segment := range segments {
		if segment.required {
			selected[i], used = true, used+segment.bytes
		}
	}
	if used > activeProjectionDynamicBytes {
		return nil, ErrContextCapacity
	}
	for i := len(segments) - 1; i >= 0; i-- {
		if selected[i] {
			continue
		}
		if used+segments[i].bytes > activeProjectionDynamicBytes {
			break
		}
		selected[i], used = true, used+segments[i].bytes
	}
	return selected, nil
}

func activeProjectionSegments(content []InvocationContent) ([]activeProjectionSegment, []int) {
	segments := make([]activeProjectionSegment, 0, len(content))
	membership := make([]int, len(content))
	groups := map[string]int{}
	for i, item := range content {
		invocation := ""
		if item.Call != nil {
			invocation = item.Call.Invocation
		} else if item.Result != nil {
			invocation = item.Result.Invocation
		}
		segment, ok := groups[invocation]
		if invocation == "" || !ok {
			segment = len(segments)
			segments = append(segments, activeProjectionSegment{invocation: invocation})
			if invocation != "" {
				groups[invocation] = segment
			}
		}
		segments[segment].indexes = append(segments[segment].indexes, i)
		membership[i] = segment
	}
	return segments, membership
}

func protectedProjectionItem(item InvocationContent) bool {
	return strings.HasPrefix(item.ID, "protected-context-") || strings.HasPrefix(item.ID, "lane-message-") || strings.HasSuffix(item.ID, "-owner-briefing")
}

func activeWorkRequiredCalls(content []InvocationContent) (map[string]bool, error) {
	calls := map[string]bool{}
	for _, item := range content {
		if item.ID != activeWorkContentID {
			continue
		}
		var value struct {
			ActiveWork ActiveWork `json:"active_work"`
		}
		if json.Unmarshal([]byte(item.Text), &value) != nil || validateActiveWorkUpdate(value.ActiveWork.State) != nil {
			return nil, ErrConflict
		}
		for _, source := range value.ActiveWork.State.RequiredSources {
			calls[source.Call] = true
		}
	}
	return calls, nil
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
		if item.Result != nil {
			raw, _ := invocationToolResultBytes(*item.Result)
			if before && item.Result.Size > uint64(len(raw)) {
				bytes += item.Result.Size - uint64(len(raw))
				continue
			}
		}
	}
	if before {
		observation.PreProjectionPublicItems, observation.PreProjectionPublicBytes = len(content), bytes
	} else {
		observation.ProjectedPublicItems, observation.ProjectedPublicBytes = len(content), bytes
	}
	return observation, nil
}
