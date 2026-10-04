//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckpointStartOfficialNewExecution(t *testing.T) {
	f, _ := ownerPermissionFixture(t)
	installBlockingProcessModel(t, f)
	target := flow.ExecutionTarget{Project: "project", Goal: f.bundle.ID, Task: f.bundle.Tasks[0].ID}
	command := sessionStartCommand(t, f.server, target, "checkpoint-start-A")
	receipt := checkpointStartAPI(t, f, command)
	if len(receipt.Workflows) != 1 || receipt.Workflows[0].StartCommit == "" {
		t.Fatalf("official Start did not freeze its initial commit: %+v", receipt.Workflows)
	}
	manifest := waitBlockingProcessStart(t, f)
	workspace, err := studio.ReadWorktreeReceipt(t.Context(), manifest.Admission.Execution.Workspace)
	if err != nil || workspace.BaseCommit != receipt.Workflows[0].StartCommit {
		t.Fatal("workspace does not use accepted commit", workspace.BaseCommit, err)
	}
}

func TestCheckpointStartOfficialRepeatedStops(t *testing.T) {
	f, _ := ownerPermissionFixture(t)
	installCheckpointBudgetModel(t, f)
	target := flow.ExecutionTarget{Project: "project", Goal: f.bundle.ID, Task: f.bundle.Tasks[0].ID}
	var previous checkpointRunSnapshot
	for i := 0; i < 3; i++ {
		command := sessionStartCommand(t, f.server, target, fmt.Sprintf("checkpoint-cycle-%d", i))
		marker := fmt.Sprintf("process-%d.txt", i+1)
		if i > 0 {
			command.Checkpoints = []flow.ExecutionStartCheckpoint{{Goal: target.Goal, Task: target.Task, Reference: previous.checkpoint.Reference}}
		}
		receipt := checkpointStartAPI(t, f, command)
		if len(receipt.Workflows) != 1 {
			t.Fatal(receipt)
		}
		current := waitCheckpointProcess(t, f, receipt.Workflows[0].WorkflowRun, marker)
		workspace, err := studio.ReadWorktreeReceipt(t.Context(), current.Admission.Execution.Workspace)
		if err != nil {
			t.Fatal(err)
		}
		assertCheckpointExecution(t, f, current, workspace, receipt.Workflows[0].StartCommit, previous)
		if replay := checkpointStartAPI(t, f, command); !reflect.DeepEqual(receipt, replay) {
			t.Fatal("replay changed receipt")
		}
		stopped := stopCheckpointExecution(t, f, current, workspace, command, i)
		assertFreshCheckpointBudget(t, stopped, previous)
		previous = stopped
	}
}

func installCheckpointBudgetModel(t *testing.T, f *sessionFixture) {
	t.Helper()
	var issued atomic.Int32
	model := httptest.NewServer(projectBudgetModel(t, func(w http.ResponseWriter, r *http.Request) {
		n := issued.Add(1)
		if n%2 == 1 {
			fmt.Fprint(w, developmentStreamID("", "workspace_read", `{"path":"source.txt"}`, "read-before-process"))
			return
		}
		args, _ := json.Marshal(map[string]any{"executable": filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "args": []string{"/d", "/c", fmt.Sprintf("echo started>process-%d.txt & %%SystemRoot%%\\System32\\ping.exe -n 120 127.0.0.1 >nul", n/2)}})
		fmt.Fprint(w, developmentStream("", "process_run", string(args)))
	}, nil))
	t.Cleanup(model.Close)
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
}

type checkpointRunSnapshot struct {
	manifest      studio.RunManifest
	workspace     studio.WorktreeReceipt
	checkpoint    studio.WorkPreservation
	index, budget []byte
}

func assertFreshCheckpointBudget(t *testing.T, current, previous checkpointRunSnapshot) {
	t.Helper()
	var budget, old studio.BudgetSummary
	if err := json.Unmarshal(current.budget, &budget); err != nil {
		t.Fatal(err)
	}
	input, output := budget.InvocationMeterTotal("input"), budget.InvocationMeterTotal("output")
	if budget.Identity == "" || input.Value == nil || output.Value == nil || input.Known != 9 || output.Known != 21 {
		t.Fatal("fresh budget did not retain only its three model meter receipts", budget.Identity, input, output)
	}
	if previous.manifest.ID == "" {
		return
	}
	if err := json.Unmarshal(previous.budget, &old); err != nil {
		t.Fatal(err)
	}
	if budget.Identity == old.Identity {
		t.Fatal("new Start reused the old budget account")
	}
}

func assertCheckpointExecution(t *testing.T, f *sessionFixture, current studio.RunManifest, workspace studio.WorktreeReceipt, commit string, previous checkpointRunSnapshot) {
	t.Helper()
	q := current.Admission.Origin.WorkExecution
	if q.StartCommit != commit || workspace.BaseCommit != commit {
		t.Fatal("unfrozen checkout", q.StartCommit, workspace.BaseCommit)
	}
	if previous.manifest.ID == "" {
		return
	}
	old := previous.manifest
	if current.ID == old.ID || current.Admission.Session == old.Admission.Session || current.Admission.Lane == old.Admission.Lane || workspace.Path == previous.workspace.Path || q.WorkUnit == old.Admission.Origin.WorkExecution.WorkUnit {
		t.Fatal("Start reused execution identities")
	}
	if q.StartCommit != previous.checkpoint.Commit || q.ContextSourceRun != "" || q.AccountingSourceRun != "" || q.WorkspaceSourceRun != "" || current.Admission.Budget.PreviousRun != "" {
		t.Fatal("Start inherited predecessor", q)
	}
	assertCheckpointContents(t, f, workspace, previous)
}

