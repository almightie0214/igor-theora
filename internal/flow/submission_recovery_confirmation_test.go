package flow

import (
	"database/sql"
	"testing"
)

func TestSubmissionRecoveryProjectionRequiresAcceptedOwnerReceipt(t *testing.T) {
	r, c, original := unsealedSubmissionContinuationFixture(t, "")
	assertSubmissionRecoveryProjection(t, r, original, c.ResultDigest, false)
	assertSubmissionRecoverySnapshot(t, r, original, "unknown")
	requestOwnerStart(t, r, original, "fresh-without-owner-continuation")
	if _, err := r.RecoverTaskCompletion(t.Context(), c); err == nil {
		t.Fatal("new Start authorized old submission continuation")
	}
	assertSubmissionRecoveryProjection(t, r, original, c.ResultDigest, false)
	assertOriginalSubmissionUnknown(t, r, original)
	assertSubmissionRecoveryProjection(t, r, original, [32]byte{99}, false)
	if _, err := r.ResumeParked(t.Context(), ResumeParkedCommand{Project: original.Project, CommandID: "generic-unknown-resume", ExpectedRun: original.RunID}); err == nil {
		t.Fatal("accepted owner receipt widened generic unknown resume")
	}
	_, err := r.store.db.Exec(`INSERT INTO flow_execution_operations(project,run_id,operation_id,effect_key,claim,state)
 SELECT project,run_id,'independent-operation','independent-effect',claim,'unknown' FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id='seal-submission'`, original.Project, original.RunID)
	if err != nil {
		t.Fatal(err)
	}
	assertSubmissionRecoveryProjection(t, r, original, c.ResultDigest, false)
	assertOriginalSubmissionUnknown(t, r, original)
}

func assertSubmissionRecoverySnapshot(t *testing.T, r Root, q ExecutionRequest, want string) {
	t.Helper()
	err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		_, _, snapshot, err := loadDevelopmentSnapshot(t.Context(), tx, q)
		if err != nil {
			return err
		}
		for _, work := range snapshot.Units {
			if work.ID == q.WorkUnit {
				if work.EffectState != want {
					t.Fatal("ordinary downstream snapshot reinterpreted source", work.EffectState, want)
				}
				return nil
			}
		}
		t.Fatal("source missing from owner snapshot")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func assertSubmissionRecoveryProjection(t *testing.T, r Root, q ExecutionRequest, digest [32]byte, want bool) {
	t.Helper()
	err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		got, err := executionRecoveryConfirmed(t.Context(), tx, q.Project, q.RunID, digest[:])
		if err != nil || got != want {
			t.Fatal("historical owner projection", got, want, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
