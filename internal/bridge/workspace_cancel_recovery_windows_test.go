//go:build theora_fixture && windows

package bridge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// Only the provider wire and the existing BindProcess callback are controlled.
// DispatchNext creates the actual claim, workspace operation, allocation and
// canceled result. No success, receipt, result or recovery row is seeded.
func TestWorkspaceCancellationRequiresExplicitTaskWake(t *testing.T) {
	f := newWorkspaceCancelFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first, err := f.rt.agents.DispatchNext(ctx, f.claim("cancel-after-workspace"), f.processBinding(t, cancel))
	if !errors.Is(err, context.Canceled) || first.RunID == "" || len(f.claims) != 1 {
		t.Fatalf("real pre-model cancellation not reached: receipt=%+v bound=%d err=%v", first, len(f.claims), err)
	}
	original := f.source(t, first.RunID)
	var stopped flow.SettleCommand
	if err := json.Unmarshal(original.Result, &stopped); err != nil || stopped.Class != "effect_unknown" || stopped.EffectState != "unknown" {
		t.Fatalf("missing authentic canceled executor result: %+v err=%v", stopped, err)
	}
	if stopped.Reason != "cancelled" {
		t.Errorf("pre-model context cancellation lost its typed reason: %q", stopped.Reason)
	}
	workspace := f.workspaces[0]
	files := workspaceCancelFiles(t, workspace)
	f.assertStopped(t, original, files)
	f.pause(t, true, "pause-before-reopen")
	f.reopen(t)
	f.assertStopped(t, original, files)
	f.plainWake(t, "plain-wake-while-paused", original, files)
	f.pause(t, false, "unpause-without-resume")
	f.plainWake(t, "plain-wake-after-unpause", original, files)
	f.plainWake(t, "duplicate-plain-wake", original, files)

	current, err := f.rt.root.flow.QueryExecutionControl(t.Context(), f.api.flowCaller(), original.Request.Project)
	if err != nil {
		t.Fatal(err)
	}
	bundle := currentDevelopmentBundle(t, f.rt)
	command := sessionWakeCommand{Project: bundle.Project, Goal: bundle.ID, Task: bundle.Tasks[0].ID,
		CommandID: "explicit-workspace-resume", ResumeStopped: true, ExpectedRevision: bundle.Tasks[0].Graph.Revision,
		ExpectedScopeRevision: current.ScopeRevision, ExpectedControlRevision: current.Control.Revision}
	wake := localResult[flow.ExecutionWakeReceipt](t, f.api, f.token, "/api/development/wake", command)
	if len(wake.Sources) != 1 || wake.Sources[0].Run != first.RunID || wake.Sources[0].ResultDigest != original.ResultDigest {
		t.Fatal("explicit Task request did not bind the actual canceled result", wake)
	}
	completed, err := f.rt.agents.DispatchNext(t.Context(), f.claim("explicit-resume-dispatch"), f.processBinding(t, nil))
	if err != nil {
		t.Fatal("ordinary explicit resume failed", err)
	}
	f.assertResumed(t, original, workspace, files, completed)
	before := workspaceCancelBudget(t, f.rt)
	if replay := localResult[flow.ExecutionWakeReceipt](t, f.api, f.token, "/api/development/wake", command); !reflect.DeepEqual(replay, wake) {
		t.Fatal("lost-response replay changed the accepted Task wake", replay, wake)
	}
	if after := workspaceCancelBudget(t, f.rt); !reflect.DeepEqual(before, after) {
		t.Fatal("wake replay changed accumulated usage")
	}
	f.assertResumed(t, original, workspace, files, completed)
	t.Logf("canceled %s remained parked across real owner close/reopen, plain wake and unpause; explicit Task wake completed new Run %s on the original workspace with one model admission, two provider turns, one Tool and one submission Artifact", first.RunID, completed.RunID)
}

