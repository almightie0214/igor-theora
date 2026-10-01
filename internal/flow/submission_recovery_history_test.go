package flow

import (
	"database/sql"
	"testing"
)

func TestSubmissionAssessmentRecoveryProtectsOtherExecutionHistory(t *testing.T) {
	for _, boundary := range []string{"unknown", "missing-result", "running"} {
		t.Run(boundary, func(t *testing.T) {
			r, q, _, result := exhaustedSubmissionAssessmentFixture(t)
			bundle, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
			if err != nil {
				t.Fatal(err)
			}
			graph := lineageTask(bundle, q.Task).Workflow
			c := TaskCompletionRecoveryCommand{Project: q.Project, SourceRun: q.RunID, Stage: DevelopmentImplement, OwnerEvidence: &TaskCompletionOwnerEvidence{FreshEligible: true, ContinuationReady: true, PreflightStop: submissionAssessmentPreflightFixture(result)}}
			err = r.store.write(t.Context(), func(tx *sql.Tx) error {
				_, err := resumeSubmissionAssessmentRecovery(t.Context(), tx, c, q)
				if err != nil {
					return err
				}
				if err = validateRestartNode(t.Context(), tx, q, graph, q.WorkUnit, false); err != nil {
					t.Fatal("control source rejected", err)
				}
				seedAdditionalSubmissionHistory(t, tx, q, boundary)
				if err = validateRestartNode(t.Context(), tx, q, graph, q.WorkUnit, false); err == nil {
					t.Fatal("independent execution history was waived", boundary)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Adversarial storage fixtures add independent immutable history, without
// changing the source result or its authenticated no-start receipt.
func seedAdditionalSubmissionHistory(t *testing.T, tx *sql.Tx, q ExecutionRequest, boundary string) {
	t.Helper()
	older := q
	older.RunID, older.ClaimToken = "independent-history", "independent-token"
	_, err := tx.Exec(`INSERT INTO flow_executions(sequence,project,id,workflow_id,work_unit,task_graph_id,task_graph_revision,epoch,claim_token,fixed_inputs,fixed_policy,replay_class,origin)
 SELECT -1,project,?,workflow_id,work_unit,task_graph_id,task_graph_revision,epoch,?,fixed_inputs,fixed_policy,replay_class,? FROM flow_executions WHERE project=? AND id=?`, older.RunID, older.ClaimToken, canonicalJSON(older), q.Project, q.RunID)
	if err != nil {
		t.Fatal(err)
	}
	switch boundary {
	case "unknown":
		result := successResult(older)
		result.Class, result.EffectState, result.Outputs, result.Outcome = "parked", "unknown", nil, ""
		digest := commandDigest("history-fixture", result)
		_, err = tx.Exec(`INSERT INTO flow_execution_observations(project,run_id,result_id,epoch,claim_token,result_digest,result,receipt) VALUES(?,?,?,?,?,?,?,'{}')`, q.Project, older.RunID, "independent-result", older.Epoch, older.ClaimToken, digest[:], canonicalJSON(result))
		if err == nil {
			_, err = tx.Exec(`INSERT INTO flow_work_results VALUES(?,?,?,'effect_unknown','independent-observation')`, q.Project, older.RunID, digest[:])
		}
	case "running":
		_, err = tx.Exec(`INSERT INTO flow_claims VALUES(?,?,?,?,'active',30000000000,'2026-01-01T00:00:00Z')`, q.Project, older.RunID, older.Epoch, older.ClaimToken)
		if err == nil {
			_, err = tx.Exec(`UPDATE flow_work_progress SET state='running',current_execution=? WHERE project=? AND workflow_id=? AND id=?`, older.RunID, q.Project, q.WorkflowRun, q.WorkUnit)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
}
