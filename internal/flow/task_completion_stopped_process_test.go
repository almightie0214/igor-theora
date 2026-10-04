package flow

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
)

func TestStoppedProcessEvidencePreservesUnknownAndRejectsOtherBindings(t *testing.T) {
	r := integrationRoot(t)
	b := prerequisiteBundle()
	integrationReadyBundle(t, r, b)
	q := claimOperation(t, r, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "stopped-process", Resources: map[WorkID]ExecutionResources{"B": {OperationKeys: []string{"repository"}}}})
	const operation = "process-agent-call"
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, operation, "repository"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := r.SettleExecutionOperation(t.Context(), q, operation, false); err != nil {
		t.Fatal(err)
	}
	stop := successResult(q)
	stop.CommandID, stop.ResultID = "stop-result", "stop-result"
	stop.Class, stop.EffectState, stop.Outcome, stop.Outputs = "effect_unknown", "unknown", "", nil
	stop.Checkpoint = []byte("retained")
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	if err := r.ReleaseExecutionResources(t.Context(), ExecutionClaim{Project: q.Project, RunID: q.RunID}); err != nil {
		t.Fatal(err)
	}
	receipt := sha256.Sum256([]byte("ended writer original receipt"))
	if err := r.ReleaseExecutionOperationResources(t.Context(), ReleaseExecutionOperationResourcesCommand{Request: q, CommandID: "ended-release", OperationID: operation, Key: "repository", Receipt: receipt}); err != nil {
		t.Fatal(err)
	}
	var rawBefore []byte
	if err := r.store.db.QueryRow(`SELECT result FROM flow_execution_records WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&rawBefore); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(rawBefore)
	proof := StoppedProcessContinuationEvidence{SourceRun: q.RunID, ResultDigest: digest, Operations: []StoppedProcessOperation{{OperationID: operation, Key: "repository", Receipt: receipt}}}
	validate := func(p StoppedProcessContinuationEvidence) error {
		return r.store.write(t.Context(), func(tx *sql.Tx) error {
			return validateStoppedProcessEvidence(t.Context(), tx, q.Project, p, q.RunID, digest)
		})
	}
	if err := validate(proof); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*StoppedProcessContinuationEvidence){
		"source":    func(p *StoppedProcessContinuationEvidence) { p.SourceRun = "other" },
		"result":    func(p *StoppedProcessContinuationEvidence) { p.ResultDigest = [32]byte{1} },
		"receipt":   func(p *StoppedProcessContinuationEvidence) { p.Operations[0].Receipt = [32]byte{1} },
		"key":       func(p *StoppedProcessContinuationEvidence) { p.Operations[0].Key = "other" },
		"operation": func(p *StoppedProcessContinuationEvidence) { p.Operations[0].OperationID = "gate" },
		"omitted":   func(p *StoppedProcessContinuationEvidence) { p.Operations = nil },
		"duplicate": func(p *StoppedProcessContinuationEvidence) { p.Operations = append(p.Operations, p.Operations[0]) },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			p := proof
			p.Operations = append([]StoppedProcessOperation(nil), proof.Operations...)
			change(&p)
			if err := validate(p); err == nil {
				t.Fatal("invalid proof accepted")
			}
		})
	}
	var rawAfter []byte
	var state string
	if err := r.store.db.QueryRow(`SELECT result FROM flow_execution_records WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&rawAfter); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.QueryRow(`SELECT state FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, operation).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rawBefore, rawAfter) || state != "unknown" {
		t.Fatal("original uncertainty changed", state)
	}
}

func stoppedProcessResumeFixture(t *testing.T, effect string, mutations ...func(*SettleCommand)) (Root, ExecutionRequest, TaskCompletionRecoveryCommand, SettleCommand) {
	t.Helper()
	r := integrationRoot(t)
	b := prerequisiteBundle()
	integrationReadyBundle(t, r, b)
	q := claimOperation(t, r, ClaimCommand{Project: b.Project, Goal: b.ID, CommandID: "stopped", Resources: map[WorkID]ExecutionResources{"B": {OperationKeys: []string{"repository"}}}})
	const operation = "process-agent-call"
	if ok, err := r.ReserveExecutionOperation(t.Context(), q, operation, "repository"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := r.SettleExecutionOperation(t.Context(), q, operation, false); err != nil {
		t.Fatal(err)
	}
	stop := successResult(q)
	stop.CommandID, stop.ResultID = "stop", "stop"
	stop.Class, stop.EffectState, stop.Outcome, stop.Outputs = "parked", effect, "", nil
	stop.Checkpoint, stop.RemainingWork = []byte("retained checkpoint"), "remaining work"
	for _, mutate := range mutations {
		mutate(&stop)
	}
	receipt := sha256.Sum256([]byte("ended original writer"))

	if err := r.ReleaseExecutionOperationResources(t.Context(), ReleaseExecutionOperationResourcesCommand{Request: q, CommandID: "release", OperationID: operation, Key: "repository", Receipt: receipt}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	if err := r.ReleaseExecutionResources(t.Context(), ExecutionClaim{Project: q.Project, RunID: q.RunID}); err != nil {
		t.Fatal(err)
	}
	var digest []byte
	if err := r.store.db.QueryRow(`SELECT result_digest FROM flow_execution_records WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&digest); err != nil {
		t.Fatal(err)
	}
	proof := &StoppedProcessContinuationEvidence{SourceRun: q.RunID, Operations: []StoppedProcessOperation{{OperationID: operation, Key: "repository", Receipt: receipt}}}
	copy(proof.ResultDigest[:], digest)
	c := TaskCompletionRecoveryCommand{Project: q.Project, SourceRun: q.RunID, ResultDigest: proof.ResultDigest, OwnerEvidence: &TaskCompletionOwnerEvidence{ContinuationReady: true, StoppedProcess: proof}}
	return r, q, c, stop
}

