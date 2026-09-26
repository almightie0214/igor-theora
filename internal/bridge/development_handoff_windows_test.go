//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestDevelopmentReviewerReceivesExactSemanticHandoff(t *testing.T) {
	rt, binding := developmentRuntimeFixture(t)
	repository, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	binding.Development = &DevelopmentBinding{GitRepository: repository, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	request := developmentClaim(t, rt, "handoff-implement", developmentResources(bundle, binding.Development.WorktreeRoot, repository, target.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, request, binding)
	candidate := reviewDevelopmentFixture(t, rt, binding, "handoff")

	state, err := rt.root.flow.QueryRuntime(t.Context(), bundle.Project, bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	reviewRun := state.Nodes[flow.NodeID(flow.DevelopmentReview)].LatestRun
	manifest := developmentManifest(t, rt, reviewRun)
	handoff := manifest.Admission.Review.Handoff
	if handoff == nil || handoff.Summary != "source written" || len(handoff.Claims) != 1 || handoff.Claims[0].Claim != "the requested source record was written" || len(handoff.Unverified) != 1 {
		t.Fatal("Reviewer request omitted the Implementer handoff", handoff)
	}
	if handoff.Candidate == "" || handoff.Head != candidate.Head || handoff.Commit != candidate.Commit || handoff.Tree != candidate.Tree || handoff.SubmissionDigest == ([32]byte{}) || handoff.SourceProjectionDigest == ([32]byte{}) || handoff.DeliveredDigest == ([32]byte{}) {
		t.Fatal("Reviewer handoff was not bound to the exact submission and candidate", handoff)
	}
	baseline, _ := json.Marshal(studio.LoopOutput{Contract: "implementation_result", Summary: "source written"})
	producer, _ := json.Marshal(studio.LoopOutput{Contract: "implementation_result", Summary: "source written", Claims: []studio.HandoffClaim{{Claim: "the requested source record was written", EvidenceRefs: []string{}}}, Unverified: []string{"live provider behavior"}})
	delivered, _ := json.Marshal(handoff)
	t.Logf("semantic handoff fixture bytes: producer baseline=%d handoff=%d delta=%d reviewer_projection=%d; live provider tokens/latency unmeasured", len(baseline), len(producer), len(producer)-len(baseline), len(delivered))
}
