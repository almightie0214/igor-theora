package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestContextTrailPreservesClaimLimitationsAndSourceCut(t *testing.T) {
	work := contextTrailWorkFixture()
	included := contextTrailEvidenceFixture("included", 0, 7)
	omitted := contextTrailEvidenceFixture("omitted", 7, 15)
	handoff := contextTrailHandoffFixture(included, omitted)
	request := InvocationRequest{Content: []InvocationContent{{ID: contextTrailContentID, Kind: "text", Role: "user", Text: "stale"}}}

	replaceContextTrail(&request, &work, handoff)
	replaceContextTrail(&request, &work, handoff)
	trail := decodedContextTrail(t, request)
	assertContextTrailIdentity(t, request, trail, work)
	assertContextTrailState(t, trail)
	assertContextTrailSources(t, trail, included, omitted)
	assertContextTrailHandoff(t, trail)
	assertContextTrailNonAuthoritative(t, trail)
}

func assertContextTrailIdentity(t *testing.T, request InvocationRequest, trail contextTrailProjection, work ActiveWork) {
	t.Helper()
	if countContentID(request.Content, contextTrailContentID) != 1 {
		t.Fatal("trail accumulated instead of replacing its D item")
	}
	if trail.StateRevision != work.Revision || trail.StateDigest != work.Digest || trail.CoveredSourceCut == ([32]byte{}) || trail.ProjectionDigest == ([32]byte{}) {
		t.Fatalf("trail lost state/cut identity: %+v", trail)
	}
}

func assertContextTrailState(t *testing.T, trail contextTrailProjection) {
	t.Helper()
	if len(trail.CurrentState.Verification) != 1 || trail.CurrentState.Verification[0].ID != "focused" || len(trail.CurrentState.Unverified) != 1 || trail.CurrentState.Unverified[0].ID != "live" || len(trail.CurrentState.PendingInput) != 1 || trail.CurrentState.PendingInput[0].ID != "approval" {
		t.Fatalf("trail lost current or pending owner state: %+v", trail.CurrentState)
	}
}

func assertContextTrailSources(t *testing.T, trail contextTrailProjection, included, omitted HandoffEvidenceBinding) {
	t.Helper()
	if len(trail.PendingReferences) != 1 || trail.PendingReferences[0].ID != "pending-source" || len(trail.IncludedSourceRanges) != 1 || trail.IncludedSourceRanges[0] != included || len(trail.OmittedSourceRanges) != 1 || trail.OmittedSourceRanges[0] != omitted {
		t.Fatalf("trail lost source coverage: %+v", trail)
	}
}

func assertContextTrailHandoff(t *testing.T, trail contextTrailProjection) {
	t.Helper()
	if trail.Handoff == nil || len(trail.Handoff.Claims) != 1 || trail.Handoff.Claims[0].Claim != "focused check passed" || len(trail.Handoff.Unverified) != 1 || trail.Handoff.Unverified[0] != "live behavior" || !trail.Handoff.Partial || trail.Handoff.OmittedClaims != 1 {
		t.Fatalf("trail widened or detached same-submission limits: %+v", trail.Handoff)
	}
}

func assertContextTrailNonAuthoritative(t *testing.T, trail contextTrailProjection) {
	t.Helper()
	raw, _ := json.Marshal(trail)
	if bytes.Contains(bytes.ToLower(raw), []byte(`"verified"`)) {
		t.Fatal("trail promoted bounded evidence into a verification verdict", string(raw))
	}
}

func TestContextTrailOmitsInvalidOptionalHandoffWithoutLosingOwnerState(t *testing.T) {
	work := contextTrailWorkFixture()
	emptyLimits := contextTrailHandoffFixture(contextTrailEvidenceFixture("included", 0, 7), HandoffEvidenceBinding{})
	emptyLimits.Unverified = nil
	emptyLimits.OmittedSourceRanges = nil
	emptyLimits.OmittedClaims = 0
	emptyLimits.Partial = false
	emptyLimits.DeliveredDigest = reviewerHandoffDigest(*emptyLimits)
	malformed := *emptyLimits
	malformed.Unverified = []string{"duplicate", "duplicate"}
	malformed.DeliveredDigest = reviewerHandoffDigest(malformed)

	for _, test := range []struct {
		name    string
		handoff *ReviewerHandoff
		want    bool
	}{
		{"absent", nil, false},
		{"empty unverified stays unknown", emptyLimits, true},
		{"malformed optional bundle", &malformed, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := InvocationRequest{}
			if err := protectActiveWork(&request, &work); err != nil {
				t.Fatal(err)
			}
			replaceContextTrail(&request, &work, test.handoff)
			trail := decodedContextTrail(t, request)
			if trail.StateRevision != work.Revision || countContentID(request.Content, activeWorkContentID) != 1 || (trail.Handoff != nil) != test.want {
				t.Fatalf("optional handoff changed required owner state: %+v", trail)
			}
			if trail.Handoff != nil && len(trail.Handoff.Unverified) != 0 {
				t.Fatal("empty unverified metadata gained an inferred limitation or pass")
			}
		})
	}
}

