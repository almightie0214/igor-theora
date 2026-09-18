//go:build theora_fixture && windows

package bridge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// The faults are the product workspace-takeover fixture's lost Flow ACK/result
// boundary. All claims, cancellation, receipts, admission and submission still
// come from ordinary DispatchNext, the real owners and the provider wire.
func TestWorkspaceTakeoverCancellationRequiresFreshTaskWake(t *testing.T) {
	f := newWorkspaceCancelFixture(t)
	originID := "workspace-takeover-before-ack"
	origin, workspace := workspaceTakeoverLoseACK(t, f, originID)
	files := workspaceCancelFiles(t, workspace)
	f.reopen(t)
	for _, name := range []string{"workspace_takeover_owner_fault", "workspace_takeover_result_fault"} {
		if _, err := f.rt.database.Exec(`DROP TRIGGER ` + name); err != nil {
			t.Fatal(err)
		}
	}
	localResult[sessionObservation](t, f.api, f.token, "/api/development/wake", sessionWakeCommand{Project: "project"})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stopID := "workspace-takeover-cancel-current-claim"
	stoppedReceipt, err := f.rt.agents.DispatchNext(ctx, f.claim(stopID), workspaceTakeoverCancelBinding(t, f, stopID, cancel))
	if !errors.Is(err, context.Canceled) || stoppedReceipt.RunID != origin.Request.RunID || len(f.claims) != 1 {
		t.Fatalf("same-Run takeover did not reach actual pre-model cancellation: receipt=%+v claims=%d err=%v", stoppedReceipt, len(f.claims), err)
	}
	stopped := f.source(t, stoppedReceipt.RunID)
	workspaceTakeoverAssertStop(t, f, origin, stopped)
	archive := workspaceTakeoverArchive(t, f, stopped, originID, stopID)
	f.assertStopped(t, stopped, files)
	workspaceTakeoverNoBudget(t, f)
	t.Logf("actual workspace receipt survived lost Flow ACK/result; reopen transferred Run %s from epoch %d to %d before cancellation; model admissions=0", stoppedReceipt.RunID, origin.CurrentEpoch, stopped.CurrentEpoch)

	f.reopen(t)
	f.plainWake(t, "takeover-plain-wake-after-reopen", stopped, files)
	workspaceTakeoverNoBudget(t, f)
	// An accepted Task command is historical evidence after the operator changes
	// control. Replaying its receipt must not supply fresh execution permission.
	oldCommand := workspaceTakeoverWakeCommand(t, f, "takeover-intent-before-control-change")
	oldWake := localResult[flow.ExecutionWakeReceipt](t, f.api, f.token, "/api/development/wake", oldCommand)
	workspaceTakeoverAssertWake(t, oldWake, stopped)
	f.pause(t, true, "takeover-pause-after-intent")
	workspaceTakeoverPlainHold(t, f, "takeover-plain-while-paused", stopped, files)
	f.pause(t, false, "takeover-unpause-invalidates-intent")
	if replay := localResult[flow.ExecutionWakeReceipt](t, f.api, f.token, "/api/development/wake", oldCommand); !reflect.DeepEqual(replay, oldWake) {
		t.Fatal("historical Task command replay changed its receipt")
	}
	workspaceTakeoverPlainHold(t, f, "takeover-stale-intent-dispatch", stopped, files)
	staleCommand := oldCommand
	staleCommand.CommandID = "takeover-old-control-new-command"
	if response := localRequest(t, f.api, f.token, "/api/development/wake", staleCommand); response.Code != http.StatusConflict {
		t.Fatal("obsolete control revision accepted as fresh Task intent", response.Code, response.Body.String())
	}
	if after := workspaceTakeoverArchive(t, f, stopped, originID, stopID); !reflect.DeepEqual(after, archive) {
		t.Fatal("reopen/plain wake/control changes rewrote original claims, owner ACK or confirmation")
	}

	command := workspaceTakeoverWakeCommand(t, f, "takeover-current-task-resume")
	wake := localResult[flow.ExecutionWakeReceipt](t, f.api, f.token, "/api/development/wake", command)
	workspaceTakeoverAssertWake(t, wake, stopped)
	resumeID := "takeover-resume-new-run"
	completed, err := f.rt.agents.DispatchNext(t.Context(), f.claim(resumeID), workspaceTakeoverCancelBinding(t, f, resumeID, nil))
	if err != nil {
		t.Fatalf("fresh explicit Task wake could not resume the canceled takeover: %v", err)
	}
	f.assertResumed(t, stopped, workspace, files, completed)
	if f.claims[1].Epoch <= stopped.CurrentEpoch || f.claims[1].ClaimToken == stopped.CurrentClaimToken {
		t.Fatal("replacement reused the canceled takeover's claim")
	}
	if after := workspaceTakeoverArchive(t, f, stopped, originID, stopID); !reflect.DeepEqual(after, archive) {
		t.Fatal("replacement rewrote original operation/claim/receipt/result evidence")
	}
	before := workspaceCancelBudget(t, f.rt)
	if replay := localResult[flow.ExecutionWakeReceipt](t, f.api, f.token, "/api/development/wake", command); !reflect.DeepEqual(replay, wake) {
		t.Fatal("lost-response replay changed the current Task wake receipt")
	}
	if after := workspaceCancelBudget(t, f.rt); !reflect.DeepEqual(before, after) {
		t.Fatal("Task wake replay changed cumulative owner usage")
	}
	f.assertResumed(t, stopped, workspace, files, completed)
	t.Logf("fresh Task intent completed new Run %s on allocation %s; original result/claims/ACK/receipt/files/index preserved; one model admission, two provider turns, one Tool, one submission; stale intent and plain wake held", completed.RunID, workspace.Origin.RunID)
}

