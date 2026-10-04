//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// This regression exercises the ordinary authored Task,
// native process, public Stop and typed Bridge Start path. Historical state
// injection is confined to this isolated test database, after the writer ends.
func TestStoppedProcessOfficialStartUsesCheckpointInNewExecution(t *testing.T) {
	for _, mode := range []string{"waiting", "historical", "retried"} {
		t.Run(mode, func(t *testing.T) {
			historical := mode == "historical"
			f, _ := ownerPermissionFixture(t)
			requests := make(chan []byte, 2)
			release := make(chan struct{})
			var observed atomic.Int32
			next := func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				n := observed.Add(1)
				if n <= 2 {
					requests <- append([]byte(nil), raw...)
				}
				if n == 2 {
					<-release
				}
				if n == 1 {
					arguments, _ := json.Marshal(map[string]any{"executable": filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "args": []string{"/d", "/c", "echo implemented>continuation.txt"}})
					fmt.Fprint(w, developmentStream("", "process_run", string(arguments)))
					return
				}
				r.Body = io.NopCloser(bytes.NewReader(raw))
				f.model(w, r)
			}
			if mode == "retried" {
				installStoppedRetryProcessModel(t, f, next)
			} else {
				installBlockingProcessModel(t, f, next)
			}
			t.Cleanup(func() { close(release) })
			approveOwnerPermissionTasks(t, f, false)
			manifest := waitBlockingProcessStart(t, f)
			if mode == "retried" {
				assertStoppedRetryPrefix(t, f, manifest)
			}
			if err := os.WriteFile(filepath.Join(manifest.Admission.Execution.Workspace, "preserved-user.txt"), []byte("original user work\n"), 0600); err != nil {
				t.Fatal(err)
			}
			operation := activeProcessOperation(t, f, manifest)
			target := flow.ExecutionTarget{Project: "project", Goal: f.bundle.ID, Task: f.bundle.Tasks[0].ID}
			f.api(t, "/api/execution/control/stop", localExecutionStopCommand{Project: target.Project, Kind: flow.TargetTask, Goal: target.Goal, Task: target.Task, CommandID: "stop-original-process", Reason: "retain original interrupted work"}, nil)
			source := unknownProcessSource(t, f, manifest, operation)
			state, terminal, effect := waitStoppedOriginal(t, f, manifest)
			t.Logf("stopped source: run=%s loop=%s terminal=%t run_state=%s effect=%s writer_ended=%t receipt=%x", manifest.ID, state, terminal, source.RunState, effect.Status, effect.LocalWriterEnded, effect.ReceiptDigest)
			if historical {
				if _, err := f.server.runtime.database.Exec(`UPDATE studio_loops SET state='executing' WHERE run_id=? AND result IS NULL`, manifest.ID); err != nil {
					t.Fatal(err)
				}
			} else if state != "waiting" || terminal {
				t.Fatalf("new Stop did not save nonterminal waiting loop: %s terminal=%t", state, terminal)
			}
			q := manifest.Admission.Origin.WorkExecution
			evidence, queryErr := f.server.runtime.agents.store.QueryWorkRecovery(t.Context(), studio.WorkRecoveryBinding{Project: q.Project, Goal: q.Goal, Task: q.Task, SourceWorkUnit: q.WorkUnit, SourceRun: q.RunID, Sources: []studio.WorkRecoverySource{{WorkUnit: q.WorkUnit, Runs: []string{q.RunID}}}})
			t.Logf("Studio recovery: fresh_eligible=%t accounting_observed=%t blocker=%s err=%v", evidence.FreshEligible, evidence.AccountingObserved, evidence.Blocker, queryErr)
			command := sessionStartCommand(t, f.server, target, "resume-ended-original-process")
			workspace, err := studio.ReadWorktreeReceipt(t.Context(), manifest.Admission.Execution.Workspace)
			if err != nil {
				t.Fatal(err)
			}
			checkpoint, err := studio.ReadWorkflowPreservation(t.Context(), workspace, q.WorkflowRun, q.ContextKey, "snapshot-"+q.RunID)
			if err != nil {
				t.Fatal(err)
			}
			command.Checkpoints = []flow.ExecutionStartCheckpoint{{Goal: target.Goal, Task: target.Task, Reference: checkpoint.Reference}}
			var retainedBudget []byte
			if err := f.server.runtime.database.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, manifest.ID).Scan(&retainedBudget); err != nil {
				t.Fatal(err)
			}
			receipt, err := startStoppedConcurrentReplay(t, f, command)
			if effect := stoppedProcessEffect(t, f, manifest); effect.Status != studio.ToolEffectUnknown {
				t.Fatal("original process unknown changed", effect.Status)
			}
			if err != nil {
				t.Fatalf("official checkpoint Start failed: %+v %v", receipt, err)
			}
			assertStoppedProcessContinuation(t, f, manifest, source, effect, requests)
			assertStoppedBudgetPreserved(t, f, manifest, retainedBudget)
		})
	}
}

func waitStoppedOriginal(t *testing.T, f *sessionFixture, manifest studio.RunManifest) (string, bool, studio.ToolEffect) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	var state string
	var terminal bool
	for time.Now().Before(deadline) {
		if err := f.server.runtime.database.QueryRow(`SELECT state,result IS NOT NULL FROM studio_loops WHERE run_id=?`, manifest.ID).Scan(&state, &terminal); err != nil {
			t.Fatal(err)
		}
		if f.server.development.observe().Active == 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	effect := stoppedProcessEffect(t, f, manifest)
	if effect.Status != studio.ToolEffectUnknown || !effect.LocalWriterEnded {
		t.Fatal("fixture requires actual ended-local-process unknown receipt", effect)
	}
	return state, terminal, effect
}

