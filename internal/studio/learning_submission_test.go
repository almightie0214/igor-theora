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
		"contract":"implementation_result",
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
			raw := []byte(`{"contract":"implementation_result","summary":"core remains valid","learning_candidates":` + sidecar + `}`)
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

func TestLearningSidecarDoesNotMaskInvalidCore(t *testing.T) {
	for _, raw := range []string{
		`{"contract":"implementation_result","summary":"one","summary":"two","learning_candidates":[]}`,
		`{"contract":"implementation_result","summary":"done","unknown_core":true,"learning_candidates":[]}`,
	} {
		if _, err := decodeRoleSubmission([]byte(raw), "implementation_result"); err == nil {
			t.Fatal("invalid core accepted", raw)
		}
	}
}

func TestLearningCandidateSealUsesOwnerEvidenceAndReplaysIdentity(t *testing.T) {
	output := &LoopOutput{Contract: "implementation_result", Summary: "sealed learning", LearningCandidates: []LearningCandidate{{
		Lesson: "Compare selected context with the final request.", When: "Changing context injection.", Action: "Verify final request inclusion.", Limits: "Does not prove provider consumption.", CounterevidenceRefs: []string{},
	}}}
	s, w, m, result, lease := submissionResultSourceWithOutput(t, func(s *Store, m RunManifest) {
		source := indexProjectSource(t, s, ProjectSourceCommand{Project: m.Admission.Lane.Room.Project, Command: "learning-source", Kind: "knowledge", Lineage: "learning-source", Revision: sha256.Sum256([]byte("learning-source-r1")), Title: "learning source", Projection: []byte("verified evidence"), ProjectReadable: true, Available: true})
		read, err := s.readProjectSource(t.Context(), m.Admission.Lane.Room.Project, source.Source, 0, len("verified evidence"))
		if err != nil {
			t.Fatal(err)
		}
		binding := InvocationRetrievalBinding{Source: read.Source, Revision: read.Revision, ProjectionDigest: read.ProjectionDigest, Start: read.Start, End: read.End}
		observation := newRetrievalObservation(m.ID, "learning-source-invocation", binding, retrievalIncluded)
		if err = s.transaction(t.Context(), func(tx *sql.Tx) error { return insertRetrievalObservationTx(t.Context(), tx, m.ID, observation) }); err != nil {
			t.Fatal(err)
		}
		output.LearningCandidates[0].EvidenceRefs = []string{observation.Reference}
		output.LearningUseRefs = []string{observation.Reference}
	}, output)
	first, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
	if err != nil || first.LearningCandidateCount != 1 || first.LearningUseCount != 1 || first.LearningCandidates[0].ID == "" || first.LearningCandidates[0].Visibility != Shared {
		t.Fatal("valid candidate did not inherit Project-readable owner evidence", first, err)
	}
	second, err := s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease)
	if err != nil || second != first {
		t.Fatal("same response changed owner identity", second, err)
	}
	var candidates, uses int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_learning_candidates WHERE source_agent_run=?`, m.ID).Scan(&candidates); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_learning_use_reports WHERE source_agent_run=?`, m.ID).Scan(&uses); err != nil || candidates != 1 || uses != 1 {
		t.Fatal("replay duplicated learning rows", candidates, uses, err)
	}
	replayed, _, found, err := s.ReplayImplementationSubmission(t.Context(), m, w)
	if err != nil || !found || replayed != first {
		t.Fatal("sealed learning receipt did not reopen", replayed, found, err)
	}
}

func TestForgedLearningSourceDropsCandidateNotCore(t *testing.T) {
	output := &LoopOutput{Contract: "implementation_result", Summary: "core accepted", LearningCandidates: []LearningCandidate{{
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

func mustCanonicalObject(t *testing.T, raw []byte) []byte {
	t.Helper()
	canonical, err := canonicalJSONObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	return canonical
}
