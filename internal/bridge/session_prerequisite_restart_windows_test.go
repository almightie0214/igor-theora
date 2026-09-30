//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"reflect"
	"testing"
	"time"
)

func TestPrerequisiteOwnerHandoffRestart(t *testing.T) {
	for _, phase := range []string{"before-block-record", "rejected-design"} {
		t.Run(phase, func(t *testing.T) { testPrerequisiteOwnerRestart(t, phase) })
	}
}

func TestPrerequisiteProductionReceiptTakeover(t *testing.T) {
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	installConflictModel(t, f, flow.ConflictOriginalImplementer)
	bind := installPrerequisiteModel(t, f)
	trigger := `CREATE TRIGGER investigation_fault BEFORE UPDATE OF state ON flow_execution_operations WHEN OLD.operation_id='finalize' AND NEW.state='settled' AND EXISTS(SELECT 1 FROM flow_execution_records r WHERE r.id=OLD.run_id AND r.work_unit LIKE '%/prerequisite-finalize') BEGIN SELECT RAISE(ABORT,'lost prerequisite finalization settlement'); END`
	if _, err := f.server.runtime.database.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := f.server.runtime.database.Exec(`CREATE TRIGGER investigation_result_fault BEFORE INSERT ON flow_work_results WHEN EXISTS(SELECT 1 FROM flow_execution_operations o WHERE o.run_id=NEW.execution_id AND o.state!='settled') BEGIN SELECT RAISE(ABORT,'crash before prerequisite Flow result settlement'); END`); err != nil {
		t.Fatal(err)
	}
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	registerConflictTask(t, f, flow.ConflictOriginalImplementer)
	saved := awaitInvestigationReceipt(t, f, "finalize-receipt")
	finalizationEvidence := prerequisiteTakeoverEvidenceSnapshot(t, f, saved.Run)
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	var nextPeer bytes.Buffer
	api := f.session.API
	api.MaestroSession = &nextPeer
	var err error
	f.server, f.token, err = StartLocalAPI(context.Background(), f.config, api)
	if err != nil {
		t.Fatal(err)
	}
	bind()
	if _, err = f.server.runtime.database.Exec(`DROP TRIGGER investigation_fault`); err != nil {
		t.Fatal(err)
	}
	if _, err = f.server.runtime.database.Exec(`DROP TRIGGER investigation_result_fault`); err != nil {
		t.Fatal(err)
	}
	startProductMaestroPeer(t, nextPeer.Bytes(), prerequisiteTestLog{t})
	f.api(t, "/api/development/wake", localQuery{Project: "project"}, nil)
	waitPrerequisitePublication(t, f)
	assertInvestigationTakeover(t, f, saved)
	assertPrerequisiteTakeoverEvidence(t, f, saved.Run, finalizationEvidence)
}

type prerequisiteTakeoverEvidence struct {
	Receipt    []byte
	SourceRun  string
	AgentRun   string
	LoopResult []byte
	Budget     []byte
	ToolRows   int
}

