package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestSemanticHandoffSidecarIsBoundedAndOptional(t *testing.T) {
	raw := []byte(`{
		"contract":"implementation_result","submitted_paths":[],
		"summary":"receipt lookup now precedes retry",
		"claims":[{"claim":"retry checks the existing receipt first","evidence_refs":[]}],
		"unverified":["live provider failure behavior"]
	}`)
	output, err := decodeRoleSubmission(raw, "implementation_result")
	if err != nil || validateLoopOutput(output, "implementation_result") != nil {
		t.Fatal("valid semantic handoff rejected", err)
	}
	if len(output.Claims) != 1 || output.Claims[0].Claim == "" || len(output.Unverified) != 1 {
		t.Fatal("semantic handoff was not decoded", output)
	}

	for name, sidecar := range map[string]string{
		"malformed claim":      `"claims":[{"claim":"missing refs"}]`,
		"oversized claim":      `"claims":[{"claim":"` + strings.Repeat("x", MaxHandoffTextBytes+1) + `","evidence_refs":[]}]`,
		"malformed unverified": `"unverified":{"not":"an array"}`,
	} {
		t.Run(name, func(t *testing.T) {
			candidate := []byte(`{"contract":"implementation_result","submitted_paths":[],"summary":"core remains valid",` + sidecar + `}`)
			got, err := decodeRoleSubmission(candidate, "implementation_result")
			if err != nil || validateLoopOutput(got, "implementation_result") != nil {
				t.Fatal("optional handoff rejected valid core", err)
			}
			if len(got.Claims) != 0 || len(got.Unverified) != 0 || len(got.HandoffDiagnostics) != 1 {
				t.Fatal("malformed handoff was not isolated", got)
			}
		})
	}
}

func TestCombinedSidecarsKeepExactResponseDigest(t *testing.T) {
	raw := []byte(`{"contract":"implementation_result","submitted_paths":[],"summary":"core","claims":[{"claim":"claim","evidence_refs":[]}],"unverified":[],"learning_candidates":[{"unexpected":true}]}`)
	output, err := decodeRoleSubmission(raw, "implementation_result")
	want := sha256.Sum256(mustCanonicalObject(t, raw))
	if err != nil || len(output.LearningDiagnostics) != 1 || output.LearningDiagnostics[0].ResponseDigest != want || len(output.Claims) != 1 {
		t.Fatal("sidecars lost the exact provider response binding", output, err)
	}
}

func TestMalformedUnverifiedOmitsClaimsButKeepsCore(t *testing.T) {
	raw := []byte(`{"contract":"implementation_result","submitted_paths":[],"summary":"core","claims":[{"claim":"claim","evidence_refs":[]}],"unverified":{"bad":true}}`)
	output, err := decodeRoleSubmission(raw, "implementation_result")
	if err != nil || len(output.Claims) != 0 || len(output.HandoffDiagnostics) != 2 {
		t.Fatal("malformed limits did not fail the semantic bundle closed", output, err)
	}
	s, w, m, result, lease := submissionResultSourceWithOutput(t, nil, output)
	submission, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
	if err != nil || submission.Summary != "core" || !submission.Handoff.Partial || submission.Handoff.OmittedClaims != 1 {
		t.Fatal("core or omitted-claim evidence was lost", submission, err)
	}
}

func TestNullSemanticHandoffSectionsKeepCore(t *testing.T) {
	for _, field := range []string{"claims", "unverified"} {
		t.Run(field, func(t *testing.T) {
			raw := []byte(`{"contract":"implementation_result","submitted_paths":[],"summary":"core","` + field + `":null}`)
			output, err := decodeRoleSubmission(raw, "implementation_result")
			if err != nil || output.Summary != "core" || len(output.HandoffDiagnostics) != 1 {
				t.Fatal("null optional handoff rejected the core submission", output, err)
			}
		})
	}
}

func TestSemanticHandoffSealBindsOwnerEvidenceAndReplay(t *testing.T) {
	output := &LoopOutput{Contract: "implementation_result", SubmittedPaths: []string{}, Summary: "implemented", Claims: []HandoffClaim{{Claim: "the selected source reached the request"}}, Unverified: []string{"provider consumption"}}
	var source ProjectSourceReceipt
	s, w, m, result, lease := submissionResultSourceWithOutput(t, func(s *Store, m RunManifest) {
		ref, indexed := appendSharedLearningEvidence(t, s, m, "handoff-source")
		source = indexed
		output.Claims[0].EvidenceRefs = []string{ref}
	}, output)
	submission, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
	if err != nil || submission.Handoff.ClaimCount != 1 || submission.Handoff.UnverifiedCount != 1 || submission.Handoff.Claims[0].EvidenceCount != 1 {
		t.Fatal("semantic handoff was not sealed", submission.Handoff, err)
	}
	if submission.Handoff.Claims[0].Evidence[0].Source != source.Source || submission.Handoff.SourceResponseDigest != result.OutputDigest {
		t.Fatal("handoff evidence lost owner binding", submission.Handoff)
	}
	replayed, _, found, err := s.ReplayImplementationSubmission(t.Context(), m, w)
	if err != nil || !found || replayed != submission {
		t.Fatal("semantic handoff replay changed identity", replayed.Handoff, found, err)
	}
}