func assertStoppedProcessContinuation(t *testing.T, f *sessionFixture, original studio.RunManifest, before flow.ExecutionOperationSource, effect studio.ToolEffect, requests <-chan []byte) {
	t.Helper()
	first := stoppedSuccessorRequest(t, f, requests)
	if len(first) == 0 {
		t.Fatal("new model request missing")
	}
	_ = stoppedSuccessorRequest(t, f, requests) // The preceding process_run has completed.
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", f.bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	q := original.Admission.Origin.WorkExecution
	var nextRun string
	for _, binding := range state.Snapshot.Bundle.Tasks[0].Workflow.Development.Units {
		if binding.Stage == flow.DevelopmentImplement && !binding.Retired {
			nextRun = state.Units[binding.ID].LatestRun
		}
	}
	next, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", nextRun)
	if err != nil || next.ID == original.ID || next.Admission.Session == original.Admission.Session || next.Admission.Execution.Workspace == original.Admission.Execution.Workspace {
		t.Fatal("new Start reused original execution", err)
	}
	if next.Admission.Origin.WorkExecution.WorkflowRun == q.WorkflowRun || next.Admission.Budget.PreviousRun != "" {
		t.Fatal("new Start inherited workflow or usage")
	}
	assertStoppedSuccessorWrite(t, next)
	assertStoppedOriginalPreserved(t, f, original, before, effect)
	assertStoppedSuccessorAvailable(t, f, next, before.Operation.Key)
	t.Log("new Start used checkpoint content with a fresh Session/workspace and process; original unknown outcome remains")
}

func assertStoppedSuccessorWrite(t *testing.T, next studio.RunManifest) {
	t.Helper()
	if data, err := os.ReadFile(filepath.Join(next.Admission.Execution.Workspace, "preserved-user.txt")); err != nil || string(data) != "original user work\n" {
		t.Fatal("original workspace content lost", err)
	}
	files, err := filepath.Glob(filepath.Join(next.Admission.Execution.Workspace, "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	written := false
	for _, path := range files {
		data, _ := os.ReadFile(path)
		written = written || strings.TrimSpace(string(data)) == "implemented"
	}
	if !written {
		t.Fatal("successor process_run did not persist")
	}
}

func assertStoppedBudgetPreserved(t *testing.T, f *sessionFixture, original studio.RunManifest, before []byte) {
	t.Helper()
	var raw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, original.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, before) {
		t.Fatal("new Start changed original cumulative usage")
	}
}

func assertStoppedOriginalPreserved(t *testing.T, f *sessionFixture, original studio.RunManifest, before flow.ExecutionOperationSource, effect studio.ToolEffect) {
	t.Helper()
	q := original.Admission.Origin.WorkExecution
	var runs int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_runs WHERE project=? AND json_extract(admission,'$.Origin.WorkExecution.WorkUnit')=?`, q.Project, q.WorkUnit).Scan(&runs); err != nil || runs != 1 {
		t.Fatal("Start dispatched the old WorkUnit", runs, err)
	}
	after, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", q.RunID, before.Operation.ID)
	if err != nil || !bytes.Equal(before.Result, after.Result) || before.ResultDigest != after.ResultDigest || after.Operation.State != "unknown" {
		t.Fatal("original Flow outcome changed", err)
	}
	if after := stoppedProcessEffect(t, f, original); !reflect.DeepEqual(after, effect) {
		t.Fatal("original receipt changed", after)
	}
}

func stoppedProcessEffect(t *testing.T, f *sessionFixture, m studio.RunManifest) studio.ToolEffect {
	t.Helper()
	effects, err := f.server.runtime.agents.store.ToolEffects(t.Context(), m.Admission.Lane, m.ID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	var processes []studio.ToolEffect
	for _, effect := range effects {
		if effect.Kind == "process" {
			processes = append(processes, effect)
		} else if effect.Status != "succeeded" {
			t.Fatal("prefix Tool not settled", effect)
		}
	}
	if len(processes) != 1 {
		t.Fatal("expected one original process", processes)
	}
	return processes[0]
}

func assertStoppedSuccessorAvailable(t *testing.T, f *sessionFixture, next studio.RunManifest, key string) {
	t.Helper()
	var operation string
	if err := f.server.runtime.database.QueryRow(`SELECT operation_id FROM flow_execution_operations WHERE project=? AND run_id=? AND operation_id LIKE 'process-%' AND state='settled' ORDER BY operation_id LIMIT 1`, "project", next.Admission.Origin.WorkExecution.RunID).Scan(&operation); err != nil {
		t.Fatal("no actual settled successor process operation", err)
	}
	if !strings.HasPrefix(operation, "process-"+string(next.ID)+"-") {
		t.Fatal("process operation owner mismatch", operation)
	}
	current, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", next.Admission.Origin.WorkExecution.RunID, operation)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"process-successor-probe", "gate"} {
		ok, err := f.server.runtime.root.flow.ReserveExecutionOperation(t.Context(), current.Request, id, key)
		if !ok || err != nil {
			t.Fatal("released writer retained process fence", id, ok, err)
		}
		if err := f.server.runtime.root.flow.SettleExecutionOperation(t.Context(), current.Request, id, true); err != nil {
			t.Fatal(err)
		}
	}
}

func stoppedSuccessorRequest(t *testing.T, f *sessionFixture, requests <-chan []byte) []byte {
	t.Helper()
	select {
	case raw := <-requests:
		return raw
	case <-time.After(20 * time.Second):
		logProductCompletionDiagnostics(t, f, f.bundle)
		t.Fatal("successor request did not arrive")
	}
	return nil
}
