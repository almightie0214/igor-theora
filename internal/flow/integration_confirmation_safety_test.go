package flow

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestIntegrationConfirmationRejectsMismatchedEvidence(t *testing.T) {
	for _, name := range []string{"project", "intent", "reservation", "run", "head", "tree", "target", "ref"} {
		t.Run(name, func(t *testing.T) {
			r, c := confirmationFixture(t)
			switch name {
			case "project":
				c.Project = "other"
			case "intent":
				c.Evidence.Intent = "other"
			case "reservation":
				c.Evidence.Reservation = "other"
			case "run":
				c.Evidence.RunID = "other"
			case "head":
				c.Evidence.ObservedHead = strings.Repeat("f", 40)
			case "tree":
				c.Evidence.Binding.Tree = strings.Repeat("f", 40)
			case "target":
				c.Evidence.IntegrationGitTargetKey = "other"
			case "ref":
				c.Evidence.IntegrationBranchRef = "refs/heads/other"
			}
			if _, err := r.ConfirmIntegration(context.Background(), c); err == nil {
				t.Fatal("accepted mismatched confirmation")
			}
			var count int
			if err := r.store.db.QueryRow("SELECT count(*) FROM flow_integration_settlements").Scan(&count); err != nil || count != 0 {
				t.Fatal(count, err)
			}
		})
	}
}

func TestIntegrationConfirmationCannotCompleteNewerRun(t *testing.T) {
	r, c := confirmationFixture(t)
	_, err := r.store.db.Exec(`INSERT INTO flow_executions(project,id,workflow_id,work_unit,task_graph_id,task_graph_revision,fixed_inputs,fixed_policy,replay_class,origin)
 SELECT project,'new-run',workflow_id,work_unit,task_graph_id,task_graph_revision,fixed_inputs,fixed_policy,replay_class,origin FROM flow_executions WHERE id=?`, c.Evidence.RunID)

	if err == nil {
		_, err = r.store.db.Exec(`UPDATE flow_work_progress SET state='running',current_execution='new-run' WHERE project=? AND (workflow_id,id) IN (SELECT workflow_id,work_unit FROM flow_executions WHERE project=? AND id=?)`, c.Project, c.Project, c.Evidence.RunID)
	}
	if err != nil {
		t.Fatal(err)
	}
	before := integrationCurrentTaskEvidence(t, r, c.Project, "task-id")
	if _, err := r.ConfirmIntegration(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := r.store.db.QueryRow("SELECT state FROM flow_execution_records WHERE id='new-run'").Scan(&state); err != nil || state != "running" {
		t.Fatal(state, err)
	}
	if after := integrationCurrentTaskEvidence(t, r, c.Project, "task-id"); after != before {
		t.Fatal("late original receipt rewrote current work or producer")
	}

}

func TestIntegrationConfirmationRejectsGenericSuccess(t *testing.T) {
	r, admission := integrationPublishFixture(t)
	c := developmentStageResult(admission.Request, DevelopmentPublish, DevelopmentRefConfirmed, "forged-success")
	if _, err := r.SettleDevelopment(context.Background(), c, developmentApplication(t, r, c)); !errors.Is(err, ErrIntegrationReconciliationRequired) {
		t.Fatalf("generic assertion accepted: %v", err)
	}
}

func TestIntegrationConfirmationPreservesParkedResultAndRejectsLateSuccess(t *testing.T) {
	r, admission := integrationPublishFixture(t)
	c := admitConfirmationFixture(t, r, admission)
	result := SettleCommand{Project: c.Project, CommandID: "unknown-result", RunID: c.Evidence.RunID, ResultID: "unknown-result", Class: "parked", EffectState: "unknown", ReplayClass: ReplayUnknown}
	if _, err := r.Settle(context.Background(), result); err != nil {
		t.Fatal(err)
	}
	var before, after []byte
	if err := r.store.db.QueryRow("SELECT result FROM flow_execution_records WHERE project=? AND id=?", c.Project, c.Evidence.RunID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmIntegration(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if err := r.store.db.QueryRow("SELECT result FROM flow_execution_records WHERE project=? AND id=?", c.Project, c.Evidence.RunID).Scan(&after); err != nil || string(before) != string(after) {
		t.Fatal("terminal result changed", err)
	}
	late := developmentStageResult(admission.Request, DevelopmentPublish, DevelopmentRefConfirmed, "late-success")
	if _, err := r.Settle(context.Background(), late); err == nil {
		t.Fatal("late success accepted")
	}
	assertConfirmationState(t, r, c)
}

func TestIntegrationConfirmationPreservesPrivateResourceHistory(t *testing.T) {
	r, c := confirmationFixture(t)
	resources := ExecutionResources{WritePaths: []string{"private/workspace"}, EffectKeys: []string{c.Evidence.IntegrationGitTargetKey}}
	if _, err := r.store.db.Exec("INSERT INTO flow_execution_resources(project,run_id,resources) VALUES(?,?,?) ON CONFLICT(project,run_id) DO UPDATE SET resources=excluded.resources", c.Project, c.Evidence.RunID, canonicalJSON(resources)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ConfirmIntegration(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	assertConfirmationState(t, r, c)
	var raw []byte
	if err := r.store.db.QueryRow("SELECT resources FROM flow_execution_resources WHERE project=? AND run_id=?", c.Project, c.Evidence.RunID).Scan(&raw); err != nil || string(raw) != string(canonicalJSON(resources)) {
		t.Fatal("resource history changed", err)
	}
	if runtimeExecutionLive(&r.store.runtime, ExecutionClaim{Project: c.Project, RunID: c.Evidence.RunID}) {
		t.Fatal("confirmation restored ended executor")
	}
}
