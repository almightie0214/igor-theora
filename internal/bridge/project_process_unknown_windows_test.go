//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectUnknownProcessAllowsIndependentWork(t *testing.T) {
	f, independent := ownerPermissionFixture(t)
	installBlockingProcessModel(t, f)
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "process-unknown-policy", Limits: flow.ExecutionLimits{Concurrency: 1}, Reason: "one process effect at a time"}, nil)
	approveOwnerPermissionTasks(t, f, false)
	manifest := waitBlockingProcessStart(t, f)
	operation := activeProcessOperation(t, f, manifest)
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	openOwnerPermissionSession(t, f)
	approveOwnerPermissionTasks(t, f, true)
	f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
	source := unknownProcessSource(t, f, manifest, operation)
	waitOwnerPermissionIndependent(t, f, independent)
	assertUnknownEffectProjectionAllowsIndependentWork(t, f, source)
	assertUnknownProcessRetained(t, f, manifest)
	t.Logf("actual process Run %s stayed unknown after Bridge cancellation while independent Goal %s completed", source.Request.RunID, independent.ID)
}

func activeProcessOperation(t *testing.T, f *sessionFixture, manifest studio.RunManifest) string {
	t.Helper()
	pending, err := f.server.runtime.root.flow.PendingExecutionOperations(t.Context(), "project")
	if err != nil {
		t.Fatal(err)
	}
	prefix := "process-" + string(manifest.ID) + "-"
	for _, operation := range pending {
		if operation.RunID == manifest.Admission.Origin.NodeRun.RunID && operation.Operation.State == "active" && strings.HasPrefix(operation.Operation.ID, prefix) {
			return operation.Operation.ID
		}
	}
	t.Fatal("started process lacks its active Flow operation")
	return ""
}

func installBlockingProcessModel(t *testing.T, f *sessionFixture) {
	t.Helper()
	var issued atomic.Bool
	model := httptest.NewServer(projectBudgetModel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if issued.CompareAndSwap(false, true) {
			executable := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
			arguments, _ := json.Marshal(map[string]any{"executable": executable, "args": []string{"/d", "/c", "echo started>process-started.txt & %SystemRoot%\\System32\\ping.exe -n 120 127.0.0.1 >nul"}})
			fmt.Fprint(w, developmentStream("", "process_run", string(arguments)))
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		f.model(w, r)
	}), nil))
	t.Cleanup(model.Close)
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
}

func waitBlockingProcessStart(t *testing.T, f *sessionFixture) studio.RunManifest {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		history, err := f.server.runtime.agents.store.QueryExecution(t.Context(), "project", 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, run := range history.Runs {
			if run.Goal != string(f.bundle.ID) {
				continue
			}
			manifest, err := f.server.runtime.agents.store.Manifest(t.Context(), run.Lane, run.ID)
			if err == nil {
				if _, err = os.Stat(filepath.Join(manifest.Admission.Execution.Workspace, "process-started.txt")); err == nil {
					return manifest
				}
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("blocking process did not start")
	return studio.RunManifest{}
}

func unknownProcessSource(t *testing.T, f *sessionFixture, manifest studio.RunManifest, operation string) flow.ExecutionOperationSource {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		pending, err := f.server.runtime.root.flow.PendingExecutionOperations(t.Context(), "project")
		if err != nil {
			t.Fatal(err)
		}
		for _, candidate := range pending {
			if candidate.RunID == manifest.Admission.Origin.NodeRun.RunID && candidate.Operation.ID == operation {
				source, err := f.server.runtime.root.flow.ReadExecutionOperationSource(t.Context(), "project", candidate.RunID, candidate.Operation.ID)
				if err == nil && source.Operation.State == "unknown" && source.RunState == "suspended" {
					return source
				}
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	pending, _ := f.server.runtime.root.flow.PendingExecutionOperations(t.Context(), "project")
	state, stateErr := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", flow.GoalID(manifest.Admission.Origin.NodeRun.Goal))
	effects, effectErr := f.server.runtime.agents.store.ToolEffects(t.Context(), manifest.Admission.Lane, manifest.ID, "", 100)
	t.Logf("pending=%+v runtime=%+v runtimeErr=%v effects=%+v effectErr=%v", pending, state.Nodes[flow.NodeID(manifest.Admission.Origin.NodeRun.Node)], stateErr, effects, effectErr)
	t.Fatal("canceled process did not retain an unknown operation")
	return flow.ExecutionOperationSource{}
}

func assertUnknownProcessRetained(t *testing.T, f *sessionFixture, manifest studio.RunManifest) {
	t.Helper()
	effects, err := f.server.runtime.agents.store.ToolEffects(t.Context(), manifest.Admission.Lane, manifest.ID, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(effects) != 1 || effects[0].Kind != "process" || effects[0].Status != studio.ToolEffectUnknown {
		t.Fatal("process receipt changed or repeated", effects)
	}
}
