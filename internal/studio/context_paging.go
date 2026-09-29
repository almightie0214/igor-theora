package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	contextPagingFinalEnvelope = "final_encoded_envelope"
	contextArchivePrefix       = "context-archive-"
)

const contextPagingSchemaSQL = `
CREATE TABLE IF NOT EXISTS studio_context_archives (
 run_id TEXT NOT NULL REFERENCES studio_runs(run_id),
 source TEXT NOT NULL,
 manifest BLOB NOT NULL,
 PRIMARY KEY(run_id,source)
);
CREATE TRIGGER IF NOT EXISTS studio_context_archives_no_update BEFORE UPDATE ON studio_context_archives BEGIN SELECT RAISE(ABORT,'immutable context archive'); END;
CREATE TRIGGER IF NOT EXISTS studio_context_archives_no_delete BEFORE DELETE ON studio_context_archives BEGIN SELECT RAISE(ABORT,'retained context archive'); END;
`

type ContextPagingPolicy struct {
	Revision        string
	SafeInputLimit  int
	HighWater       int
	LowWater        int
	CurrentEstimate int
}

type ContextArchiveManifest struct {
	Source          string
	PreviousSource  string `json:",omitempty"`
	Project         string
	Lane            LaneID
	Run             AgentRunID
	PredecessorView string
	ItemStart       int
	ItemEnd         int
	Digest          [32]byte
	Bytes           int
	Generation      uint64
}

type ContextPagingAttempt struct {
	Identity string
	Policy   string
	Status   string
}

type contextPagingGroup struct {
	Identity   string
	Start, End int
	Complete   bool
	Protected  bool
}

type contextPagingCandidate struct {
	lane                            LaneRef
	head, stateRevision             string
	history, pending, pins, effects [32]byte
	protected                       [32]byte
	policy                          ContextPagingPolicy
	next                            ContextView
	archive                         *ContextArchiveManifest
}

func contextPagingPolicy(r InvocationRequest, wire EncodedInvocation, model CatalogModel) (ContextPagingPolicy, error) {
	observation, err := measureCodexCapacity(r, wire, model)
	if err != nil && !errors.Is(err, ErrContextCapacity) {
		return ContextPagingPolicy{}, err
	}
	return contextPagingPolicyFromObservation(model, observation)
}

func contextPagingPolicyFromObservation(model CatalogModel, observation ContextObservation) (ContextPagingPolicy, error) {
	if model.Context == nil || model.Context.AutoCompact == nil || model.Context.AutoCompactUnit != "tokens" || model.Context.AutoCompactInclusion != contextPagingFinalEnvelope || observation.PrivateContext != "" {
		return ContextPagingPolicy{}, ErrUnavailable
	}
	high := *model.Context.AutoCompact
	safe := int64(observation.ContextTokens - observation.ReserveTokens)
	low := high - min((high+7)/8, int64(16000))
	if low <= 0 || low >= high || high > safe {
		return ContextPagingPolicy{}, ErrUnavailable
	}
	canonical, canonicalErr := json.Marshal(struct {
		High, Low, Safe int64
		Unit, Inclusion string
	}{high, low, safe, model.Context.AutoCompactUnit, model.Context.AutoCompactInclusion})
	if canonicalErr != nil {
		return ContextPagingPolicy{}, canonicalErr
	}
	digest := sha256.Sum256(canonical)
	return ContextPagingPolicy{
		Revision: hex.EncodeToString(digest[:]), SafeInputLimit: int(safe),
		HighWater: int(high), LowWater: int(low), CurrentEstimate: observation.EstimatedInputTokens,
	}, nil
}

func contextPagingGroups(content []InvocationContent, work *ActiveWork) []contextPagingGroup {
	protected := protectedContextPagingIdentities(work)
	groups := make([]contextPagingGroup, 0, len(content))
	for i, item := range content {
		identity := contextPagingIdentity(item)
		if contextPagingItemProtected(item) {
			continue
		}
		if len(groups) == 0 || groups[len(groups)-1].Identity != identity {
			groups = append(groups, contextPagingGroup{Identity: identity, Start: i, End: i + 1})
		} else {
			groups[len(groups)-1].End = i + 1
		}
	}
	for i := range groups {
		group := &groups[i]
		group.Complete = completeContextPagingGroup(content[group.Start:group.End], group.Identity)
		group.Protected = protected[group.Identity]
		for _, item := range content[group.Start:group.End] {
			group.Protected = group.Protected || protected[item.ID]
		}
	}
	for i := 1; i < len(groups); i++ {
		if groups[i].Start > groups[i-1].End {
			groups[i].Protected = true
		}
	}
	for i := len(groups) - 1; i >= 0; i-- {
		if groups[i].Complete {
			groups[i].Protected = true
			break
		}
	}
	return groups
}

func contextPagingIdentity(item InvocationContent) string {
	if item.Call != nil {
		return item.Call.Invocation
	}
	if item.Result != nil {
		return item.Result.Invocation
	}
	if source, _, ok := strings.Cut(item.ID, "/item/"); ok && source != "" {
		return source
	}
	return item.ID
}

