//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func productPipelineFixture(t *testing.T, assess ...func(budgetplan.Request) budgetplan.Assessment) *sessionFixture {
	return newProductPipelineFixture(t, false, assess)
}

func newProductPipelineFixture(t *testing.T, process bool, assess []func(budgetplan.Request) budgetplan.Assessment, configure ...func(*LocalAPIConfig)) *sessionFixture {
	t.Helper()
	rt, _ := developmentRuntimeWithReview(t, nil, process)
	config := resolvedTestConfig(t, filepath.Dir(rt.lease.file.Name()))
	config.ExecutionCapacity = 2
	repo, _, target := developmentRepository(t)
	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	api := LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "product", Mutations: true, Administrator: true,
		CrewCeiling: flow.ExecutionLimits{Concurrency: 2}, ProjectCeiling: flow.ExecutionLimits{Concurrency: 2},
		Development: &ProjectDevelopmentConfig{GitRepository: repo, WorktreeRoot: projectWorktreeRoot(t), ScratchRoot: t.TempDir(), IntegrationGitTarget: target, GoExecutable: goPath}}
	api.Development.ProcessTools = process
	for _, set := range configure {
		set(&api)
	}
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	f := &sessionFixture{config: config, target: target, release: make(chan struct{}), blocked: make(chan struct{}, 2)}
	f.server, f.token, err = StartLocalAPI(context.Background(), config, api)
	if err != nil {
		t.Fatal(err)
	}
	if f.server.development == nil || len(f.server.development.config.Tasks) != 0 {
		t.Fatal("operating entry point did not start project execution")
	}
	f.session = f.server.development.config
	model := httptest.NewServer(projectBudgetModel(t, f.model, assess))
	t.Cleanup(func() { f.once.Do(func() { close(f.release) }); f.server.Close(); model.Close() })
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
	return f
}

// Git for Windows bounds its linked-worktree gitdir even with core.longpaths.
// Keep the host root independent of long Go subtest names, as the Studio Git
// fixtures do; this changes only test configuration, not allocation semantics.
func projectWorktreeRoot(t *testing.T) string {
	t.Helper()
	path, err := os.MkdirTemp("", "project-work-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(path); err != nil {
			t.Error(err)
		}
	})
	return path
}

func TestProjectDevelopmentAuthoringPipeline(t *testing.T) {
	f := productPipelineFixture(t)
	if os.Getenv("THEORA_UI_ACCEPTANCE") == "1" {
		acceptanceBrowser(t, f.server, f.token, map[string]any{"phase": "product-register"})
	} else {
		draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("ac", 32), Title: "Product pipeline", Template: "development", Tasks: []GoalDraftTask{{Title: "A", Content: "write a unique source record"}}}
		f.api(t, "/api/authoring/publish", draft, nil)
		f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "defaults", Limits: flow.ExecutionLimits{Concurrency: 1}, Reason: "product default"}, nil)
		var preview flow.ExecutionScopePreview
		f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}, &preview)
		f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "scope", Selection: preview.Selection, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}, nil)
	}
	var list flow.TaskListProjection
	f.api(t, "/api/flow/tasks/query", localQuery{Project: "project"}, &list)
	if len(list.Goals) != 1 || len(list.Goals[0].Bundle.Tasks) != 1 {
		t.Fatal("ordinary registration did not create one Task")
	}
	bundle := list.Goals[0].Bundle
	if bundle.Tasks[0].Graph.Development.IntegrationGitTargetKey != f.server.handler.config.Development.IntegrationGitTarget.RepositoryRefKey {
		t.Fatal("authored Graph did not bind the trusted integration target")
	}
	waitProductCompletion(t, f, bundle)
}

func TestProjectDevelopmentRejectsChangedTargetAndConflictingBindings(t *testing.T) {
	repo, _, target := developmentRepository(t)
	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	p := ProjectDevelopmentConfig{GitRepository: repo, WorktreeRoot: t.TempDir(), ScratchRoot: t.TempDir(), IntegrationGitTarget: target, GoExecutable: goPath}
	if err := validateProjectDevelopment(&p); err != nil {
		t.Fatal(err)
	}
	p.IntegrationGitTarget.Identity = "changed"
	if err := validateProjectDevelopment(&p); err == nil {
		t.Fatal("replacement target was silently re-pinned")
	}
	p.IntegrationGitTarget = target
	c := DevelopmentSessionConfig{Capacity: 1, API: LocalAPIConfig{Project: "project", Development: &p}, Tasks: []DevelopmentTaskConfig{{Goal: "g", Task: "t"}}}
	if err := validateSessionConfig(c); err == nil {
		t.Fatal("two authoritative binding sources accepted")
	}
}

func waitProductCompletion(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, gateCount ...int) {
	t.Helper()
	wantGates := 1
	if len(gateCount) != 0 {
		wantGates = gateCount[0]
	}
	deadline := time.Now().Add(3 * time.Minute)
	approved := map[string]bool{}
	for time.Now().Before(deadline) {
		var gates []sessionGate
		f.api(t, "/api/development/gates", localQuery{Project: "project"}, &gates)
		for _, gate := range gates {
			if approved[gate.Run] {
				continue
			}
			if os.Getenv("THEORA_UI_ACCEPTANCE") == "1" {
				acceptanceBrowser(t, f.server, f.token, map[string]any{"phase": "product-gate", "run": gate.Run})
			} else {
				f.approve(t, gate)
			}
			approved[gate.Run] = true
		}
		var state flow.RuntimeQuery
		f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: bundle.ID}, &state)
		if state.Tasks[bundle.Tasks[0].ID] == flow.TaskSucceeded {
			var exactGateApprovals int
			if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_process_approvals WHERE json_extract(payload,'$.Binding.Kind')='gate' AND json_extract(payload,'$.Binding.Task')=?`, string(bundle.Tasks[0].ID)).Scan(&exactGateApprovals); err != nil || exactGateApprovals != wantGates {
				t.Fatal("completion bypassed exact derived Gate approval", exactGateApprovals, err)
			}
			if os.Getenv("THEORA_UI_ACCEPTANCE") == "1" {
				acceptanceBrowser(t, f.server, f.token, map[string]any{"phase": "product-complete"})
			}
			t.Log("ordinary authored Task -> production project execution -> structural Gate -> independent Review -> confirmed local publication")
			return
		}
		assertProductNodeState(t, f, state)
		var observation sessionObservation
		f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
		if observation.LastError != "" || observation.AdmissionError != "" {
			t.Fatal(observation)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("product pipeline did not finish")
}

func assertProductNodeState(t *testing.T, f *sessionFixture, state flow.RuntimeQuery) {
	t.Helper()
	for node, runtime := range state.Nodes {
		nodeState := state.Snapshot.Nodes[node].State
		if nodeState != flow.NodeFailed && (nodeState != flow.NodeParked || runtime.RunState != "suspended") {
			continue
		}
		var raw []byte
		if err := f.server.runtime.database.QueryRow(`SELECT result FROM flow_runs WHERE id=?`, runtime.LatestRun).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var result flow.SettleCommand
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		if result.Reason != "publication_confirmation_required" {
			t.Fatalf("product node %s stopped: %+v, class=%s reason=%s assessment=%s remaining=%s", node, runtime, result.Class, result.Reason, result.TokenAssessment, result.RemainingWork)
		}
	}
}
