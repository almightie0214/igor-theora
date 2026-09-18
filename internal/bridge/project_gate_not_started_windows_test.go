//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// The project dispatcher produces the real input, implementation and candidate.
// Only the existing GateCurrent callback cancels at the reserved/pre-intent seam.
func TestProjectGateNotStarted(t *testing.T) {
	f, material := productGateReadyForFault(t)
	old, approval := dispatchProductGateAdmissionFault(t, f, material, false)
	assertProductGateNotStartedResult(t, old)
	originalClaim := productGateOriginalClaim(t, f, old)
	files := productGitOwnerFiles(t, old.Command.Scratch)
	finalizer := productStageRun(t, f, flow.DevelopmentFinalize)
	implementation := conflictTakeoverEvidenceSnapshot(t, f, finalizer)
	reopenProductNotStartedGate(t, f)
	assertProductNoStartHeld(t, f, old, originalClaim, "")
	assertProductGateNextAction(t, f, old, "gate_not_started", "operator", "request_task_execution")
	resumeProductGateTask(t, f, old, "resume-original-not-started-gate")
	waitProductCompletion(t, f, f.bundle, 2)
	next := requireProductNoStartFreshGate(t, f, old, approval)
	gate := next.Observed.Receipt
	assertProductGateStoppedEvidence(t, f, old)
	assertProductGateRetryPolicy(t, f, old, next)
	assertProductGateNoStartRecords(t, f, old, originalClaim)
	assertProductGateOwnerAbsent(t, old)
	if !reflect.DeepEqual(files, productGitOwnerFiles(t, old.Command.Scratch)) {
		t.Fatal("continuation rewrote the original scratch evidence")
	}
	assertConflictTakeoverEvidence(t, f, finalizer, implementation)
	assertProductGateFreshStages(t, f, old)
	head, err := studio.ObserveIntegrationHead(t.Context(), f.target)
	if err != nil || head != gate.Commit {
		t.Fatal("publication did not use the fresh actual Gate candidate", head, err)
	}
	t.Logf("reserved Gate %s cancelled before Studio intent; original result=%x and claim retained; explicit Task wake completed fresh Prepare/Gate/Review/Publish via %s with the original semantic round and implementation", old.Source.Request.RunID, old.Source.ResultDigest, next.Source.Request.RunID)
}

func assertProductGateNotStartedResult(t *testing.T, old productGateRun) {
	t.Helper()
	var stopped flow.SettleCommand
	if err := json.Unmarshal(old.Source.Result, &stopped); err != nil || stopped.Class != "parked" || stopped.EffectState != "settled" || stopped.Outcome != "" || len(stopped.Outputs) != 0 || stopped.Stop != nil {
		t.Fatalf("actual no-start result was not retained: %+v err=%v", stopped, err)
	}
	if stopped.Reason != "gate_not_started" {
		t.Errorf("typed GateNotStartedError lost its durable reason: %q", stopped.Reason)
	}
	if old.Source.RunState != "suspended" || old.Source.Operation.State != "settled" {
		t.Fatal("no-start cancellation did not honestly settle its reservation", old.Source.RunState, old.Source.Operation)
	}
	assertProductGateOwnerAbsent(t, old)
}

func requireProductNoStartFreshGate(t *testing.T, f *sessionFixture, old productGateRun, approval studio.ProcessApproval) productGateRun {
	t.Helper()
	next, found := currentProductGate(t, f)
	if !found || next.Source.Request.RunID == old.Source.Request.RunID || next.Observed.Receipt == nil || next.Observed.Receipt.Outcome != studio.StructuralGatePass {
		t.Fatal("explicit Task wake did not complete a fresh actual Gate", next)
	}
	gate := next.Observed.Receipt
	if !gate.Build.Activated || !gate.Check.Activated || !gate.Build.Exited || !gate.Check.Exited || !next.Observed.EffectsSettled || next.Observed.Cancelled {
		t.Fatal("fresh Gate pass lacks actual native build/check and joined effects", gate)
	}
	if gate.Command.Execution.Scratch == old.Command.Scratch || gate.Approval.ID == approval.ID || gate.Command.Execution.ScopeDigest == approval.Payload.ScopeDigest {
		t.Fatal("new Gate reused the cancelled attempt's approval or scratch")
	}
	return next
}

