//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

const developmentReviewSource = "U5 reviewer source: write source.txt and preserve checker files; verify the exact candidate independently."

func TestDevelopmentReviewerReceivesExactSemanticHandoff(t *testing.T) {
	rt, binding, prepareReviewer := developmentPagingRuntimeFixture(t)
	repository, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	binding.Development = &DevelopmentBinding{GitRepository: repository, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	request := developmentClaim(t, rt, "handoff-implement", developmentResources(bundle, binding.Development.WorktreeRoot, repository, target.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, request, binding)
	implementer := developmentManifest(t, rt, request.RunID)
	implementerHead := developmentPagingHead(t, rt, implementer)
	reviewSource := publishDevelopmentReviewSource(t, rt)
	prepareReviewer(reviewSource.Source)
	candidate := reviewDevelopmentFixture(t, rt, binding, "handoff")

	state, err := rt.root.flow.QueryRuntime(t.Context(), bundle.Project, bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	reviewRun := state.Nodes[flow.NodeID(flow.DevelopmentReview)].LatestRun
	reviewer := developmentManifest(t, rt, reviewRun)
	assertDevelopmentReviewerIsolation(t, rt, reviewer)
	assertDevelopmentHandoffReads(t, rt, implementer.ID, reviewer.ID, state.Nodes[flow.NodeID(flow.DevelopmentFinalize)].LatestRun, reviewSource)
	handoff := assertDevelopmentReviewerHandoff(t, reviewer, candidate)
	baseline, _ := json.Marshal(studio.LoopOutput{Contract: "implementation_result", Summary: "source written"})
	producer, _ := json.Marshal(studio.LoopOutput{Contract: "implementation_result", Summary: "source written", Claims: []studio.HandoffClaim{{Claim: "the requested source record was written", EvidenceRefs: []string{}}}, Unverified: []string{"live provider behavior"}})
	delivered, _ := json.Marshal(handoff)
	t.Logf("semantic handoff fixture bytes: producer baseline=%d handoff=%d delta=%d reviewer_projection=%d generations=%d; live provider tokens/latency unmeasured", len(baseline), len(producer), len(producer)-len(baseline), len(delivered), implementerHead.PagingGeneration)
}

func publishDevelopmentReviewSource(t *testing.T, rt *bridgeRuntime) studio.ProjectSourceReceipt {
	t.Helper()
	body := []byte(developmentReviewSource)
	receipt, err := rt.agents.store.ProjectSource(t.Context(), studio.ProjectSourceCommand{
		Project: "project", Command: "u5-review-source", Kind: "document", Lineage: "u5-review-source", Title: "write source.txt reviewer evidence",
		Revision: sha256.Sum256(body), Projection: body, ProjectReadable: true, Available: true,
	})
	if err != nil || receipt.Source == "" || receipt.State != "available" {
		t.Fatal("Project-readable Reviewer source was not published", receipt, err)
	}
	return receipt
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

func assertDevelopmentHandoffReads(t *testing.T, rt *bridgeRuntime, implementer, reviewer studio.AgentRunID, finalizer string, projectSource studio.ProjectSourceReceipt) {
	t.Helper()
	var writes, finalizations int
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, implementer).Scan(&writes); err != nil || writes != 5 {
		t.Fatal("Implementer Tool effects were missing or replayed", writes, err)
	}
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_implementation_finalizations WHERE finalization_run=? AND state='completed'`, finalizer).Scan(&finalizations); err != nil || finalizations != 1 {
		t.Fatal("committed Implementer head was not finalized exactly once", finalizations, err)
	}
	reads, candidateRead, sourceRead := developmentReviewerReads(t, rt, reviewer, projectSource)
	expectedSource := []byte(developmentReviewSource)[:32]
	var opened int
	if err := rt.database.QueryRow(`SELECT count(*) FROM studio_retrieval_observations WHERE run_id=? AND source=? AND event_kind='opened' AND range_start=0 AND range_end=?`, reviewer, projectSource.Source, len(expectedSource)).Scan(&opened); err != nil || reads != 2 || !candidateRead || !sourceRead || opened != 1 {
		t.Fatal("Reviewer did not independently read the exact candidate and authorized Project source", reads, candidateRead, sourceRead, opened, err)
	}
}

func developmentReviewerReads(t *testing.T, rt *bridgeRuntime, reviewer studio.AgentRunID, projectSource studio.ProjectSourceReceipt) (int, bool, bool) {
	t.Helper()
	expectedSource := []byte(developmentReviewSource)[:32]
	rows, err := rt.database.Query(`SELECT receipt,source FROM studio_tool_calls WHERE run_id=? ORDER BY call_id`, reviewer)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	reads := 0
	var candidateRead, sourceRead bool
	for rows.Next() {
		var raw, source []byte
		if err = rows.Scan(&raw, &source); err != nil {
			t.Fatal(err)
		}
		reads++
		candidateRead = candidateRead || bytes.Contains(source, []byte("paging segment 5"))
		sourceRead = sourceRead || validDevelopmentProjectSourceRead(raw, source, projectSource.Source, expectedSource)
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	return reads, candidateRead, sourceRead
}

func validDevelopmentProjectSourceRead(raw, source []byte, handle string, expected []byte) bool {
	var opened studio.ProjectSourceRead
	if json.Unmarshal(source, &opened) != nil || opened.Source != handle || opened.Start != 0 || opened.End != len(expected) || opened.Content != string(expected) || opened.DeliveredDigest != sha256.Sum256(expected) {
		return false
	}
	var result studio.ToolResult
	return json.Unmarshal(raw, &result) == nil && result.Status == studio.ToolSucceeded && result.Size == len(source) && bytes.Equal(result.Output, source) && result.Digest == sha256.Sum256(source)
}
