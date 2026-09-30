//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectGateSuspendedReceiptAcceptance(t *testing.T) {
	f := productPipelineFixture(t)
	// Only the actual owner's operation ACK is lost. Its ordinary error result
	// may commit, so this exercises suspended acceptance rather than a live claim.
	if _, err := f.server.runtime.database.Exec(`CREATE TRIGGER gate_receipt_fault BEFORE UPDATE OF state ON flow_execution_operations
WHEN OLD.operation_id='gate' AND NEW.state='settled'
BEGIN SELECT RAISE(ABORT,'lost Gate acknowledgement with durable stopped result'); END`); err != nil {
		t.Fatal(err)
	}
	registerGateRecoveryTask(t, f)
	old := waitProductGateReceipt(t, f)
	var stopped flow.SettleCommand
	if old.Source.RunState != "suspended" || json.Unmarshal(old.Source.Result, &stopped) != nil || stopped.Class != "effect_unknown" || stopped.Stop != nil || old.Observed.Receipt.Outcome != studio.StructuralGatePass || old.Observed.Cancelled {
		t.Fatal("actual successful Gate did not retain the interrupted Flow result", old)
	}
	files := productGitOwnerFiles(t, old.Command.Scratch)
	finalizer := productStageRun(t, f, flow.DevelopmentFinalize)
	implementation := conflictTakeoverEvidenceSnapshot(t, f, finalizer)
	var originalClaim []byte
	if err := f.server.runtime.database.QueryRow(`SELECT claim FROM flow_execution_operations WHERE run_id=? AND operation_id='gate'`, old.Source.Request.RunID).Scan(&originalClaim); err != nil {
		t.Fatal(err)
	}
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	reopenProductGateFixture(t, f)
	if _, err := f.server.runtime.database.Exec(`DROP TRIGGER gate_receipt_fault`); err != nil {
		t.Fatal(err)
	}
	f.api(t, "/api/development/wake", localQuery{Project: "project"}, nil)
	accepted := waitProductStoppedOwnerResult(t, f, old.Source)
	assertProductStoppedOwnerAcceptance(t, old.Source, old.Observed.Reference.Digest, accepted)
	waitProductCompletion(t, f, f.bundle)
	assertProductStoppedGateHistory(t, f, old, originalClaim)
	if after := productGitOwnerFiles(t, old.Command.Scratch); !reflect.DeepEqual(after, files) {
		t.Fatal("completed Gate replay changed native child, approval or receipt evidence")
	}
	assertConflictTakeoverEvidence(t, f, finalizer, implementation)
	f.api(t, "/api/development/wake", localQuery{Project: "project"}, nil)
	assertProductStoppedGateHistory(t, f, old, originalClaim)
	t.Log("actual passing Gate accepted once after suspended settlement and owner reopen; original result/claim/receipt retained, no second Gate or model/Tool/usage charge, original candidate published")
}

func assertProductStoppedGateHistory(t *testing.T, f *sessionFixture, old productGateRun, originalClaim []byte) {
	t.Helper()
	q := old.Source.Request
	after, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, "gate")
	if err != nil || after.RunState != "suspended" || after.CurrentEpoch != q.Epoch || after.CurrentClaimToken != q.ClaimToken || after.Operation.State != "settled" || !reflect.DeepEqual(after.Request, q) || after.ResultDigest != old.Source.ResultDigest || !bytes.Equal(after.Result, old.Source.Result) {
		t.Fatal("completed Gate acceptance changed its stopped producer or original result", after, err)
	}
	assertProductGateAcceptanceProducer(t, f, q, originalClaim)
	observed, err := studio.ObserveGateOperation(t.Context(), old.Command)
	if err != nil || !reflect.DeepEqual(observed, old.Observed) {
		t.Fatal("Gate receipt/candidate changed after acceptance", observed, err)
	}
	head, err := studio.ObserveIntegrationHead(t.Context(), f.target)
	if err != nil || head != old.Observed.Receipt.Commit {
		t.Fatal("publication did not retain the original passed Gate candidate", head, err)
	}
}

func assertProductGateAcceptanceProducer(t *testing.T, f *sessionFixture, q flow.ExecutionRequest, originalClaim []byte) {
	t.Helper()
	var claim []byte
	var runs, artifacts, newClaims, acceptances int
	err := f.server.runtime.database.QueryRow(`SELECT
(SELECT claim FROM flow_execution_operations WHERE run_id=? AND operation_id='gate'),
(SELECT count(*) FROM flow_execution_records WHERE project=? AND work_unit=?),
(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?),
(SELECT count(*) FROM flow_events WHERE run_id=? AND json_extract(evidence,'$.Request.Epoch')>?),
(SELECT count(*) FROM flow_receipts WHERE project=? AND command_id=?)`, q.RunID, q.Project, q.WorkUnit, q.RunID, q.RunID, q.Epoch, q.Project, "operation-result-"+q.RunID).Scan(&claim, &runs, &artifacts, &newClaims, &acceptances)
	if err != nil || !bytes.Equal(claim, originalClaim) || runs != 1 || artifacts != 1 || newClaims != 0 || acceptances != 1 || productStageRun(t, f, flow.DevelopmentGate) != q.RunID {
		t.Fatal("Gate receipt replay replaced its producer or duplicated acceptance", runs, artifacts, newClaims, acceptances, err)
	}
}
