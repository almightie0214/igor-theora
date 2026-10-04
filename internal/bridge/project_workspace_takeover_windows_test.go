//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectWorkspaceProductionReceiptTakeover(t *testing.T) {
	f := productPipelineFixture(t)
	for _, fault := range []string{
		`CREATE TRIGGER workspace_owner_fault BEFORE UPDATE OF state ON flow_execution_operations
WHEN OLD.operation_id='workspace' AND NEW.state='settled'
BEGIN SELECT RAISE(ABORT,'lost workspace owner receipt settlement'); END`,
		`CREATE TRIGGER workspace_result_fault BEFORE INSERT ON flow_work_results
WHEN EXISTS(SELECT 1 FROM flow_execution_operations o WHERE o.run_id=NEW.execution_id AND o.operation_id='workspace' AND o.state!='settled')
BEGIN SELECT RAISE(ABORT,'crash before workspace Flow result'); END`,
	} {
		if _, err := f.server.runtime.database.Exec(fault); err != nil {
			t.Fatal(err)
		}
	}
	registerGateRecoveryTask(t, f)
	source, command, before := waitProductWorkspaceReceipt(t, f)
	if source.RunState != "running" || len(source.Result) != 0 || before.AdmissionPresent {
		t.Fatal("workspace crash passed the intended pre-model boundary", source, before)
	}
	path := filepath.Join(filepath.Dir(before.Receipt.Path), "receipt.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	setProductRecoveryPause(t, f, true, "pause-workspace-recovery")
	if err = f.server.Close(); err != nil {
		t.Fatal(err)
	}
	// Remove only the injected faults while stopped. The official pause keeps
	// startup from admitting a model before its fixture transport is rebound.
	database, err := openDatabase(t.Context(), filepath.Join(f.config.DataDir, "bridge.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	for _, fault := range []string{"workspace_owner_fault", "workspace_result_fault"} {
		if _, err = database.Exec(`DROP TRIGGER ` + fault); err != nil {
			t.Fatal(err)
		}
	}
	if err = database.Close(); err != nil {
		t.Fatal(err)
	}
	reopenProductGateFixture(t, f)
	setProductRecoveryPause(t, f, false, "continue-workspace-recovery")
	f.api(t, "/api/development/wake", localQuery{Project: "project"}, nil)
	awaitWorkspaceReplacement(t, f, source.Request)
	waitProductCompletion(t, f, f.bundle)
	assertWorkspaceTakeover(t, f, source, command, before, raw)
}

func assertWorkspaceTakeover(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource, command studio.WorkspaceOperationCommand, before studio.WorkspaceOperationObservation, raw []byte) {
	t.Helper()
	q := source.Request
	after, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, "workspace")
	if err != nil || after.RunState == "running" || !hasReplacementExecution(t, f.server.runtime.database, q) || after.Operation.State != "settled" || !reflect.DeepEqual(after.Request, q) {
		t.Fatal("workspace owner receipt or replacement identity did not converge", after, err)
	}
	if productStageRun(t, f, flow.DevelopmentImplement) == q.RunID {
		t.Fatal("workspace recovery reused the ended Implement execution")
	}
	retained, err := os.ReadFile(filepath.Join(filepath.Dir(before.Receipt.Path), "receipt.json"))
	if err != nil || !bytes.Equal(raw, retained) {
		t.Fatal("takeover replaced the original allocation receipt", err)
	}
	observed, err := f.server.runtime.agents.store.ObserveWorkspaceOperation(t.Context(), command)
	if err != nil || observed.Receipt == nil || *observed.Receipt != *before.Receipt || observed.AdmissionPresent {
		t.Fatal("original pre-admission execution gained a model admission", observed, err)
	}
	assertWorkspaceTakeoverAccounting(t, f, after)
}

