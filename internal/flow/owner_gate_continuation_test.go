package flow

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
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
		ExpectedRevision: sources[0].Revision, ResultDigest: sources[0].ResultDigest, Gate: gate, Outcome: "operational_failure"}
	if approvalOnly {
		c.Gate, c.Outcome, c.Cancelled = ReviewGateReference{}, "not_started", true
	} else {
		c.ReceiptDigest = gate.Digest
		confirmOwnerGateFixture(t, r, q, c.ReceiptDigest)
	}
	return r, q, c
}

func TestOwnerGatePreflightWithoutOperationContinues(t *testing.T) {
	r, q, c := ownerGateFixture(t, false, true, "executor_preflight_failed")
	c.ResumeCommand = requestOwnerWake(t, r, q, "restart-after-gate-preflight").CommandID
	if _, err := r.ContinueOwnerGate(t.Context(), c); err != nil {
		t.Fatal("proven no-start Gate preflight had no next action", err)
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

func ownerWakeCaller(q ExecutionRequest) ExecutionPolicyCaller {
	limits := ExecutionLimits{Concurrency: 1024}
	return ExecutionPolicyCaller{Project: q.Project, Principal: "operator", Operator: true, AuthorityRevision: "owner-wake", CrewCeiling: limits, ProjectCeiling: limits}
}

func requestOwnerWake(t *testing.T, r Root, q ExecutionRequest, id string) ExecutionWakeReceipt {
	t.Helper()
	control, err := r.QueryExecutionControl(t.Context(), ownerWakeCaller(q), q.Project)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	wake, err := r.RequestExecutionWake(t.Context(), ownerWakeCaller(q), ExecutionWakeCommand{Project: q.Project, Goal: q.Goal, Task: q.Task,
		CommandID: id, ExpectedRevision: lineageTask(bundle, q.Task).Graph.Revision, ExpectedScopeRevision: control.ScopeRevision, ExpectedControlRevision: control.Control.Revision})
	if err != nil {
		t.Fatal(err)
	}
	return wake
}

func retainedOwnerGateResult(t *testing.T, r Root, q ExecutionRequest) []byte {
	t.Helper()
	var raw []byte
	if err := r.store.db.QueryRow(`SELECT result FROM flow_runs WHERE project=? AND id=?`, q.Project, q.RunID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestOwnerGateContinuationPreservesSemanticRoundAndHistory(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		t.Run(map[bool]string{false: "settled", true: "late-confirmed"}[unknown], func(t *testing.T) {
			r, q, c := ownerGateFixture(t, unknown, false)
			if _, err := r.ContinueOwnerGate(t.Context(), c); !errors.Is(err, ErrExecutionResumeBlocked) {
				t.Fatal("operational recheck repeated without a new Task request", err)
			}
			c.ResumeCommand = requestOwnerWake(t, r, q, "request-operational-recheck").CommandID
			before := retainedOwnerGateResult(t, r, q)
			bundle, _ := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
			oldGraph := lineageTask(bundle, q.Task).Graph
			receipt, err := r.ContinueOwnerGate(t.Context(), c)
			if err != nil || receipt.Prepare == "" || receipt.Replayed {
				t.Fatal(receipt, err)
			}
			if !bytes.Equal(before, retainedOwnerGateResult(t, r, q)) {
				t.Fatal("original Gate result changed")
			}
			assertOwnerGateSemanticRound(t, r, q, oldGraph)
			if replay, err := r.ContinueOwnerGate(t.Context(), c); err != nil || !replay.Replayed || replay.Prepare != receipt.Prepare {
				t.Fatal("exact response-loss replay", replay, err)
			}
			claim, err := r.ClaimProject(t.Context(), ProjectClaimCommand{Project: q.Project, CommandID: "ordinary-next-claim"})
			if err != nil || claim.Request == nil || claim.Request.Node != receipt.Prepare || claim.Request.RunID == q.RunID || claim.Request.Integration.Round != 1 {
				t.Fatal("normal scheduler did not claim fresh same-round preparation", claim, err)
			}
		})
	}
}

func assertOwnerGateSemanticRound(t *testing.T, r Root, q ExecutionRequest, oldGraph ExecutionGraph) {
	t.Helper()
	after, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
	if err != nil {
		t.Fatal(err)
	}
	graph := lineageTask(after, q.Task).Graph
	if graph.Development.Policy != oldGraph.Development.Policy || !reflect.DeepEqual(graph.Development.ConflictRepair, oldGraph.Development.ConflictRepair) {
		t.Fatal("operational retry changed semantic repair or budget policy")
	}
	added := 0
	for _, binding := range graph.Development.Nodes {
		if _, old := developmentBinding(oldGraph, binding.ID); old {
			continue
		}
		added++
		if binding.Round != 1 || binding.BranchID != "main" {
			t.Fatal("operational retry consumed semantic round", binding)
		}
	}
	if added != 4 {
		t.Fatal("fresh Prepare/Gate/Review/Publish path missing", added)
	}
}

func TestOwnerGateCancellationRequiresExplicitTaskWake(t *testing.T) {
	r, q, c := ownerGateFixture(t, false, false)
	c.Cancelled = true
	if _, err := r.ContinueOwnerGate(t.Context(), c); !errors.Is(err, ErrExecutionResumeBlocked) {
		t.Fatal("canceled source restarted automatically", err)
	}
	wake := requestOwnerWake(t, r, q, "operator-requests-current-task")
	if len(wake.Sources) != 1 || wake.Sources[0].Run != q.RunID || wake.Sources[0].ResultDigest != c.ResultDigest {
		t.Fatal("operator intent not bound to stopped source", wake)
	}
	observed, err := r.QueryExecutionWake(t.Context(), q.Project, q.RunID)
	if err != nil || observed.CommandID != wake.CommandID {
		t.Fatal(observed, err)
	}
	c.ResumeCommand = wake.CommandID
	if _, err = r.ContinueOwnerGate(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	var oldState string
	if err = r.store.db.QueryRow(`SELECT state FROM flow_runs WHERE id=?`, q.RunID).Scan(&oldState); err != nil || oldState != "suspended" {
		t.Fatal("old canceled Run resurrected", oldState, err)
	}
	if _, err = r.QueryExecutionWake(t.Context(), q.Project, q.RunID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("old request retained current restart authority", err)
	}
}

func TestOwnerGateApprovalStopDoesNotInventOperation(t *testing.T) {
	r, q, c := ownerGateFixture(t, false, true)
	c.ResumeCommand = requestOwnerWake(t, r, q, "restart-after-approval-stop").CommandID
	if _, err := r.ContinueOwnerGate(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	var operations int
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_operations WHERE run_id=?`, q.RunID).Scan(&operations); err != nil || operations != 0 {
		t.Fatal("invented physical operation at approval-only boundary", operations, err)
	}
}

func TestOwnerGateContinuationAtomicReceiptFailure(t *testing.T) {
	r, q, c := ownerGateFixture(t, false, false)
	c.ResumeCommand = requestOwnerWake(t, r, q, "request-before-storage-fault").CommandID
	before := retainedOwnerGateResult(t, r, q)
	if _, err := r.store.db.Exec(`CREATE TRIGGER owner_gate_receipt_fault BEFORE INSERT ON flow_receipts WHEN NEW.command_id='continue-owner-gate' BEGIN SELECT RAISE(ABORT,'lost continuation receipt'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ContinueOwnerGate(t.Context(), c); err == nil {
		t.Fatal("fault not reached")
	}
	bundle, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
	if err != nil || lineageTask(bundle, q.Task).Graph.Revision != c.ExpectedRevision || !bytes.Equal(before, retainedOwnerGateResult(t, r, q)) {
		t.Fatal("partial continuation persisted", err)
	}
	var reserved bool
	if err = r.store.db.QueryRow(`SELECT reserved FROM flow_integration_queue WHERE identity=?`, q.Integration.Identity).Scan(&reserved); err != nil || !reserved {
		t.Fatal("reservation released without continuation receipt", reserved, err)
	}
	if _, err = r.store.db.Exec(`DROP TRIGGER owner_gate_receipt_fault`); err != nil {
		t.Fatal(err)
	}
	if _, err = r.ContinueOwnerGate(t.Context(), c); err != nil {
		t.Fatal(err)
	}
}

func TestExecutionWakeControlChangeInvalidatesIntentButNotReceipt(t *testing.T) {
	r, q, c := ownerGateFixture(t, false, false)
	c.Cancelled = true
	wake := requestOwnerWake(t, r, q, "stopped-task-request")
	caller := ownerWakeCaller(q)
	pause, err := r.SetExecutionPaused(context.Background(), caller, SetExecutionPausedCommand{Project: q.Project, CommandID: "pause-after-request",
		ExpectedScopeRevision: wake.ScopeRevision, ExpectedRevision: wake.ControlRevision, Paused: true, Reason: "withdraw continuation"})
	if err != nil {
		t.Fatal(err)
	}
	c.ResumeCommand = wake.CommandID
	if _, err = r.ContinueOwnerGate(t.Context(), c); !errors.Is(err, ErrExecutionResumeBlocked) {
		t.Fatal("stale task intent bypassed pause", err)
	}
	if _, err = r.SetExecutionPaused(t.Context(), caller, SetExecutionPausedCommand{Project: q.Project, CommandID: "unpause-without-restart",
		ExpectedScopeRevision: wake.ScopeRevision, ExpectedRevision: pause.Revision, Reason: "ordinary work may continue"}); err != nil {
		t.Fatal(err)
	}
	if _, err = r.QueryExecutionWake(t.Context(), q.Project, q.RunID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("control replacement revived old canceled work", err)
	}
	replay, err := r.RequestExecutionWake(t.Context(), caller, ExecutionWakeCommand{Project: q.Project, Goal: q.Goal, Task: q.Task,
		CommandID: wake.CommandID, ExpectedRevision: wake.Revision, ExpectedScopeRevision: wake.ScopeRevision, ExpectedControlRevision: wake.ControlRevision})
	if err != nil || !reflect.DeepEqual(replay, wake) {
		t.Fatal("historical operator receipt no longer replayed", replay, err)
	}
	c.ResumeCommand = requestOwnerWake(t, r, q, "new-current-task-request").CommandID
	if _, err = r.ContinueOwnerGate(t.Context(), c); err != nil {
		t.Fatal(err)
	}
}

func TestOwnerGateContinuationRejectsStaleOrUnverifiedProof(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*ContinueOwnerGateCommand)
	}{
		{"result", func(c *ContinueOwnerGateCommand) { c.ResultDigest[0] ^= 1 }},
		{"graph", func(c *ContinueOwnerGateCommand) { c.ExpectedRevision.Revision++ }},
		{"receipt", func(c *ContinueOwnerGateCommand) { c.ReceiptDigest[0] ^= 1 }},
		{"gate-binding", func(c *ContinueOwnerGateCommand) { c.Gate.Digest[0] ^= 1 }},
		{"missing-intent", func(c *ContinueOwnerGateCommand) { c.ResumeCommand = "" }},
		{"different-intent", func(c *ContinueOwnerGateCommand) { c.ResumeCommand = "another-task-request" }},
		{"pass", func(c *ContinueOwnerGateCommand) { c.Outcome = "pass" }},
		{"violation", func(c *ContinueOwnerGateCommand) { c.Outcome = "violation" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, q, c := ownerGateFixture(t, false, false)
			c.ResumeCommand = requestOwnerWake(t, r, q, "current-intent").CommandID
			before := retainedOwnerGateResult(t, r, q)
			expected := c.ExpectedRevision
			tc.mutate(&c)
			if _, err := r.ContinueOwnerGate(t.Context(), c); err == nil {
				t.Fatal("unverified/stale continuation accepted")
			}
			bundle, err := r.QueryBundle(t.Context(), q.Project, q.Goal, 0)
			if err != nil || lineageTask(bundle, q.Task).Graph.Revision != expected || !bytes.Equal(before, retainedOwnerGateResult(t, r, q)) {
				t.Fatal("rejection changed original state", err)
			}
		})
	}
}

func TestExecutionWakeScopeReplacementInvalidatesStoppedIntent(t *testing.T) {
	r, q, c := ownerGateFixture(t, true, false)
	c.ResumeCommand = requestOwnerWake(t, r, q, "before-scope-change").CommandID
	request := ScopePreviewRequest{Project: q.Project, Selection: ExecutionScopeSelection{Mode: ScopeProject}}
	if _, err := r.ApproveExecutionScope(t.Context(), scopeApprovalDraft(t, r, request, "replace-current-scope")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ContinueOwnerGate(t.Context(), c); !errors.Is(err, ErrExecutionResumeBlocked) {
		t.Fatal("previous observed scope authorized a new Gate", err)
	}
	if _, err := r.QueryExecutionWake(t.Context(), q.Project, q.RunID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("old source request still considered current", err)
	}
}
