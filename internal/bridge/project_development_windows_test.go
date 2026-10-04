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
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func productPipelineFixture(t *testing.T, assess ...func(budgetplan.Request) budgetplan.Assessment) *sessionFixture {
	// Project coding always derives a process-scoped admission. Provision that
	// capability in the ordinary product fixture; denial fixtures remain explicit.
	return newProductPipelineFixture(t, true, assess)
}

func newProductPipelineFixture(t *testing.T, process bool, assess []func(budgetplan.Request) budgetplan.Assessment, configure ...func(*LocalAPIConfig)) *sessionFixture {
	t.Helper()
	rt, _ := developmentRuntimeWithReview(t, nil, process)
	config := resolvedTestConfig(t, filepath.Dir(rt.lease.file.Name()))
	repo, _, target := developmentRepository(t)
	roleRepository, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	api := LocalAPIConfig{Project: "project", Principal: "operator", AuthorityRevision: "product",
		Development: &ProjectDevelopmentConfig{GitRepository: repo, RoleContractRepository: roleRepository, WorktreeRoot: projectWorktreeRoot(t), ScratchRoot: t.TempDir(), IntegrationGitTarget: target, GoExecutable: goPath}}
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
		startSessionExecution(t, f.server, sessionStartCommand(t, f.server, flow.ExecutionTarget{Project: "project"}, "scope"))
	}
	var list flow.TaskListProjection
	f.api(t, "/api/flow/tasks/query", localQuery{Project: "project"}, &list)
	if len(list.Goals) != 1 || len(list.Goals[0].Bundle.Tasks) != 1 {
		t.Fatal("ordinary registration did not create one Task")
	}
	bundle := list.Goals[0].Bundle
	if bundle.Tasks[0].Workflow.Development.IntegrationGitTargetKey != f.server.handler.config.Development.IntegrationGitTarget.RepositoryRefKey {
		t.Fatal("authored Graph did not bind the trusted integration target")
	}
	waitProductCompletion(t, f, bundle)
}

func TestProjectDevelopmentAcceptedTaskAdmitsSuccessorWithinSameStart(t *testing.T) {
	f := productPipelineFixture(t)
	f.findings.Store(1)
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("de", 32), Title: "Accepted result unlocks the next Task", Template: "development", Tasks: []GoalDraftTask{{Title: "First", Content: "publish a source record after resolving the review finding"}, {Title: "Successor", Content: "publish a second record after the first Task is accepted", Predecessors: []int{0}}}}
	f.api(t, "/api/authoring/publish", draft, nil)
	startSessionExecution(t, f.server, sessionStartCommand(t, f.server, flow.ExecutionTarget{Project: "project"}, "successor-start"))
	var list flow.TaskListProjection
	f.api(t, "/api/flow/tasks/query", localQuery{Project: "project"}, &list)
	if len(list.Goals) != 1 || len(list.Goals[0].Bundle.Tasks) != 2 {
		t.Fatal("formal authoring did not register both Tasks", list)
	}
	bundle := list.Goals[0].Bundle
	waitProductGoalAcceptance(t, f, bundle)
	assertSuccessorAcceptedWithinStart(t, f, bundle)
}

func waitProductGoalAcceptance(t *testing.T, f *sessionFixture, bundle flow.GoalBundle) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		var state flow.RuntimeQuery
		f.api(t, "/api/flow/runtime/query", localQuery{Project: bundle.Project, Goal: bundle.ID}, &state)
		complete := true
		for _, task := range bundle.Tasks {
			complete = complete && state.Tasks[task.ID] == flow.TaskSucceeded
		}
		if complete {
			return
		}
		assertProductNodeState(t, f, state)
		time.Sleep(100 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, bundle)
	t.Fatal("the same formal Start did not accept both dependent Tasks")
}

func assertSuccessorAcceptedWithinStart(t *testing.T, f *sessionFixture, bundle flow.GoalBundle) {
	t.Helper()
	scope, err := f.server.runtime.root.flow.QueryExecutionScope(t.Context(), "project")
	if err != nil || scope.CommandID != "successor-start" || len(scope.Members) != 2 {
		t.Fatal("dependent Task required another Start", scope, err)
	}
	var state flow.RuntimeQuery
	f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: bundle.ID}, &state)
	for _, task := range bundle.Tasks {
		if state.Tasks[task.ID] != flow.TaskSucceeded {
			t.Fatal("model activity was mistaken for Task acceptance", task.ID, state.Tasks)
		}
	}
	history, err := f.server.runtime.root.flow.QueryExecution(t.Context(), bundle.Project, bundle.ID, 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Edges) != 1 || bundle.Edges[0].Kind != flow.RequiresSuccess {
		t.Fatal("the formal draft lost its dependency", bundle.Edges)
	}
	sourceTask := bundle.Edges[0].From
	type resultKind struct{ Stage, Outcome string }
	counts := map[resultKind]int{}
	for _, run := range history.Runs {
		if run.Task == sourceTask && run.Result != nil {
			counts[resultKind{run.Stage, run.Result.Outcome}]++
		}
	}
	for kind, expected := range map[resultKind]int{{string(flow.DevelopmentGate), string(flow.DevelopmentGatePassed)}: 2, {string(flow.DevelopmentReview), string(flow.DevelopmentReviewPassed)}: 1, {string(flow.DevelopmentReview), string(flow.DevelopmentChangesRequested)}: 1} {
		if counts[kind] != expected {
			t.Fatal("first Task skipped actual fix, candidate Gate or independent rereview", kind, expected, counts)
		}
	}
}