func contextPagingItemProtected(item InvocationContent) bool {
	return strings.HasPrefix(item.ID, "protected-context-") || item.ID == contextArchiveContentID
}

func protectedContextPagingIdentities(work *ActiveWork) map[string]bool {
	protected := map[string]bool{}
	if work == nil {
		return protected
	}
	for _, pin := range work.State.Pins {
		protected[pin.ID], protected[pin.Value] = true, true
	}
	for _, pending := range work.State.PendingInput {
		protected[pending.ID], protected[pending.Value] = true, true
	}
	for _, source := range work.State.RequiredSources {
		protected[source.ID], protected[source.Value.Invocation], protected[source.Value.Call] = true, true, true
	}
	return protected
}

func completeContextPagingGroup(items []InvocationContent, identity string) bool {
	calls, results := map[string]bool{}, map[string]bool{}
	for _, item := range items {
		if contextPagingIdentity(item) != identity {
			return false
		}
		if item.Call != nil {
			calls[item.Call.ID] = true
		}
		if item.Result != nil {
			if item.Result.Status == ToolEffectUnknown {
				return false
			}
			results[item.Result.Call] = true
		}
	}
	if len(calls) == 0 && len(results) == 0 {
		return len(items) == 1
	}
	if len(calls) != len(results) {
		return false
	}
	for call := range calls {
		if !results[call] {
			return false
		}
	}
	return true
}

func retireableContextPrefix(groups []contextPagingGroup) []contextPagingGroup {
	var retired []contextPagingGroup
	for _, group := range groups {
		if !group.Complete || group.Protected {
			break
		}
		retired = append(retired, group)
	}
	return retired
}

func canonicalContextContent(content []InvocationContent) ([]byte, [32]byte, error) {
	for _, item := range content {
		if err := validateInvocationContent(item); err != nil {
			return nil, [32]byte{}, err
		}
	}
	return canonicalInvocation(struct {
		Content []InvocationContent `json:"content"`
	}{content})
}

func contextPagingCutoff(value any) [32]byte {
	raw, _ := json.Marshal(struct {
		Value any `json:"value"`
	}{value})
	return sha256.Sum256(raw)
}

func buildContextPagingCandidate(lane LaneRef, head ContextView, policy ContextPagingPolicy, effects []ToolEffect) (contextPagingCandidate, error) {
	if head.Invocation == nil || head.ID == "" || head.Run == "" || policy.Revision == "" || policy.CurrentEstimate < policy.HighWater {
		return contextPagingCandidate{}, ErrContextUnchanged
	}
	candidate, groups, err := prepareContextPagingCandidate(lane, head, policy, effects)
	if err != nil {
		return contextPagingCandidate{}, err
	}
	retireable := retireableContextPrefix(groups)
	if len(retireable) == 0 {
		return noProgressPagingCandidate(candidate, head, head.EnvelopeDigest, "no_complete_group"), nil
	}
	request, retired, wire, used, err := retireContextPagingGroups(head, policy, retireable)
	if err != nil {
		return contextPagingCandidate{}, err
	}
	return completeContextPagingCandidate(candidate, head, request, retired, wire, retireable, used, effects)
}

func prepareContextPagingCandidate(lane LaneRef, head ContextView, policy ContextPagingPolicy, effects []ToolEffect) (contextPagingCandidate, []contextPagingGroup, error) {
	_, history, err := canonicalContextContent(head.Invocation.Content)
	if err != nil {
		return contextPagingCandidate{}, nil, err
	}
	candidate := contextPagingCandidate{lane: lane, head: head.ID, stateRevision: activeWorkRevision(head.ActiveWork), history: history, policy: policy}
	candidate.protected, candidate.effects = contextPagingProtectedCutoff(head.Invocation.Content), contextPagingCutoff(effects)
	if head.ActiveWork != nil {
		candidate.pending = contextPagingCutoff(head.ActiveWork.State.PendingInput)
		candidate.pins = contextPagingCutoff(head.ActiveWork.State.Pins)
	}
	groups := contextPagingGroups(head.Invocation.Content, head.ActiveWork)
	unresolved := map[string]bool{}
	for _, effect := range effects {
		if effect.Status == ToolEffectUnknown {
			unresolved[effect.Invocation] = true
		}
	}
	for i := range groups {
		groups[i].Protected = groups[i].Protected || unresolved[groups[i].Identity]
	}
	return candidate, groups, nil
}

func retireContextPagingGroups(head ContextView, policy ContextPagingPolicy, retireable []contextPagingGroup) (InvocationRequest, []InvocationContent, EncodedInvocation, int, error) {
	request := *head.Invocation
	request.Content = slices.Clone(request.Content)
	var retired []InvocationContent
	var wire EncodedInvocation
	removed, used := 0, 0
	for _, group := range retireable {
		start, end := group.Start-removed, group.End-removed
		retired = append(retired, request.Content[start:end]...)
		request.Content = slices.Delete(request.Content, start, end)
		request.Retrieval = slices.DeleteFunc(slices.Clone(request.Retrieval), func(binding InvocationRetrievalBinding) bool {
			return !slices.ContainsFunc(request.Content, func(item InvocationContent) bool { return item.ID == binding.ContentID })
		})
		removed += group.End - group.Start
		used++
		encoded, err := EncodeCodexInvocation(request, retainedNativeMappings(request.Content, head.Mappings), nil)
		if err != nil {
			return InvocationRequest{}, nil, EncodedInvocation{}, 0, err
		}
		wire = encoded
		if estimateCodexInput(request, wire) <= policy.LowWater {
			break
		}
	}
	return request, retired, wire, used, nil
}

