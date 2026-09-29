package flow

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
)

func TestTaskCompletionRestartRetryKeepsFreshAccountingProvenance(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t, func(b *GoalBundle) {
		g := &b.Tasks[0].Workflow
		for i := range g.Development.Executors {
			if g.Development.Executors[i].Stage == DevelopmentImplement {
				g.Development.Executors[i].Policy.MaxRetries = 1
			}
		}
		for i := range g.Units {
			if g.Units[i].ID == "B" {
				g.Units[i].Policy.MaxRetries = 1
			}
		}
	})
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	first, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "fresh-retry-first", ReplayClass: ReplaySideEffectFree})
	if err != nil || first.Request == nil {
		t.Fatal(first, err)
	}
	fail := successResult(*first.Request)
	fail.CommandID, fail.ResultID = "fresh-retry-failure", "fresh-retry-failure"
	fail.Class, fail.Outcome, fail.Outputs = "retryable_failure", "", nil
	fail.ReplayClass = ReplaySideEffectFree
	if _, err = r.Settle(t.Context(), fail); err != nil {
		t.Fatal(err)
	}
	retry, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "fresh-retry-second", ReplayClass: ReplaySideEffectFree})
	if err != nil || retry.Request == nil {
		t.Fatal(retry, err)
	}
	q := retry.Request
	if !reflect.DeepEqual(q.FreshRecovery, &out.Recovery) || q.ContinuationRun != "" || !slices.Equal(q.ReplacedRuns, []string{first.Request.RunID}) {
		t.Fatal("retry mixed old continuation with fresh lineage", q)
	}
	if slices.Contains(q.ReplacedRuns, c.SourceRun) {
		t.Fatal("old missing manifest entered retry chain")
	}
}

func TestTaskCompletionRestartPreservesGenuinePrerequisite(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t, func(b *GoalBundle) {
		g := &b.Tasks[0].Workflow
		g.Units = append(g.Units, WorkUnit{ID: "prerequisite", Key: "zz-prerequisite", ExecutorKey: "opaque", Policy: &RetryPolicy{Revision: 1, OnExhausted: ExhaustedPark}, Outcomes: []string{"ok"}})
		g.Requirements = append(g.Requirements, WorkDependency{From: "prerequisite", To: WorkID(DevelopmentGate), Kind: RequiresSuccess})
	})
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "real-prerequisite"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != "prerequisite" {
		t.Fatal(claim, err)
	}
	fail := successResult(*claim.Request)
	fail.CommandID, fail.ResultID = "real-prerequisite-failure", "real-prerequisite-failure"
	fail.Class, fail.Outcome, fail.Outputs = "fatal_failure", "", nil
	if _, err = r.Settle(t.Context(), fail); err != nil {
		t.Fatal(err)
	}
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	b := mustQueryBundle(t, r, c.Project, c.Goal)
	if !slices.Contains(lineageTask(b, c.Task).Workflow.Requirements, WorkDependency{From: "prerequisite", To: out.WorkUnit, Kind: RequiresSuccess}) {
		t.Fatal("real prerequisite disappeared")
	}
	next, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "must-not-bypass-prerequisite"})
	if err != nil || next.Request != nil {
		t.Fatal("failed prerequisite bypassed", next, err)
	}
}

func TestTaskCompletionRestartKeepsIndependentActiveSibling(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t, func(b *GoalBundle) {
		b.Tasks[0].Workflow.Units = append(b.Tasks[0].Workflow.Units, WorkUnit{ID: "sibling", Key: "zz-sibling", ExecutorKey: "opaque", Policy: &RetryPolicy{Revision: 1, OnExhausted: ExhaustedPark}, Outcomes: []string{"ok"}})
		b.Tasks[0].Workflow.Requirements = append(b.Tasks[0].Workflow.Requirements, WorkDependency{From: "sibling", To: WorkID(DevelopmentGate), Kind: RequiresSuccess})
	})
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: c.Project, Goal: c.Goal, CommandID: "active-sibling"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != "sibling" {
		t.Fatal(claim, err)
	}
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if out.WorkflowRun != claim.Request.WorkflowRun || out.WorkUnit == c.SourceWork {
		t.Fatal("recovery changed retained sibling workflow or reused source identity", out)
	}
	var state WorkState
	if err = r.store.db.QueryRow(`SELECT state FROM flow_work_progress WHERE project=? AND workflow_id=? AND id='sibling'`, c.Project, claim.Request.WorkflowRun).Scan(&state); err != nil || state != WorkRunning {
		t.Fatal("independent sibling changed", state, err)
	}
	unit, err := r.RegisterWorkUnit(t.Context(), RegisterWorkUnitCommand{Project: c.Project, CommandID: "retained-sibling-progress", RunID: claim.Request.RunID, Epoch: claim.Request.Epoch, ClaimToken: claim.Request.ClaimToken, Unit: WorkUnit{ID: "sibling/progress", WorkflowRun: claim.Request.WorkflowRun, Parent: claim.Request.WorkUnit, Meaning: "retained sibling progress"}})
	if err != nil || unit.Parent != claim.Request.WorkUnit {
		t.Fatal("retained sibling lost exact work authority", unit, err)
	}
	result := successResult(*claim.Request)
	result.CommandID, result.ResultID = "sibling-completed", "sibling-completed"
	result.Outcome, result.Outputs = "ok", nil
	if _, err = r.Settle(t.Context(), result); err != nil {
		t.Fatal("sibling lost original claim", err)
	}
}

