//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectProcessUsesShortSharedEffect(t *testing.T) {
	f := newProductPipelineFixture(t, true, nil)
	model := httptest.NewServer(projectBudgetModel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if serveGeneralDevelopment(t, w, raw) {
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		f.model(w, r)
	}), nil))
	t.Cleanup(func() { f.server.Close(); model.Close() })
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root, f.server.runtime.agents.store)
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("ef", 32), Title: "Process scope", Template: "development", Tasks: []GoalDraftTask{{Title: "A", Content: "implement and verify a source record"}}}
	f.api(t, "/api/authoring/publish", draft, nil)
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "process-policy", Limits: flow.ExecutionLimits{Concurrency: 1}, Reason: "one native process"}, nil)
	var preview flow.ExecutionScopePreview
	f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}, &preview)
	var list flow.TaskListProjection
	f.api(t, "/api/flow/tasks/query", localQuery{Project: "project"}, &list)
	bundle := list.Goals[0].Bundle
	var delegation permissionPreview
	f.api(t, "/api/development/delegation/preview", taskDelegationPreviewRequest{Project: "project", Goal: bundle.ID, Task: bundle.Tasks[0].ID, Hours: 1}, &delegation)
	f.api(t, "/api/development/permission/approve", permissionApproveRequest{Project: "project", Preview: delegation.ID, Acknowledged: true}, nil)
	f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "process-scope", Selection: preview.Selection, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}, nil)
	waitProductCompletion(t, f, list.Goals[0].Bundle)
	var grants int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_process_delegations`).Scan(&grants); err != nil || grants != 1 {
		t.Fatal("repeated operator approval", grants, err)
	}
	var count, settled int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*),sum(state='settled') FROM flow_execution_operations WHERE operation_id LIKE 'process-%'`).Scan(&count, &settled); err != nil || count != 1 || settled != 1 {
		t.Fatal("native process did not reserve and settle its shared effect", count, settled, err)
	}
}

func approveProjectProcess(t *testing.T, f *sessionFixture) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		var processes []sessionProcess
		f.api(t, "/api/development/processes", localQuery{Project: "project"}, &processes)
		if len(processes) != 0 {
			var preview permissionPreview
			f.api(t, "/api/development/permission/preview", permissionPreviewRequest{Project: "project", Kind: "process", Run: processes[0].Run, Hours: 1}, &preview)
			f.api(t, "/api/development/permission/approve", permissionApproveRequest{Project: "project", Preview: preview.ID, Acknowledged: true}, nil)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("native process approval scope was not prepared")
}