func completeContextPagingCandidate(candidate contextPagingCandidate, head ContextView, request InvocationRequest, retired []InvocationContent, wire EncodedInvocation, groups []contextPagingGroup, used int, effects []ToolEffect) (contextPagingCandidate, error) {
	policy := candidate.policy
	if len(retired) == 0 {
		return noProgressPagingCandidate(candidate, head, head.EnvelopeDigest, "insufficient_shrink"), nil
	}
	archiveRaw, archiveDigest, err := canonicalContextContent(retired)
	if err != nil {
		return contextPagingCandidate{}, err
	}
	first, last := groups[0], groups[used-1]
	manifest := ContextArchiveManifest{
		Project: candidate.lane.Room.Project, Lane: candidate.lane.ID, Run: head.Run, PredecessorView: head.ID,
		PreviousSource: head.ArchiveHead, ItemStart: first.Start, ItemEnd: last.End, Digest: archiveDigest, Bytes: len(archiveRaw), Generation: head.PagingGeneration + 1,
	}
	manifest.Source = contextArchiveSource(manifest)
	if head.ActiveWork != nil {
		base, err := activeWorkContext(head.ActiveWork)
		if err != nil {
			return contextPagingCandidate{}, err
		}
		for i := range request.Content {
			if request.Content[i].ID == activeWorkContentID {
				request.Content[i] = base
			}
		}
	}
	appendContextArchiveProjection(&request, manifest)
	mappings := retainedNativeMappings(request.Content, head.Mappings)
	wire, err = EncodeCodexInvocation(request, mappings, nil)
	if err != nil {
		return contextPagingCandidate{}, err
	}
	estimate := estimateCodexInput(request, wire)
	if len(wire.Body) >= head.Observation.EnvelopeBytes || len(wire.Body) > MaxCodexWireBytes || estimate >= policy.HighWater || estimate > policy.SafeInputLimit {
		return noProgressPagingCandidate(candidate, head, head.EnvelopeDigest, "insufficient_shrink"), nil
	}
	next := head
	next.ID, next.Previous, next.Invocation = "", head.ID, &request
	next.Mappings = mappings
	next.PagingGeneration++
	next.ArchiveHead = manifest.Source
	next.PagingAttempt = &ContextPagingAttempt{Identity: pagingAttemptIdentity(wire.WireDigest, policy, candidate), Policy: policy.Revision, Status: "published"}
	next.EnvelopeDigest, next.CommonDigest = wire.WireDigest, &wire.CommonDigest
	next.Observation.EnvelopeBytes, next.Observation.EstimatedInputTokens = len(wire.Body), estimate
	next.State, next.Reason, next.Resumable, next.RequiredChanges = "ready", "", true, nil
	next.Rejected, next.PreparationReasons = nil, nil
	if estimate > policy.LowWater {
		next.Reason = "low_water_target_unmet"
	}
	if slices.ContainsFunc(effects, func(effect ToolEffect) bool { return effect.Status == ToolEffectUnknown }) {
		parkContext(&next, string(EffectUnknown), "reconcile unresolved Tool effects before resume")
	}
	candidate.next, candidate.archive = next, &manifest
	return candidate, nil
}

func noProgressPagingCandidate(candidate contextPagingCandidate, head ContextView, digest [32]byte, status string) contextPagingCandidate {
	head.ID, head.Previous = "", head.ID
	head.State, head.Reason, head.Resumable = "parked", string(ContextCapacityExceeded), false
	head.RequiredChanges = append(slices.Clone(head.RequiredChanges), "change protected, pinned, pending, or incomplete history before retrying paging")
	head.PagingAttempt = &ContextPagingAttempt{Identity: pagingAttemptIdentity(digest, candidate.policy, candidate), Policy: candidate.policy.Revision, Status: status}
	candidate.next = head
	return candidate
}

func pagingAttemptIdentity(encoded [32]byte, policy ContextPagingPolicy, candidate contextPagingCandidate) string {
	raw, _ := json.Marshal(struct {
		Encoded                  [32]byte
		Policy                   string
		Protected, Pins, Pending [32]byte
	}{encoded, policy.Revision, candidate.protected, candidate.pins, candidate.pending})
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func contextPagingProtectedCutoff(content []InvocationContent) [32]byte {
	protected := slices.DeleteFunc(slices.Clone(content), func(item InvocationContent) bool { return !contextPagingItemProtected(item) })
	return contextPagingCutoff(protected)
}

func contextArchiveSource(manifest ContextArchiveManifest) string {
	manifest.Source = ""
	raw, _ := json.Marshal(manifest)
	return fmt.Sprintf("%s%x", contextArchivePrefix, sha256.Sum256(raw))
}
