//go:build theora_fixture && windows

package bridge

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestProductionProcessReceiptReconcilesBeforeClaim(t *testing.T) {
	for _, full := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "full-session"}[full], func(t *testing.T) { testProductionProcessReceiptReconciliation(t, full) })
	}
}

func testProductionProcessReceiptReconciliation(t *testing.T, full bool) {
	t.Helper()
	ctx := context.Background()
	rt, binding := developmentRuntimeWithReview(t, nil, true)
	repo, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	binding.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	binding.Execution.Scratch = binding.Development.WorktreeRoot
	q := developmentClaim(t, rt, "implement-lost-process-settlement", developmentResources(bundle, binding.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	binding = generalProcessBinding(t, rt, q, binding)
	if _, err := rt.database.Exec(`CREATE TRIGGER fail_process_settlement BEFORE UPDATE OF state ON flow_execution_operations WHEN OLD.operation_id LIKE 'process-%' AND NEW.state='settled' BEGIN SELECT RAISE(ABORT,'lost process settlement'); END`); err != nil {
		t.Fatal(err)
	}
	execution, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, runErr := withAgentClaimLease(execution, q, flowClaimLeaseDuration/3, rt.root.flow.RenewLease, func(ctx context.Context, settlement *claimSettlement) (flow.SettleReceipt, error) {
		return rt.agents.executeClaim(ctx, q, binding, settlement)
	})
	if runErr == nil {
		t.Fatal("injected process settlement loss was not observed")
	}
	if _, err := rt.database.Exec(`DROP TRIGGER fail_process_settlement`); err != nil {
		t.Fatal(err)
	}
	var operation, state string
	if err := rt.database.QueryRow(`SELECT operation_id,state FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id LIKE 'process-%'`, q.Project, q.RunID).Scan(&operation, &state); err != nil || state == "settled" {
		diagnosticGeneralRun(t, rt, q.RunID)
	}
	var runsBefore, processesBefore int
	if err := rt.database.QueryRow(`SELECT (SELECT count(*) FROM flow_runs),(SELECT count(*) FROM studio_process_calls)`).Scan(&runsBefore, &processesBefore); err != nil {
		t.Fatal(err)
	}
	if full {
		session := &developmentSession{rt: rt, config: DevelopmentSessionConfig{API: LocalAPIConfig{Project: q.Project}}}
		if _, _, err := session.dispatch(ctx, 0); err != nil {
			t.Fatal("full session reconciliation", err)
		}
	} else {
		_, _ = rt.agents.DispatchNext(ctx, flow.ClaimCommand{Project: q.Project, Goal: q.Goal, CommandID: "reconcile-before-next-claim"}, binding)
	}
	if err := rt.database.QueryRow(`SELECT state FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id=?`, q.Project, q.RunID, operation).Scan(&state); err != nil || state != "settled" {
		t.Fatal("pre-admission reconciliation did not settle exact receipt", state, err)
	}
	var runsAfter, processesAfter int
	if err := rt.database.QueryRow(`SELECT (SELECT count(*) FROM flow_runs),(SELECT count(*) FROM studio_process_calls)`).Scan(&runsAfter, &processesAfter); err != nil || runsAfter != runsBefore || processesAfter != processesBefore {
		t.Fatal("settlement-only reconciliation created execution", runsBefore, runsAfter, processesBefore, processesAfter, err)
	}
}