// An existing create-only slot has no proof that its child never started. Its
// missing intent/receipt must stay unknown even after an explicit current wake.
func TestProjectGateNoIntentUnproven(t *testing.T) {
	f, material := productGateReadyForFault(t)
	old, _ := dispatchProductGateAdmissionFault(t, f, material, true)
	if old.Source.RunState != "suspended" || old.Source.Operation.State != "unknown" || old.Observed.Intent != nil || old.Observed.Receipt != nil || old.Observed.EffectsSettled {
		t.Fatal("actual slot collision did not preserve unknown no-intent state", old)
	}
	var stopped flow.SettleCommand
	if err := json.Unmarshal(old.Source.Result, &stopped); err != nil || stopped.Reason == "gate_not_started" || stopped.Class != "effect_unknown" || stopped.EffectState != "unknown" {
		t.Fatal("unproven absence acquired typed no-start evidence", stopped, err)
	}
	originalClaim := productGateOriginalClaim(t, f, old)
	files := productGitOwnerFiles(t, old.Command.Scratch)
	reopenProductNotStartedGate(t, f)
	assertProductNoStartHeld(t, f, old, originalClaim, "")
	assertProductGateNextAction(t, f, old, "effect_unknown", "studio_effect_owner", "confirm_exact_effect_receipt")
	wake := requestProductNoStartWake(t, f, old, "request-unproven-gate")
	assertProductNoStartHeld(t, f, old, originalClaim, wake.CommandID)
	if !reflect.DeepEqual(files, productGitOwnerFiles(t, old.Command.Scratch)) {
		t.Fatal("unproven owner records changed on explicit wake")
	}
	var reserved bool
	if err := f.server.runtime.database.QueryRow(`SELECT reserved FROM flow_integration_queue WHERE identity=?`, old.Source.Request.Integration.Identity).Scan(&reserved); err != nil || !reserved {
		t.Fatal("unknown Gate released its integration reservation", reserved, err)
	}
	t.Log("actual existing-slot failure retained unknown operation and reservation across owner reopen and explicit Task wake; absent intent/receipt did not create continuation")
}

func assertProductGateNextAction(t *testing.T, f *sessionFixture, old productGateRun, cause, owner, action string) {
	t.Helper()
	q := old.Source.Request
	var projection ExecutionProjection
	f.api(t, "/api/execution/query", ExecutionProjectionRequest{Project: q.Project, Goal: q.Goal, Limit: 100}, &projection)
	if projection.Flow.Status != "ok" || projection.Flow.Data == nil {
		t.Fatal("current owner projection unavailable", projection.Flow.Error)
	}
	values := projection.Flow.Data.Tasks[q.Task].RunInterruptions[q.RunID]
	for _, value := range values {
		if value.Cause != cause {
			continue
		}
		if value.Owner != owner || value.NextAction != action || value.Wake.Automatic {
			t.Fatal("recorded Gate disposition lost its actual next owner/action", value)
		}
		if cause == "gate_not_started" && (value.Wake.Kind != "operator_action" || value.InvestigationRequired) {
			t.Fatal("known no-start is incorrectly presented as an unspecified investigation", value)
		}
		return
	}
	t.Fatal("actual Gate interruption missing from the public projection", cause, values)
}

