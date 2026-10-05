package studio

import (
	"crypto/sha256"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
)

func TestReviewerContextPreservesBindingsWithoutEvidenceCopies(t *testing.T) {
	p := &ReviewerPacket{Head: "base", Commit: "candidate", Tree: "tree", Report: ReviewerGateReport{Outcome: StructuralGatePass}, LearningCandidates: []ReviewerLearningCandidate{{Receipt: LearningCandidateReceipt{ID: "learning-one"}, EvidenceDigest: [32]byte{1}}}}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var projected ReviewerPacket
	if err = json.Unmarshal(raw, &projected); err != nil || !reflect.DeepEqual(p, &projected) {
		t.Fatal("lost bindings", err)
	}
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	for _, key := range []string{"Diff", "Sources"} {
		if _, exists := fields[key]; exists {
			t.Fatal("eager copy", key)
		}
	}
	if len(raw) > 3000 {
		t.Fatal("oversized binding packet", len(raw))
	}
}

func TestReviewerRepositoryContractReachesModelContext(t *testing.T) {
	s, c := reviewerFixture(t)
	contracts, err := crew.LoadRoleContracts(filepath.Join("..", ".."), []crew.RoleID{crew.RoleReviewer})
	if err != nil {
		t.Fatal(err)
	}
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	material["Contract"] = contracts[0]
	encoded, err := json.Marshal(material)
	if err != nil {
		t.Fatal(err)
	}
	c.Crew, err = CaptureCrewMaterial(encoded, sha256.Sum256(encoded))
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.AdmitReviewer(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if m.Admission.Review.RoleContract != contracts[0].Content {
		t.Fatal("repository Role contract changed before model context")
	}
	var view ContextView
	if err := s.composeProtected(t.Context(), ContextCommand{Lane: m.Admission.Lane, Run: m.ID}, m, &view); err != nil {
		t.Fatal(err)
	}
	assertReadableReviewerContext(t, view, m.Admission.Review)
}
