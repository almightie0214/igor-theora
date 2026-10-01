package studio

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
)

func TestLearningSidecarDoesNotWeakenCoreSubmission(t *testing.T) {
	output, err := decodeRoleSubmission([]byte(`{
		"contract":"implementation_result","submitted_paths":[],
		"summary":"implemented and verified",
		"learning_candidates":[{
			"lesson":"Compare the final provider request with the selected context.",
			"when":"Changing context injection.",
			"action":"Verify the selected material reached the request.",
			"limits":"This does not prove a provider consumed the material.",
			"evidence_refs":["dispatch/run-inv-1/response"],
			"counterevidence_refs":[]
		}]
	}`), "implementation_result")
	if err != nil {
		t.Fatal("valid optional learning sidecar rejected with the core submission", err)
	}
	if err = validateLoopOutput(output, "implementation_result"); err != nil {
		t.Fatal("learning sidecar changed core validation", err)
	}
}

func TestLearningSidecarFailureLeavesValidCoreUsable(t *testing.T) {
	valid := `{"lesson":"lesson","when":"when","action":"action","limits":"limits","evidence_refs":["evidence"],"counterevidence_refs":[]}`
	for name, sidecar := range map[string]string{
		"malformed": `{"unexpected":true}`,
		"oversized": `[{"lesson":"` + strings.Repeat("x", MaxLearningCandidateBytes) + `","when":"when","action":"action","limits":"limits","evidence_refs":["evidence"],"counterevidence_refs":[]}]`,
		"too many":  `[` + strings.Join([]string{valid, valid, valid, valid}, ",") + `]`,
	} {
		t.Run(name, func(t *testing.T) {
			raw := []byte(`{"contract":"implementation_result","submitted_paths":[],"summary":"core remains valid","learning_candidates":` + sidecar + `}`)
			output, err := decodeRoleSubmission(raw, "implementation_result")
			if err != nil || validateLoopOutput(output, "implementation_result") != nil {
				t.Fatal("optional failure rejected valid core", err)
			}
			if len(output.LearningCandidates) != 0 || len(output.LearningDiagnostics) != 1 || output.LearningDiagnostics[0].ResponseDigest != sha256.Sum256(mustCanonicalObject(t, raw)) {
				t.Fatal("optional failure was not bounded to a digest-only diagnostic", output)
			}
			stored, err := json.Marshal(output)
			if err != nil || strings.Contains(string(stored), strings.Repeat("x", 128)) {
				t.Fatal("malformed optional payload was retained", err)
			}
		})
	}
}

func TestLearningUseSidecarFailureLeavesValidCoreUsable(t *testing.T) {
	for name, sidecar := range map[string]string{
		"malformed": `{"unexpected":true}`,
		"duplicate": `["observation","observation"]`,
		"too many":  `[` + strings.Repeat(`"observation",`, MaxLearningUseRefs) + `"observation"]`,
	} {
		t.Run(name, func(t *testing.T) {
			raw := []byte(`{"contract":"implementation_result","submitted_paths":[],"summary":"core remains valid","learning_use_refs":` + sidecar + `}`)
			output, err := decodeRoleSubmission(raw, "implementation_result")
			if err != nil || validateLoopOutput(output, "implementation_result") != nil {
				t.Fatal("optional use failure rejected valid core", err)
			}
			if len(output.LearningUseRefs) != 0 || len(output.LearningDiagnostics) != 1 {
				t.Fatal("optional use failure was not isolated", output)
			}
		})
	}
}

func TestLearningSidecarDoesNotMaskInvalidCore(t *testing.T) {
	for _, raw := range []string{
		`{"contract":"implementation_result","submitted_paths":[],"summary":"one","summary":"two","learning_candidates":[]}`,
		`{"contract":"implementation_result","submitted_paths":[],"summary":"done","unknown_core":true,"learning_candidates":[]}`,
	} {
		if _, err := decodeRoleSubmission([]byte(raw), "implementation_result"); err == nil {
			t.Fatal("invalid core accepted", raw)
		}
	}
}

