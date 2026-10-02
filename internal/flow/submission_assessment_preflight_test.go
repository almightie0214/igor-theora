package flow

import (
	"database/sql"
	"errors"
	"testing"
)

func TestSubmissionAssessmentRecoveryRequiresCurrentPreflightProof(t *testing.T) {
	for _, change := range []func(*TaskCompletionOwnerEvidence){
		func(e *TaskCompletionOwnerEvidence) { e.PreflightStop = nil },
		func(e *TaskCompletionOwnerEvidence) { e.PreflightStop.SourceRun = "another-source" },
		func(e *TaskCompletionOwnerEvidence) { e.PreflightStop.AgentRun = "another-worker" },
		func(e *TaskCompletionOwnerEvidence) { e.PreflightStop.TokenAssessment = "another-assessment" },
		func(e *TaskCompletionOwnerEvidence) { e.PreflightStop.ManifestDigest = [32]byte{99} },
	} {
		r, q, _ := submissionRecoveredClaim(t)
		result := settleSubmissionAssessmentFixture(t, r, q, "current-assessment", "recovery_required")
		owner := &TaskCompletionOwnerEvidence{FreshEligible: true, ContinuationReady: true, PreflightStop: submissionAssessmentPreflightFixture(result)}
		change(owner)
		c := TaskCompletionRecoveryCommand{Project: q.Project, SourceRun: q.RunID, Stage: DevelopmentImplement, OwnerEvidence: owner}
		err := r.store.write(t.Context(), func(tx *sql.Tx) error {
			_, err := resumeSubmissionAssessmentRecovery(t.Context(), tx, c, q)
			return err
		})
		if !errors.Is(err, ErrResumeDenied) {
			t.Fatal("current source lacked exact Studio no-worker proof", err)
		}
	}
}