type workspaceCancelFixture struct {
	rt         *bridgeRuntime
	config     Config
	binding    AgentBinding
	session    *developmentSession
	api        *LocalAPI
	token      string
	wire       *workspaceCancelWire
	claims     []flow.ExecutionRequest
	workspaces []studio.WorktreeReceipt
	approvals  []string
}

func newWorkspaceCancelFixture(t *testing.T) *workspaceCancelFixture {
	t.Helper()
	rt, b := developmentRuntimeWithReview(t, nil, true)
	repo, _, target := developmentRepository(t)
	b.ProcessTools = true
	b.Execution.Scratch = t.TempDir()
	b.Development = &DevelopmentBinding{Stage: flow.DevelopmentImplement, GitRepository: repo, WorktreeRoot: t.TempDir(), IntegrationGitTarget: target}
	var databasePath string
	if err := rt.database.QueryRow(`SELECT file FROM pragma_database_list WHERE name='main'`).Scan(&databasePath); err != nil {
		t.Fatal(err)
	}
	f := &workspaceCancelFixture{rt: rt, binding: b, config: resolvedTestConfig(t, filepath.Dir(databasePath)), wire: &workspaceCancelWire{bootstrap: newProductionWireFixture(t)}}
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: f.wire})
	rt.agents = newAgentRuntime(rt.root)
	goExecutable, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	bundle := developmentBundle()
	if _, err := rt.root.flow.Publish(t.Context(), flow.PublishCommand{Project: bundle.Project, CommandID: "workspace-cancel-publish", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, bundle.Project)
	limits := flow.ExecutionLimits{Concurrency: 1024}
	c := DevelopmentTaskConfig{Goal: bundle.ID, Task: bundle.Tasks[0].ID, InputNode: "input", Specification: "retain the original allocation and write after-resume.txt", GoExecutable: goExecutable,
		Stages: map[flow.DevelopmentStage]AgentBinding{flow.DevelopmentImplement: b}}
	f.session = &developmentSession{rt: rt, config: DevelopmentSessionConfig{API: LocalAPIConfig{Project: bundle.Project, Principal: "fixture", AuthorityRevision: "fixture", Mutations: true, CrewCeiling: limits, ProjectCeiling: limits}, Tasks: []DevelopmentTaskConfig{c}}}
	f.openAPI(t)
	t.Cleanup(func() { f.api.Close(); _ = f.rt.Close() })
	// Execute the real intake producer, rather than inventing accepted inputs.
	q := developmentClaim(t, rt, "workspace-cancel-intake", nil)
	if q.Node != c.InputNode {
		t.Fatal("unexpected intake claim", q.Node)
	}
	if _, err := withAgentClaimLease(t.Context(), q, flowClaimLeaseDuration/3, rt.root.flow.RenewLease, func(ctx context.Context, settlement *claimSettlement) (flow.SettleReceipt, error) {
		return f.session.executeSessionInput(ctx, q, c, settlement)
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *workspaceCancelFixture) openAPI(t *testing.T) {
	t.Helper()
	var err error
	f.api, f.token, err = f.rt.newLocalAPI(f.session.config.API, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	f.api.developmentRoutes(f.session)
	f.api.changed = f.session.signal.wake
}

func (f *workspaceCancelFixture) reopen(t *testing.T) {
	t.Helper()
	old := f.rt
	f.api.Close()
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	if err := old.database.PingContext(t.Context()); err == nil {
		t.Fatal("original owner database remained open")
	}
	reopened, err := openRuntime(t.Context(), f.config)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.root.studio == old.root.studio {
		t.Fatal("Studio was not reopened")
	}
	f.rt = reopened
	studio.UseCodexFixtureTransport(f.rt.agents.store, &http.Client{Transport: f.wire})
	f.rt.agents = newAgentRuntime(f.rt.root)
	f.session = &developmentSession{rt: reopened, config: f.session.config}
	f.openAPI(t)
}

func (f *workspaceCancelFixture) claim(id string) flow.ClaimCommand {
	return flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: id, ReplayClass: flow.ReplayUnknown,
		Resources: map[flow.NodeID]flow.ExecutionResources{"implement": sessionResources(f.binding)}}
}

func (f *workspaceCancelFixture) processBinding(t *testing.T, cancel context.CancelFunc) AgentBinding {
	t.Helper()
	b := f.binding
	b.BindProcess = func(ctx context.Context, w studio.WorktreeReceipt, scope studio.ExecutionScope, req crew.ResolveRequest) (studio.ExecutionScope, *studio.ToolEffectAuthority, error) {
		state, err := f.rt.root.flow.QueryRuntime(ctx, "project", "goal")
		if err != nil {
			return scope, nil, err
		}
		source := f.source(t, state.Nodes["implement"].LatestRun)
		if source.RunState != "running" || source.Operation.State != "settled" {
			t.Fatal("callback did not follow actual completed workspace operation", source.RunState, source.Operation)
		}
		actual, err := studio.ReadWorktreeReceipt(ctx, w.Path)
		if err != nil || actual != w {
			t.Fatal("callback preceded actual workspace receipt", err)
		}
		if _, err = f.rt.agents.store.NodeRunManifest(ctx, "project", source.Request.RunID); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("model admitted before cancellation seam", err)
		}
		// Use unchanged production process delegation, current Crew and Flow scope
		// on both the canceled Run and its eventual replacement.
		approved, authority, err := f.session.bindProcess(ctx, source.Request, w, scope, req)
		if err != nil {
			return scope, nil, err
		}
		if approved.ApprovalID == "" || authority == nil || authority.Current == nil {
			t.Fatal("real process authority missing")
		}
		f.claims = append(f.claims, source.Request)
		f.workspaces = append(f.workspaces, w)
		f.approvals = append(f.approvals, approved.ApprovalID)
		if cancel != nil {
			cancel()
			return approved, authority, context.Canceled
		}
		return approved, authority, nil
	}
	return b
}

func (f *workspaceCancelFixture) source(t *testing.T, run string) flow.ExecutionOperationSource {
	t.Helper()
	source, err := f.rt.root.flow.ReadExecutionOperationSource(t.Context(), "project", run, "workspace")
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func (f *workspaceCancelFixture) pause(t *testing.T, paused bool, id string) {
	t.Helper()
	current, err := f.rt.root.flow.QueryExecutionControl(t.Context(), f.api.flowCaller(), "project")
	if err != nil {
		t.Fatal(err)
	}
	localResult[flow.ExecutionControlReceipt](t, f.api, f.token, "/api/flow/control", flow.SetExecutionPausedCommand{Project: "project", CommandID: id,
		ExpectedScopeRevision: current.ScopeRevision, ExpectedRevision: current.Control.Revision, Paused: paused, Reason: "fixture operator controls admission"})
}

func (f *workspaceCancelFixture) plainWake(t *testing.T, id string, original flow.ExecutionOperationSource, files map[string][32]byte) {
	t.Helper()
	localResult[sessionObservation](t, f.api, f.token, "/api/development/wake", sessionWakeCommand{Project: "project"})
	receipt, err := f.rt.agents.DispatchNext(t.Context(), f.claim(id), f.processBinding(t, nil))
	if !errors.Is(err, studio.ErrConflict) || receipt.RunID != "" {
		t.Errorf("%s admitted canceled work: receipt=%+v err=%v", id, receipt, err)
	}
	f.assertStopped(t, original, files)
}

func (f *workspaceCancelFixture) assertOriginal(t *testing.T, original flow.ExecutionOperationSource) {
	t.Helper()
	after := f.source(t, original.Request.RunID)
	if after.RunState != "suspended" || after.CurrentEpoch != original.CurrentEpoch || after.CurrentClaimToken != original.CurrentClaimToken ||
		!reflect.DeepEqual(after.Request, original.Request) || !reflect.DeepEqual(after.Result, original.Result) || after.ResultDigest != original.ResultDigest {
		t.Fatal("recovery rewrote the original canceled Run/result/claim")
	}
	if _, err := f.rt.agents.store.NodeRunManifest(t.Context(), "project", original.Request.RunID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("canceled Run acquired a model admission", err)
	}
}

func (f *workspaceCancelFixture) assertStopped(t *testing.T, original flow.ExecutionOperationSource, files map[string][32]byte) {
	t.Helper()
	f.assertOriginal(t, original)
	state, err := f.rt.root.flow.QueryRuntime(t.Context(), "project", "goal")
	if err != nil || state.Snapshot.Nodes["implement"].State != flow.NodeParked || state.Nodes["implement"].LatestRun != original.Request.RunID || state.Nodes["implement"].SlotState != "quarantined" {
		t.Fatalf("canceled Node lost its parked protection: %+v err=%v", state.Nodes["implement"], err)
	}
	if _, err := f.rt.root.flow.QueryExecutionWake(t.Context(), "project", original.Request.RunID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("plain wake manufactured explicit Task intent", err)
	}
	counts := workspaceCancelCounts(t, f.rt)
	if counts != ([5]int{}) || f.wire.calls.Load() != 0 || len(f.claims) != 1 {
		t.Fatalf("canceled work started before explicit resume: model/http/tool/process/seal=%v wire=%d claims=%d", counts, f.wire.calls.Load(), len(f.claims))
	}
	if !reflect.DeepEqual(files, workspaceCancelFiles(t, f.workspaces[0])) {
		t.Fatal("plain wake/reopen changed original files, index, HEAD, intent or receipt")
	}
	var runs, artifacts, resources int
	err = f.rt.database.QueryRow(`SELECT (SELECT count(*) FROM flow_runs WHERE node_id='implement'),
		(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?),
		(SELECT count(*) FROM flow_execution_resources WHERE run_id=?)`, original.Request.RunID, original.Request.RunID).Scan(&runs, &artifacts, &resources)
	if err != nil || runs != 1 || artifacts != 0 || resources != 1 {
		t.Fatal("canceled Run was replaced or lost resource protection", runs, artifacts, resources, err)
	}
}

func (f *workspaceCancelFixture) assertResumed(t *testing.T, original flow.ExecutionOperationSource, workspace studio.WorktreeReceipt, files map[string][32]byte, result flow.SettleReceipt) {
	t.Helper()
	f.assertOriginal(t, original)
	f.assertResumeLineage(t, original, workspace, result)
	m, err := f.rt.agents.store.NodeRunManifest(t.Context(), "project", result.RunID)
	if err != nil || m.Admission.Execution.Workspace != workspace.Path || m.Admission.Execution.ApprovalID != f.approvals[1] {
		t.Fatal("resumed model did not use authenticated original workspace", err)
	}
	counts := workspaceCancelCounts(t, f.rt)
	if counts != ([5]int{1, 2, 1, 0, 1}) || f.wire.calls.Load() != 2 {
		t.Fatalf("resumed execution duplicated model/Tool/submission: counts=%v provider=%d", counts, f.wire.calls.Load())
	}
	after := workspaceCancelFiles(t, workspace)
	added := filepath.Join(workspace.Path, "after-resume.txt")
	if after[added] != sha256.Sum256([]byte("resumed once\n")) {
		t.Fatal("normal provider Tool did not produce the expected file")
	}
	delete(after, added)
	if !reflect.DeepEqual(after, files) {
		t.Fatal("resumed submission changed pre-existing files/index/allocation evidence")
	}
	submission, _, _, found, err := f.rt.agents.store.ReadImplementationSubmissionResult(t.Context(), result.RunID)
	if err != nil || !found || submission.AgentRun != m.ID || submission.WorkspaceNodeRun != workspace.Origin.RunID || submission.WorkspaceOwner != workspace.Owner {
		t.Fatal("owner submission lost original allocation lineage", err)
	}
}

func (f *workspaceCancelFixture) assertResumeLineage(t *testing.T, original flow.ExecutionOperationSource, workspace studio.WorktreeReceipt, result flow.SettleReceipt) {
	t.Helper()
	if result.RunID == "" || result.RunID == original.Request.RunID || len(result.Artifacts) != 1 || result.Artifacts["submission"].ProducerRun != result.RunID || len(f.claims) != 2 {
		t.Fatal("explicit request did not complete one replacement Implement Run", result, len(f.claims))
	}
	q := f.claims[1]
	if q.RunID != result.RunID || q.ResumeExisting || !reflect.DeepEqual(q.ReplacedRuns, []string{original.Request.RunID}) || q.Epoch <= original.Request.Epoch || f.workspaces[1] != workspace || f.approvals[0] == f.approvals[1] {
		t.Fatal("replacement lost original workspace lineage or fresh authority", q.RunID)
	}
}

func workspaceCancelCounts(t *testing.T, rt *bridgeRuntime) (counts [5]int) {
	t.Helper()
	err := rt.database.QueryRow(`SELECT (SELECT count(*) FROM studio_runs), (SELECT count(*) FROM studio_http_intents),
		(SELECT count(*) FROM studio_tool_calls), (SELECT count(*) FROM studio_process_calls),
		(SELECT count(*) FROM studio_implementation_submissions)`).Scan(&counts[0], &counts[1], &counts[2], &counts[3], &counts[4])
	if err != nil {
		t.Fatal(err)
	}
	return counts
}

func workspaceCancelFiles(t *testing.T, w studio.WorktreeReceipt) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	read := func(path string) {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out[path] = sha256.Sum256(body)
	}
	if err := filepath.WalkDir(w.Path, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			read(path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(w.GitDir, "index"), filepath.Join(w.GitDir, "HEAD"), filepath.Join(filepath.Dir(w.Path), "intent.json"), filepath.Join(filepath.Dir(w.Path), "receipt.json")} {
		read(path)
	}
	return out
}

func workspaceCancelBudget(t *testing.T, rt *bridgeRuntime) []byte {
	t.Helper()
	var raw []byte
	if err := rt.database.QueryRow(`SELECT summary FROM studio_budget_accounts`).Scan(&raw); err != nil || !json.Valid(raw) {
		t.Fatal("missing cumulative owner budget", err)
	}
	return raw
}

type workspaceCancelWire struct {
	bootstrap *productionWireFixture
	calls     atomic.Int64
}

func (f *workspaceCancelWire) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.String() != studio.CodexProfile().Endpoint {
		return f.bootstrap.RoundTrip(r)
	}
	f.calls.Add(1)
	var request struct {
		Tools []struct{ Name string }
		Input []struct{ Type, Output string }
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		return nil, err
	}
	write, process, done := false, false, false
	for _, tool := range request.Tools {
		write = write || tool.Name == "workspace_write"
		process = process || tool.Name == "process_run"
	}
	if !write || !process {
		return nil, fmt.Errorf("authentic coding capabilities missing: workspace_write=%t process_run=%t", write, process)
	}
	for _, item := range request.Input {
		if item.Type == "function_call_output" {
			var result struct{ Status string }
			if json.Unmarshal([]byte(item.Output), &result) != nil || result.Status != "succeeded" || done {
				return nil, errors.New("expected exactly one successful workspace Tool")
			}
			done = true
		}
	}
	body := developmentStream(`{"contract":"implementation_result","summary":"resumed exactly once"}`, "", "")
	if !done {
		body = developmentStream("", "workspace_write", `{"path":"after-resume.txt","content":"resumed once\n"}`)
	}
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}