func TestContextTrailCarriesHandoffWithInitialOwnerState(t *testing.T) {
	handoff := contextTrailHandoffFixture(contextTrailEvidenceFixture("included", 0, 7), HandoffEvidenceBinding{})
	handoff.OmittedSourceRanges = nil
	handoff.OmittedClaims = 0
	handoff.Partial = false
	handoff.DeliveredDigest = reviewerHandoffDigest(*handoff)
	request := InvocationRequest{}
	replaceContextTrail(&request, nil, handoff)
	trail := decodedContextTrail(t, request)
	if trail.StateRevision != initialActiveWorkRevision || trail.Handoff == nil || len(trail.Handoff.Claims) != 1 {
		t.Fatal("initial owner state dropped the reviewer handoff", trail)
	}
}

func TestContextTrailRebuildsForFollowUp(t *testing.T) {
	store, command, _ := productionRouteFixture(t)
	update := emptyActiveWorkUpdate(initialActiveWorkRevision)
	update.Verification = []ActiveWorkChange{{Operation: "add", ID: "focused", Value: "follow-up evidence"}}
	if _, err := store.applyActiveWorkUpdate(t.Context(), command.Lane, activeWorkCall(t, command.Run, command.Request.ID, "trail-follow-up", update)); err != nil {
		t.Fatal(err)
	}
	input := cloneInvocationRequest(command.Request)
	stripContextTrail(&input)
	composer := codexCallComposer{agent: NewAgentExecutor(store, ExecutionAuthority{}), command: LoopCommand{Lane: command.Lane, Run: command.Run}}
	if err := composer.applyActiveWork(t.Context(), &input); err != nil {
		t.Fatal(err)
	}
	trail := decodedContextTrail(t, input)
	if len(trail.CurrentState.Verification) != 1 || trail.CurrentState.Verification[0].Value != "follow-up evidence" || countContentID(input.Content, contextTrailContentID) != 1 {
		t.Fatal("follow-up did not rebuild the current Work Trail", trail)
	}
}

func TestContextTrailExactSourceReopenDoesNotAccumulate(t *testing.T) {
	_, store := openJournal(t, t.TempDir()+"/trail-source.sqlite")
	body := []byte("exact current source")
	receipt := indexProjectSource(t, store, ProjectSourceCommand{
		Project: "p", Command: "trail-source", Kind: "knowledge", Lineage: "trail-source",
		Revision: sha256.Sum256([]byte("trail-source-r1")), Title: "trail source", Projection: body, ProjectReadable: true, Available: true,
	})
	manifest := admitSourceTools(t, store, "p", []string{"source.read"})
	call := ToolCall{Lane: manifest.Admission.Lane, Run: manifest.ID, Invocation: "trail-read", ID: "trail-read", Tool: "source.read", Source: receipt.Source, Limit: len(body)}
	result, err := store.DispatchTool(t.Context(), call)
	var read ProjectSourceRead
	if err != nil || result.Status != ToolSucceeded || json.Unmarshal(result.Output, &read) != nil || read.Content != string(body) || read.DeliveredDigest != sha256.Sum256(body) {
		t.Fatal("exact source did not reopen through the ordinary reader", read, err)
	}
	evidence := HandoffEvidenceBinding{Reference: "trail-source-ref", Kind: EvidenceLearningOpened, Digest: sha256.Sum256([]byte("receipt")), Source: read.Source, Revision: read.Revision, ProjectionDigest: read.ProjectionDigest, DeliveredDigest: read.DeliveredDigest, Start: read.Start, End: read.End}
	handoff := contextTrailHandoffFixture(evidence, HandoffEvidenceBinding{})
	handoff.OmittedSourceRanges = nil
	handoff.OmittedClaims = 0
	handoff.Partial = false
	handoff.DeliveredDigest = reviewerHandoffDigest(*handoff)
	work := contextTrailWorkFixture()
	input := InvocationRequest{Content: []InvocationContent{{ID: "ordinary", Kind: "text", Role: "user", Text: "continue"}}}
	replaceContextTrail(&input, &work, handoff)
	trail := decodedContextTrail(t, input)
	if len(trail.IncludedSourceRanges) != 1 || trail.IncludedSourceRanges[0].DeliveredDigest != read.DeliveredDigest || strings.Contains(trailItem(input).Text, read.Content) {
		t.Fatal("trail did not preserve the exact pointer-only source binding")
	}
	turn := InvocationTurn{Content: []InvocationContent{{ID: "answer", Kind: "text", Role: "assistant", Text: "done"}}}
	finished, err := new(AgentExecutor).advanceInvocationInput(t.Context(), LoopCommand{}, &input, turn, new(LoopResult))
	if err != nil || finished || countContentID(input.Content, contextTrailContentID) != 0 {
		t.Fatalf("trail accumulated into the next invocation: %+v %v", input.Content, err)
	}
}

