//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// Both interruptions abort real writes, never seed successful admission or
// receipts. The second fault is after Studio Admit commits, before the first
// provider reservation, at the ordinary loop owner's first persistence boundary.
func TestProjectWorkspaceAdmittedTakeoverAllowsIndependentWork(t *testing.T) {
	f, other := ownerPermissionFixture(t)
	drainAdmittedWorkspaceSession(f)
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "admitted-workspace-policy", Limits: flow.ExecutionLimits{Concurrency: 1}, Reason: "admitted owner isolation regression"}, nil)
	approveOwnerPermissionTasks(t, f, false)
	installAdmittedWorkspaceFaults(t, f)
	dispatchAdmittedWorkspaceFault(t, f, "crash before workspace result")
	origin := readAdmittedWorkspaceSource(t, f)
	if origin.RunState != "running" || len(origin.Result) != 0 || origin.Operation.State == "settled" {
		t.Fatal("first fault did not retain the running workspace owner", origin)
	}
	reopenAdmittedWorkspaceSession(t, f)
	for _, name := range []string{"admitted_workspace_ack_fault", "admitted_workspace_result_fault"} {
		if _, err := f.server.runtime.database.Exec(`DROP TRIGGER ` + name); err != nil {
			t.Fatal(err)
		}
	}
	dispatchAdmittedWorkspaceFault(t, f, "admitted owner before first call")
	stopped := readAdmittedWorkspaceSource(t, f)
	assertAdmittedWorkspaceTakeover(t, f, origin, stopped)
	before := snapshotAdmittedWorkspace(t, f, stopped)
	if _, err := f.server.runtime.database.Exec(`DROP TRIGGER admitted_workspace_loop_fault`); err != nil {
		t.Fatal(err)
	}
	reopenAdmittedWorkspaceSession(t, f)
	approveOwnerPermissionTasks(t, f, true)
	f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
	finishAdmittedWorkspaceIndependent(t, f, other)
	if after := snapshotAdmittedWorkspace(t, f, stopped); !reflect.DeepEqual(before, after) {
		t.Fatal("independent execution changed the admitted owner's original evidence or protection")
	}
	f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
	if batch, _, err := f.server.development.dispatch(t.Context(), 1); err != nil {
		t.Fatal("duplicate ordinary wake failed on the retained workspace acknowledgement", err)
	} else if batch != nil {
		for _, run := range batch.Runs {
			<-run.Done
		}
	}
	if after := snapshotAdmittedWorkspace(t, f, stopped); !reflect.DeepEqual(before, after) {
		t.Fatal("duplicate wake rewrote admitted source evidence")
	}
	t.Log("real workspace receipt -> lost ACK/result -> owner reopen -> same-Run takeover -> committed Studio admission -> loop write fault before any call -> owner reopen and ordinary project wake; independent authorized model/finalizer progresses, original admission/claim/result/receipt/files/index and holds unchanged")
}

func drainAdmittedWorkspaceSession(f *sessionFixture) {
	f.server.development.cancel()
	<-f.server.development.done
}

func reopenAdmittedWorkspaceSession(t *testing.T, f *sessionFixture) {
	t.Helper()
	setProductRecoveryPause(t, f, true, "pause-admitted-"+readAdmittedWorkspaceSource(t, f).RunState)
	old := f.server.runtime.database
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := old.Ping(); err == nil {
		t.Fatal("original owner database did not close")
	}
	openOwnerPermissionSession(t, f)
	drainAdmittedWorkspaceSession(f)
	setProductRecoveryPause(t, f, false, "unpause-admitted-"+readAdmittedWorkspaceSource(t, f).RunState)
}

func installAdmittedWorkspaceFaults(t *testing.T, f *sessionFixture) {
	t.Helper()
	for _, statement := range []string{
		`CREATE TRIGGER admitted_workspace_ack_fault BEFORE UPDATE OF state ON flow_execution_operations
WHEN OLD.operation_id='workspace' AND NEW.state='settled'
BEGIN SELECT RAISE(ABORT,'lost workspace acknowledgement'); END`,
		`CREATE TRIGGER admitted_workspace_result_fault BEFORE UPDATE OF result ON flow_runs
WHEN EXISTS(SELECT 1 FROM flow_execution_operations o WHERE o.run_id=OLD.id AND o.operation_id='workspace' AND o.state!='settled')
BEGIN SELECT RAISE(ABORT,'crash before workspace result'); END`,
		`CREATE TRIGGER admitted_workspace_loop_fault BEFORE INSERT ON studio_loops
BEGIN SELECT RAISE(ABORT,'admitted owner before first call'); END`,
	} {
		if _, err := f.server.runtime.database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
}

func dispatchAdmittedWorkspaceFault(t *testing.T, f *sessionFixture, message string) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		batch, _, err := f.server.development.dispatch(t.Context(), 1)
		if err != nil {
			t.Fatal("ordinary project admission failed before the intended fault", err)
		}
		if batch == nil || len(batch.Runs) != 1 {
			t.Fatal("ordinary source admission missing", batch)
		}
		result := <-batch.Runs[0].Done
		if result.Err != nil {
			if !strings.Contains(result.Err.Error(), message) {
				t.Fatal("unexpected execution failure", result.Err)
			}
			return
		}
	}
	t.Fatal("production execution did not reach the fault", message)
}