func workspaceTakeoverLoseACK(t *testing.T, f *workspaceCancelFixture, id string) (flow.ExecutionOperationSource, studio.WorktreeReceipt) {
	t.Helper()
	for _, fault := range []string{
		`CREATE TRIGGER workspace_takeover_owner_fault BEFORE UPDATE OF state ON flow_execution_operations
WHEN OLD.operation_id='workspace' AND NEW.state='settled'
BEGIN SELECT RAISE(ABORT,'lost workspace owner receipt settlement'); END`,
		`CREATE TRIGGER workspace_takeover_result_fault BEFORE UPDATE OF result ON flow_runs
WHEN EXISTS(SELECT 1 FROM flow_execution_operations o WHERE o.run_id=OLD.id AND o.operation_id='workspace' AND o.state!='settled')
BEGIN SELECT RAISE(ABORT,'crash before workspace Flow result'); END`,
	} {
		if _, err := f.rt.database.Exec(fault); err != nil {
			t.Fatal(err)
		}
	}
	_, err := f.rt.agents.DispatchNext(t.Context(), f.claim(id), f.processBinding(t, nil))
	if err == nil || !strings.Contains(err.Error(), "crash before workspace Flow result") || len(f.claims) != 0 {
		t.Fatal("lost ACK/result fault did not stop the production path before model admission", err)
	}
	state, err := f.rt.root.flow.QueryRuntime(t.Context(), "project", "goal")
	if err != nil {
		t.Fatal(err)
	}
	source := f.source(t, state.Nodes["implement"].LatestRun)
	if source.RunState != "running" || len(source.Result) != 0 || source.Operation.State == "settled" || source.CurrentEpoch != source.Request.Epoch || source.CurrentClaimToken != source.Request.ClaimToken {
		t.Fatal("fault did not retain the original running claim and unsettled workspace operation", source.RunState, source.Operation)
	}
	return source, workspaceTakeoverOriginalReceipt(t, f, source)
}

func workspaceTakeoverOriginalReceipt(t *testing.T, f *workspaceCancelFixture, source flow.ExecutionOperationSource) studio.WorktreeReceipt {
	t.Helper()
	command, err := f.rt.agents.workspaceOperationCommand(t.Context(), source, f.binding)
	if err != nil {
		t.Fatal(err)
	}
	observed, err := f.rt.agents.store.ObserveWorkspaceOperation(t.Context(), command)
	if err != nil || observed.State != studio.WorkspaceOperationCompleted || observed.Receipt == nil || observed.AdmissionPresent {
		t.Fatal("actual owner receipt with no model admission missing", observed, err)
	}
	if observed.Receipt.Origin != developmentOrigin(source.Request) || workspaceCancelCounts(t, f.rt) != ([5]int{}) || f.wire.calls.Load() != 0 {
		t.Fatal("lost ACK crossed the pre-model boundary or changed the receipt origin")
	}
	return *observed.Receipt
}