func productGateReadyForFault(t *testing.T) (*sessionFixture, sessionMaterial) {
	t.Helper()
	f := productPipelineFixture(t)
	// Drain the idle session before publishing. Prerequisites still use its normal
	// dispatcher; the one Gate callback below needs control of cancellation.
	s := f.server.development
	s.cancel()
	<-s.done
	registerGateRecoveryTask(t, f)
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		material, err := s.material(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range material.bindings {
			if node.binding.Development != nil && node.binding.Development.Stage == flow.DevelopmentGate {
				if len(material.bindings) != 1 {
					t.Fatal("unexpected competing Gate prerequisite", len(material.bindings))
				}
				return f, material
			}
		}
		batch, _, err := s.dispatch(t.Context(), 1)
		if err != nil {
			t.Fatal("ordinary project prerequisite dispatch", err)
		}
		if batch != nil && len(batch.Runs) != 0 {
			result := <-batch.Runs[0].Done
			if result.Err != nil {
				t.Fatal("ordinary project prerequisite execution", batch.Runs[0].Request.Node, result.Err)
			}
		} else {
			time.Sleep(20 * time.Millisecond)
		}
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("ordinary project prerequisites never reached Gate admission")
	return nil, sessionMaterial{}
}

func dispatchProductGateAdmissionFault(t *testing.T, f *sessionFixture, material sessionMaterial, existingSlot bool) (productGateRun, studio.ProcessApproval) {
	t.Helper()
	s := f.server.development
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var approval studio.ProcessApproval
	checks := 0
	command := flow.ProjectClaimCommand{Project: "project", CommandID: "gate-admission-fault", ReplayClass: flow.ReplayUnknown, Resources: material.resources, ExpectedWork: material.expected}
	batch, err := s.rt.root.flow.DispatchProjectReady(ctx, command, 1, func(ctx context.Context, q flow.ExecutionRequest) (flow.SettleReceipt, error) {
		return withAgentClaimLease(ctx, q, flowClaimLeaseDuration/3, s.rt.root.flow.RenewLease, func(ctx context.Context, settlement *claimSettlement) (flow.SettleReceipt, error) {
			binding, err := s.bindClaim(ctx, q, material.bindings[sessionNodeKey{q.Goal, q.Node}])
			if err != nil {
				return flow.SettleReceipt{}, err
			}
			gate := binding.Development.Gate
			if existingSlot {
				// Fault injection is an actual private-slot collision, without an
				// owner result, intent, successful receipt or Flow state insertion.
				if err := os.Mkdir(filepath.Join(gate.Execution.Scratch, "structural-gate"), 0700); err != nil {
					return flow.SettleReceipt{}, err
				}
			}
			current := binding.Development.GateCurrent
			binding.Development.GateCurrent = func(ctx context.Context, p studio.ProcessApproval) error {
				if err := current(ctx, p); err != nil {
					return err
				}
				source, err := s.rt.root.flow.ReadExecutionOperationSource(ctx, q.Project, q.RunID, "gate")
				if err != nil {
					return err
				}
				if source.Operation.State != "active" || source.RunState != "running" || !reflect.DeepEqual(source.Request, q) || p.ID == "" || p.ID != gate.Execution.ApprovalID {
					return fmt.Errorf("cancellation seam lacks actual approval and Flow reservation: %+v", source.Operation)
				}
				if _, err := os.Lstat(filepath.Join(gate.Execution.Scratch, "structural-gate")); !errors.Is(err, os.ErrNotExist) {
					return fmt.Errorf("cancellation seam followed Studio slot creation: %v", err)
				}
				checks++
				approval = p
				cancel()
				return ctx.Err()
			}
			return s.rt.agents.executeClaim(ctx, q, binding, settlement)
		})
	})
	if err != nil || batch == nil || len(batch.Runs) != 1 {
		t.Fatal("Gate was not admitted by the production project scheduler", batch, err)
	}
	result := <-batch.Runs[0].Done
	var notStarted *studio.GateNotStartedError
	if existingSlot {
		if result.Err == nil || errors.As(result.Err, &notStarted) || checks != 0 {
			t.Fatal("existing slot was misclassified as a fresh no-start", result.Err, checks)
		}
	} else if !errors.As(result.Err, &notStarted) || !errors.Is(result.Err, context.Canceled) || checks != 1 {
		t.Fatal("actual pre-intent cancellation was not reached", result.Err, checks)
	}
	old, found := currentProductGate(t, f)
	if !found || old.Source.Request.RunID != batch.Runs[0].Request.RunID {
		t.Fatal("original Gate operation missing after actual executor settlement", old)
	}
	t.Logf("Gate fault reached: run=%s operation=%s result=%s intent=%t receipt=%t", old.Source.Request.RunID, old.Source.Operation.State, old.Source.Result, old.Observed.Intent != nil, old.Observed.Receipt != nil)
	return old, approval
}

func reopenProductNotStartedGate(t *testing.T, f *sessionFixture) {
	t.Helper()
	setProductRecoveryPause(t, f, true, "pause-before-no-start-reopen")
	old := f.server.runtime
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := old.database.PingContext(t.Context()); err == nil {
		t.Fatal("original owners did not close their database")
	}
	reopenProductGateFixture(t, f)
	if old.root.studio == f.server.runtime.root.studio {
		t.Fatal("Studio owner was not reopened")
	}
	setProductRecoveryPause(t, f, false, "unpause-without-no-start-resume")
	f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
}

func assertProductGateOwnerAbsent(t *testing.T, old productGateRun) {
	t.Helper()
	observed, err := studio.ObserveGateOperation(t.Context(), old.Command)
	if err != nil || observed.Intent != nil || observed.Receipt != nil || observed.Reference != (studio.StructuralGateReference{}) || observed.EffectsSettled || !reflect.DeepEqual(observed, old.Observed) {
		t.Fatal("no-start gained fabricated owner evidence", observed, err)
	}
	if _, err := os.Lstat(filepath.Join(old.Command.Scratch, "structural-gate")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cancelled attempt created a native child slot/cache/binary", err)
	}
}

func productGateOriginalClaim(t *testing.T, f *sessionFixture, old productGateRun) []byte {
	t.Helper()
	var claim []byte
	if err := f.server.runtime.database.QueryRow(`SELECT claim FROM flow_execution_operations WHERE run_id=? AND operation_id='gate'`, old.Source.Request.RunID).Scan(&claim); err != nil {
		t.Fatal(err)
	}
	return claim
}

func assertProductGateNoStartRecords(t *testing.T, f *sessionFixture, old productGateRun, originalClaim []byte) {
	t.Helper()
	q := old.Source.Request
	var confirmations, artifacts, runs int
	if err := f.server.runtime.database.QueryRow(`SELECT
	(SELECT count(*) FROM flow_execution_operation_confirmations WHERE run_id=? AND operation_id='gate'),
	(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?),
	(SELECT count(*) FROM flow_runs WHERE project=? AND node_id=?)`, q.RunID, q.RunID, q.Project, q.Node).Scan(&confirmations, &artifacts, &runs); err != nil || confirmations != 0 || artifacts != 0 || runs != 1 {
		t.Fatal("original no-start acquired a fake confirmation, pass Artifact or re-execution", confirmations, artifacts, runs, err)
	}
	if !bytes.Equal(originalClaim, productGateOriginalClaim(t, f, old)) {
		t.Fatal("original operation claim bytes changed")
	}
	if _, err := f.server.runtime.agents.store.NodeRunManifest(t.Context(), string(q.Project), q.RunID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("deterministic original Gate admitted a model", err)
	}
}

func assertProductNoStartHeld(t *testing.T, f *sessionFixture, old productGateRun, claim []byte, resume string) {
	t.Helper()
	// Exercise the same owner reconciliation used by the waking session before
	// asserting the negative case; an idle polling observation is insufficient.
	if err := f.server.runtime.agents.reconcileExecutionOperations(t.Context(), "project", f.server.development.operationBinding); err != nil {
		t.Fatal(err)
	}
	sources, err := f.server.runtime.root.flow.QueryOwnerGateSources(t.Context(), "project")
	if err != nil || len(sources) != 1 || sources[0].Request.RunID != old.Source.Request.RunID || sources[0].ResumeCommand != resume || sources[0].ResultDigest != old.Source.ResultDigest || productStageRun(t, f, flow.DevelopmentGate) != old.Source.Request.RunID {
		t.Fatal("wake changed the parked Gate without complete current no-start proof", sources, err)
	}
	current, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", old.Source.Request.RunID, "gate")
	if err != nil || current.Operation.State != old.Source.Operation.State || current.CurrentEpoch != old.Source.CurrentEpoch || current.CurrentClaimToken != old.Source.CurrentClaimToken {
		t.Fatal("wake changed original Gate operation or claim", current, err)
	}
	assertProductGateStoppedEvidence(t, f, old)
	assertProductGateNoStartRecords(t, f, old, claim)
}

func requestProductNoStartWake(t *testing.T, f *sessionFixture, old productGateRun, id string) flow.ExecutionWakeReceipt {
	t.Helper()
	var control flow.ExecutionControlQuery
	f.api(t, "/api/flow/control/query", localQuery{Project: "project"}, &control)
	var state flow.RuntimeQuery
	f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: f.bundle.ID}, &state)
	command := sessionWakeCommand{Project: "project", Goal: f.bundle.ID, Task: f.bundle.Tasks[0].ID, CommandID: id, ResumeStopped: true,
		ExpectedRevision: state.Snapshot.Bundle.Tasks[0].Graph.Revision, ExpectedScopeRevision: control.ScopeRevision, ExpectedControlRevision: control.Control.Revision}
	var wake, replay flow.ExecutionWakeReceipt
	f.api(t, "/api/development/wake", command, &wake)
	f.api(t, "/api/development/wake", command, &replay)
	if len(wake.Sources) != 1 || wake.Sources[0].Run != old.Source.Request.RunID || wake.Sources[0].ResultDigest != old.Source.ResultDigest || !reflect.DeepEqual(wake, replay) {
		t.Fatal("explicit Task request lost original source or stable replay", wake, replay)
	}
	return wake
}

func assertProductGateFreshStages(t *testing.T, f *sessionFixture, old productGateRun) {
	t.Helper()
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", f.bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	completed := map[flow.DevelopmentStage]bool{}
	for _, node := range state.Snapshot.Bundle.Tasks[0].Graph.Development.Nodes {
		if node.Retired || node.Stage != flow.DevelopmentPrepare && node.Stage != flow.DevelopmentGate && node.Stage != flow.DevelopmentReview && node.Stage != flow.DevelopmentPublish {
			continue
		}
		// Publication preserves its original confirmation-required Run result;
		// the confirmed ref advances the Node projection, without rewriting it.
		if state.Snapshot.Nodes[node.ID].State != flow.NodeSucceeded || state.Nodes[node.ID].LatestRun == old.Source.Request.RunID || node.Round != old.Source.Request.Integration.Round {
			t.Fatal("fresh integration path did not complete in the original semantic round", node, state.Nodes[node.ID])
		}
		completed[node.Stage] = true
	}
	if len(completed) != 4 {
		t.Fatal("fresh Prepare/Gate/Review/Publish path missing", completed)
	}
}
