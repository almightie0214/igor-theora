//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectSameRepositoryParallelWorktrees(t *testing.T) {
	f := productPipelineFixture(t)
	entered := make(chan string, 2)
	model := httptest.NewServer(projectBudgetModel(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		var request struct {
			Tools []struct{ Name string }
			Input []struct{ Type string }
		}
		_ = json.Unmarshal(raw, &request)
		write, done := false, false
		for _, tool := range request.Tools {
			write = write || tool.Name == "workspace_write"
		}
		for _, input := range request.Input {
			done = done || input.Type == "function_call_output"
		}
		if write && !done {
			select {
			case entered <- r.Header.Get("Session_ID"):
			case <-r.Context().Done():
				return
			}
			select {
			case <-f.release:
			case <-r.Context().Done():
				return
			}
		}
		f.model(w, r)
	}), nil))
	t.Cleanup(func() { f.once.Do(func() { close(f.release) }); f.server.Close(); model.Close() })
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
	initial, err := studio.ObserveIntegrationHead(context.Background(), f.target)
	if err != nil {
		t.Fatal(err)
	}
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("de", 32), Title: "Parallel repository", Template: "development", Tasks: []GoalDraftTask{
		{Title: "A", Content: "write one independent source record"},
		{Title: "B", Content: "write another independent source record"},
	}}
	f.api(t, "/api/authoring/publish", draft, nil)
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "parallel-policy", Limits: flow.ExecutionLimits{Concurrency: 2}, Reason: "two independent Tasks"}, nil)
	var preview flow.ExecutionScopePreview
	f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}, &preview)
	f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "parallel-scope", Selection: preview.Selection, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}, nil)
	var sessions []string
	for len(sessions) < 2 {
		select {
		case id := <-entered:
			sessions = append(sessions, id)
		case <-time.After(20 * time.Second):
			var observation sessionObservation
			f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
			t.Fatal("same repository Tasks did not overlap", sessions, observation)
		}
	}
	if sessions[0] == sessions[1] {
		t.Fatal("parallel Tasks shared an Agent session")
	}
	workers := assertParallelProjectWorkspaces(t, f, initial)
	f.once.Do(func() { close(f.release) })
	var list flow.TaskListProjection
	f.api(t, "/api/flow/tasks/query", localQuery{Project: "project"}, &list)
	gates := waitParallelPublication(t, f, list.Goals[0].Bundle)
	if gates[0].Head != initial || gates[1].Head != gates[0].Commit {
		t.Fatal("candidates were not based on sequential target heads", gates)
	}
	final, err := studio.ObserveIntegrationHead(context.Background(), f.target)
	if err != nil || final != gates[1].Commit {
		t.Fatal("final ref differs from the last reviewed candidate", final, err)
	}
	assertParallelReviewEvidence(t, f, workers, gates)
	t.Log("same repository and roots: two overlapping implementation sessions, distinct owned worktrees, two candidate gates and independent reviews, sequential exact-ref publication")
}

func assertParallelProjectWorkspaces(t *testing.T, f *sessionFixture, initial string) map[string]studio.LaneRef {
	t.Helper()
	ctx := context.Background()
	history, err := f.server.runtime.agents.store.QueryExecution(ctx, "project", 0, 10)
	if err != nil || len(history.Runs) != 2 {
		t.Fatal("expected two admitted workers", history, err)
	}
	paths := map[string]bool{}
	workers := map[string]studio.LaneRef{}
	for _, run := range history.Runs {
		m, err := f.server.runtime.agents.store.Manifest(ctx, run.Lane, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		w, err := studio.ReadWorktreeReceipt(ctx, m.Admission.Execution.Workspace)
		if err != nil || w.GitRepository != f.session.API.Development.GitRepository || paths[w.Path] || w.BaseCommit != initial {
			t.Fatal("workers did not use separate worktrees of the same repository", w, err)
		}
		paths[w.Path] = true
		workers[run.Task] = m.Admission.Lane
		assertParallelWorkerReservation(t, f, run.NodeRun)
	}
	return workers
}

func assertParallelWorkerReservation(t *testing.T, f *sessionFixture, nodeRun string) {
	t.Helper()
	var raw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT resources FROM flow_execution_resources WHERE project=? AND run_id=?`, "project", nodeRun).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var scope flow.ExecutionResources
	if json.Unmarshal(raw, &scope) != nil || len(scope.EffectKeys) != 0 || len(scope.OperationKeys) != 1 {
		t.Fatal("model Run retained the repository effect", string(raw))
	}
	for _, path := range scope.WritePaths {
		if strings.EqualFold(path, f.session.API.Development.WorktreeRoot) || strings.EqualFold(path, f.session.API.Development.ScratchRoot) {
			t.Fatal("model Run retained a shared parent", path)
		}
	}
}

func assertParallelReviewEvidence(t *testing.T, f *sessionFixture, workers map[string]studio.LaneRef, gates []sessionGate) {
	t.Helper()
	ctx := context.Background()
	history, err := f.server.runtime.agents.store.QueryExecution(ctx, "project", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	byTask := map[string]sessionGate{}
	for _, gate := range gates {
		byTask[string(gate.Task)] = gate
	}
	reviews := 0
	for _, run := range history.Runs {
		m, err := f.server.runtime.agents.store.Manifest(ctx, run.Lane, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if m.Admission.Review == nil {
			continue
		}
		reviews++
		worker, gate := workers[run.Task], byTask[run.Task]
		if worker.Agent == m.Admission.Lane.Agent || worker.ID == m.Admission.Lane.ID {
			t.Fatal("implementation and review shared Agent/session", run.Task)
		}
		if m.Admission.Review.Commit != gate.Commit || m.Admission.Review.Tree != gate.Tree {
			t.Fatal("Reviewer saw a different candidate", run.Task)
		}
	}
	if reviews != 2 {
		t.Fatal("missing independent reviews", reviews)
	}
}

func waitParallelPublication(t *testing.T, f *sessionFixture, bundle flow.GoalBundle) []sessionGate {
	t.Helper()
	var approved []sessionGate
	seen := map[string]bool{}
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		var gates []sessionGate
		f.api(t, "/api/development/gates", localQuery{Project: "project"}, &gates)
		for _, gate := range gates {
			if !seen[gate.Run] {
				f.approve(t, gate)
				seen[gate.Run] = true
				approved = append(approved, gate)
			}
		}
		var state flow.RuntimeQuery
		f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: bundle.ID}, &state)
		if state.Tasks[bundle.Tasks[0].ID] == flow.TaskSucceeded && state.Tasks[bundle.Tasks[1].ID] == flow.TaskSucceeded {
			if len(approved) != 2 {
				t.Fatal("both exact candidate gates were not executed", len(approved))
			}
			return approved
		}
		var observation sessionObservation
		f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
		if observation.LastError != "" || observation.AdmissionError != "" {
			t.Fatal(observation)
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("parallel Tasks did not complete sequential publication")
	return nil
}