func TestFlowRunnerDevelopmentJourneyHasNoBridgeSettlementCallback(t *testing.T) {
	f := productPipelineFixture(t)
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("bf", 32), Title: "Flow runner journey", Template: "development", Tasks: []GoalDraftTask{{Title: "A", Content: "write and publish one source record"}}}
	f.api(t, "/api/authoring/publish", draft, nil)
	startSessionExecution(t, f.server, sessionStartCommand(t, f.server, flow.ExecutionTarget{Project: "project"}, "flow-runner-journey"))
	var list flow.TaskListProjection
	f.api(t, "/api/flow/tasks/query", localQuery{Project: "project"}, &list)
	waitProductCompletion(t, f, list.Goals[0].Bundle)
}

func TestProjectDevelopmentInitializesFreshCrew(t *testing.T) {
	_, _, target := developmentRepository(t)
	repository, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	config := resolvedTestConfig(t, data)
	api := LocalAPIConfig{Project: "fresh-project", Principal: "operator", AuthorityRevision: "fresh",
		Development: &ProjectDevelopmentConfig{GitRepository: repository, RoleContractRepository: repository, WorktreeRoot: projectWorktreeRoot(t), ScratchRoot: t.TempDir(), IntegrationGitTarget: target, GoExecutable: goPath}}
	server, _, err := StartLocalAPI(t.Context(), config, api)
	if err != nil {
		t.Fatal(err)
	}
	current, err := server.runtime.root.crew.QueryCurrent(t.Context(), "fresh-project")
	if err != nil {
		t.Fatal(err)
	}
	if current.Revision != 1 || !reflect.DeepEqual(current.Registry, crew.DefaultRegistry()) || len(current.Contracts) != len(current.Registry.Roles) || len(current.Routes) != 0 {
		t.Fatalf("unexpected fresh Crew configuration: %+v", current)
	}
	if err = server.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, _, err := StartLocalAPI(t.Context(), config, api)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	after, err := reopened.runtime.root.crew.QueryCurrent(t.Context(), "fresh-project")
	if err != nil || after.Revision != current.Revision || after.Digest != current.Digest {
		t.Fatalf("fresh Crew initialization was not idempotent: before=%+v after=%+v error=%v", current, after, err)
	}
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
	c := DevelopmentSessionConfig{API: LocalAPIConfig{Project: "project", Development: &p}, Tasks: []DevelopmentTaskConfig{{Goal: "g", Task: "t"}}}
	if err := validateSessionConfig(c); err == nil {
		t.Fatal("two authoritative binding sources accepted")
	}
}

