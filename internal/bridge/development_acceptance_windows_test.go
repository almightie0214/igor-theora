//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestDevelopmentFullTask(t *testing.T) {
	rt, b := developmentRuntimeFixture(t)
	repo, base, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	q := developmentClaim(t, rt, "implement", developmentResources(bundle, b.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	if receipt := executeDevelopmentFixture(t, rt, q, b); len(receipt.Artifacts) != 1 {
		var outcome string
		queryErr := rt.database.QueryRow(`SELECT json_object('class',json_extract(result,'$.Class'),'reason',json_extract(result,'$.Reason'),'outcome',json_extract(result,'$.Outcome')) FROM flow_execution_records WHERE id=?`, q.RunID).Scan(&outcome)
		t.Fatal(receipt, outcome, queryErr)
	}
	candidate := reviewDevelopmentFixture(t, rt, b, "first")
	b.Development.Stage = flow.DevelopmentPublish
	bundle = currentDevelopmentBundle(t, rt)
	q = developmentClaim(t, rt, "publish", developmentResources(bundle, b.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, q, b)
	if err := rt.agents.reconcilePublications(t.Context(), q.Project, func(flow.GoalID, flow.TaskID) (studio.IntegrationGitTarget, bool) { return target, true }); err != nil {
		t.Fatal(err)
	}
	assertDevelopmentPublished(t, rt, repo, base, target, candidate)
	if _, err := rt.database.Exec(`UPDATE flow_execution_operations SET state='active' WHERE operation_id='finalize'`); err != nil {
		t.Fatal(err)
	}
	if err := rt.agents.reconcileExecutionOperations(t.Context(), "project", nil); err != nil {
		t.Fatal("completed finalization operation did not reconcile", err)
	}
	var settledOperations int
	if err := rt.database.QueryRow(`SELECT count(*) FROM flow_execution_operations WHERE operation_id IN ('seal-submission','finalize') AND effect_key=? AND state='settled'`, repo).Scan(&settledOperations); err != nil || settledOperations != 2 {
		t.Fatal("finalization operations were not settled", settledOperations, err)
	}
	assertCurrentWorkflowBudgetAfterPublication(t, rt, q)
}

func TestDevelopmentSubmissionSettlementReplayDoesNotRepeatModel(t *testing.T) {
	rt, b := developmentRuntimeFixture(t)
	repo, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	q := developmentClaim(t, rt, "implement-lost-settlement", developmentResources(bundle, b.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	if _, err := rt.database.Exec(`CREATE TRIGGER fail_submission_handoff BEFORE INSERT ON flow_development_handoffs BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	_, err := executeDevelopmentResult(context.Background(), rt, q, b)
	if err == nil {
		t.Fatal("lost Flow settlement was reported successful")
	}
	if _, err = rt.database.Exec(`DROP TRIGGER fail_submission_handoff`); err != nil {
		t.Fatal(err)
	}
	var intents, seals, handoffs int
	if err = rt.database.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&intents); err != nil {
		t.Fatal(err)
	}
	if err = rt.database.QueryRow(`SELECT count(*) FROM studio_implementation_submissions`).Scan(&seals); err != nil || seals != 1 {
		t.Fatal("sealed submission receipt missing", seals, err)
	}
	workspace := readDevelopmentWorkspace(t, b.Development.WorktreeRoot)
	if err = os.WriteFile(filepath.Join(workspace.Path, "source.txt"), []byte("changed after durable seal\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = rt.database.Exec(`UPDATE flow_execution_operations SET state='active' WHERE run_id=? AND operation_id='seal-submission'`, q.RunID); err != nil {
		t.Fatal(err)
	}
	reopenDevelopmentFlow(t, rt)
	state := reconcilePreservedSubmission(t, rt, q)
	var after int
	if err = rt.database.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&after); err != nil || after != intents {
		t.Fatal("model invocation repeated", intents, after, err)
	}
	if err = rt.database.QueryRow(`SELECT count(*) FROM flow_development_handoffs`).Scan(&handoffs); err != nil || handoffs != 1 || state.Snapshot.Units[q.WorkUnit].Outputs["submission"].ProducerRun != q.RunID {
		t.Fatal("submission replay did not converge", handoffs, err)
	}
	assertDevelopmentPreservedCompletion(t, rt, q, workspace)
}

func TestDevelopmentFinalizationReceiptReconcilesBeforeTransferredReplay(t *testing.T) {
	rt, b := developmentRuntimeFixture(t)
	repo, _, target := developmentRepository(t)
	root := t.TempDir()
	bundle := publishDevelopmentFixture(t, rt, target)
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: root, Stage: flow.DevelopmentImplement}
	source := developmentClaim(t, rt, "implement-before-finalization-loss", developmentResources(bundle, root, repo, target.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, source, b)
	b.Development.Stage = flow.DevelopmentFinalize
	resources := developmentResources(currentDevelopmentBundle(t, rt), root, repo, target.RepositoryRefKey)
	finalizer := developmentClaim(t, rt, "finalization-settlement-loss", resources)
	if _, err := rt.database.Exec(`CREATE TRIGGER fail_finalize_operation BEFORE UPDATE OF state ON flow_execution_operations WHEN OLD.operation_id='finalize' AND NEW.state='settled' BEGIN SELECT RAISE(ABORT,'lost finalize settlement'); END`); err != nil {
		t.Fatal(err)
	}
	material, err := rt.agents.developmentMaterial(t.Context(), finalizer, b)
	if err != nil {
		t.Fatal(err)
	}
	_, err = rt.agents.developmentFinalize(t.Context(), finalizer, b, material)
	if err == nil {
		t.Fatal("lost finalization settlement was reported successful")
	}
	if _, err = rt.database.Exec(`DROP TRIGGER fail_finalize_operation`); err != nil {
		t.Fatal(err)
	}
	reopenDevelopmentFlow(t, rt)
	receipt, err := rt.agents.dispatchNextFixture(t.Context(), flow.ClaimCommand{Project: finalizer.Project, Goal: finalizer.Goal, CommandID: "recover-finalization", Resources: resources}, b)
	if err != nil || receipt.Artifacts["implementation"].ProducerRun != finalizer.RunID {
		t.Fatal("completed finalization did not reconcile and replay after takeover", receipt, err)
	}
	var finalizations int
	if err = rt.database.QueryRow(`SELECT count(*) FROM studio_implementation_finalizations WHERE finalization_run=? AND state='completed'`, finalizer.RunID).Scan(&finalizations); err != nil || finalizations != 1 {
		t.Fatal("finalization recaptured after takeover", finalizations, err)
	}
}

func reopenDevelopmentFlow(t *testing.T, rt *bridgeRuntime) {
	t.Helper()
	reopened, err := flow.Open(t.Context(), rt.database)
	if err != nil {
		t.Fatal(err)
	}
	if err = reopened.Initialize(t.Context(), flow.RuntimePolicy{}); err != nil {
		t.Fatal(err)
	}
	rt.root.flow = reopened
	rt.agents = newAgentRuntime(rt.root)
}

func TestDevelopmentFinalizerProtectsChangedWorkspaceAndResumesOriginalInput(t *testing.T) {
	rt, b := developmentRuntimeFixture(t)
	repo, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	root := t.TempDir()
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: root, Stage: flow.DevelopmentImplement}
	q := developmentClaim(t, rt, "implement-before-change", developmentResources(bundle, root, repo, target.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, q, b)
	workspace := readDevelopmentWorkspace(t, root)
	path := filepath.Join(workspace.Path, "source.txt")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("foreign change\n"), 0600); err != nil {
		t.Fatal(err)
	}
	b.Development.Stage = flow.DevelopmentFinalize
	finalizer := developmentClaim(t, rt, "finalize-changed", developmentResources(currentDevelopmentBundle(t, rt), root, repo, target.RepositoryRefKey))
	originalResult := assertChangedFinalizerProtected(t, rt, finalizer, b)
	if err = os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	// This owner-action regression complements the real close/reopen Finalize
	// takeover fixture. Only the fixture restores the original input; recovery
	// cannot rewrite the caller's changed files to manufacture a matching digest.
	if err = rt.agents.reconcileExecutionOperations(t.Context(), finalizer.Project, func(context.Context, flow.ExecutionOperationSource) (AgentBinding, error) { return b, nil }); err != nil {
		t.Fatal("owner could not finish the original protected finalization", err)
	}
	assertChangedFinalizerCompleted(t, rt, finalizer, originalResult)
	b.Development.Stage = flow.DevelopmentPrepare
	next := developmentClaim(t, rt, "prepare-restored-input", developmentResources(currentDevelopmentBundle(t, rt), root, repo, target.RepositoryRefKey))
	if result := executeDevelopmentFixture(t, rt, next, b); len(result.Artifacts) != 1 {
		t.Fatal("normal workflow did not consume recovered finalization", result)
	}
}

func assertChangedFinalizerProtected(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, b AgentBinding) []byte {
	t.Helper()
	_, err := executeDevelopmentResult(t.Context(), rt, q, b)
	if !errors.Is(err, studio.ErrConflict) {
		t.Fatal("changed input was not rejected by its owner", err)
	}
	source, err := rt.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, "finalize")
	if err != nil || source.RunState != "suspended" || source.Operation.State != "unknown" {
		t.Fatal("possible prospective-index effects were falsely cleared", source, err)
	}
	var artifacts, protected, active int
	if err = rt.database.QueryRow(`SELECT
(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?),
(SELECT count(*) FROM flow_execution_operations WHERE project='project' AND run_id=? AND operation_id='finalize' AND state='unknown'),
(SELECT count(*) FROM studio_implementation_finalizations WHERE finalization_run=? AND state='active')`, q.RunID, q.RunID, q.RunID).Scan(&artifacts, &protected, &active); err != nil || artifacts != 0 || protected != 1 || active != 1 {
		t.Fatal("changed workspace lost its original effect protection", artifacts, protected, active, err)
	}
	return source.Result
}

func assertChangedFinalizerCompleted(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, before []byte) {
	t.Helper()
	source, err := rt.root.flow.ReadExecutionOperationSource(t.Context(), q.Project, q.RunID, "finalize")
	if err != nil || source.Operation.State != "settled" || !bytes.Equal(before, source.Result) {
		t.Fatal("completion rewrote original uncertain result", source, err)
	}
	var artifacts, completed int
	if err = rt.database.QueryRow(`SELECT
(SELECT count(*) FROM flow_artifacts WHERE producer_run_id=?),
(SELECT count(*) FROM studio_implementation_finalizations WHERE finalization_run=? AND state='completed')`, q.RunID, q.RunID).Scan(&artifacts, &completed); err != nil || artifacts != 1 || completed != 1 {
		t.Fatal("original finalizer did not complete exactly once", artifacts, completed, err)
	}
}

func publishDevelopmentFixture(t *testing.T, rt *bridgeRuntime, target studio.IntegrationGitTarget) flow.GoalBundle {
	t.Helper()
	bundle := developmentBundle()
	publishDevelopmentBundleFixture(t, rt, target, bundle)
	return currentDevelopmentBundle(t, rt)
}

func publishDevelopmentBundleFixture(t *testing.T, rt *bridgeRuntime, target studio.IntegrationGitTarget, bundle flow.GoalBundle) {
	t.Helper()
	ctx := context.Background()
	if _, err := rt.root.flow.Publish(ctx, flow.PublishCommand{Project: bundle.Project, CommandID: "publish", Bundle: bundle}); err != nil {
		t.Fatal(err)
	}
	approveFlowFixture(t, rt.root.flow, bundle.Project)
	startDevelopmentTask(t, &developmentSession{rt: rt}, flow.ExecutionControlCaller{Project: bundle.Project, Principal: "fixture", Operator: true, AuthorityRevision: "fixture"}, flow.ExecutionTarget{Project: bundle.Project, Goal: bundle.ID, Task: bundle.Tasks[0].ID}, "start-development-fixture")
	q := developmentClaim(t, rt, "input", nil)
	c := fakeResult(q)
	for _, p := range bundle.Tasks[0].Workflow.Units[0].Outputs {
		value := p.Name
		if p.Name == "target" {
			value = target.RepositoryRefKey
		}
		raw, _ := json.Marshal(value)
		c.Outputs = append(c.Outputs, flow.ArtifactOutput{Port: p.Name, Type: p.Type, Payload: raw, Digest: sha256.Sum256(raw)})
	}
	if _, err := rt.root.flow.Settle(ctx, c); err != nil {
		t.Fatal(err)
	}
}

func currentDevelopmentBundle(t *testing.T, rt *bridgeRuntime) flow.GoalBundle {
	t.Helper()
	b, err := rt.root.flow.QueryBundle(context.Background(), "project", "goal", 0)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func reviewDevelopmentFixture(t *testing.T, rt *bridgeRuntime, b AgentBinding, id string) studio.CandidateArtifact {
	t.Helper()
	d := b.Development
	d.Stage = flow.DevelopmentFinalize
	bundle := currentDevelopmentBundle(t, rt)
	q := developmentClaim(t, rt, id+"-finalize", developmentResources(bundle, d.WorktreeRoot, d.GitRepository, d.IntegrationGitTarget.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, q, b)
	d.Stage, d.WorktreeRoot = flow.DevelopmentPrepare, t.TempDir()
	bundle = currentDevelopmentBundle(t, rt)
	q = developmentClaim(t, rt, id+"-prepare", developmentResources(bundle, d.WorktreeRoot, d.GitRepository, d.IntegrationGitTarget.RepositoryRefKey))
	executeDevelopmentFixture(t, rt, q, b)
	d.Stage = flow.DevelopmentGate
	q = developmentClaim(t, rt, id+"-gate", developmentResources(bundle, d.WorktreeRoot, d.GitRepository, d.IntegrationGitTarget.RepositoryRefKey))
	material, err := rt.root.flow.ReadClaimMaterial(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	var envelope PreparationArtifact
	if err = developmentInput(material, "preparation", &envelope); err != nil {
		t.Fatal(err)
	}
	candidate, err := studio.ReadCandidate(context.Background(), d.GitRepository, studio.CandidateReference(*envelope.Candidate))
	if err != nil {
		t.Fatal(err)
	}
	workspace := readDevelopmentWorkspace(t, d.WorktreeRoot)
	if workspace.Origin.RunID != candidate.Preparation.RunID {
		t.Fatal("wrong prepare allocation")
	}
	scratch := makeDevelopmentScratch(t, d.WorktreeRoot)
	d.Gate = developmentGateApproval(t, rt, studio.CandidateReference(*envelope.Candidate), workspace, scratch)
	d.GateCurrent = func(ctx context.Context, p studio.ProcessApproval) error {
		return rt.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{workspace.Path, scratch}})
	}
	executeDevelopmentFixture(t, rt, q, b)
	d.Stage = flow.DevelopmentReview
	b.Crew.Agent, b.Crew.Tools = crew.AgentID(crew.RoleReviewer), []crew.ToolID{"context.search", "source.read", "workspace.read"}
	b.Execution.Scratch = t.TempDir()
	q = developmentClaim(t, rt, id+"-review", nil)
	executeDevelopmentFixture(t, rt, q, b)
	return candidate
}

func assertDevelopmentPublished(t *testing.T, rt *bridgeRuntime, repo, base string, target studio.IntegrationGitTarget, candidate studio.CandidateArtifact) {
	t.Helper()
	state, err := rt.root.flow.QueryRuntime(context.Background(), "project", "goal")
	if err != nil || state.Tasks["task"] != flow.TaskSucceeded {
		t.Fatal(state, err)
	}
	if developmentGit(t, target.GitRepository, "rev-parse", target.BranchRef) != candidate.Commit || developmentGit(t, repo, "rev-parse", "HEAD") != base {
		t.Fatal("publication/source identity")
	}
	t.Logf("C/H/M lineage H=%s M=%s tree=%s prepare=%s", candidate.Head, candidate.Commit, candidate.Tree, candidate.Preparation.RunID)
}

func developmentClaim(t *testing.T, rt *bridgeRuntime, id string, resources map[flow.WorkID]flow.ExecutionResources) flow.ExecutionRequest {
	t.Helper()
	resources = developmentCurrentResources(t, rt, resources)
	receipt, err := rt.root.flow.Claim(context.Background(), flow.ClaimCommand{Project: "project", Goal: "goal", CommandID: "claim-" + id, Resources: resources, ReplayClass: flow.ReplayUnknown})
	if err != nil || receipt.Request == nil {
		t.Fatalf("claim %s: %+v %v", id, receipt, err)
	}
	return *receipt.Request
}
func developmentResources(bundle flow.GoalBundle, root, repo, target string) map[flow.WorkID]flow.ExecutionResources {
	resources := map[flow.WorkID]flow.ExecutionResources{}
	for _, task := range bundle.Tasks {
		for _, node := range task.Workflow.Units {
			scope := flow.ExecutionResources{WritePaths: []string{root}, OperationKeys: []string{repo}}
			if node.ContextKey != "" {
				scope.OperationKeys = append(scope.OperationKeys, checkpointOperationKey(repo, task.Workflow.WorkflowRun, node.ContextKey))
			}
			if fixtureDevelopmentStage(task.Workflow, node.ID) == flow.DevelopmentPublish {
				scope.EffectKeys = []string{target}
			}
			resources[node.ID] = scope
		}
	}
	return resources
}

func fixtureDevelopmentStage(graph flow.WorkflowSpecification, node flow.WorkID) flow.DevelopmentStage {
	if graph.Development != nil {
		for _, binding := range graph.Development.Units {
			if binding.ID == node {
				return binding.Stage
			}
		}
	}
	return ""
}
func executeDevelopmentFixture(t *testing.T, rt *bridgeRuntime, q flow.ExecutionRequest, b AgentBinding) flow.SettleReceipt {
	t.Helper()
	receipt, err := executeDevelopmentResult(context.Background(), rt, q, b)
	if err != nil {
		t.Fatal(q.WorkUnit, err)
	}
	return receipt
}

func executeDevelopmentResult(ctx context.Context, rt *bridgeRuntime, q flow.ExecutionRequest, b AgentBinding) (flow.SettleReceipt, error) {
	command, executeErr := rt.agents.withDispatch(ctx, q, func(ctx context.Context) (flow.SettleCommand, error) {
		return rt.agents.executeCommand(ctx, q, b)
	})
	if command.RunID == "" {
		return flow.SettleReceipt{}, executeErr
	}
	if _, err := rt.root.flow.ObserveExecution(context.WithoutCancel(ctx), command); err != nil {
		return flow.SettleReceipt{}, errors.Join(executeErr, err)
	}
	receipt, err := rt.root.flow.AcceptExecution(context.WithoutCancel(ctx), command)
	return receipt, errors.Join(executeErr, err)
}
func developmentGateApproval(t *testing.T, rt *bridgeRuntime, candidate studio.CandidateReference, workspace studio.WorktreeReceipt, scratch string) studio.StructuralGateCommand {
	t.Helper()
	executable, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	command := studio.StructuralGateCommand{Candidate: candidate, Workspace: workspace, GoExecutable: executable, Execution: studio.ExecutionScope{Workspace: workspace.Path, Scratch: scratch, Profile: "trusted-local-" + runtime.GOOS, Platform: runtime.GOOS + "/" + runtime.GOARCH}}
	command.Execution.ScopeDigest = studio.StructuralGateScopeDigest(command)
	var profile studio.ProcessProfile
	for _, p := range studio.ProcessProfiles() {
		if p.ID == command.Execution.Profile {
			profile = p
		}
	}
	approval, err := rt.agents.store.ApproveProcess(context.Background(), studio.ProcessCaller{Project: "project", Principal: "fixture", PolicyRevision: "fixture", Operator: true}, studio.ApprovalCommand{Project: "project", Command: "gate-" + scratch, Approver: "fixture", PolicyRevision: "fixture", Profile: profile.ID, Platform: profile.Platform, ScopeDigest: command.Execution.ScopeDigest, RiskDigest: profile.RiskDigest, ApprovedAt: time.Now().Add(-time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	command.Execution.ApprovalID = approval.ID
	return command
}

func TestDevelopmentNestedParents(t *testing.T) {
	rt, b := developmentRuntimeFixture(t)
	repo, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: t.TempDir(), Stage: flow.DevelopmentImplement}
	q := developmentClaim(t, rt, "nested-implement", developmentResources(bundle, b.Development.WorktreeRoot, repo, target.RepositoryRefKey))
	if receipt := executeDevelopmentFixture(t, rt, q, b); len(receipt.Artifacts) != 1 {
		t.Fatal(receipt)
	}
	m := developmentManifest(t, rt, q.RunID)
	files, err := filepath.Glob(filepath.Join(m.Admission.Execution.Workspace, "nested", "parents", "*.txt"))
	if err != nil || len(files) != 1 {
		t.Fatal("nested file missing", files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil || string(data) != "implemented\n" {
		t.Fatalf("nested file content: %q %v", data, err)
	}
	t.Log("normal Implement fixture created the nested file with exact expected bytes")
}

// Fixture inputs name authored work. Claims always carry the concrete current
// workflow units produced by the official Start boundary.
func developmentCurrentResources(t *testing.T, rt *bridgeRuntime, authored map[flow.WorkID]flow.ExecutionResources) map[flow.WorkID]flow.ExecutionResources {
	t.Helper()
	if authored == nil {
		return nil
	}
	state, err := rt.root.flow.QueryRuntime(t.Context(), "project", "goal")
	if err != nil {
		t.Fatal(err)
	}
	current := make(map[flow.WorkID]flow.ExecutionResources, len(authored))
	for id, resources := range authored {
		current[id] = resources
		for _, task := range state.Snapshot.Bundle.Tasks {
			for _, unit := range task.Workflow.Units {
				if unit.AuthoredWork == id && unit.ID != id {
					delete(current, id)
					current[unit.ID] = resources
				}
			}
		}
	}
	return current
}
