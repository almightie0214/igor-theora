package flow

import (
	"bytes"
	"crypto/sha256"
	"reflect"
	"testing"
)

func TestExecutionOperationLateOwnerResultPreservesSuccessorStop(t *testing.T) {
	r, origin := ownerPrepareFixture(t)
	result := normalizedOwnerResult(t, r, origin, DevelopmentPrepare)
	if ok, err := r.ReserveExecutionOperation(t.Context(), origin, "prepare", origin.Resources.OperationKeys[0]); !ok || err != nil {
		t.Fatal(ok, err)
	}
	digest := sha256.Sum256([]byte("original Prepare owner result"))
	if _, err := r.AcceptExecutionOperationResult(t.Context(), readOperationSource(t, r, origin, "prepare"), digest, result, ""); err != nil {
		t.Fatal(err)
	}
	r, current := takeoverRecordedOperation(t, r, origin)
	stop := successResult(current)
	stop.CommandID, stop.ResultID = "interrupted-takeover-result", "interrupted-takeover-result"
	stop.Class, stop.EffectState, stop.Outputs = "effect_unknown", "unknown", nil
	joinExecutionFixture(t, r, current.Project, current.RunID)
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	var successorBefore []byte
	if err := r.store.db.QueryRow(`SELECT result FROM flow_execution_records WHERE project=? AND id=?`, current.Project, current.RunID).Scan(&successorBefore); err != nil {
		t.Fatal(err)
	}
	source := readOperationSource(t, r, origin, "prepare")
	accepted, err := r.AcceptExecutionOperationResult(t.Context(), source, digest, result, "")
	if err != nil || len(accepted.Artifacts) != 0 {
		t.Fatal("late original receipt created successor artifacts", accepted, err)
	}
	after := assertStoppedOwnerTakeoverHistory(t, r, source, current)
	if replay, err := r.AcceptExecutionOperationResult(t.Context(), after, digest, result, ""); err != nil || !reflect.DeepEqual(replay, accepted) {
		t.Fatal("accepted original result failed exact replay", replay, err)
	}
	var successorAfter []byte
	if err := r.store.db.QueryRow(`SELECT result FROM flow_execution_records WHERE project=? AND id=?`, current.Project, current.RunID).Scan(&successorAfter); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(successorBefore, successorAfter) {
		t.Fatal("late original receipt rewrote successor")
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE project=? AND producer_run_id IN (?,?)`, origin.Project, origin.RunID, current.RunID), 0, "late history created producer artifacts")
	var active, acceptedRun string
	if err := r.store.db.QueryRow(`SELECT current_execution,coalesce(accepted_run_id,'') FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=?`, current.Project, current.WorkflowRun, current.WorkUnit).Scan(&active, &acceptedRun); err != nil || active != current.RunID || acceptedRun != "" {
		t.Fatal("late receipt changed current progress", active, acceptedRun, err)
	}
}

func assertStoppedOwnerTakeoverHistory(t *testing.T, r Root, source ExecutionOperationSource, current ExecutionRequest) ExecutionOperationSource {
	t.Helper()
	after := readOperationSource(t, r, source.Request, source.Operation.ID)
	if !bytes.Equal(after.Result, source.Result) || after.ResultDigest != source.ResultDigest || !reflect.DeepEqual(after.Request, source.Request) || after.Request.RunID != source.Request.RunID {
		t.Fatal("owner acceptance rewrote the original operation or current stopped claim", after)
	}
	return after
}

func takeoverRecordedOperation(t *testing.T, r Root, origin ExecutionRequest) (Root, ExecutionRequest) {
	t.Helper()
	reopened, err := Open(t.Context(), r.store.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.Initialize(t.Context(), r.store.runtime.policy); err != nil {
		t.Fatal(err)
	}
	approveClaimFixture(t, reopened, origin.Project)
	current := claimOperation(t, reopened, ClaimCommand{Project: origin.Project, Goal: origin.Goal, CommandID: "recorded-owner-takeover", Resources: map[WorkID]ExecutionResources{origin.WorkUnit: origin.Resources}})
	if current.RunID == origin.RunID {
		t.Fatal("ordinary claim did not transfer the original Run", current)
	}
	return reopened, current
}