// Unlike the original cancellation fixture, a same-Run takeover has a workspace
// operation whose Request belongs to an older claim. Read the exact new claim
// receipt emitted by this ordinary DispatchNext; never reconstruct its token.
func workspaceTakeoverCancelBinding(t *testing.T, f *workspaceCancelFixture, commandID string, cancel context.CancelFunc) AgentBinding {
	t.Helper()
	b := f.binding
	b.BindProcess = func(ctx context.Context, w studio.WorktreeReceipt, scope studio.ExecutionScope, req crew.ResolveRequest) (studio.ExecutionScope, *studio.ToolEffectAuthority, error) {
		q := workspaceTakeoverRecordedClaim(t, ctx, f, commandID)
		source := f.source(t, q.RunID)
		if source.RunState != "running" || source.Operation.State != "settled" || source.CurrentEpoch != q.Epoch || source.CurrentClaimToken != q.ClaimToken {
			t.Fatal("callback lacks the current running claim and completed workspace ACK")
		}
		actual, err := studio.ReadWorktreeReceipt(ctx, w.Path)
		if err != nil || actual != w {
			t.Fatal("callback preceded the actual workspace receipt", err)
		}
		if _, err = f.rt.agents.store.NodeRunManifest(ctx, "project", q.RunID); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("model admitted before cancellation callback", err)
		}
		approved, authority, err := f.session.bindProcess(ctx, q, w, scope, req)
		if err != nil {
			return scope, nil, err
		}
		if approved.ApprovalID == "" || authority == nil || authority.Current == nil {
			t.Fatal("real current process authority missing")
		}
		f.claims = append(f.claims, q)
		f.workspaces = append(f.workspaces, w)
		f.approvals = append(f.approvals, approved.ApprovalID)
		if cancel != nil {
			cancel()
			return approved, authority, context.Canceled
		}
		return approved, authority, nil
	}
	return b
}

func workspaceTakeoverRecordedClaim(t *testing.T, ctx context.Context, f *workspaceCancelFixture, commandID string) flow.ExecutionRequest {
	t.Helper()
	var raw []byte
	if err := f.rt.database.QueryRowContext(ctx, `SELECT evidence FROM flow_events WHERE project='project' AND command_id=? ORDER BY sequence LIMIT 1`, commandID).Scan(&raw); err != nil {
		t.Fatal("missing actual DispatchNext claim receipt", err)
	}
	var receipt flow.ClaimReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil || receipt.Request == nil || receipt.Replayed {
		t.Fatal("invalid actual DispatchNext claim receipt", err)
	}
	return *receipt.Request
}

func workspaceTakeoverAssertStop(t *testing.T, f *workspaceCancelFixture, origin, stopped flow.ExecutionOperationSource) {
	t.Helper()
	q := f.claims[0]
	if q.RunID != origin.Request.RunID || !q.ResumeExisting || q.Epoch <= origin.CurrentEpoch || q.ClaimToken == origin.CurrentClaimToken || !reflect.DeepEqual(stopped.Request, origin.Request) {
		t.Fatal("ordinary takeover did not preserve operation origin A and acquire current claim B")
	}
	workspaceTakeoverAssertCanceledResult(t, stopped.Result, q)
	if stopped.RunState != "suspended" || stopped.Operation.State != "settled" || stopped.CurrentEpoch != q.Epoch || stopped.CurrentClaimToken != q.ClaimToken {
		t.Fatal("takeover cancellation lost its settled operation or stopped claim")
	}
	workspaceTakeoverAssertACKOrdering(t, f, q)
}

func workspaceTakeoverAssertCanceledResult(t *testing.T, raw []byte, q flow.ExecutionRequest) {
	t.Helper()
	var result flow.SettleCommand
	if err := json.Unmarshal(raw, &result); err != nil || result.Reason != "cancelled" || result.Class != "effect_unknown" || result.EffectState != "unknown" || result.Epoch != q.Epoch || result.ClaimToken != q.ClaimToken {
		t.Fatal("actual cancellation result is not bound to takeover claim B", err)
	}
}

func workspaceTakeoverAssertACKOrdering(t *testing.T, f *workspaceCancelFixture, q flow.ExecutionRequest) {
	t.Helper()
	var confirmation, claim int64
	if err := f.rt.database.QueryRow(`SELECT min(sequence) FROM flow_events WHERE run_id=? AND command_id=?`, q.RunID, "workspace-operation-"+q.RunID).Scan(&confirmation); err != nil {
		t.Fatal(err)
	}
	if err := f.rt.database.QueryRow(`SELECT min(sequence) FROM flow_events WHERE run_id=? AND json_extract(evidence,'$.Request.Epoch')=?`, q.RunID, q.Epoch).Scan(&claim); err != nil || confirmation >= claim {
		t.Fatal("takeover claim preceded actual workspace owner ACK", confirmation, claim, err)
	}
}

