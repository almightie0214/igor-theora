//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// TestConflictProductionReceiptTakeover exercises the mandatory owner-receipt
// boundary through the production session wake path. The Fix finalizer's Studio
// receipt becomes durable, Flow crashes before recording that owner receipt as a
// settled operation/result, then a new server epoch must take over the same Run.
func TestConflictProductionReceiptTakeover(t *testing.T) {
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	bindModel := installConflictModel(t, f, flow.ConflictOriginalImplementer)
	installConflictFinalizationFault(t, f)
	maestroDir := t.TempDir()
	_, stopMaestro := startProductMaestroPeerAt(t, peer.Bytes(), maestroDir, prerequisiteTestLog{t})
	registerConflictTask(t, f, flow.ConflictOriginalImplementer)
	source := waitSessionConflict(t, f)
	saved := awaitInvestigationReceipt(t, f, "finalize-receipt")
	before := conflictTakeoverEvidenceSnapshot(t, f, saved.Run)
	if before.FlowArtifacts != 0 {
		t.Fatal("Flow artifact existed before owner receipt reconciliation", before.FlowArtifacts)
	}

	// Remove the injected one-shot settlement faults while the crashed runtime is
	// still stopped at the durable owner-receipt boundary. StartLocalAPI launches
	// the replacement development session immediately, so dropping these only
	// after reopen can race with pre-admission reconciliation and fault the same
	// stored receipt a second time instead of exercising takeover.
	for _, trigger := range []string{"conflict_finalize_fault", "conflict_result_fault"} {
		if _, err := f.server.runtime.database.Exec(`DROP TRIGGER ` + trigger); err != nil {
			t.Fatal(err)
		}
	}
	stopMaestro()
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
	bindModel()
	_, stopNextMaestro := startProductMaestroPeerAt(t, nextPeer.Bytes(), maestroDir, prerequisiteTestLog{t})
	t.Cleanup(stopNextMaestro)
	f.api(t, "/api/development/wake", localQuery{Project: "project"}, nil)
	waitConflictPublication(t, f, source)

	assertInvestigationTakeover(t, f, saved)
	assertConflictTakeoverEvidence(t, f, saved.Run, before)
	assertSessionConflictResult(t, f, source, flow.ConflictOriginalImplementer)
	var confirmations int
	if err = f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_integration_settlements WHERE outcome='ref_confirmed'`).Scan(&confirmations); err != nil || confirmations != 1 {
		t.Fatal("publication confirmation duplicated", confirmations, err)
	}
}

func installConflictFinalizationFault(t *testing.T, f *sessionFixture) {
	t.Helper()
	trigger := `CREATE TRIGGER conflict_finalize_fault BEFORE UPDATE OF state ON flow_execution_operations
WHEN OLD.operation_id='finalize' AND NEW.state='settled'
AND EXISTS(SELECT 1 FROM flow_execution_records r WHERE r.id=OLD.run_id AND r.work_unit LIKE '%/finalize_implementation')
BEGIN SELECT RAISE(ABORT,'lost conflict finalization settlement'); END`
	if _, err := f.server.runtime.database.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	result := `CREATE TRIGGER conflict_result_fault BEFORE INSERT ON flow_work_results
WHEN EXISTS(SELECT 1 FROM flow_executions e WHERE e.project=NEW.project AND e.id=NEW.execution_id AND e.work_unit LIKE '%/finalize_implementation')
AND EXISTS(SELECT 1 FROM flow_execution_operations o WHERE o.run_id=NEW.execution_id AND o.state!='settled')
BEGIN SELECT RAISE(ABORT,'crash before conflict Flow result settlement'); END`
	if _, err := f.server.runtime.database.Exec(result); err != nil {
		t.Fatal(err)
	}
}

type conflictTakeoverEvidence struct {
	Receipt                                       []byte
	SourceRun, AgentRun                           string
	LoopResult, Budget                            []byte
	ModelIntents, ToolRows                        int
	ProcessRows, Finalizations                    int
	FlowArtifacts                                 int
	Reference                                     studio.ImplementationReference
	Implementation                                studio.ImplementationArtifact
	RetentionObject, RetentionRefs, WorkspaceHead string
}

func conflictTakeoverEvidenceSnapshot(t *testing.T, f *sessionFixture, finalizer string) conflictTakeoverEvidence {
	t.Helper()
	var e conflictTakeoverEvidence
	receipt := loadConflictFinalizationReceipt(t, f, finalizer, &e)
	e.Reference = receipt.Reference
	loadConflictAgentEvidence(t, f, &e)
	loadConflictFinalizationCounts(t, f, finalizer, &e)
	loadConflictGitEvidence(t, f, &e)
	return e
}

func loadConflictFinalizationReceipt(t *testing.T, f *sessionFixture, finalizer string, e *conflictTakeoverEvidence) studio.ImplementationFinalizationReceipt {
	t.Helper()
	if err := f.server.runtime.database.QueryRow(`SELECT source_work_execution,source_agent_run,receipt FROM studio_implementation_finalizations WHERE finalization_run=? AND state='completed'`, finalizer).Scan(&e.SourceRun, &e.AgentRun, &e.Receipt); err != nil {
		t.Fatal(err)
	}
	var receipt studio.ImplementationFinalizationReceipt
	if json.Unmarshal(e.Receipt, &receipt) != nil || receipt.FinalizationRun != finalizer || string(receipt.SourceAgentRun) != e.AgentRun || receipt.SourceExecution != e.SourceRun {
		t.Fatal("invalid conflict finalization receipt", receipt)
	}
	return receipt
}

func loadConflictFinalizationCounts(t *testing.T, f *sessionFixture, finalizer string, e *conflictTakeoverEvidence) {
	t.Helper()
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_implementation_finalizations WHERE finalization_run=? AND state='completed'`, finalizer).Scan(&e.Finalizations); err != nil {
		t.Fatal(err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?`, finalizer).Scan(&e.FlowArtifacts); err != nil {
		t.Fatal(err)
	}
}

func loadConflictAgentEvidence(t *testing.T, f *sessionFixture, e *conflictTakeoverEvidence) {
	t.Helper()
	if err := f.server.runtime.database.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, e.AgentRun).Scan(&e.LoopResult); err != nil {
		t.Fatal(err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, e.AgentRun).Scan(&e.Budget); err != nil {
		t.Fatal(err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_http_intents WHERE json_extract(owner,'$.Studio.AgentRun')=?`, e.AgentRun).Scan(&e.ModelIntents); err != nil || e.ModelIntents == 0 {
		t.Fatal("conflict Fix model receipt missing", e.ModelIntents, err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, e.AgentRun).Scan(&e.ToolRows); err != nil || e.ToolRows == 0 {
		t.Fatal("conflict Fix Tool receipt missing", e.ToolRows, err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_process_calls WHERE run_id=?`, e.AgentRun).Scan(&e.ProcessRows); err != nil {
		t.Fatal(err)
	}
}

func loadConflictGitEvidence(t *testing.T, f *sessionFixture, e *conflictTakeoverEvidence) {
	t.Helper()
	repo := f.session.API.Development.GitRepository
	var err error
	e.Implementation, err = studio.ReadImplementation(t.Context(), repo, e.Reference)
	if err != nil {
		t.Fatal(err)
	}
	retention := fmt.Sprintf("refs/studio/implementations/%x", e.Reference.Digest)
	e.RetentionObject = developmentGit(t, repo, "rev-parse", "--verify", retention)
	e.RetentionRefs = developmentGit(t, repo, "for-each-ref", "--format=%(refname) %(objectname)", "refs/studio/implementations/")
	manifest, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", e.SourceRun)
	if err != nil {
		t.Fatal(err)
	}
	e.WorkspaceHead = developmentGit(t, manifest.Admission.Execution.Workspace, "rev-parse", "HEAD")
	if e.RetentionObject != e.Reference.Object || e.Implementation.Commit == "" {
		t.Fatal("conflict implementation retention mismatch", e.Reference, e.RetentionObject)
	}
}

func assertConflictTakeoverEvidence(t *testing.T, f *sessionFixture, finalizer string, before conflictTakeoverEvidence) {
	t.Helper()
	after := conflictTakeoverEvidenceSnapshot(t, f, finalizer)
	assertConflictTakeoverAgentEvidence(t, before, after)
	assertConflictTakeoverGitEvidence(t, before, after)
	if after.Finalizations != 1 || after.FlowArtifacts != 1 {
		t.Fatal("conflict finalization or Flow Artifact duplicated", after.Finalizations, after.FlowArtifacts)
	}
}

func assertConflictTakeoverAgentEvidence(t *testing.T, before, after conflictTakeoverEvidence) {
	t.Helper()
	if after.SourceRun != before.SourceRun || after.AgentRun != before.AgentRun ||
		after.ModelIntents != before.ModelIntents || after.ToolRows != before.ToolRows || after.ProcessRows != before.ProcessRows ||
		!bytes.Equal(after.Receipt, before.Receipt) || !bytes.Equal(after.LoopResult, before.LoopResult) || !bytes.Equal(after.Budget, before.Budget) {
		t.Fatal("conflict takeover repeated or rewrote model/Tool/Git/usage evidence", before, after)
	}
}

func assertConflictTakeoverGitEvidence(t *testing.T, before, after conflictTakeoverEvidence) {
	t.Helper()
	if after.Reference != before.Reference || !reflect.DeepEqual(after.Implementation, before.Implementation) ||
		after.RetentionObject != before.RetentionObject || after.RetentionRefs != before.RetentionRefs ||
		after.WorkspaceHead != before.WorkspaceHead {
		t.Fatal("conflict takeover repeated or rewrote model/Tool/Git/usage evidence", before, after)
	}
}