func contextTrailWorkFixture() ActiveWork {
	state := emptyActiveWorkState()
	state.Verification = []ActiveWorkEntry{{ID: "focused", Value: "focused check passed"}}
	state.Unverified = []ActiveWorkEntry{{ID: "live", Value: "live behavior"}}
	state.PendingInput = []ActiveWorkEntry{{ID: "approval", Value: "await owner input"}}
	state.RequiredSources = []ActiveWorkSourceEntry{{ID: "pending-source", Value: ActiveWorkSource{OriginRun: "run-source", Invocation: "invocation", Call: "call", Receipt: "receipt", OutputDigest: strings.Repeat("1", 64), OriginalSize: 42}}}
	digest, _ := activeWorkDigest(state)
	return ActiveWork{Revision: strings.Repeat("a", 64), State: state, Digest: digest}
}

func contextTrailEvidenceFixture(name string, start, end int) HandoffEvidenceBinding {
	handle := fmt.Sprintf("%x", sha256.Sum256([]byte(name)))[:32]
	return HandoffEvidenceBinding{
		Reference: name + "-reference", Kind: EvidenceLearningIncluded, Digest: sha256.Sum256([]byte(name + "-receipt")),
		Source: "source-" + handle, Revision: sha256.Sum256([]byte(name + "-revision")), ProjectionDigest: sha256.Sum256([]byte(name + "-projection")), DeliveredDigest: sha256.Sum256([]byte(name + "-delivery")), Start: start, End: end,
	}
}

func contextTrailHandoffFixture(included, omitted HandoffEvidenceBinding) *ReviewerHandoff {
	handoff := ReviewerHandoff{
		SourceAgentRun: "source-run", SourceNodeRun: "source-node", SubmissionDigest: sha256.Sum256([]byte("submission")),
		Candidate: "candidate", Head: "head", Commit: "commit", Tree: "tree", Summary: "bounded summary",
		Claims:     []ReviewerHandoffClaim{{Claim: "focused check passed", Evidence: []HandoffEvidenceBinding{included}}},
		Unverified: []string{"live behavior"}, SourceProjectionDigest: sha256.Sum256([]byte("source-projection")),
		OmittedSourceRanges: []HandoffEvidenceBinding{omitted}, OmittedClaims: 1, Partial: true,
	}
	handoff.DeliveredDigest = reviewerHandoffDigest(handoff)
	return &handoff
}

func decodedContextTrail(t *testing.T, request InvocationRequest) contextTrailProjection {
	t.Helper()
	item := trailItem(request)
	if item == nil {
		t.Fatal("context trail item missing")
	}
	var envelope struct {
		WorkTrail contextTrailProjection `json:"work_trail"`
	}
	if err := json.Unmarshal([]byte(item.Text), &envelope); err != nil {
		t.Fatal(err)
	}
	return envelope.WorkTrail
}

func trailItem(request InvocationRequest) *InvocationContent {
	for i := range request.Content {
		if request.Content[i].ID == contextTrailContentID {
			return &request.Content[i]
		}
	}
	return nil
}
