//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectGateViolationReceiptSurvivesLostAcknowledgement(t *testing.T) {
	// Keep the fresh Go build cache independent of this long regression name.
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) {
		c.Development.ScratchRoot = projectWorktreeRoot(t)
	})
	f.hardViolation.Store(true)
	if _, err := f.server.runtime.database.Exec(`CREATE TRIGGER gate_receipt_fault BEFORE UPDATE OF state ON flow_execution_operations
WHEN OLD.operation_id='gate' AND NEW.state='settled'
BEGIN SELECT RAISE(ABORT,'lost Gate acknowledgement with durable stopped result'); END`); err != nil {
		t.Fatal(err)
	}
	registerGateRecoveryTask(t, f)
	old := waitProductGateReceipt(t, f)
	var stopped flow.SettleCommand
	if old.Source.RunState != "suspended" || json.Unmarshal(old.Source.Result, &stopped) != nil || stopped.Class != "effect_unknown" || old.Observed.Receipt.Outcome != studio.StructuralGateViolation || old.Observed.Cancelled {
		t.Fatal("not the intended real violation receipt/lost ACK boundary", old)
	}
	files := productGitOwnerFiles(t, old.Command.Scratch)
	finalizer := productStageRun(t, f, flow.DevelopmentFinalize)
	implementation := conflictTakeoverEvidenceSnapshot(t, f, finalizer)
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	reopenProductGateFixture(t, f)
	if _, err := f.server.runtime.database.Exec(`DROP TRIGGER gate_receipt_fault`); err != nil {
		t.Fatal(err)
	}
	f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
	deadline := time.Now().Add(15 * time.Second)
	var detail flow.RunDetail
	for time.Now().Before(deadline) {
		f.api(t, "/api/run/query", localRunQuery{Project: "project", Goal: old.Source.Request.Goal, Run: old.Source.Request.RunID}, &detail)
		if detail.GateReport != nil {
			assertRecoveredGateViolation(t, f, old, detail)
			f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
			assertRecoveredGateViolation(t, f, old, detail)
			if after := productGitOwnerFiles(t, old.Command.Scratch); !reflect.DeepEqual(after, files) {
				t.Fatal("recovery reran the checker or changed original child/approval/receipt evidence")
			}
			assertConflictTakeoverEvidence(t, f, finalizer, implementation)
			t.Log("actual hard violation receipt recovered after lost ACK/reopen; original result and accounting preserved, report retained, no Gate rerun or Review/Publish")
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	current, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", old.Source.Request.RunID, "gate")
	t.Fatalf("durable hard_violation receipt lost from normal repair projection after owner reopen/wake: GateReport=%v reason=%s class=%s operation=%s readError=%v", detail.GateReport, detail.Reason, detail.Class, current.Operation.State, err)
}

func assertRecoveredGateViolation(t *testing.T, f *sessionFixture, old productGateRun, detail flow.RunDetail) {
	t.Helper()
	q := old.Source.Request
	if detail.Class != "effect_unknown" || detail.GateReport == nil || detail.GateReport.Binding.Gate != flow.ReviewGateReference(old.Observed.Reference) || detail.GateReport.Outcome != "hard_violation" {
		t.Fatal("history was rewritten or the original violation report was lost", detail)
	}
	assertStoppedGateSourcePreserved(t, f, old.Source)
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), q.Project, q.Goal)
	if err != nil || state.Observation.QuarantinedSlots != 0 || state.Snapshot.Nodes[q.Node].State != flow.NodeParked {
		t.Fatal("verified physical completion did not retain semantic repair wait", err)
	}
	if productStageRun(t, f, flow.DevelopmentReview) != "" || productStageRun(t, f, flow.DevelopmentPublish) != "" {
		t.Fatal("failed Gate admitted Review or Publish")
	}
	var runs, artifacts, acceptances int
	err = f.server.runtime.database.QueryRow(`SELECT (SELECT count(*) FROM flow_runs WHERE project=? AND node_id=?),(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?),(SELECT count(*) FROM flow_receipts WHERE project=? AND command_id=?)`, q.Project, q.Node, q.RunID, q.Project, "operation-result-"+q.RunID).Scan(&runs, &artifacts, &acceptances)
	if err != nil || runs != 1 || artifacts != 0 || acceptances != 1 {
		t.Fatal("duplicate Gate or fabricated passing artifact", runs, artifacts, acceptances, err)
	}
}

func assertStoppedGateSourcePreserved(t *testing.T, f *sessionFixture, original flow.ExecutionOperationSource) {
	t.Helper()
	q := original.Request
	current, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, "gate")
	if err != nil || current.RunState != "suspended" || current.Operation.State != "settled" || current.CurrentEpoch != original.CurrentEpoch || current.CurrentClaimToken != original.CurrentClaimToken || current.ResultDigest != original.ResultDigest || !bytes.Equal(current.Result, original.Result) {
		t.Fatal("recovery changed original result or claim", current, err)
	}
}