func TestSemanticHandoffDropsForgedClaimWithoutWeakeningSubmission(t *testing.T) {
	output := &LoopOutput{Contract: "implementation_result", SubmittedPaths: []string{}, Summary: "implemented", Claims: []HandoffClaim{{Claim: "forged", EvidenceRefs: []string{"not-owner-issued"}}}, Unverified: []string{"still unknown"}}
	s, w, m, result, lease := submissionResultSourceWithOutput(t, nil, output)
	submission, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
	if err != nil || submission.Summary != output.Summary || submission.Handoff.ClaimCount != 0 || submission.Handoff.UnverifiedCount != 1 || !submission.Handoff.Partial || submission.Handoff.OmittedClaims != 1 {
		t.Fatal("forged optional claim affected the core submission", submission, err)
	}
}

func TestSemanticHandoffKeepsOwnerExecutionReceiptAsClaimEvidence(t *testing.T) {
	const reference = "focused-test-receipt"
	output := &LoopOutput{Contract: "implementation_result", SubmittedPaths: []string{}, Summary: "implemented", Claims: []HandoffClaim{{Claim: "focused test passed", EvidenceRefs: []string{reference}}}}
	s, w, m, result, lease := submissionResultSourceWithOutput(t, func(s *Store, m RunManifest) {
		_, err := s.appendEvidence(t.Context(), EvidenceCommand{Lane: m.Admission.Lane, Run: m.ID, Command: reference, Kind: EvidenceInvocation, Invocation: "focused-test", Reference: reference, Digest: sha256.Sum256([]byte("focused pass"))})
		if err != nil {
			t.Fatal(err)
		}
	}, output)
	submission, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
	evidence := submission.Handoff.Claims[0].Evidence[0]
	if err != nil || submission.Handoff.ClaimCount != 1 || evidence.Reference != reference || evidence.Source != "" || evidence.Digest == ([32]byte{}) {
		t.Fatal("owner execution receipt was not preserved as exact metadata", submission.Handoff, err)
	}
}

func TestHandoffBindingUsesCompactBoundedJSON(t *testing.T) {
	binding := HandoffBinding{SourceResponseDigest: [32]byte{1}, ProjectionDigest: [32]byte{2}}
	raw, err := json.Marshal(binding)
	if err != nil || len(raw) > 400 || bytes.Contains(raw, []byte(`"Claims"`)) || bytes.Contains(raw, []byte(`"Unverified"`)) {
		t.Fatal("empty fixed capacity leaked into JSON", len(raw), string(raw), err)
	}
	for i := range MaxHandoffClaims {
		binding.Claims[i] = HandoffClaimBinding{Claim: strings.Repeat(string(rune('a'+i)), 4)}
		binding.ClaimCount++
	}
	for i := range MaxHandoffUnverified {
		binding.Unverified[i] = strings.Repeat(string(rune('k'+i)), 4)
		binding.UnverifiedCount++
	}
	raw, err = json.Marshal(binding)
	var replay HandoffBinding
	if err != nil || json.Unmarshal(raw, &replay) != nil || replay != binding {
		t.Fatal("compact maximum binding did not round trip", err)
	}
}

type reviewerHandoffFixture struct {
	store          *Store
	implementation ImplementationArtifact
	reference      CandidateReference
	candidate      CandidateArtifact
	source         ProjectSourceReceipt
	project        string
}

func newReviewerHandoffFixture(t *testing.T) reviewerHandoffFixture {
	t.Helper()
	output := &LoopOutput{Contract: "implementation_result", SubmittedPaths: []string{}, Summary: "implemented", Claims: []HandoffClaim{{Claim: "the source supports the change"}}, Unverified: []string{"live behavior"}}
	var source ProjectSourceReceipt
	s, w, m, result, lease := submissionResultSourceWithOutput(t, func(s *Store, m RunManifest) {
		ref, indexed := appendSharedLearningEvidence(t, s, m, "review-handoff-source")
		source = indexed
		output.Claims[0].EvidenceRefs = []string{ref}
	}, output)
	submission, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := CommitImplementation(t.Context(), w, submission, lease)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := CaptureImplementation(context.Background(), ImplementationCommand{Worktree: w, Commit: commit, SourceAgentRun: m.ID, Finalization: ImplementationFinalization{WorkUnit: "finalize", RunID: "finalize-handoff", Epoch: 1}}, lease)
	if err != nil {
		t.Fatal(err)
	}
	implementation, err := ReadImplementation(t.Context(), w.GitRepository, ref)
	if err != nil {
		t.Fatal(err)
	}
	candidateRef := CandidateReference{Object: "candidate"}
	candidate := CandidateArtifact{Head: "head", Commit: "commit", Tree: "tree"}
	return reviewerHandoffFixture{s, implementation, candidateRef, candidate, source, m.Admission.Lane.Room.Project}
}

