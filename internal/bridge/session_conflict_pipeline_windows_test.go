//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestSessionConflictCommonInvestigationPipeline(t *testing.T) {
	for _, mode := range []flow.ConflictRepairAction{flow.ConflictOriginalImplementer, flow.ConflictIsolatedFixer} {
		t.Run(string(mode), func(t *testing.T) { testSessionConflictCommonInvestigation(t, mode) })
	}
}

func TestSessionConflictTargetMovesAfterFixStartRevalidatesCurrentHead(t *testing.T) {
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	moved := make(chan string, 1)
	installConflictModelWithHooks(t, f, flow.ConflictOriginalImplementer, conflictModelHooks{OnFixStarted: func() {
		moved <- advanceConflictTargetAfterFixStart(t, f)
	}})
	registerConflictTask(t, f, flow.ConflictOriginalImplementer)
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	source := waitSessionConflict(t, f)
	waitConflictPublication(t, f, source)
	assertSessionConflictResult(t, f, source, flow.ConflictOriginalImplementer)

	var movedHead string
	select {
	case movedHead = <-moved:
	default:
		t.Fatal("target did not move after Fix admission")
	}
	var raw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT evidence FROM flow_integration_intents WHERE project='project'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var intent flow.IntegrationIntent
	if json.Unmarshal(raw, &intent) != nil || intent.Candidate.Binding.Head != movedHead || intent.Candidate.PrepareRun == source.RunID {
		t.Fatal("publication did not use fresh post-Fix target validation", intent.Candidate, movedHead, source.RunID)
	}
	if body := developmentGit(t, f.target.GitRepository, "show", f.target.BranchRef+":during-fix.txt"); body != "moved-during-fix" {
		t.Fatal("fresh candidate dropped target movement", body)
	}
}