func waitProductCompletion(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, gateCount ...int) {
	t.Helper()
	completed := false
	defer func() {
		if !completed {
			logProductCompletionDiagnostics(t, f, bundle)
		}
	}()
	wantGates := 1
	if len(gateCount) != 0 {
		wantGates = gateCount[0]
	}
	deadline := time.Now().Add(3 * time.Minute)
	approved := map[string]bool{}
	lastProgress := ""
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
			}
			approved[gate.Run] = true
		}
		var state flow.RuntimeQuery
		f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: bundle.ID}, &state)
		progress, err := json.Marshal(struct {
			Tasks map[flow.TaskID]flow.TaskState
			Units map[flow.WorkID]flow.WorkRuntimeEvidence
		}{state.Tasks, state.Units})
		if err != nil {
			t.Fatal(err)
		}
		if string(progress) != lastProgress {
			t.Logf("product workflow progress: %s", progress)
			lastProgress = string(progress)
		}
		if state.Tasks[bundle.Tasks[0].ID] == flow.TaskSucceeded {
			var exactGateApprovals int
			if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_process_approvals WHERE json_extract(payload,'$.Binding.Kind')='gate' AND json_extract(payload,'$.Binding.Task')=?`, string(bundle.Tasks[0].ID)).Scan(&exactGateApprovals); err != nil || exactGateApprovals != wantGates {
				t.Fatal("completion bypassed exact derived Gate approval", exactGateApprovals, err)
			}
			if os.Getenv("THEORA_UI_ACCEPTANCE") == "1" {
				acceptanceBrowser(t, f.server, f.token, map[string]any{"phase": "product-complete"})
			}
			completed = true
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

// Failure diagnostics read owner evidence and retry the existing publication
// confirmation boundary. They never grant dispatch authority or change the
// wait deadline, and model activity is not workflow completion.
func logProductCompletionDiagnostics(t *testing.T, f *sessionFixture, bundle flow.GoalBundle) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	intents, pendingErr := f.server.runtime.root.flow.PendingIntegrationIntents(ctx, "project")
	t.Logf("product pending publication: count=%d error=%v", len(intents), pendingErr)
	for _, intent := range intents {
		_, confirmErr := f.server.runtime.agents.confirmDevelopment(ctx, intent, f.server.handler.config.Development.IntegrationGitTarget)
		t.Logf("product publication confirmation: execution=%s intent=%s error=%v", intent.Request.RunID, intent.Identity, confirmErr)
	}
	t.Logf("product session: %+v", f.server.development.observe())
	state, err := f.server.runtime.root.flow.QueryRuntime(ctx, bundle.Project, bundle.ID)
	if err != nil {
		t.Logf("product Flow diagnostics: %v", err)
	} else {
		t.Logf("product Flow: goal=%s tasks=%+v nodes=%+v frontier=%+v", state.Goal, state.Tasks, state.Units, state.Frontier)
	}
	history, err := f.server.runtime.agents.store.QueryExecution(ctx, string(bundle.Project), 0, 10)
	if err != nil {
		t.Logf("product Studio diagnostics: %v", err)
		return
	}
	for _, run := range history.Runs {
		if run.Goal != string(bundle.ID) {
			continue
		}
		t.Logf("product Studio: node=%s node_run=%s agent_run=%s loop=%+v budget=%+v dispatch_errors=%+v", run.WorkUnit, run.Execution, run.ID, run.Loop, run.Budget, run.Diagnostics)
		var calls, tools, processes, rejected int
		var step uint64
		err := f.server.runtime.database.QueryRowContext(ctx, `SELECT
		 (SELECT count(*) FROM studio_http_intents WHERE json_extract(owner,'$.Studio.AgentRun')=?),
		 (SELECT count(*) FROM studio_tool_calls WHERE run_id=?),
		 (SELECT count(*) FROM studio_process_calls WHERE run_id=?),
		 (SELECT count(*) FROM studio_http_responses r JOIN studio_http_intents i USING(dispatch) WHERE json_extract(i.owner,'$.Studio.AgentRun')=? AND r.kind='submission_processing'),
		 (SELECT COALESCE(MAX(step),0) FROM studio_progress WHERE run_id=?)`, run.ID, run.ID, run.ID, run.ID, run.ID).Scan(&calls, &tools, &processes, &rejected, &step)
		t.Logf("product receipts: agent_run=%s model_intents=%d tools=%d processes=%d rejected_submissions=%d latest_step=%d error=%v", run.ID, calls, tools, processes, rejected, step, err)
		after := uint64(0)
		if step > 3 {
			after = step - 3
		}
		checkpoints, err := f.server.runtime.agents.store.QueryRunCheckpoints(ctx, run.Lane, run.ID, &after, 3)
		t.Logf("product latest checkpoints: %+v error=%v", checkpoints, err)
		if rejected > 0 {
			var raw []byte
			err := f.server.runtime.database.QueryRowContext(ctx, `SELECT r.evidence FROM studio_http_responses r JOIN studio_http_intents i USING(dispatch) WHERE json_extract(i.owner,'$.Studio.AgentRun')=? AND r.kind='submission_processing' ORDER BY i.rowid DESC LIMIT 1`, run.ID).Scan(&raw)
			t.Logf("product latest submission processing: %s error=%v", raw, err)
		}
	}
}

func assertProductNodeState(t *testing.T, f *sessionFixture, state flow.RuntimeQuery) {
	t.Helper()
	retired := map[flow.WorkID]bool{}
	for _, task := range state.Snapshot.Bundle.Tasks {
		if task.Workflow.Development != nil {
			for _, binding := range task.Workflow.Development.Units {
				retired[binding.ID] = binding.Retired
			}
		}
	}
	for node, runtime := range state.Units {
		// Owner continuation preserves stopped history. Only the current path
		// can block completion; recovery tests separately verify old receipts.
		if retired[node] {
			continue
		}
		nodeState := state.Snapshot.Units[node].State
		if nodeState != flow.WorkFailed && (nodeState != flow.WorkParked || runtime.RunState != "suspended") {
			continue
		}
		var raw []byte
		if err := f.server.runtime.database.QueryRow(`SELECT result FROM flow_execution_records WHERE id=?`, runtime.LatestRun).Scan(&raw); err != nil {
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
