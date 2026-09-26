//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestDevelopmentReviewerReceivesExactSemanticHandoff(t *testing.T) {
	rt, binding, disablePaging := developmentPagingRuntimeFixture(t)
	repository, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	binding.Development = &DevelopmentBinding{GitRepository: repository, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	request := developmentClaim(t, rt, "handoff-implement", developmentResources(bundle, binding.Development.WorktreeRoot, repository, target.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, request, binding)
	implementer := developmentManifest(t, rt, request.RunID)
	implementerHead := developmentPagingHead(t, rt, implementer)
	disablePaging()
	candidate := reviewDevelopmentFixture(t, rt, binding, "handoff")

	state, err := rt.root.flow.QueryRuntime(t.Context(), bundle.Project, bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	reviewRun := state.Nodes[flow.NodeID(flow.DevelopmentReview)].LatestRun
	reviewer := developmentManifest(t, rt, reviewRun)
	assertDevelopmentReviewerIsolation(t, rt, reviewer)
	assertDevelopmentHandoffReads(t, rt, implementer.ID, reviewer.ID, state.Nodes[flow.NodeID(flow.DevelopmentFinalize)].LatestRun)
	handoff := assertDevelopmentReviewerHandoff(t, reviewer, candidate)
	baseline, _ := json.Marshal(studio.LoopOutput{Contract: "implementation_result", Summary: "source written"})
	producer, _ := json.Marshal(studio.LoopOutput{Contract: "implementation_result", Summary: "source written", Claims: []studio.HandoffClaim{{Claim: "the requested source record was written", EvidenceRefs: []string{}}}, Unverified: []string{"live provider behavior"}})
	delivered, _ := json.Marshal(handoff)
	t.Logf("semantic handoff fixture bytes: producer baseline=%d handoff=%d delta=%d reviewer_projection=%d generations=%d; live provider tokens/latency unmeasured", len(baseline), len(producer), len(producer)-len(baseline), len(delivered), implementerHead.PagingGeneration)
}

func developmentPagingHead(t *testing.T, rt *bridgeRuntime, implementer studio.RunManifest) studio.ContextView {
	t.Helper()
	head, err := rt.agents.store.ContextHead(t.Context(), implementer.Admission.Lane, implementer.ID)
	if err != nil || head.PagingGeneration < 2 || len(head.Archives) < 2 {
		t.Fatal("Implementer did not cross high-water more than once", head.PagingGeneration, len(head.Archives), err)
	}
	return head
}

func assertDevelopmentReviewerIsolation(t *testing.T, rt *bridgeRuntime, reviewer studio.RunManifest) {
	t.Helper()
	head, err := rt.agents.store.ContextHead(t.Context(), reviewer.Admission.Lane, reviewer.ID)
	if err != nil || head.PagingGeneration != 0 || len(head.Archives) != 0 {
		t.Fatal("Reviewer inherited Implementer paged history", head.PagingGeneration, len(head.Archives), err)
	}
}

func assertDevelopmentReviewerHandoff(t *testing.T, manifest studio.RunManifest, candidate studio.CandidateArtifact) *studio.ReviewerHandoff {
	t.Helper()
	handoff := manifest.Admission.Review.Handoff
	if handoff == nil || handoff.Summary != "source written" || len(handoff.Claims) != 1 || handoff.Claims[0].Claim != "the requested source record was written" || len(handoff.Unverified) != 1 {
		t.Fatal("Reviewer request omitted the Implementer handoff", handoff)
	}
	if handoff.Candidate == "" || handoff.Head != candidate.Head || handoff.Commit != candidate.Commit || handoff.Tree != candidate.Tree || handoff.SubmissionDigest == ([32]byte{}) || handoff.SourceProjectionDigest == ([32]byte{}) || handoff.DeliveredDigest == ([32]byte{}) {
		t.Fatal("Reviewer handoff was not bound to the exact submission and candidate", handoff)
	}
	return handoff
}

func assertDevelopmentHandoffReads(t *testing.T, rt *bridgeRuntime, implementer, reviewer studio.AgentRunID, finalizer string) {
	t.Helper()
	var writes, finalizations int
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, implementer).Scan(&writes); err != nil || writes != 5 {
		t.Fatal("Implementer Tool effects were missing or replayed", writes, err)
	}
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_implementation_finalizations WHERE finalization_run=? AND state='completed'`, finalizer).Scan(&finalizations); err != nil || finalizations != 1 {
		t.Fatal("committed Implementer head was not finalized exactly once", finalizations, err)
	}
	rows, err := rt.database.Query(`SELECT call_id,source FROM studio_tool_calls WHERE run_id=? ORDER BY call_id`, reviewer)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string][]byte{}
	for rows.Next() {
		var id string
		var source []byte
		if err = rows.Scan(&id, &source); err != nil {
			t.Fatal(err)
		}
		seen[id] = source
	}
	var candidateRead, sourceRead bool
	for _, source := range seen {
		candidateRead = candidateRead || bytes.Contains(source, []byte("paging segment 5"))
		sourceRead = sourceRead || bytes.Contains(source, []byte("Reviewer historical source required"))
	}
	if err = rows.Err(); err != nil || len(seen) != 2 || !candidateRead || !sourceRead {
		t.Fatal("Reviewer did not independently read the exact candidate and task source", len(seen), candidateRead, sourceRead, err)
	}
}