func testSessionConflictCommonInvestigation(t *testing.T, mode flow.ConflictRepairAction) {
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	installConflictModel(t, f, mode)
	registerConflictTask(t, f, mode)
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	n := waitSessionConflict(t, f)
	waitReleasedConflict(t, f, n)
	waitConflictPublication(t, f, n)
	assertSessionConflictResult(t, f, n, mode)

	items, err := f.server.runtime.root.flow.QueryInvestigations(t.Context(), n.Project)
	if err != nil || len(items) != 1 || items[0].Source.Conflict == nil || items[0].Decision == nil || !items[0].Decision.Resumed {
		t.Fatal("conflict did not use the common Investigation workflow", items, err)
	}
	var legacyTables int
	if err = f.server.runtime.database.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('flow_conflict_analyses','flow_conflict_repairs')`).Scan(&legacyTables); err != nil || legacyTables != 0 {
		t.Fatal("legacy conflict progress schema remains in current contract", legacyTables, err)
	}
}

func waitReleasedConflict(t *testing.T, f *sessionFixture, source flow.IntegrationConflictNotification) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		entries, err := f.server.runtime.root.flow.QueryIntegrationQueue(context.Background(), source.IntegrationGitTargetKey)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.Identity == source.Reservation && !entry.Reserved {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("settled conflict reservation was not released")
}

func waitConflictPublication(t *testing.T, f *sessionFixture, source flow.IntegrationConflictNotification) {
	t.Helper()
	const idleLimit = 90 * time.Second
	hardDeadline := time.Now().Add(4 * time.Minute)
	idleDeadline := time.Now().Add(idleLimit)
	lastProgress := ""
	for time.Now().Before(hardDeadline) && time.Now().Before(idleDeadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(context.Background(), source.Project, source.Goal)
		if err != nil {
			t.Fatal(err)
		}
		if state.Tasks[source.Task] == flow.TaskSucceeded {
			return
		}
		if progress := conflictPublicationProgress(state, source.Task); progress != lastProgress {
			lastProgress = progress
			idleDeadline = time.Now().Add(idleLimit)
		}
		for id, node := range state.Nodes {
			if node.RunState != "suspended" && node.RunState != "failed" || node.LatestRun == "" {
				continue
			}
			detail, err := f.server.runtime.root.flow.QueryRunDetail(context.Background(), source.Project, source.Goal, node.LatestRun)
			if err == nil && detail.Reason == "admission_failed" {
				t.Fatalf("conflict pipeline admission failed: node=%s observation=%+v", id, f.server.development.observe())
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	items, _ := f.server.runtime.root.flow.QueryInvestigations(context.Background(), source.Project)
	t.Logf("conflict investigations: %+v", items)
	state, _ := f.server.runtime.root.flow.QueryRuntime(context.Background(), source.Project, source.Goal)
	for id, node := range state.Nodes {
		if node.LatestRun == "" {
			continue
		}
		detail, _ := f.server.runtime.root.flow.QueryRunDetail(context.Background(), source.Project, source.Goal, node.LatestRun)
		t.Logf("conflict node=%s state=%s reasons=%v detail=%+v", id, node.RunState, node.Reasons, detail)
	}
	t.Logf("conflict bridge observation: %+v", f.server.development.observe())
	t.Fatal("common conflict recovery did not reach independently reviewed publication")
}

func conflictPublicationProgress(state flow.RuntimeQuery, task flow.TaskID) string {
	ids := make([]flow.NodeID, 0, len(state.Nodes))
	for id := range state.Nodes {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var progress strings.Builder
	fmt.Fprintf(&progress, "task=%s;", state.Tasks[task])
	for _, id := range ids {
		node := state.Nodes[id]
		fmt.Fprintf(&progress, "%s=%s/%s/%s/%d;", id, node.LatestRun, node.RunState, node.SlotState, node.RetryCount)
	}
	return progress.String()
}

func registerConflictTask(t *testing.T, f *sessionFixture, mode flow.ConflictRepairAction) {
	t.Helper()
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("cd", 32), Title: "Resolve the local conflict", Template: "development", Tasks: []GoalDraftTask{{Title: "prefer target content on conflict", Content: "Initially implement source.txt; if target changes conflict, retain the target content and pass independent review."}}}
	command, problems := authorGoal(draft, f.target.RepositoryRefKey, f.session.API.AuthorityRevision)
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	if mode == flow.ConflictIsolatedFixer {
		p := command.Bundle.Tasks[0].Graph.Development.ConflictRepair
		p.Allowed = []flow.ConflictRepairAction{flow.ConflictIsolatedFixer, flow.ConflictOriginalImplementer, flow.ConflictReprepare}
		p.PolicyReference = ""
		raw, _ := json.Marshal(p)
		digest := sha256.Sum256(raw)
		p.PolicyReference = hex.EncodeToString(digest[:])
	}
	f.bundle = command.Bundle
	f.api(t, "/api/flow/publish", command, nil)
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "policy", Limits: flow.ExecutionLimits{Concurrency: 2}, Reason: "conflict common workflow fixture"}, nil)
	var preview flow.ExecutionScopePreview
	f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}, &preview)
	f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "scope", Selection: preview.Selection, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}, nil)
}

type conflictModelHooks struct {
	OnFixStarted func()
}

func installConflictModel(t *testing.T, f *sessionFixture, mode flow.ConflictRepairAction) func() {
	return installConflictModelWithHooks(t, f, mode, conflictModelHooks{})
}

func installConflictModelWithHooks(t *testing.T, f *sessionFixture, mode flow.ConflictRepairAction, hooks conflictModelHooks) func() {
	t.Helper()
	rt := f.server.runtime
	current, err := rt.root.crew.QueryCurrent(context.Background(), "project")
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	roles := []crew.RoleID{}
	current.Registry.Roles = crew.DefaultRoles()
	for i := range current.Registry.Agents {
		a := &current.Registry.Agents[i]
		if a.Role == crew.RoleImplementer || a.Role == crew.RoleFixer {
			if !slices.Contains(a.Tools.ToolCatalog, crew.ToolID("workspace.patch")) {
				a.Tools.ToolCatalog = append(a.Tools.ToolCatalog, "workspace.patch")
				a.Tools.Authority.Agent = append(a.Tools.Authority.Agent, "workspace.patch")
				a.Tools.Scopes.Project = append(a.Tools.Scopes.Project, "workspace.patch")
				a.Tools.Scopes.RoomVisibility = append(a.Tools.Scopes.RoomVisibility, "workspace.patch")
				a.Tools.Scopes.Origin = append(a.Tools.Scopes.Origin, "workspace.patch")
				a.Tools.Scopes.ActiveCapabilities = append(a.Tools.Scopes.ActiveCapabilities, "workspace.patch")
			}
		}
	}
	for _, r := range current.Registry.Roles {
		roles = append(roles, r.ID)
	}
	contracts, err := crew.LoadRoleContracts(root, roles)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rt.root.crew.Publish(context.Background(), crew.PublishCommand{Project: current.Project, Command: "canonical-conflict-roles", ExpectedRevision: current.Revision, Registry: current.Registry, Routes: current.Routes, Contracts: contracts}); err != nil {
		t.Fatal(err)
	}
	var targetOnce, fixStartedOnce sync.Once
	worker := func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var request struct {
			Tools []struct{ Name string }
			Input []struct{ Type string }
		}
		if json.Unmarshal(raw, &request) != nil {
			t.Error("invalid native request")
			return
		}
		if conflictAnalysisRequest(request.Tools) {
			fmt.Fprint(w, developmentStream(string(conflictInvestigationResponse(t, f, mode)), "", ""))
			return
		}
		write, done := false, false
		for _, tool := range request.Tools {
			write = write || tool.Name == "workspace_patch"
		}
		for _, item := range request.Input {
			done = done || item.Type == "function_call_output"
		}
		if !write {
			fmt.Fprint(w, developmentStream(`{"contract":"findings_and_verdict","summary":"reviewed exact candidate","verdict":"pass","findings":[]}`, "", ""))
			return
		}
		// The product path no longer exposes a conflict-specific Node contract. The
		// fixture recognizes the normal Fix admission by its authenticated remaining
		// work, rather than depending on deleted Node.ConflictRepair metadata.
		fix := strings.Contains(string(raw), "Resolve the authenticated integration conflict")
		if !done {
			if fix && hooks.OnFixStarted != nil {
				fixStartedOnce.Do(hooks.OnFixStarted)
			}
			old, content := "base", "implementation"
			if fix {
				old, content = "implementation", "target"
			}
			args, _ := json.Marshal(map[string]any{"files": []studio.PatchFile{{Path: "source.txt", Operation: "update", Hunks: []studio.PatchHunk{{Old: old, New: content}}}}})
			fmt.Fprint(w, developmentStream("", "workspace_patch", string(args)))
			return
		}
		if !fix {
			targetOnce.Do(func() { advanceConflictTarget(t, f) })
		}
		contract := "implementation_result"
		if fix && mode == flow.ConflictIsolatedFixer {
			contract = "revised_artifact"
		}
		body, _ := json.Marshal(studio.LoopOutput{Contract: contract, Summary: "source updated for current assignment"})
		fmt.Fprint(w, developmentStream(string(body), "", ""))
	}
	server := httptest.NewServer(projectBudgetModel(t, worker, nil))
	t.Cleanup(server.Close)
	bind := func() {
		rt := f.server.runtime
		studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: developmentWire{newProductionWireFixture(t), server.Client(), server.URL}})
		rt.agents = newAgentRuntime(rt.root)
	}
	bind()
	return bind
}

func conflictAnalysisRequest(tools []struct{ Name string }) bool {
	if len(tools) == 0 {
		return true
	}
	for _, tool := range tools {
		if tool.Name != "source_read" {
			return false
		}
	}
	return true
}

func conflictInvestigationResponse(t *testing.T, f *sessionFixture, mode flow.ConflictRepairAction) []byte {
	t.Helper()
	items, err := f.server.runtime.root.flow.QueryInvestigations(context.Background(), "project")
	if err != nil || len(items) != 1 || items[0].Source.Conflict == nil || items[0].Analysis == nil {
		t.Error("conflict Investigation source unavailable", items, err)
		return nil
	}
	n := items[0]
	state, err := f.server.runtime.root.flow.QueryRuntime(context.Background(), "project", n.Source.Goal)
	if err != nil {
		t.Error(err)
		return nil
	}
	manifest, err := f.server.runtime.agents.store.NodeRunManifest(context.Background(), "project", state.Nodes[n.Analysis.Node].LatestRun)
	if err != nil {
		t.Error(err)
		return nil
	}
	var admission flow.GraphRevision
	var inputs map[string]flow.ArtifactBinding
	if json.Unmarshal(manifest.Admission.Origin.NodeRun.ExecutionGraph, &admission) != nil || json.Unmarshal(manifest.Admission.Origin.NodeRun.Inputs, &inputs) != nil {
		t.Error("invalid common Investigation admission")
		return nil
	}
	evidence := []string{}
	for _, name := range []string{"implementation", "target"} {
		if input, ok := inputs[name]; ok {
			evidence = append(evidence, input.ID)
		}
	}
	plan := map[string]any{
		"Source": n.Source.Run, "ResultDigest": n.Source.ResultDigest, "ExpectedRevision": admission,
		"Guidance": "repair the authenticated integration conflict and continue through the normal development workflow",
		"Evidence": evidence, "Conflict": map[string]any{"Action": mode},
	}
	body, _ := json.Marshal(map[string]any{"contract": "repair_proposal", "summary": "repair the integration conflict", "action": "continue_work", "investigation": plan})
	return body
}

func advanceConflictTarget(t *testing.T, f *sessionFixture) {
	t.Helper()
	repo := f.session.API.Development.GitRepository
	if err := os.WriteFile(filepath.Join(repo, "source.txt"), []byte("target\n"), 0600); err != nil {
		t.Fatal(err)
	}
	developmentGit(t, repo, "add", "source.txt")
	developmentGit(t, repo, "commit", "-qm", "parallel target input")
	developmentGit(t, repo, "push", f.target.GitRepository, "HEAD:"+f.target.BranchRef)
}

func advanceConflictTargetAfterFixStart(t *testing.T, f *sessionFixture) string {
	t.Helper()
	repo := f.session.API.Development.GitRepository
	external := filepath.Join(t.TempDir(), "target-during-fix")
	branch := strings.TrimPrefix(f.target.BranchRef, "refs/heads/")
	developmentGit(t, repo, "clone", "--branch", branch, f.target.GitRepository, external)
	if err := os.WriteFile(filepath.Join(external, "during-fix.txt"), []byte("moved-during-fix\n"), 0600); err != nil {
		t.Fatal(err)
	}
	developmentGit(t, external, "add", "during-fix.txt")
	developmentGit(t, external, "commit", "-qm", "move target during conflict Fix")
	developmentGit(t, external, "push", "origin", "HEAD:"+f.target.BranchRef)
	return developmentGit(t, f.target.GitRepository, "rev-parse", f.target.BranchRef)
}

func waitSessionConflict(t *testing.T, f *sessionFixture) flow.IntegrationConflictNotification {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		ns, err := f.server.runtime.root.flow.QueryIntegrationConflicts(context.Background(), "project", false)
		if err != nil {
			t.Fatal(err)
		}
		if len(ns) == 1 {
			return ns[0]
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("normal Prepare never observed the real Git conflict")
	return flow.IntegrationConflictNotification{}
}

func assertSessionConflictResult(t *testing.T, f *sessionFixture, n flow.IntegrationConflictNotification, mode flow.ConflictRepairAction) {
	t.Helper()
	ctx := context.Background()
	rt := f.server.runtime
	state, err := rt.root.flow.QueryRuntime(ctx, n.Project, n.Goal)
	if err != nil {
		t.Fatal(err)
	}
	implementationRun := state.Nodes[flow.NodeID(string(n.Task)+"-implement")].LatestRun
	original, err := rt.agents.store.NodeRunManifest(ctx, string(n.Project), implementationRun)
	if err != nil {
		t.Fatal(err)
	}
	var fixed studio.RunManifest
	for _, node := range state.Snapshot.Bundle.Tasks[0].Graph.Development.Nodes {
		if node.Stage == flow.DevelopmentFix && !node.Retired {
			fixed, err = rt.agents.store.NodeRunManifest(ctx, string(n.Project), state.Nodes[node.ID].LatestRun)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if fixed.ID == "" || (fixed.Admission.Lane == original.Admission.Lane) != (mode == flow.ConflictOriginalImplementer) {
		t.Fatal("repair session lineage", fixed.ID)
	}
	assertSessionAccounting(t, f, original, fixed)
	if mode == flow.ConflictIsolatedFixer && fixed.Admission.Execution.Workspace == original.Admission.Execution.Workspace {
		t.Fatal("isolated repair shared workspace")
	}
	if body := developmentGit(t, f.target.GitRepository, "show", f.target.BranchRef+":source.txt"); body != "target" {
		t.Fatal("resolved content not published", body)
	}
	if body := developmentGit(t, f.session.API.Development.GitRepository, "show", n.Evidence.ImplementationCommit+":source.txt"); body != "implementation" {
		t.Fatal("original immutable result changed", body)
	}
	if state.Tasks[n.Task] != flow.TaskSucceeded {
		t.Fatal("confirmed repaired publication did not complete Task", state.Tasks[n.Task])
	}
}

func assertSessionAccounting(t *testing.T, f *sessionFixture, old, fixed studio.RunManifest) {
	t.Helper()
	if fixed.Admission.Budget.PreviousRun != old.ID {
		t.Fatal("repair reset prior accounting")
	}
	before, after := sessionRecordedBudget(t, f, old.ID), sessionRecordedBudget(t, f, fixed.ID)
	if before.Identity == "" || before.Identity != after.Identity || len(after.InvocationMeters) <= len(before.InvocationMeters) {
		t.Fatal("repair did not extend the original accounting ledger")
	}
	if !reflect.DeepEqual(before.InvocationMeters, after.InvocationMeters[:len(before.InvocationMeters)]) {
		t.Fatal("repair changed prior invocation receipts")
	}
}

func sessionRecordedBudget(t *testing.T, f *sessionFixture, run studio.AgentRunID) studio.BudgetSummary {
	t.Helper()
	var raw []byte
	if err := f.server.runtime.database.QueryRow(`SELECT result FROM studio_loops WHERE run_id=?`, run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var result studio.LoopResult
	if err := json.Unmarshal(raw, &result); err != nil || result.Budget == nil {
		t.Fatal("missing native accounting evidence", err)
	}
	return *result.Budget
}