func TestTaskCompletionRestartPreservesUnresolvedOperation(t *testing.T) {
	r, c, _ := taskCompletionRestartFixture(t)
	if _, err := r.store.db.Exec(`INSERT INTO flow_execution_operations(project,run_id,operation_id,effect_key,claim,state) VALUES(?,?, 'effect','protected-target','{}','unknown')`, c.Project, c.SourceRun); err != nil {
		t.Fatal(err)
	}
	before := developmentCounts(t, r)
	if _, err := r.RecoverTaskCompletion(t.Context(), c); !errors.Is(err, ErrIntegrationReconciliationRequired) {
		t.Fatal("unknown effect allowed fresh work", err)
	}
	if !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("blocked effect changed graph")
	}
	var state string
	if err := r.store.db.QueryRow(`SELECT state FROM flow_execution_operations WHERE project=? AND run_id=?`, c.Project, c.SourceRun).Scan(&state); err != nil || state != "unknown" {
		t.Fatal("effect cleared", state, err)
	}
}

func TestTaskCompletionRestartReleasesOwnerVerifiedNoSendOccupancy(t *testing.T) {
	r, c := ownerVerifiedNoSendCompletionFixture(t)
	out, err := r.RecoverTaskCompletion(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	assertOwnerVerifiedNoSendRecovery(t, r, c, out)
}

func TestTaskCompletionRestartRejectsIncompleteNoSendOccupancy(t *testing.T) {
	r, c := ownerVerifiedNoSendCompletionFixture(t)
	if _, err := r.store.db.Exec(`DELETE FROM flow_execution_resources WHERE project=? AND run_id=?`, c.Project, c.SourceRun); err != nil {
		t.Fatal(err)
	}
	before := developmentCounts(t, r)
	if _, err := r.RecoverTaskCompletion(t.Context(), c); !errors.Is(err, ErrIntegrationReconciliationRequired) {
		t.Fatal("incomplete occupancy accepted", err)
	}
	if !reflect.DeepEqual(before, developmentCounts(t, r)) {
		t.Fatal("rejected occupancy changed graph")
	}
}

func ownerVerifiedNoSendCompletionFixture(t *testing.T) (Root, TaskCompletionRecoveryCommand) {
	t.Helper()
	r, c, _ := taskCompletionRestartFixture(t)
	var raw []byte
	var epoch int64
	var claim, runState string
	if err := r.store.db.QueryRow(`SELECT result,epoch,claim_token,state FROM flow_execution_records WHERE project=? AND id=?`, c.Project, c.SourceRun).Scan(&raw, &epoch, &claim, &runState); err != nil {
		t.Fatal(err)
	}
	var original SettleCommand
	if err := json.Unmarshal(raw, &original); err != nil {
		t.Fatal(err)
	}
	original.Class, original.EffectState, original.Reason = "effect_unknown", "unknown", "waiting"
	if runState != "suspended" || original.RunID != c.SourceRun {
		t.Fatal("invalid no-send fixture", runState, original.RunID, c.SourceRun)
	}
	raw, _ = json.Marshal(original)
	allowNativeObservationCorruption(t, r)
	if _, err := r.store.db.Exec(`UPDATE flow_execution_observations SET result=? WHERE project=? AND run_id=?`, raw, c.Project, c.SourceRun); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.db.Exec(`INSERT INTO flow_claims VALUES(?,?,?,?,'quarantined',1,'2026-01-01T00:00:00Z')`, c.Project, c.SourceRun, epoch, claim); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.db.Exec(`INSERT INTO flow_execution_resources VALUES(?,?,'{}')`, c.Project, c.SourceRun); err != nil {
		t.Fatal(err)
	}
	var retained, unsettled int
	if err := r.store.db.QueryRow(`SELECT (SELECT count(*) FROM flow_claims WHERE project=? AND run_id=? AND state='quarantined')+(SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?)`, c.Project, c.SourceRun, c.Project, c.SourceRun).Scan(&retained); err != nil || retained != 2 {
		t.Fatal("invalid retained occupancy fixture", retained, err)
	}
	if err := r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_operations WHERE project=? AND run_id=? AND state!='settled'`, c.Project, c.SourceRun).Scan(&unsettled); err != nil || unsettled != 0 {
		t.Fatal("invalid operation fixture", unsettled, err)
	}
	return r, c
}

func assertOwnerVerifiedNoSendRecovery(t *testing.T, r Root, c TaskCompletionRecoveryCommand, out TaskCompletionRecoveryReceipt) {
	t.Helper()
	var result SettleCommand
	var raw []byte
	var claims, resources, settlements int
	if err := r.store.db.QueryRow(`SELECT result,
(SELECT count(*) FROM flow_claims WHERE project=? AND run_id=?),
(SELECT count(*) FROM flow_execution_resources WHERE project=? AND run_id=?),
(SELECT count(*) FROM flow_events WHERE project=? AND run_id=? AND json_extract(evidence,'$.Kind')='task_completion_no_send')
FROM flow_execution_records WHERE project=? AND id=?`, c.Project, c.SourceRun, c.Project, c.SourceRun, c.Project, c.SourceRun, c.Project, c.SourceRun).Scan(&raw, &claims, &resources, &settlements); err != nil || json.Unmarshal(raw, &result) != nil {
		t.Fatal(err)
	}
	if result.Class != "effect_unknown" || result.EffectState != "unknown" || claims != 0 || resources != 0 || settlements != 1 || out.SourceRun != c.SourceRun {
		t.Fatal("no-send recovery rewrote history or retained occupancy", result, claims, resources, settlements, out)
	}
}
