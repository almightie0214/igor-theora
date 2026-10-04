package flow

import (
	"bytes"
	"database/sql"
	"testing"
)

func TestResolvedOperationPreservesAcceptedInvestigation(t *testing.T) {
	r, _, source, _ := acceptedCommonConflictInvestigation(t, ConflictReprepare, []ConflictRepairAction{ConflictReprepare})
	var before []byte
	if err := r.store.db.QueryRow(`SELECT evidence FROM flow_investigations WHERE project=? AND source=?`, source.Project, source.Run).Scan(&before); err != nil {
		t.Fatal(err)
	}
	var dispatches []ExecutionDispatch
	err := r.store.write(t.Context(), func(tx *sql.Tx) error {
		q, err := readRecordedExecutionClaim(t.Context(), tx, source.Project, source.Run)
		if err != nil {
			return err
		}
		dispatches, err = retireResolvedOperationInvestigations(t.Context(), tx, ExecutionOperationSource{Request: q, ResultDigest: source.ResultDigest})
		return err
	})
	if err != nil || len(dispatches) != 0 {
		t.Fatal("accepted evidence was retired", dispatches, err)
	}
	var after []byte
	if err := r.store.db.QueryRow(`SELECT evidence FROM flow_investigations WHERE project=? AND source=?`, source.Project, source.Run).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatal("source evidence changed", err)
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_work_progress p JOIN flow_work_units u ON u.project=p.project AND u.workflow_id=p.workflow_id AND u.id=p.id WHERE p.project=? AND json_extract(u.definition,'$.Investigation.Source.Run')=? AND p.state='succeeded' AND p.accepted_run_id IS NOT NULL`, source.Project, source.Run), 1, "accepted investigation state changed")
}

func TestResolvedOperationRetiresOnlyUnacceptedSourceInvestigation(t *testing.T) {
	r := integrationRoot(t)
	b := integrationBundle("p", "repo:refs/heads/main", 0)
	b.Tasks[0].Workflow.Development.ConflictAnalysis = &ConflictAnalysisPolicy{InvestigateStops: true, ExecutorKey: "maestro-conductor", BudgetReference: "analysis", MaxAnalyses: 4, Retry: RetryPolicy{Revision: 1, OnExhausted: ExhaustedPark}}
	integrationReadyBundle(t, r, b)
	source, _ := settleCommonConflictInvestigationSource(t, r, b, commonConflictInvestigationOptions{})
	analysis, err := r.RequestInvestigation(t.Context(), InvestigationRequest{Project: source.Project, Source: source.Run, CommandID: "analysis"})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := r.Claim(t.Context(), ClaimCommand{Project: source.Project, Goal: source.Goal, CommandID: "claim-analysis"})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != analysis.WorkUnit {
		t.Fatal(claim, err)
	}
	var dispatches []ExecutionDispatch
	err = r.store.write(t.Context(), func(tx *sql.Tx) error {
		q, err := readRecordedExecutionClaim(t.Context(), tx, source.Project, source.Run)
		if err != nil {
			return err
		}
		dispatches, err = retireResolvedOperationInvestigations(t.Context(), tx, ExecutionOperationSource{Request: q, ResultDigest: source.ResultDigest})
		return err
	})
	if err != nil || len(dispatches) != 1 || dispatches[0] != DispatchIdentity(*claim.Request) {
		t.Fatal(dispatches, err)
	}
	if !runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: claim.Request.Project, RunID: claim.Request.RunID}) {
		t.Fatal("retirement discarded physical writer before join")
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_work_progress WHERE project=? AND workflow_id=? AND id=? AND state='skipped'`, source.Project, analysis.WorkflowRun, analysis.WorkUnit), 1, "resolved source investigation stayed runnable")
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_stopped_dispatches WHERE project=? AND run_id=?`, source.Project, claim.Request.RunID), 1, "exact analysis authority remained live")
	assertRetiredInvestigationLateResult(t, r, *claim.Request)
}

func assertRetiredInvestigationLateResult(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	runner := &ExecutionRunner{root: r, project: q.Project, ctx: t.Context()}
	result := successResult(q)
	result.CommandID, result.ResultID = "retired-analysis-result", "retired-analysis-result"
	if err := runner.observeAndAccept(result); err != nil {
		t.Fatal(err)
	}
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_work_results WHERE project=? AND execution_id=?`, q.Project, q.RunID), 0, "late investigation result was accepted")
	assertCount(t, r.store.db.QueryRow(`SELECT count(*) FROM flow_execution_observations WHERE project=? AND run_id=?`, q.Project, q.RunID), 1, "late investigation history was lost")
}