func readAdmittedWorkspaceSource(t *testing.T, f *sessionFixture) flow.ExecutionOperationSource {
	t.Helper()
	run := productStageRun(t, f, flow.DevelopmentImplement)
	source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", run, "workspace")
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func assertAdmittedWorkspaceTakeover(t *testing.T, f *sessionFixture, origin, source flow.ExecutionOperationSource) {
	t.Helper()
	if !reflect.DeepEqual(source.Request, origin.Request) || source.CurrentEpoch <= origin.CurrentEpoch || source.CurrentClaimToken == origin.CurrentClaimToken || source.RunState != "suspended" || source.Operation.State != "settled" {
		t.Fatal("real takeover did not retain separate original and stopped claims", source)
	}
	manifest, err := f.server.runtime.agents.store.NodeRunManifest(t.Context(), "project", source.Request.RunID)
	if err != nil || manifest.Admission.Origin.NodeRun.Epoch != source.CurrentEpoch || manifest.Admission.Origin.NodeRun.ClaimToken != source.CurrentClaimToken {
		t.Fatal("second fault did not follow committed current Studio admission", err)
	}
	var result flow.SettleCommand
	if json.Unmarshal(source.Result, &result) != nil || result.Class != "effect_unknown" || result.EffectState != "unknown" {
		t.Fatal("real admitted failure did not preserve its uncertain result")
	}
	var acknowledgement, claim int64
	err = f.server.runtime.database.QueryRow(`SELECT
(SELECT min(sequence) FROM flow_events WHERE run_id=? AND command_id=?),
(SELECT min(sequence) FROM flow_events WHERE run_id=? AND json_extract(evidence,'$.Request.Epoch')=?)`, source.Request.RunID, "workspace-operation-"+source.Request.RunID, source.Request.RunID, source.CurrentEpoch).Scan(&acknowledgement, &claim)
	if err != nil || acknowledgement >= claim {
		t.Fatal("original owner acknowledgement did not precede the takeover claim", acknowledgement, claim, err)
	}
}

type admittedWorkspaceEvidence struct {
	Source flow.ExecutionOperationSource
	Rows   [][]byte
	Files  map[string][]byte
	Refs   string
}

func snapshotAdmittedWorkspace(t *testing.T, f *sessionFixture, original flow.ExecutionOperationSource) admittedWorkspaceEvidence {
	t.Helper()
	source := readAdmittedWorkspaceSource(t, f)
	source.RuntimeEpoch = 0
	if source.Request.RunID != original.Request.RunID {
		t.Fatal("original admitted Run was replaced")
	}
	m, err := f.server.runtime.agents.store.NodeRunManifest(t.Context(), "project", source.Request.RunID)
	if err != nil {
		t.Fatal(err)
	}
	w, err := f.server.runtime.agents.store.WorkSessionWorkspace(t.Context(), m)
	if err != nil {
		t.Fatal(err)
	}
	e := admittedWorkspaceEvidence{Source: source, Files: productGitOwnerFiles(t, filepath.Dir(w.Path), filepath.Join(w.GitDir, "index"), filepath.Join(w.GitDir, "HEAD")), Refs: developmentGit(t, w.GitRepository, "for-each-ref", "--format=%(refname) %(objectname)")}
	e.Rows = admittedWorkspaceRows(t, f, source.Request.RunID)
	var calls, loops, artifacts, continuations int
	err = f.server.runtime.database.QueryRow(`SELECT
(SELECT count(*) FROM flow_call_reservations WHERE run_id=?),
(SELECT count(*) FROM studio_loops WHERE run_id=?),
(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?),
(SELECT count(*) FROM flow_receipts WHERE command_id=?)`, source.Request.RunID, m.ID, source.Request.RunID, "workspace-recovered-"+source.Request.RunID).Scan(&calls, &loops, &artifacts, &continuations)
	if err != nil || calls+loops+artifacts+continuations != 0 {
		t.Fatal("admitted source executed or gained a workspace-only continuation", calls, loops, artifacts, continuations, err)
	}
	return e
}

func admittedWorkspaceRows(t *testing.T, f *sessionFixture, run string) [][]byte {
	t.Helper()
	queries := []string{
		`SELECT claim FROM flow_execution_operations WHERE run_id=? AND operation_id='workspace'`,
		`SELECT admission FROM studio_runs WHERE node_run=?`,
		`SELECT result_identity FROM flow_receipts WHERE command_id='workspace-operation-'||?`,
		`SELECT receipt_digest FROM flow_execution_operation_confirmations WHERE run_id=? AND operation_id='workspace'`,
		`SELECT resources FROM flow_execution_resources WHERE run_id=?`,
		`SELECT json_array(epoch,claim_token,state) FROM flow_slots WHERE run_id=? AND state='quarantined'`,
	}
	rows := make([][]byte, len(queries))
	for i, query := range queries {
		if err := f.server.runtime.database.QueryRow(query, run).Scan(&rows[i]); err != nil {
			t.Fatal("original owner evidence or protection missing", i, err)
		}
	}
	return rows
}

func finishAdmittedWorkspaceIndependent(t *testing.T, f *sessionFixture, other flow.GoalBundle) {
	t.Helper()
	for i := 0; i < 4; i++ {
		batch, _, err := f.server.development.dispatch(t.Context(), 1)
		if err != nil {
			t.Fatal("admitted workspace recovery blocked independent project admission", err)
		}
		if batch == nil || len(batch.Runs) != 1 || batch.Runs[0].Request.Goal != other.ID {
			t.Fatal("expected normal independent Task admission", batch)
		}
		run := batch.Runs[0]
		result := <-run.Done
		if result.Err != nil {
			t.Fatal("independent execution failed", result.Err)
		}
		if run.Request.Node == flow.NodeID(string(other.Tasks[0].ID)+"-finalize_implementation") {
			waitOwnerPermissionIndependent(t, f, other)
			return
		}
	}
	t.Fatal("independent model/finalizer did not complete")
}