func TestLearningCandidateSealUsesOwnerEvidenceAndReplaysIdentity(t *testing.T) {
	output := &LoopOutput{Contract: "implementation_result", SubmittedPaths: []string{}, Summary: "sealed learning", LearningCandidates: []LearningCandidate{{
		Lesson: "Compare selected context with the final request.", When: "Changing context injection.", Action: "Verify final request inclusion.", Limits: "Does not prove provider consumption.", CounterevidenceRefs: []string{},
	}}}
	var evidenceSource ProjectSourceReceipt
	s, w, m, result, lease := submissionResultSourceWithOutput(t, func(s *Store, m RunManifest) {
		scope := []byte("project-readable admitted work")
		indexProjectSource(t, s, ProjectSourceCommand{Project: m.Admission.Lane.Room.Project, Command: "learning-scope", Kind: "work", Lineage: LearningScopeLineage(m.ID), Revision: sha256.Sum256(scope), Title: "learning scope", Projection: scope, ProjectReadable: true, Available: true})
		ref, source := appendSharedLearningEvidence(t, s, m, "learning-source")
		evidenceSource = source
		output.LearningCandidates[0].EvidenceRefs = []string{ref}
		output.LearningUseRefs = []string{ref}
	}, output)
	first := sealLearningCandidateTwice(t, s, w, m, result, lease)
	assertLearningCandidateReplay(t, s, w, m, first)
	assertCurrentLearningCandidateCount(t, s, m, 1)
	if _, err := s.ProjectSource(t.Context(), ProjectSourceCommand{Project: m.Admission.Lane.Room.Project, Command: "learning-source-revoke", Kind: "knowledge", Lineage: "learning-source", Revision: evidenceSource.Revision}); err != nil {
		t.Fatal(err)
	}
	assertCurrentLearningCandidateCount(t, s, m, 0)
}

func sealLearningCandidateTwice(t *testing.T, s *Store, w WorktreeReceipt, m RunManifest, result LoopResult, lease WorktreeLeasePort) ImplementationSubmission {
	t.Helper()
	first, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
	if err != nil || first.LearningCandidateCount != 1 || first.LearningUseCount != 1 || first.LearningCandidates[0].ID == "" || first.LearningCandidates[0].Visibility != Shared {
		t.Fatal("valid candidate did not inherit Project-readable owner evidence", first, err)
	}
	second, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
	if err != nil || second != first {
		t.Fatal("same response changed owner identity", second, err)
	}
	return first
}

func assertLearningCandidateReplay(t *testing.T, s *Store, w WorktreeReceipt, m RunManifest, first ImplementationSubmission) {
	t.Helper()
	var candidates, uses int
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_learning_candidates WHERE source_agent_run=?`, m.ID).Scan(&candidates); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM studio_learning_use_reports WHERE source_agent_run=?`, m.ID).Scan(&uses); err != nil || candidates != 1 || uses != 1 {
		t.Fatal("replay duplicated learning rows", candidates, uses, err)
	}
	replayed, _, found, err := s.ReplayImplementationSubmission(t.Context(), m, w)
	if err != nil || !found || replayed != first {
		t.Fatal("sealed learning receipt did not reopen", replayed, found, err)
	}
}

func assertCurrentLearningCandidateCount(t *testing.T, s *Store, m RunManifest, want int) {
	t.Helper()
	implementation := ImplementationArtifact{Provenance: ImplementationProvenance{SourceAgentRun: m.ID}}
	if current, err := s.LearningCandidatesForImplementation(t.Context(), implementation); err != nil || len(current) != want {
		t.Fatalf("current learning candidate count = %d, want %d: %v", len(current), want, err)
	}
}

