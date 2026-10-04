package flow

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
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