func prerequisiteTakeoverEvidenceSnapshot(t *testing.T, f *sessionFixture, finalizer string) prerequisiteTakeoverEvidence {
	t.Helper()
	var e prerequisiteTakeoverEvidence
	if err := f.server.runtime.database.QueryRow(`SELECT source_work_execution,source_agent_run,receipt FROM studio_implementation_finalizations WHERE finalization_run=? AND state='completed'`, finalizer).Scan(&e.SourceRun, &e.AgentRun, &e.Receipt); err != nil {
		t.Fatal(err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, e.AgentRun).Scan(&e.LoopResult); err != nil {
		t.Fatal(err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, e.AgentRun).Scan(&e.Budget); err != nil {
		t.Fatal(err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, e.AgentRun).Scan(&e.ToolRows); err != nil || e.ToolRows == 0 {
		t.Fatal("prerequisite Tool receipt missing", e.ToolRows, err)
	}
	return e
}

func assertPrerequisiteTakeoverEvidence(t *testing.T, f *sessionFixture, finalizer string, before prerequisiteTakeoverEvidence) {
	t.Helper()
	after := prerequisiteTakeoverEvidenceSnapshot(t, f, finalizer)
	if after.SourceRun != before.SourceRun || after.AgentRun != before.AgentRun || after.ToolRows != before.ToolRows || !bytes.Equal(after.Receipt, before.Receipt) || !bytes.Equal(after.LoopResult, before.LoopResult) || !reflect.DeepEqual(after.Budget, before.Budget) {
		t.Fatal("prerequisite takeover repeated or rewrote owner effects/accounting", before, after)
	}
	var finalizations, artifacts int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_implementation_finalizations WHERE finalization_run=? AND state='completed'`, finalizer).Scan(&finalizations); err != nil || finalizations != 1 {
		t.Fatal("prerequisite finalization duplicated", finalizations, err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?`, finalizer).Scan(&artifacts); err != nil || artifacts != 1 {
		t.Fatal("prerequisite implementation artifact duplicated", artifacts, err)
	}
}

func testPrerequisiteOwnerRestart(t *testing.T, phase string) {
	t.Helper()
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	installConflictModel(t, f, flow.ConflictOriginalImplementer)
	bind := installPrerequisiteModel(t, f, phase == "rejected-design")
	if _, err := f.server.runtime.database.Exec(prerequisiteRestartTrigger(phase)); err != nil {
		t.Fatal(err)
	}
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	registerConflictTask(t, f, flow.ConflictOriginalImplementer)
	original := waitPrerequisiteRestartBoundary(t, f, phase)
	retained := retainedPrerequisiteResult(t, f, original.ID)
	reopenPrerequisiteProductFixture(t, f, bind)
	waitPrerequisitePublication(t, f)
	if !bytes.Equal(retained, retainedPrerequisiteResult(t, f, original.ID)) {
		t.Fatal("original Studio result/effects/accounting changed on replay")
	}
	items, err := f.server.runtime.root.flow.QueryPrerequisites(context.Background(), "project")
	if err != nil || len(items) != 1 || items[0].Source.Run != original.Admission.Origin.WorkExecution.RunID {
		t.Fatal("source B replaced", items, err)
	}
	assertPrerequisiteDesignRetry(t, f, phase)
	t.Log("normal server restart recovered retained Studio result/Flow state; no manual resume, repeated B effects, new approval, or replacement B workspace")
}

func prerequisiteRestartTrigger(phase string) string {
	if phase == "rejected-design" {
		return `CREATE TRIGGER hold_restart BEFORE UPDATE OF analysis ON flow_investigations WHEN OLD.decision IS NOT NULL AND json_extract(OLD.decision,'$.Action')='revise_plan' BEGIN SELECT RAISE(ABORT,'before investigation replan'); END`
	}
	return `CREATE TRIGGER hold_restart BEFORE INSERT ON flow_prerequisites BEGIN SELECT RAISE(ABORT,'before block record'); END`
}

func reopenPrerequisiteProductFixture(t *testing.T, f *sessionFixture, bind func()) {
	t.Helper()
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	var peer bytes.Buffer
	api := f.session.API
	api.MaestroSession = &peer
	var err error
	f.server, f.token, err = StartLocalAPI(context.Background(), f.config, api)
	if err != nil {
		t.Fatal(err)
	}
	bind()
	if _, err = f.server.runtime.database.Exec(`DROP TRIGGER hold_restart`); err != nil {
		t.Fatal(err)
	}
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
}

func assertPrerequisiteDesignRetry(t *testing.T, f *sessionFixture, phase string) {
	t.Helper()
	if phase != "rejected-design" {
		return
	}
	investigations, err := f.server.runtime.root.flow.QueryInvestigations(context.Background(), "project")
	if err != nil || len(investigations) != 1 || investigations[0].Analysis == nil {
		t.Fatal(investigations, err)
	}
	var attempts int
	if err = f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_execution_records WHERE work_unit LIKE ?`, string(investigations[0].Source.Run)+"/investigation/%").Scan(&attempts); err != nil || attempts != 2 {
		t.Fatal("design was not retried once", attempts, err)
	}
}

func waitPrerequisiteRestartBoundary(t *testing.T, f *sessionFixture, phase string) studio.RunManifest {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(ctx, "project", f.bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		run := state.Units[flow.WorkID(string(f.bundle.Tasks[0].ID)+"-implement")].LatestRun
		if run == "" {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		proof, err := f.server.runtime.agents.store.InspectRepairSource(ctx, "project", run, studio.BudgetSnapshot{})
		if err != nil || !proof.EffectsSettled {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		items, err := f.server.runtime.root.flow.QueryInvestigations(ctx, "project")
		if err != nil {
			t.Fatal(err)
		}
		ready := phase == "before-block-record" && len(items) == 0
		if phase == "rejected-design" {
			ready = len(items) == 1 && items[0].Decision != nil && items[0].Decision.Action == "revise_plan"
		}
		if ready {
			if proof.Budget.Steps == 0 {
				t.Fatal("B did not perform work")
			}
			return proof.Manifest
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("restart boundary not observed")
	return studio.RunManifest{}
}

func retainedPrerequisiteResult(t *testing.T, f *sessionFixture, id studio.AgentRunID) []byte {
	t.Helper()
	var raw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	return raw
}