func TestReviewerHandoffBindsExactSourceAndCandidate(t *testing.T) {
	f := newReviewerHandoffFixture(t)
	handoff, err := f.store.reviewerHandoff(t.Context(), f.implementation, f.reference, f.candidate, false)
	if err != nil || handoff == nil || len(handoff.Claims) != 1 || len(handoff.Claims[0].Evidence) != 1 || handoff.Claims[0].Evidence[0].Source != f.source.Source || len(handoff.Unverified) != 1 {
		t.Fatal("Reviewer did not receive the exact handoff", handoff, err)
	}
	before := handoff.DeliveredDigest
	again, err := f.store.reviewerHandoff(t.Context(), f.implementation, f.reference, f.candidate, false)
	if err != nil || again.DeliveredDigest != before {
		t.Fatal("Reviewer handoff replay changed delivery", again, err)
	}
	evidence := handoff.Claims[0].Evidence[0]
	read, err := f.store.readProjectSource(t.Context(), f.project, evidence.Source, evidence.Start, evidence.End-evidence.Start)
	if err != nil || read.DeliveredDigest != evidence.DeliveredDigest || read.Content != "review-handoff-source evidence" {
		t.Fatal("common source reader did not reopen exact handoff evidence", read, err)
	}
	inline, err := f.store.reviewerHandoff(t.Context(), f.implementation, f.reference, f.candidate, true)
	if err != nil || inline.Claims[0].Evidence[0].Content != "review-handoff-source evidence" {
		t.Fatal("tool-less Reviewer did not receive bounded evidence content", inline, err)
	}
}

func TestReviewerHandoffPreservesLimitsAfterSourceRevocation(t *testing.T) {
	f := newReviewerHandoffFixture(t)
	before, err := f.store.reviewerHandoff(t.Context(), f.implementation, f.reference, f.candidate, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.store.ProjectSource(t.Context(), ProjectSourceCommand{Project: f.project, Command: "review-handoff-revoke", Kind: "knowledge", Lineage: "review-handoff-source", Revision: f.source.Revision}); err != nil {
		t.Fatal(err)
	}
	stale, err := f.store.reviewerHandoff(t.Context(), f.implementation, f.reference, f.candidate, false)
	if err != nil || stale == nil || len(stale.Claims) != 0 || len(stale.OmittedSourceRanges) != 1 || stale.OmittedSourceRanges[0].Source != f.source.Source || !stale.Partial || stale.OmittedClaims != 1 || len(stale.Unverified) != 1 || stale.DeliveredDigest == before.DeliveredDigest {
		t.Fatal("revoked evidence widened or erased handoff limits", stale, err)
	}
}

func TestReviewerHandoffPropagatesSourceIntegrityFailure(t *testing.T) {
	f := newReviewerHandoffFixture(t)
	if _, err := f.store.db.Exec(`DROP TRIGGER studio_project_sources_no_update`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.db.Exec(`UPDATE studio_project_sources SET projection_digest=zeroblob(32) WHERE source_id=?`, f.source.Source); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.reviewerHandoff(t.Context(), f.implementation, f.reference, f.candidate, false); !errors.Is(err, ErrConflict) {
		t.Fatal("source integrity failure became an ordinary omission", err)
	}
}

func TestFreshReviewerAdmissionFenceRejectsRevokedHandoffSource(t *testing.T) {
	f := newReviewerHandoffFixture(t)
	handoff, err := f.store.reviewerHandoff(t.Context(), f.implementation, f.reference, f.candidate, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.store.ProjectSource(t.Context(), ProjectSourceCommand{Project: f.project, Command: "admission-fence-revoke", Kind: "knowledge", Lineage: "review-handoff-source", Revision: f.source.Revision}); err != nil {
		t.Fatal(err)
	}
	err = f.store.transaction(t.Context(), func(tx *sql.Tx) error { return validateReviewerHandoffCurrentTx(t.Context(), tx, f.project, handoff) })
	if !errors.Is(err, ErrConflict) {
		t.Fatal("fresh admission accepted a revoked source binding", err)
	}
}

func TestReviewerContextCarriesSemanticHandoffAsUntrustedEvidence(t *testing.T) {
	p := &ReviewerPacket{Handoff: &ReviewerHandoff{Summary: "reported change", Claims: []ReviewerHandoffClaim{{Claim: "claim"}}, Unverified: []string{"not live-tested"}, DeliveredDigest: sha256.Sum256([]byte("delivery"))}}
	raw, err := reviewerContext(p)
	if err != nil {
		t.Fatal(err)
	}
	var projected struct{ Handoff *ReviewerHandoff }
	if json.Unmarshal(raw, &projected) != nil || projected.Handoff == nil || projected.Handoff.Claims[0].Claim != "claim" || projected.Handoff.Unverified[0] != "not live-tested" {
		t.Fatal("Reviewer context omitted semantic handoff", string(raw))
	}
}
