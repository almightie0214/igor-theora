package studio

import (
	"crypto/sha256"
	"encoding/json"
	"slices"
	"strings"
)

const contextTrailContentID = "dynamic-context-work-trail"

const contextTrailNotice = "Non-authoritative work trail. Claims remain bounded evidence, limitations remain unresolved, and source coverage is not semantic proof."

type contextTrailProjection struct {
	Notice               string
	StateRevision        string
	StateDigest          [32]byte
	CurrentState         ActiveWorkState
	CoveredSourceCut     [32]byte
	PendingReferences    []ActiveWorkSourceEntry
	IncludedSourceRanges []HandoffEvidenceBinding
	OmittedSourceRanges  []HandoffEvidenceBinding
	Handoff              *contextTrailHandoff `json:",omitempty"`
	ProjectionDigest     [32]byte
}

type contextTrailHandoff struct {
	SourceProjectionDigest [32]byte
	DeliveredDigest        [32]byte
	Summary                string `json:",omitempty"`
	Claims                 []ReviewerHandoffClaim
	Unverified             []string
	OmittedClaims          int
	Partial                bool
}

func reviewerHandoffDigest(handoff ReviewerHandoff) [32]byte {
	handoff.DeliveredDigest = [32]byte{}
	raw, _ := json.Marshal(handoff)
	return sha256.Sum256(raw)
}

func appendContextTrail(request *InvocationRequest, work *ActiveWork, handoff *ReviewerHandoff) {
	trail, ok := newContextTrail(work, handoff)
	if !ok {
		return
	}
	raw, err := json.Marshal(struct {
		WorkTrail contextTrailProjection `json:"work_trail"`
	}{trail})
	if err != nil || len(raw) > MaxHandoffSidecarBytes {
		return
	}
	id := contextTrailContentID
	for i := len(request.Content) - 1; i >= 0; i-- {
		item := request.Content[i]
		if item.ID == contextTrailContentID || strings.HasPrefix(item.ID, contextTrailContentID+"-") {
			if item.Text == string(raw) {
				return
			}
			id += "-" + trail.StateRevision
			break
		}
	}
	request.Content = append(request.Content, InvocationContent{ID: id, Kind: "text", Role: "user", Text: string(raw)})
}

func newContextTrail(work *ActiveWork, handoff *ReviewerHandoff) (contextTrailProjection, bool) {
	if work == nil {
		if !validReviewerHandoff(handoff) {
			return contextTrailProjection{}, false
		}
		initial := newInitialActiveWork()
		work = &initial
	}
	if !validActiveWorkRevision(work.Revision) || activeWorkStateDigest(work.State) != work.Digest || validateActiveWorkState(work.State) != nil {
		return contextTrailProjection{}, false
	}
	trail := contextTrailProjection{
		Notice:            contextTrailNotice,
		StateRevision:     work.Revision,
		StateDigest:       work.Digest,
		CurrentState:      cloneActiveWorkState(work.State),
		PendingReferences: slices.Clone(work.State.RequiredSources),
	}
	if validReviewerHandoff(handoff) {
		trail.Handoff = projectContextTrailHandoff(*handoff)
		for _, claim := range trail.Handoff.Claims {
			trail.IncludedSourceRanges = appendTrailSourceRanges(trail.IncludedSourceRanges, claim.Evidence)
		}
		trail.OmittedSourceRanges = appendTrailSourceRanges(nil, handoff.OmittedSourceRanges)
	}
	trail.CoveredSourceCut = contextTrailSourceCutDigest(trail)
	trail.ProjectionDigest = contextTrailProjectionDigest(trail)
	return trail, true
}

func activeWorkStateDigest(state ActiveWorkState) [32]byte {
	digest, _ := activeWorkDigest(state)
	return digest
}

func validReviewerHandoff(handoff *ReviewerHandoff) bool {
	return validReviewerHandoffHeader(handoff) && validReviewerHandoffLimitations(handoff.Unverified) && validReviewerHandoffClaims(handoff.Claims) && validReviewerHandoffEvidence(handoff.OmittedSourceRanges, MaxHandoffClaims*MaxHandoffEvidenceRefs)
}