func TestStoppedProcessResumePreservesSettledRunAndUnknownOperation(t *testing.T) {
	for _, effect := range []string{"settled", "unknown"} {
		t.Run(effect, func(t *testing.T) {
			r, q, c, stop := stoppedProcessResumeFixture(t, effect)
			before := stoppedProcessOriginalBytes(t, r, q)
			err := r.store.write(t.Context(), func(tx *sql.Tx) error {
				resume, _, err := stoppedTaskCompletionResume(t.Context(), tx, c, q)
				if err != nil {
					return err
				}
				_, err = tx.Exec(`INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, q.Project, q.WorkUnit, q.RunID, canonicalJSON(resume))
				return err
			})
			if err != nil {
				t.Fatal("exact stopped continuation rejected", err)
			}
			if after := stoppedProcessOriginalBytes(t, r, q); !bytes.Equal(before, after) {
				t.Fatal("original result or operation changed")
			}
			assertStoppedProcessLoaded(t, r, q, stop)
		})
	}
}

func stoppedProcessOriginalBytes(t *testing.T, r Root, q ExecutionRequest) []byte {
	t.Helper()
	var result, operation []byte
	if err := r.store.db.QueryRow(`SELECT result FROM flow_execution_records WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&result); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.QueryRow(`SELECT json_array(operation_id,state,effect_key,hex(claim)) FROM flow_execution_operations WHERE project=? AND run_id=?`, q.Project, q.RunID).Scan(&operation); err != nil {
		t.Fatal(err)
	}
	return append(result, operation...)
}

func assertStoppedProcessLoaded(t *testing.T, r Root, q ExecutionRequest, stop SettleCommand) {
	t.Helper()
	var loaded bool
	err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		var err error
		loaded, err = loadStoppedProcessContinuation(t.Context(), tx, &q, q.RunID, stop)
		return err
	})
	if err != nil || !loaded || q.ContinuationRun != stop.RunID || !bytes.Equal(q.Checkpoint, stop.Checkpoint) || q.RemainingWork != stop.RemainingWork {
		t.Fatal("stopped continuation lost", loaded, err)
	}
}

func TestStoppedProcessSettledLoaderRejectsStaleProof(t *testing.T) {
	r, q, c, stop := stoppedProcessResumeFixture(t, "settled")
	c.OwnerEvidence.StoppedProcess.ResultDigest = [32]byte{1}
	resume := ResumeReceipt{Resumed: true, RunID: q.RunID, StoppedProcess: c.OwnerEvidence.StoppedProcess}
	raw, _ := json.Marshal(resume)
	if _, err := r.store.db.Exec(`INSERT INTO flow_events(project,entity_id,run_id,evidence) VALUES(?,?,?,?)`, q.Project, q.WorkUnit, q.RunID, raw); err != nil {
		t.Fatal(err)
	}
	err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		_, err := loadStoppedProcessContinuation(t.Context(), tx, &q, q.RunID, stop)
		return err
	})
	if !errors.Is(err, ErrStaleRun) || q.ContinuationRun != "" {
		t.Fatal("settled result bypassed stale process proof", err)
	}
}

func TestStoppedProcessResumeDoesNotReleaseLiveOccupancy(t *testing.T) {
	for _, effect := range []string{"settled", "unknown"} {
		t.Run(effect, func(t *testing.T) {
			r, q, c, _ := stoppedProcessResumeFixture(t, effect)
			owner := executionOperationIdentity{q.Project, q.RunID, "process-still-joining"}
			r.store.runtime.liveOperations[owner] = executionOperationLifetime{ExecutionOperation: ExecutionOperation{ID: owner.OperationID, Key: "repository", State: "active"}}
			before := stoppedProcessOriginalBytes(t, r, q)
			err := r.store.write(t.Context(), func(tx *sql.Tx) error {
				_, _, err := stoppedTaskCompletionResume(t.Context(), tx, c, q)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := r.store.runtime.liveOperations[owner]; !ok {
				t.Fatal("semantic continuation released live writer")
			}
			if !bytes.Equal(before, stoppedProcessOriginalBytes(t, r, q)) {
				t.Fatal("history changed")
			}
		})
	}
}

func assertStoppedProcessNoOccupancy(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	if runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: q.Project, RunID: q.RunID}) {
		t.Fatal("joined execution retained live occupancy")
	}
	var count int
	if err := r.store.db.QueryRow("SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?", q.Project, q.RunID).Scan(&count); err != nil || count != 1 {
		t.Fatal("historical resource declaration was not preserved", count, err)
	}
}
func TestStoppedProcessResumeKeepsBudgetAndCheckpointGates(t *testing.T) {
	for name, mutate := range map[string]func(*SettleCommand){
		"budget":     func(c *SettleCommand) { c.Class = "budget_exhausted" },
		"checkpoint": func(c *SettleCommand) { c.Checkpoint = nil },
	} {
		t.Run(name, func(t *testing.T) {
			r, q, c, _ := stoppedProcessResumeFixture(t, "settled", mutate)
			err := r.store.write(t.Context(), func(tx *sql.Tx) error {
				_, _, err := stoppedTaskCompletionResume(t.Context(), tx, c, q)
				return err
			})
			if !errors.Is(err, ErrResumeDenied) {
				t.Fatal("Flow obligation bypassed", err)
			}
		})
	}
}
