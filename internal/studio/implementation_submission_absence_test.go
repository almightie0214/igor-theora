package studio

import (
	"errors"
	"os"
	"testing"
)

func TestAbsentImplementationSubmissionRequiresNoSealOrPreservation(t *testing.T) {
	s, w, m, result, lease := submissionResultSourceFixture(t, nil)
	first, err := s.AbsentImplementationSubmissionDigest(t.Context(), m, w, "workflow", "context")
	if err != nil || first == ([32]byte{}) {
		t.Fatal(first, err)
	}
	again, err := s.AbsentImplementationSubmissionDigest(t.Context(), m, w, "workflow", "context")
	if err != nil || first != again {
		t.Fatal("absence was not stable", again, err)
	}
	slot := workflowPreservationSlot(w, "workflow", "context", m.Admission.Origin.WorkExecution.RunID)
	if err := os.Mkdir(slot, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AbsentImplementationSubmissionDigest(t.Context(), m, w, "workflow", "context"); !errors.Is(err, ErrGitOwnerUnknown) {
		t.Fatal("incomplete preservation treated as absent", err)
	}
	if _, err = s.SealImplementationSubmission(t.Context(), m, w, result, "implement", lease); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AbsentImplementationSubmissionDigest(t.Context(), m, w, "other-workflow", "context"); !errors.Is(err, ErrConflict) {
		t.Fatal("existing sealed submission treated as absent", err)
	}
}
