//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func reconcilePreservedSubmission(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest) flow.RuntimeQuery {
	t.Helper()
	source, err := rt.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, "seal-submission")
	if err != nil {
		t.Fatal(err)
	}
	t.Log("submission recovery source state", source.RunState)
	if _, err = rt.agents.acceptSubmissionReceipt(t.Context(), source); err != nil {
		t.Fatal("direct receipt recovery", err)
	}
	if err = rt.agents.reconcileExecutionOperations(t.Context(), q.Project, nil); err != nil {
		t.Fatal("completed seal did not reconcile and replay after takeover", err)
	}
	state, err := rt.root.flow.QueryRuntime(t.Context(), q.Project, q.Goal)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func assertDevelopmentPreservedCompletion(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, workspace studio.WorktreeReceipt) {
	t.Helper()
	preserved, err := studio.ReadWorkflowPreservation(t.Context(), workspace, q.WorkflowRun, q.ContextKey, q.RunID)
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err = rt.database.QueryRow(`SELECT evidence FROM flow_completion_checkpoints WHERE project=? AND workflow_id=? AND work_unit=?`, q.Project, q.WorkflowRun, q.WorkUnit).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var checkpoint flow.CompletionCheckpoint
	if err = json.Unmarshal(raw, &checkpoint); err != nil {
		t.Fatal(err)
	}
	if checkpoint.Commit != preserved.Commit || checkpoint.Tree != preserved.Tree || checkpoint.Session == "" || checkpoint.LedgerRevision <= 0 || checkpoint.SourceExecution != q.RunID {
		t.Fatal("completion detached from immutable preservation/session", checkpoint, preserved)
	}
	m, err := rt.agents.store.WorkExecutionManifest(t.Context(), string(q.Project), q.RunID)
	if err != nil {
		t.Fatal(err)
	}
	head, err := rt.agents.store.SessionRunHead(t.Context(), string(q.Project), m.ID)
	if err != nil || head.Session != checkpoint.Session || head.Revision != checkpoint.LedgerRevision {
		t.Fatal("source ledger changed", head, checkpoint, err)
	}
}

func TestDevelopmentStoppedWorkPreservesWithoutCompletion(t *testing.T) {
	rt, b, wire, _, _ := developmentRuntime(t, nil, nil, 0)
	repo, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	q := developmentClaim(t, rt, "snapshot-stop", developmentResources(bundle, b.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var calls atomic.Int32
	handler := developmentModelHandler(t, nil, nil, 0, new(string))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if calls.Add(1) == 2 {
			_, err := rt.root.flow.StopExecution(t.Context(), flow.ExecutionControlCaller{Project: q.Project, Principal: "fixture", Operator: true, AuthorityRevision: "fixture"}, flow.StopExecutionCommand{Target: flow.ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}, CommandID: "stop-checkpoint-fixture", Reason: "explicit Stop"})
			if err != nil {
				t.Error(err)
			}
			cancel()
			return
		}
		handler(w, request)
	}))
	t.Cleanup(server.Close)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: developmentWire{wire, server.Client(), server.URL}})
	rt.agents.codex = studio.NewCodexExecutor(rt.agents.store)
	_, err := executeDevelopmentResult(ctx, rt, q, b)
	t.Log("stopped execution evidence", err)
	if err == nil || (!errors.Is(err, context.Canceled) && ctx.Err() == nil) {
		t.Fatal("expected canceled execution", err)
	}
	workspace := readDevelopmentWorkspace(t, b.Development.WorktreeRoot)
	preserved, err := studio.ReadWorkflowPreservation(t.Context(), workspace, q.WorkflowRun, q.ContextKey, "snapshot-"+q.RunID)
	if err != nil || preserved.Commit == workspace.BaseCommit {
		t.Fatal("dirty stop snapshot missing", preserved, err)
	}
	var completions int
	if err = rt.database.QueryRow(`SELECT count(*) FROM flow_completion_checkpoints WHERE source_attempt=?`, q.RunID).Scan(&completions); err != nil || completions != 0 {
		t.Fatal("Stop advanced completion", completions, err)
	}
	if got := developmentGit(t, workspace.Path, "rev-parse", "HEAD"); got != workspace.BaseCommit {
		t.Fatal("snapshot changed HEAD", got)
	}
}