func workspaceTakeoverWakeCommand(t *testing.T, f *workspaceCancelFixture, id string) sessionWakeCommand {
	t.Helper()
	current, err := f.rt.root.flow.QueryExecutionControl(t.Context(), f.api.flowCaller(), "project")
	if err != nil {
		t.Fatal(err)
	}
	bundle := currentDevelopmentBundle(t, f.rt)
	return sessionWakeCommand{Project: bundle.Project, Goal: bundle.ID, Task: bundle.Tasks[0].ID, CommandID: id, ResumeStopped: true,
		ExpectedRevision: bundle.Tasks[0].Graph.Revision, ExpectedScopeRevision: current.ScopeRevision, ExpectedControlRevision: current.Control.Revision}
}

func workspaceTakeoverAssertWake(t *testing.T, wake flow.ExecutionWakeReceipt, stopped flow.ExecutionOperationSource) {
	t.Helper()
	if len(wake.Sources) != 1 || wake.Sources[0].Run != stopped.Request.RunID || wake.Sources[0].ResultDigest != stopped.ResultDigest {
		t.Fatal("typed Task wake did not bind the actual canceled takeover result", wake)
	}
}

func workspaceTakeoverPlainHold(t *testing.T, f *workspaceCancelFixture, id string, stopped flow.ExecutionOperationSource, files map[string][32]byte) {
	t.Helper()
	localResult[sessionObservation](t, f.api, f.token, "/api/development/wake", sessionWakeCommand{Project: "project"})
	receipt, err := f.rt.agents.DispatchNext(t.Context(), f.claim(id), workspaceTakeoverCancelBinding(t, f, id, nil))
	if !errors.Is(err, studio.ErrConflict) || receipt.RunID != "" {
		t.Fatal("plain wake admitted a canceled takeover using obsolete Task intent", receipt, err)
	}
	f.assertOriginal(t, stopped)
	state, err := f.rt.root.flow.QueryRuntime(t.Context(), "project", "goal")
	if err != nil || state.Snapshot.Nodes["implement"].State != flow.NodeParked || state.Nodes["implement"].LatestRun != stopped.Request.RunID || state.Nodes["implement"].SlotState != "quarantined" {
		t.Fatal("stale Task intent released the stopped Run's protection", err)
	}
	if workspaceCancelCounts(t, f.rt) != ([5]int{}) || f.wire.calls.Load() != 0 || len(f.claims) != 1 || !reflect.DeepEqual(workspaceCancelFiles(t, f.workspaces[0]), files) {
		t.Fatal("stale Task intent created effects or changed original allocation bytes")
	}
	workspaceTakeoverNoBudget(t, f)
}

func workspaceTakeoverNoBudget(t *testing.T, f *workspaceCancelFixture) {
	t.Helper()
	var count int
	if err := f.rt.database.QueryRow(`SELECT count(*) FROM studio_budget_accounts`).Scan(&count); err != nil || count != 0 {
		t.Fatal("pre-model takeover cancellation created or charged a model budget", count, err)
	}
}

func workspaceTakeoverArchive(t *testing.T, f *workspaceCancelFixture, stopped flow.ExecutionOperationSource, originID, stopID string) [][]byte {
	t.Helper()
	run := stopped.Request.RunID
	queries := []struct {
		sql  string
		args []any
	}{
		{`SELECT claim FROM flow_execution_operations WHERE project='project' AND run_id=? AND operation_id='workspace'`, []any{run}},
		{`SELECT evidence FROM flow_events WHERE project='project' AND command_id=? ORDER BY sequence LIMIT 1`, []any{originID}},
		{`SELECT evidence FROM flow_events WHERE project='project' AND command_id=? ORDER BY sequence LIMIT 1`, []any{stopID}},
		{`SELECT result_identity FROM flow_receipts WHERE project='project' AND command_id=?`, []any{"workspace-operation-" + run}},
		{`SELECT receipt_digest FROM flow_execution_operation_confirmations WHERE project='project' AND run_id=? AND operation_id='workspace'`, []any{run}},
		{`SELECT result FROM flow_runs WHERE project='project' AND id=?`, []any{run}},
		{`SELECT result_digest FROM flow_runs WHERE project='project' AND id=?`, []any{run}},
	}
	out := make([][]byte, len(queries))
	for i, query := range queries {
		if err := f.rt.database.QueryRow(query.sql, query.args...).Scan(&out[i]); err != nil || len(out[i]) == 0 {
			t.Fatal("missing original evidence archive", i, err)
		}
	}
	return out
}
