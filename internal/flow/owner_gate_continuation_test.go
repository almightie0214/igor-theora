package flow

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"
)

func ownerGateFixture(t *testing.T, unknown, approvalOnly bool, preflight ...string) (Root, ExecutionRequest, ContinueOwnerGateCommand) {
	t.Helper()
	r, q, _ := confirmationGateFixture(t)
	gate := ReviewGateReference{Path: "owner/gate-receipt", Digest: sha256.Sum256([]byte("exact operational Gate receipt"))}
	if !approvalOnly {
		if ok, err := r.ReserveExecutionOperation(t.Context(), q, "gate", "gate-repository"); err != nil || !ok {
			t.Fatal(ok, err)
		}
		if err := r.SettleExecutionOperation(t.Context(), q, "gate", !unknown); err != nil {
			t.Fatal(err)
		}
	}
	result := successResult(q)
	result.CommandID, result.ResultID = "gate-operation-stop", "gate-operation-stop"
	result.Class, result.EffectState, result.Outcome, result.Outputs = "parked", "settled", "", nil
	result.Reason, result.Checkpoint = "structural_gate_operational_failure", canonicalJSON(gate)
	if unknown {
		result.Class, result.EffectState = "effect_unknown", "unknown"
	}
	if approvalOnly {
		result.Reason, result.Checkpoint = "gate_approval", nil
		if len(preflight) != 0 {
			result.Reason = preflight[0]
		}
	}
	if _, err := r.Settle(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	sources, err := r.QueryOwnerGateSources(t.Context(), q.Project)
	if err != nil || len(sources) != 1 || sources[0].Request.RunID != q.RunID {
		t.Fatal("current stopped Gate source unavailable", sources, err)
	}
	c := ContinueOwnerGateCommand{Project: q.Project, CommandID: "continue-owner-gate", SourceRun: q.RunID,
		ExpectedWorkflowRun: sources[0].WorkflowRun, ResultDigest: sources[0].ResultDigest, Gate: gate, Outcome: "operational_failure"}
	if approvalOnly {
		c.Gate, c.Outcome, c.Cancelled = ReviewGateReference{}, "not_started", true
	} else {
		c.ReceiptDigest = gate.Digest
		confirmOwnerGateFixture(t, r, q, c.ReceiptDigest)
	}
	return r, q, c
}

func TestOwnerGatePreflightNewStartDoesNotContinueOldGate(t *testing.T) {
	r, q, c := ownerGateFixture(t, false, true, "executor_preflight_failed")
	c.StartCommand = requestOwnerStart(t, r, q, "restart-after-gate-preflight").CommandID
	if _, err := r.ContinueOwnerGate(t.Context(), c); err == nil {
		t.Fatal("new Start authorized old no-start Gate", err)
	}
	var operations int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_operations WHERE run_id=?`, q.RunID).Scan(&operations); err != nil || operations != 0 {
		t.Fatal("preflight continuation invented a Gate effect", operations, err)
	}
}

func confirmOwnerGateFixture(t *testing.T, r Root, q ExecutionRequest, digest [32]byte) {
	t.Helper()
	source, err := r.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, "gate")
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.ConfirmExecutionOperation(t.Context(), ConfirmExecutionOperationCommand{Project: q.Project, CommandID: "gate-owner-confirmation",
		RunID: q.RunID, Operation: source.Operation, Receipt: digest, Source: &source})
	if err != nil {
		t.Fatal("original Gate receipt confirmation", err)
	}
}

func ownerWakeCaller(q ExecutionRequest) ExecutionControlCaller {
	return ExecutionControlCaller{Project: q.Project, Principal: "operator", Operator: true, AuthorityRevision: "owner-wake"}
}

func requestOwnerStart(t *testing.T, r Root, q ExecutionRequest, id string) ExecutionStartReceipt {
	t.Helper()
	preview, err := r.PreviewExecutionStart(t.Context(), ownerWakeCaller(q), ExecutionStartPreviewRequest{
		Target: ExecutionTarget{Kind: TargetTask, Project: q.Project, Goal: q.Goal, Task: q.Task},
	})
	if err != nil {
		t.Fatal(err)
	}
	start, err := r.StartExecution(t.Context(), ownerWakeCaller(q), startCommand(preview, id))
	if err != nil {
		t.Fatal(err)
	}
	return start
}

func retainedOwnerGateResult(t *testing.T, r Root, q ExecutionRequest) []byte {
	t.Helper()
	var raw []byte
	if err := r.store.db.QueryRow(`SELECT result FROM flow_execution_records WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestOwnerGateNewStartPreservesOldRoundAndHistory(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		t.Run(map[bool]string{false: "settled", true: "late-confirmed"}[unknown], func(t *testing.T) {
			r, q, c := ownerGateFixture(t, unknown, false)
			if _, err := r.ContinueOwnerGate(t.Context(), c); !errors.Is(err, ErrExecutionResumeBlocked) {
				t.Fatal("operational recheck repeated without a new Task request", err)
			}
			before := retainedOwnerGateResult(t, r, q)
			bundle, _ := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
			oldGraph := lineageTask(bundle, q.Task).Workflow
			start := requestOwnerStart(t, r, q, "request-operational-recheck")
			c.StartCommand = start.CommandID
			if _, err := r.ContinueOwnerGate(t.Context(), c); err == nil {
				t.Fatal("new Start authorized old Gate continuation")
			}
			if !bytes.Equal(before, retainedOwnerGateResult(t, r, q)) {
				t.Fatal("original Gate result changed")
			}
			assertOwnerGateSemanticRound(t, r, q, oldGraph)
			claim, err := r.ClaimProject(t.Context(), ProjectClaimCommand{Project: q.Project, CommandID: "ordinary-next-claim"})
			if err != nil || claim.Request == nil || claim.Request.WorkflowRun != start.Workflows[0].WorkflowRun || claim.Request.RunID == q.RunID || claim.Request.ContinuationRun != "" {
				t.Fatal("normal scheduler did not claim fresh workflow", claim, err)
			}
		})
	}
}

func assertOwnerGateSemanticRound(t *testing.T, r Root, q ExecutionRequest, oldGraph WorkflowSpecification) {
	t.Helper()
	after, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	graph := lineageTask(after, q.Task).Workflow
	if !reflect.DeepEqual(graph.Development.ConflictRepair, oldGraph.Development.ConflictRepair) {
		t.Fatal("operational retry changed repair authority")
	}
	if graph.WorkflowRun == oldGraph.WorkflowRun {
		t.Fatal("new Start reused stopped workflow")
	}
	for _, node := range graph.Units {
		for _, old := range oldGraph.Units {
			if node.ID == old.ID {
				t.Fatal("new Start borrowed old WorkUnit", node.ID)
			}
		}
	}
}

func TestOwnerGateCancellationRequiresExplicitTaskStart(t *testing.T) {
	r, q, c := ownerGateFixture(t, false, false)
	c.Cancelled = true
	if _, err := r.ContinueOwnerGate(t.Context(), c); !errors.Is(err, ErrExecutionResumeBlocked) {
		t.Fatal("canceled source restarted automatically", err)
	}
	start := requestOwnerStart(t, r, q, "operator-requests-current-task")
	if len(start.Sources) != 0 || len(start.Workflows) != 1 || start.Workflows[0].WorkflowRun == q.WorkflowRun {
		t.Fatal("operator Start did not create fresh work", start)
	}
	c.StartCommand = start.CommandID
	if _, err := r.ContinueOwnerGate(t.Context(), c); err == nil {
		t.Fatal("new Start authorized old Gate dispatch")
	}
	var oldState string
	if err := r.store.db.QueryRow(`SELECT state FROM flow_execution_records WHERE id=?`, q.RunID).Scan(&oldState); err != nil || oldState != "suspended" {
		t.Fatal("old canceled Run resurrected", oldState, err)
	}
}

func TestOwnerGateApprovalStopDoesNotInventOperation(t *testing.T) {
	r, q, c := ownerGateFixture(t, false, true)
	c.StartCommand = requestOwnerStart(t, r, q, "restart-after-approval-stop").CommandID
	if _, err := r.ContinueOwnerGate(t.Context(), c); err == nil {
		t.Fatal("new Start authorized old approval-only Gate")
	}
	var operations int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_operations WHERE run_id=?`, q.RunID).Scan(&operations); err != nil || operations != 0 {
		t.Fatal("invented physical operation at approval-only boundary", operations, err)
	}
}

func TestOwnerGateFreshStartAtomicReceiptFailure(t *testing.T) {
	r, q, c := ownerGateFixture(t, false, false)
	caller := ownerWakeCaller(q)
	preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}, StartExact)
	command := startCommand(preview, "request-before-storage-fault")
	before := retainedOwnerGateResult(t, r, q)
	if _, err := r.store.db.Exec(`CREATE TRIGGER owner_gate_receipt_fault BEFORE INSERT ON flow_receipts WHEN NEW.command_id='request-before-storage-fault' BEGIN SELECT RAISE(ABORT,'lost start receipt'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.StartExecution(t.Context(), caller, command); err == nil {
		t.Fatal("fault not reached")
	}
	bundle, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
	if err != nil || lineageTask(bundle, q.Task).Workflow.WorkflowRun != c.ExpectedWorkflowRun || !bytes.Equal(before, retainedOwnerGateResult(t, r, q)) {
		t.Fatal("partial continuation persisted", err)
	}
	var reserved bool
	if err = r.store.db.QueryRow(`SELECT reserved FROM flow_integration_queue WHERE identity=?`, q.Integration.Identity).Scan(&reserved); err != nil || !reserved {
		t.Fatal("reservation released without continuation receipt", reserved, err)
	}
	if _, err = r.store.db.Exec(`DROP TRIGGER owner_gate_receipt_fault`); err != nil {
		t.Fatal(err)
	}
	if _, err = r.StartExecution(t.Context(), caller, command); err != nil {
		t.Fatal(err)
	}
}

func TestExecutionWakeControlChangeInvalidatesIntentButNotReceipt(t *testing.T) {
	r, q, c := ownerGateFixture(t, false, false)
	c.Cancelled = true
	start := requestOwnerStart(t, r, q, "stopped-task-request")
	caller := ownerWakeCaller(q)
	pause, err := r.SetExecutionPaused(context.Background(), caller, SetExecutionPausedCommand{Project: q.Project, CommandID: "pause-after-request",
		ExpectedScopeRevision: start.ScopeRevision, ExpectedRevision: 0, Paused: true, Reason: "withdraw continuation"})
	if err != nil {
		t.Fatal(err)
	}
	c.StartCommand = start.CommandID
	if _, err = r.ContinueOwnerGate(t.Context(), c); err == nil {
		t.Fatal("stale task intent bypassed pause", err)
	}
	if _, err = r.SetExecutionPaused(t.Context(), caller, SetExecutionPausedCommand{Project: q.Project, CommandID: "unpause-without-restart",
		ExpectedScopeRevision: start.ScopeRevision, ExpectedRevision: pause.Revision, Reason: "ordinary work may continue"}); err != nil {
		t.Fatal(err)
	}
	if _, err = r.ContinueOwnerGate(t.Context(), c); err == nil {
		t.Fatal("unpause authorized old Gate continuation")
	}
}

func TestOwnerGateContinuationRejectsStaleOrUnverifiedProof(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*ContinueOwnerGateCommand)
	}{
		{"result", func(c *ContinueOwnerGateCommand) { c.ResultDigest[0] ^= 1 }},
		{"graph", func(c *ContinueOwnerGateCommand) { c.ExpectedWorkflowRun += "-foreign" }},
		{"receipt", func(c *ContinueOwnerGateCommand) { c.ReceiptDigest[0] ^= 1 }},
		{"gate-binding", func(c *ContinueOwnerGateCommand) { c.Gate.Digest[0] ^= 1 }},
		{"missing-intent", func(c *ContinueOwnerGateCommand) { c.StartCommand = "" }},
		{"different-intent", func(c *ContinueOwnerGateCommand) { c.StartCommand = "another-task-request" }},
		{"pass", func(c *ContinueOwnerGateCommand) { c.Outcome = "pass" }},
		{"violation", func(c *ContinueOwnerGateCommand) { c.Outcome = "violation" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, q, c := ownerGateFixture(t, false, false)
			start := requestOwnerStart(t, r, q, "current-intent")
			c.StartCommand = start.CommandID
			before := retainedOwnerGateResult(t, r, q)
			expected := start.Workflows[0].WorkflowRun
			tc.mutate(&c)
			if _, err := r.ContinueOwnerGate(t.Context(), c); err == nil {
				t.Fatal("unverified/stale continuation accepted")
			}
			bundle, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
			if err != nil || lineageTask(bundle, q.Task).Workflow.WorkflowRun != expected || !bytes.Equal(before, retainedOwnerGateResult(t, r, q)) {
				t.Fatal("rejection changed original state", err)
			}
		})
	}
}

func TestExecutionStartSurvivesUnrelatedScopeRevision(t *testing.T) {
	r, q, c := ownerGateFixture(t, true, false)
	c.StartCommand = requestOwnerStart(t, r, q, "before-scope-change").CommandID
	request := ScopePreviewRequest{Project: q.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	if _, err := r.ApproveExecutionScope(t.Context(), scopeApprovalDraft(t, r, request, "replace-current-scope")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ContinueOwnerGate(t.Context(), c); err == nil {
		t.Fatal("scope revision authorized retired Gate")
	}
}
