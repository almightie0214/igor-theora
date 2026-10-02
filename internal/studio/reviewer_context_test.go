package studio

import (
	"encoding/json"
	"reflect"
	"testing"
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