func waitProductWorkspaceReceipt(t *testing.T, f *sessionFixture) (flow.ExecutionOperationSource, studio.WorkspaceOperationCommand, studio.WorkspaceOperationObservation) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		run := productStageRun(t, f, flow.DevelopmentImplement)
		if run != "" {
			source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", run, "workspace")
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				t.Fatal(err)
			}
			if err == nil && f.server.development.observe().Active == 0 {
				binding, err := f.server.development.operationBinding(t.Context(), source)
				if err != nil {
					t.Fatal(err)
				}
				command, err := f.server.runtime.agents.workspaceOperationCommand(t.Context(), source, binding)
				if err != nil {
					t.Fatal(err)
				}
				observed, err := f.server.runtime.agents.store.ObserveWorkspaceOperation(t.Context(), command)
				if err != nil {
					t.Fatal(err)
				}
				if observed.State == studio.WorkspaceOperationCompleted {
					return source, command, observed
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	t.Fatal("workspace owner receipt boundary was not reached")
	return flow.ExecutionOperationSource{}, studio.WorkspaceOperationCommand{}, studio.WorkspaceOperationObservation{}
}

func assertWorkspaceTakeoverAccounting(t *testing.T, f *sessionFixture, source flow.ExecutionOperationSource) {
	t.Helper()
	q := source.Request
	var confirmation, claim int64
	if err := f.server.runtime.database.QueryRow(`SELECT min(sequence) FROM flow_events WHERE run_id=? AND command_id=?`, q.RunID, "workspace-operation-"+q.RunID).Scan(&confirmation); err != nil {
		t.Fatal(err)
	}
	if err := f.server.runtime.database.QueryRow(`SELECT min(sequence) FROM flow_events WHERE run_id=? AND json_extract(evidence,'$.Request.RunID')=?`, q.RunID, q.RunID).Scan(&claim); err != nil || confirmation <= claim {
		t.Fatal("workspace receipt preceded its original execution", confirmation, claim, err)
	}
	assertWorkspaceOriginalUnadmitted(t, f, q)
	current := productStageRun(t, f, flow.DevelopmentImplement)
	manifest, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), string(q.Project), current)
	if err != nil {
		t.Fatal(err)
	}
	var artifacts, calls, tools int
	if err = f.server.runtime.database.QueryRow(`SELECT
(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?),
(SELECT count(*) FROM studio_http_intents WHERE json_extract(owner,'$.Studio.AgentRun')=?),
(SELECT count(*) FROM studio_tool_calls WHERE run_id=?)`, current, manifest.ID, manifest.ID).Scan(&artifacts, &calls, &tools); err != nil || artifacts != 1 || calls < 2 || tools != 1 {
		t.Fatal("workspace takeover repeated model/Tool or Flow Artifact", artifacts, calls, tools, err)
	}
	var budget []byte
	if err = f.server.runtime.database.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, manifest.ID).Scan(&budget); err != nil || !json.Valid(budget) {
		t.Fatal("retained usage is missing", err)
	}
	f.api(t, "/api/development/wake", localQuery{Project: "project"}, nil)
	var after []byte
	if err = f.server.runtime.database.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, manifest.ID).Scan(&after); err != nil || !bytes.Equal(budget, after) {
		t.Fatal("duplicate wake rewrote cumulative usage", err)
	}
}

func awaitWorkspaceReplacement(t *testing.T, f *sessionFixture, old flow.ExecutionRequest) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if hasReplacementExecution(t, f.server.runtime.database, old) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("workspace owner recovery did not admit a new execution", f.server.development.observe())
}

func assertWorkspaceOriginalUnadmitted(t *testing.T, f *sessionFixture, q flow.ExecutionRequest) {
	t.Helper()
	var originalArtifacts int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?`, q.RunID).Scan(&originalArtifacts); err != nil || originalArtifacts != 0 {
		t.Fatal("late workspace receipt changed the original producer", originalArtifacts, err)
	}
	if _, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), string(q.Project), q.RunID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("pre-admission original execution gained a manifest", err)
	}
}