func assertCheckpointContents(t *testing.T, f *sessionFixture, workspace studio.WorktreeReceipt, previous checkpointRunSnapshot) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(workspace.Path, "source.txt"))
	if err != nil || string(data) != "full checkpoint\n" {
		t.Fatal("Start lost full tree", string(data), err)
	}
	if got := developmentGit(t, workspace.Path, "show", ":source.txt"); got != "full checkpoint" {
		t.Fatal("Start copied old staging", got)
	}
	index, err := os.ReadFile(filepath.Join(previous.workspace.GitDir, "index"))
	if err != nil || !bytes.Equal(previous.index, index) {
		t.Fatal("old index changed", err)
	}
	lock, err := os.Stat(filepath.Join(previous.workspace.GitDir, "index.lock"))
	if err != nil || lock.Size() != 0 {
		t.Fatal("old lock changed", err)
	}
	var budget []byte
	if err = f.server.runtime.database.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, previous.manifest.ID).Scan(&budget); err != nil || !bytes.Equal(previous.budget, budget) {
		t.Fatal("old usage changed", err)
	}
}

func stopCheckpointExecution(t *testing.T, f *sessionFixture, current studio.RunManifest, workspace studio.WorktreeReceipt, command flow.StartExecutionCommand, cycle int) checkpointRunSnapshot {
	t.Helper()
	out := checkpointRunSnapshot{manifest: current, workspace: workspace}
	operation := activeProcessOperation(t, f, current)
	if err := os.WriteFile(filepath.Join(workspace.Path, "source.txt"), []byte("staged checkpoint\n"), 0600); err != nil {
		t.Fatal(err)
	}
	developmentGit(t, workspace.Path, "add", "source.txt")
	if err := os.WriteFile(filepath.Join(workspace.Path, "source.txt"), []byte("full checkpoint\n"), 0600); err != nil {
		t.Fatal(err)
	}
	target := command.Target
	f.api(t, "/api/execution/control/stop", localExecutionStopCommand{Project: target.Project, Kind: flow.TargetTask, Goal: target.Goal, Task: target.Task, CommandID: fmt.Sprintf("checkpoint-stop-%d", cycle), ExpectedGeneration: command.ExpectedHoldGeneration, Reason: "preserve this execution"}, nil)
	unknownProcessSource(t, f, current, operation)
	waitStoppedOriginal(t, f, current)
	q := current.Admission.Origin.WorkExecution
	var err error
	out.checkpoint, err = studio.ReadWorkflowPreservation(t.Context(), workspace, q.WorkflowRun, q.ContextKey, "snapshot-"+q.RunID)
	if err != nil || out.checkpoint.Commit == out.checkpoint.IndexCommit {
		t.Fatal("missing full-work checkpoint", out.checkpoint, err)
	}
	out.index, err = os.ReadFile(filepath.Join(workspace.GitDir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.server.runtime.database.QueryRow(`SELECT summary FROM studio_budget_accounts WHERE head=?`, current.ID).Scan(&out.budget); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(workspace.GitDir, "index.lock"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	return out
}
func checkpointStartAPI(t *testing.T, f *sessionFixture, command flow.StartExecutionCommand) flow.ExecutionStartReceipt {
	t.Helper()
	var receipt flow.ExecutionStartReceipt
	f.api(t, "/api/execution/control/start", localExecutionStartCommand{Project: command.Target.Project, Kind: flow.TargetTask, Goal: command.Target.Goal, Task: command.Target.Task, CommandID: command.CommandID, Mode: command.Mode, ExpectedHoldGeneration: command.ExpectedHoldGeneration, ExpectedScopeRevision: command.ExpectedScopeRevision, ExpectedGraphs: command.ExpectedGraphs, PreviewDigest: command.PreviewDigest, Reason: command.Reason, Checkpoints: command.Checkpoints}, &receipt)
	return receipt
}

func waitCheckpointProcess(t *testing.T, f *sessionFixture, workflow, marker string) studio.RunManifest {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		history, err := f.server.runtime.agents.store.QueryExecution(t.Context(), "project", 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, run := range history.Runs {
			m, err := f.server.runtime.agents.store.Manifest(t.Context(), run.Lane, run.ID)
			if err != nil || m.Admission.Origin.WorkExecution == nil || m.Admission.Origin.WorkExecution.WorkflowRun != workflow {
				continue
			}
			if _, err = os.Stat(filepath.Join(m.Admission.Execution.Workspace, marker)); err == nil {
				return m
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, f.bundle)
	for _, query := range []string{
		`SELECT coalesce(json_group_array(json_object('run',id,'state',state)),'[]') FROM flow_execution_records`,
		`SELECT coalesce(json_group_array(json_object('run',run_id,'resources',cast(resources AS TEXT))),'[]') FROM flow_execution_resources`,
		`SELECT coalesce(json_group_array(json_object('run',o.run_id,'op',o.operation_id,'state',o.state,'released',exists(SELECT 1 FROM flow_execution_operation_releases r WHERE r.project=o.project AND r.run_id=o.run_id AND r.operation_id=o.operation_id))),'[]') FROM flow_execution_operations o WHERE o.state!='settled'`,
	} {
		var raw string
		err := f.server.runtime.database.QueryRow(query).Scan(&raw)
		t.Log("checkpoint contention", raw, err)
	}
	t.Fatal("new process did not start", workflow, marker)
	return studio.RunManifest{}
}