func TestForgedLearningSourceDropsCandidateNotCore(t *testing.T) {
	output := &LoopOutput{Contract: "implementation_result", SubmittedPaths: []string{}, Summary: "core accepted", LearningCandidates: []LearningCandidate{{
		Lesson: "forged", When: "always", Action: "trust it", Limits: "none", EvidenceRefs: []string{"not-owner-issued"}, CounterevidenceRefs: []string{},
	}}}
	s, w, m, result, lease := submissionResultSourceWithOutput(t, nil, output)
	submission, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
	if err != nil || submission.Summary != output.Summary || submission.LearningCandidateCount != 0 || submission.LearningDiagnosticCount != 1 {
		t.Fatal("forged optional source affected core submission", submission, err)
	}
	var rows int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_learning_candidates WHERE source_agent_run=?`, m.ID).Scan(&rows); err != nil || rows != 0 {
		t.Fatal("forged candidate persisted", rows, err)
	}
}

func TestLearningCandidateVisibilityRequiresOwnerScopeAndSharedCounterevidence(t *testing.T) {
	for _, test := range []struct {
		name         string
		withScope    bool
		privateCount bool
	}{
		{name: "missing owner scope"},
		{name: "private counterevidence", withScope: true, privateCount: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			output := &LoopOutput{Contract: "implementation_result", SubmittedPaths: []string{}, Summary: "visibility", LearningCandidates: []LearningCandidate{{Lesson: "lesson", When: "when", Action: "action", Limits: "limits"}}}
			s, w, m, result, lease := submissionResultSourceWithOutput(t, func(s *Store, m RunManifest) {
				if test.withScope {
					scope := []byte("all admitted inputs")
					indexProjectSource(t, s, ProjectSourceCommand{Project: m.Admission.Lane.Room.Project, Command: "scope", Kind: "work", Lineage: LearningScopeLineage(m.ID), Revision: sha256.Sum256(scope), Title: "scope", Projection: scope, ProjectReadable: true, Available: true})
				}
				ref, _ := appendSharedLearningEvidence(t, s, m, "shared")
				output.LearningCandidates[0].EvidenceRefs = []string{ref}
				if test.privateCount {
					const ref = "private-counter"
					if _, err := s.appendEvidence(t.Context(), EvidenceCommand{Lane: m.Admission.Lane, Run: m.ID, Command: ref, Kind: EvidenceInvocation, Invocation: "private-invocation", Reference: ref, Digest: sha256.Sum256([]byte(ref))}); err != nil {
						t.Fatal(err)
					}
					output.LearningCandidates[0].CounterevidenceRefs = []string{ref}
				}
			}, output)
			submission, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
			if err != nil || submission.LearningCandidateCount != 1 || submission.LearningCandidates[0].Visibility != Private {
				t.Fatal("candidate escaped the narrowest visibility", submission, err)
			}
		})
	}
}

func appendSharedLearningEvidence(t *testing.T, s *Store, m RunManifest, name string) (string, ProjectSourceReceipt) {
	t.Helper()
	body := []byte(name + " evidence")
	source := indexProjectSource(t, s, ProjectSourceCommand{Project: m.Admission.Lane.Room.Project, Command: name, Kind: "knowledge", Lineage: name, Revision: sha256.Sum256(body), Title: name, Projection: body, ProjectReadable: true, Available: true})
	read, err := s.readProjectSource(t.Context(), m.Admission.Lane.Room.Project, source.Source, 0, len(body))
	if err != nil {
		t.Fatal(err)
	}
	binding := InvocationRetrievalBinding{Source: read.Source, Revision: read.Revision, ProjectionDigest: read.ProjectionDigest, Start: read.Start, End: read.End}
	observation := newRetrievalObservation(m.ID, name+"-invocation", binding, retrievalIncluded)
	if err = s.transaction(t.Context(), func(tx *sql.Tx) error { return insertRetrievalObservationTx(t.Context(), tx, m.ID, observation) }); err != nil {
		t.Fatal(err)
	}
	return observation.Reference, source
}

func mustCanonicalObject(t *testing.T, raw []byte) []byte {
	t.Helper()
	canonical, err := canonicalJSONObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	return canonical
}