func validReviewerHandoffHeader(handoff *ReviewerHandoff) bool {
	if handoff == nil {
		return false
	}
	return handoff.SourceProjectionDigest != ([32]byte{}) && handoff.DeliveredDigest != ([32]byte{}) && handoff.DeliveredDigest == reviewerHandoffDigest(*handoff) && len(handoff.Claims) <= MaxHandoffClaims && handoff.OmittedClaims >= 0 && handoff.OmittedClaims <= MaxHandoffClaims && (handoff.Summary == "" || validHandoffText(handoff.Summary))
}

func validReviewerHandoffLimitations(limitations []string) bool {
	if len(limitations) > MaxHandoffUnverified {
		return false
	}
	seen := make(map[string]bool, len(limitations))
	for _, limitation := range limitations {
		if !validHandoffText(limitation) || seen[limitation] {
			return false
		}
		seen[limitation] = true
	}
	return true
}

func validReviewerHandoffClaims(claims []ReviewerHandoffClaim) bool {
	for _, claim := range claims {
		if !validHandoffText(claim.Claim) || !validReviewerHandoffEvidence(claim.Evidence, MaxHandoffEvidenceRefs) {
			return false
		}
	}
	return true
}

func validReviewerHandoffEvidence(evidence []HandoffEvidenceBinding, limit int) bool {
	return len(evidence) <= limit && !slices.ContainsFunc(evidence, func(item HandoffEvidenceBinding) bool { return !validHandoffEvidenceBinding(item) })
}

func projectContextTrailHandoff(handoff ReviewerHandoff) *contextTrailHandoff {
	claims := make([]ReviewerHandoffClaim, len(handoff.Claims))
	for i, claim := range handoff.Claims {
		claims[i] = ReviewerHandoffClaim{Claim: claim.Claim, Evidence: pointerOnlyHandoffEvidence(claim.Evidence)}
	}
	return &contextTrailHandoff{
		SourceProjectionDigest: handoff.SourceProjectionDigest,
		DeliveredDigest:        handoff.DeliveredDigest,
		Summary:                handoff.Summary,
		Claims:                 claims,
		Unverified:             slices.Clone(handoff.Unverified),
		OmittedClaims:          handoff.OmittedClaims,
		Partial:                handoff.Partial,
	}
}

func pointerOnlyHandoffEvidence(evidence []HandoffEvidenceBinding) []HandoffEvidenceBinding {
	out := slices.Clone(evidence)
	for i := range out {
		out[i].Content = ""
	}
	return out
}

func appendTrailSourceRanges(current, candidates []HandoffEvidenceBinding) []HandoffEvidenceBinding {
	type sourceRange struct {
		Source                          string
		Revision, Projection, Delivered [32]byte
		Start, End                      int
	}
	key := func(evidence HandoffEvidenceBinding) sourceRange {
		return sourceRange{evidence.Source, evidence.Revision, evidence.ProjectionDigest, evidence.DeliveredDigest, evidence.Start, evidence.End}
	}
	seen := make(map[sourceRange]bool, len(current)+len(candidates))
	for i := range current {
		current[i].Content = ""
		seen[key(current[i])] = true
	}
	for _, evidence := range candidates {
		evidence.Content = ""
		if evidence.Source == "" || seen[key(evidence)] {
			continue
		}
		current = append(current, evidence)
		seen[key(evidence)] = true
	}
	return current
}

func contextTrailSourceCutDigest(trail contextTrailProjection) [32]byte {
	raw, _ := json.Marshal(struct {
		StateRevision string
		StateDigest   [32]byte
		Pending       []ActiveWorkSourceEntry
		Included      []HandoffEvidenceBinding
		Omitted       []HandoffEvidenceBinding
	}{trail.StateRevision, trail.StateDigest, trail.PendingReferences, trail.IncludedSourceRanges, trail.OmittedSourceRanges})
	return sha256.Sum256(raw)
}

func contextTrailProjectionDigest(trail contextTrailProjection) [32]byte {
	trail.ProjectionDigest = [32]byte{}
	raw, _ := json.Marshal(trail)
	return sha256.Sum256(raw)
}
