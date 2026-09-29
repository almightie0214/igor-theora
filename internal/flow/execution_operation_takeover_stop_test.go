package flow

import (
	"bytes"
	"crypto/sha256"
	"reflect"
	"testing"
)

func TestExecutionOperationOwnerResultAfterTakeoverStop(t *testing.T) {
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
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	source := readOperationSource(t, r, origin, "prepare")
	accepted, err := r.AcceptExecutionOperationResult(t.Context(), source, digest, result, "")
	if err != nil || len(accepted.Artifacts) != 1 || accepted.Artifacts["preparation"].ProducerRun != origin.RunID {
		t.Fatal("second interruption stranded the original completed Prepare result", accepted, err)
	}
	after := assertStoppedOwnerTakeoverHistory(t, r, source, current)
	if replay, err := r.AcceptExecutionOperationResult(t.Context(), after, digest, result, ""); err != nil || !reflect.DeepEqual(replay, accepted) {
		t.Fatal("accepted original result failed exact replay", replay, err)
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_claims WHERE project=? AND run_id=? AND state='quarantined'`, origin.Project, origin.RunID), 0, "stopped takeover kept stale quarantine")
	next := claimOperation(t, r, ClaimCommand{Project: origin.Project, Goal: origin.Goal, CommandID: "gate-after-second-interruption"})
	if next.WorkUnit != WorkID(DevelopmentGate) || next.Inputs["preparation"].ProducerRun != origin.RunID {
		t.Fatal("normal downstream did not consume original owner result", next)
	}
}

func assertStoppedOwnerTakeoverHistory(t *testing.T, r Root, source ExecutionOperationSource, current ExecutionRequest) ExecutionOperationSource {
	t.Helper()
	after := readOperationSource(t, r, source.Request, source.Operation.ID)
	if !bytes.Equal(after.Result, source.Result) || after.ResultDigest != source.ResultDigest || !reflect.DeepEqual(after.Request, source.Request) || after.CurrentEpoch != current.Epoch || after.CurrentClaimToken != current.ClaimToken {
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
	if !current.ResumeExisting || current.RunID != origin.RunID || current.Epoch <= origin.Epoch || current.ClaimToken == origin.ClaimToken {
		t.Fatal("ordinary claim did not transfer the original Run", current)
	}
	return reopened, current
}
