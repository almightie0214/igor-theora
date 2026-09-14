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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestSessionConflictFixPipeline(t *testing.T) {
	for _, mode := range []flow.ConflictRepairAction{flow.ConflictOriginalImplementer, flow.ConflictIsolatedFixer} {
		t.Run(string(mode), func(t *testing.T) { testSessionConflictFix(t, mode) })
	}
}

func TestMaestroSessionConflictFixPipeline(t *testing.T) {
	for _, mode := range []flow.ConflictRepairAction{flow.ConflictOriginalImplementer, flow.ConflictIsolatedFixer} {
		t.Run(string(mode), func(t *testing.T) { testMaestroSessionConflictFix(t, mode) })
	}
}

func testMaestroSessionConflictFix(t *testing.T, mode flow.ConflictRepairAction) {
	var session bytes.Buffer
	f := newProductPipelineFixture(t, false, nil, func(c *LocalAPIConfig) { c.MaestroSession = &session })
	installConflictModel(t, f, mode)
	failedApply := make(repairFailureLog, 1)
	incidents := startProductMaestroPeer(t, session.Bytes(), failedApply)
	if mode == flow.ConflictOriginalImplementer {
		if _, err := f.server.runtime.database.Exec(`CREATE TRIGGER reject_fixture_repair BEFORE INSERT ON flow_conflict_repairs BEGIN SELECT RAISE(ABORT,'fixture crash after reservation release'); END`); err != nil {
			t.Fatal(err)
		}
	}
	registerConflictTask(t, f, mode)
	n := waitSessionConflict(t, f)
	if mode == flow.ConflictOriginalImplementer {
		waitReleasedConflict(t, f, n)
		select {
		case <-failedApply:
		case <-time.After(10 * time.Second):
			t.Fatal("injected apply failure was not observed before recovery")
		}
		if _, err := f.server.runtime.database.Exec(`DROP TRIGGER reject_fixture_repair`); err != nil {
			t.Fatal(err)
		}
	}
	delivery := waitProductRepairDelivery(t, f, incidents, f.bundle)
	if delivery.Command.Action != mode || delivery.Command.Assignment == nil {
		t.Fatal("delegated policy did not authorize its selected repair", delivery)
	}
	replayed, err := f.server.applyMaestroRepair(context.Background(), delivery.Command)
	if err != nil || !reflect.DeepEqual(replayed, *delivery.Receipt) {
		t.Fatal("applied repair replay rechecked its released reservation", replayed, err)
	}
	previous, err := f.server.runtime.agents.store.NodeRunManifest(context.Background(), "project", delivery.Command.Assignment.Lineage.PreviousNodeRun)
	if err != nil {
		t.Fatal(err)
	}
	waitConflictPublication(t, f, n)
	assertSessionConflictResult(t, f, n, *delivery.Receipt, previous, mode)
	t.Log("automatic private Maestro assessment/delivery and ordinary authoring policy used throughout; no manual analysis, repair, or reservation release")
}

type repairFailureLog chan struct{}

func (c repairFailureLog) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "rejected repair/apply: HTTP") {
		select {
		case c <- struct{}{}:
		default:
		}
	}
	return len(p), nil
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
	t.Fatal("automatic repair did not retain its source release before the injected apply failure")
}

func testSessionConflictFix(t *testing.T, mode flow.ConflictRepairAction) {
	f := productPipelineFixture(t)
	installConflictModel(t, f, mode)
	registerConflictTask(t, f, mode)
	ctx := context.Background()
	n := waitSessionConflict(t, f)
	rt := f.server.runtime
	state, err := rt.root.flow.QueryRuntime(ctx, "project", f.bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	implementationRun := state.Nodes[flow.NodeID(string(n.Task)+"-implement")].LatestRun
	previous, err := rt.agents.store.NodeRunManifest(ctx, "project", implementationRun)
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := rt.root.flow.RequestConflictAnalysis(ctx, flow.RequestConflictAnalysisCommand{Project: n.Project, Goal: n.Goal, Task: n.Task, CommandID: "analysis", Notification: n.Identity, Incident: "fixture-maestro", SourceRevision: n.Revision, ExpectedRevision: n.Revision, BudgetReference: "development-conflict-analysis"})
	if err != nil {
		t.Fatal(err)
	}
	f.api(t, "/api/development/wake", localQuery{Project: "project"}, nil)
	proposal := waitSessionAnalysis(t, f, n)
	repair := applySessionRepair(t, f, n, analysis, proposal, previous, mode)
	var queue []flow.IntegrationEntry
	f.api(t, "/api/development/integration/query", sessionReconcileCommand{Project: "project", Goal: n.Goal, Task: n.Task}, &queue)
	for _, entry := range queue {
		if entry.Reserved {
			if _, err := rt.root.flow.SettleIntegrationReservation(ctx, flow.SettleIntegrationReservationCommand{Project: "project", CommandID: "release-conflict", Reservation: entry.Identity, SourceRun: n.RunID, ExpectedRevision: repair.Revision}); err != nil {
				t.Fatal(err)
			}
		}
	}
	f.api(t, "/api/development/wake", localQuery{Project: "project"}, nil)
	waitConflictPublication(t, f, n)
	assertSessionConflictResult(t, f, n, repair, previous, mode)
}

func waitConflictPublication(t *testing.T, f *sessionFixture, source flow.IntegrationConflictNotification) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(context.Background(), source.Project, source.Goal)
		if err != nil {
			t.Fatal(err)
		}
		if state.Tasks[source.Task] == flow.TaskSucceeded {
			return
		}
		for id, node := range state.Nodes {
			for _, reason := range node.Reasons {
				if reason.Code == "ref_confirmed" {
					return
				}
			}
			if id == source.Node && node.LatestRun == source.RunID {
				continue
			}
			if node.RunState != "suspended" && node.RunState != "failed" {
				continue
			}
			detail, err := f.server.runtime.root.flow.QueryRunDetail(context.Background(), source.Project, source.Goal, node.LatestRun)
			if err != nil {
				t.Fatal(err)
			}
			if detail.Reason != "publication_confirmation_required" {
				t.Fatalf("repair pipeline stopped: node=%s class=%s reason=%s remaining=%s", id, detail.Class, detail.Reason, detail.RemainingWork)
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	state, _ := f.server.runtime.root.flow.QueryRuntime(context.Background(), source.Project, source.Goal)
	for id, n := range state.Nodes {
		t.Logf("completion node=%s state=%s reasons=%v", id, n.RunState, n.Reasons)
	}
	t.Logf("session observation: %+v", f.server.development.observe())
	t.Fatal("conflict repair did not reach independently reviewed publication")
}

// Normal registration/scope/grant API supplies the work. Explicit fixture repair
// policy is the input to this dispatch test; semantic assessment is tested by its owner.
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
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "policy", Limits: flow.ExecutionLimits{Concurrency: 2}, Reason: "isolated conflict dispatch fixture"}, nil)
	var delegation permissionPreview
	f.api(t, "/api/development/delegation/preview", taskDelegationPreviewRequest{Project: "project", Goal: f.bundle.ID, Task: f.bundle.Tasks[0].ID, Hours: 1}, &delegation)
	f.api(t, "/api/development/permission/approve", permissionApproveRequest{Project: "project", Preview: delegation.ID, Acknowledged: true}, nil)
	var preview flow.ExecutionScopePreview
	f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}, &preview)
	f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "scope", Selection: preview.Selection, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}, nil)
}

func installConflictModel(t *testing.T, f *sessionFixture, mode flow.ConflictRepairAction) {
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
			a.Tools.ToolCatalog = append(a.Tools.ToolCatalog, "workspace.patch")
			a.Tools.Authority.Agent = append(a.Tools.Authority.Agent, "workspace.patch")
			a.Tools.Scopes.Project = append(a.Tools.Scopes.Project, "workspace.patch")
			a.Tools.Scopes.RoomVisibility = append(a.Tools.Scopes.RoomVisibility, "workspace.patch")
			a.Tools.Scopes.Origin = append(a.Tools.Scopes.Origin, "workspace.patch")
			a.Tools.Scopes.ActiveCapabilities = append(a.Tools.Scopes.ActiveCapabilities, "workspace.patch")
		}
	}
	for _, r := range current.Registry.Roles {
		roles = append(roles, r.ID)
	}
	contracts, err := crew.LoadRoleContracts(root, roles)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.root.crew.Publish(context.Background(), crew.PublishCommand{Project: current.Project, Command: "canonical-conflict-roles", ExpectedRevision: current.Revision, SchemaVersion: current.SchemaVersion, Registry: current.Registry, Routes: current.Routes, Contracts: contracts}); err != nil {
		t.Fatal(err)
	}
	var targetOnce sync.Once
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
		write, done := false, false
		for _, tool := range request.Tools {
			if tool.Name == "workspace_patch" {
				write = true
			}
		}
		for _, item := range request.Input {
			if item.Type == "function_call_output" {
				done = true
			}
		}
		if len(request.Tools) == 0 {
			proposal := sessionProposal(t, f, mode)
			body, _ := json.Marshal(proposal)
			fmt.Fprint(w, developmentStream(string(body), "", ""))
			return
		}
		if !write {
			fmt.Fprint(w, developmentStream(`{"contract":"findings_and_verdict","summary":"target resolution verified","verdict":"pass","findings":[]}`, "", ""))
			return
		}
		fix := strings.Contains(string(raw), "ConflictRepair")
		if !done {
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
		body, _ := json.Marshal(studio.LoopOutput{Contract: contract, Summary: "source updated for current assignment", Reference: "owned workspace"})
		fmt.Fprint(w, developmentStream(string(body), "", ""))
	}
	server := httptest.NewServer(projectBudgetModel(t, worker, nil))
	t.Cleanup(server.Close)
	studio.UseCodexFixtureTransport(rt.agents.store, &http.Client{Transport: developmentWire{newProductionWireFixture(t), server.Client(), server.URL}})
	rt.agents = newAgentRuntime(rt.root)
}

func advanceConflictTarget(t *testing.T, f *sessionFixture) {
	t.Helper()
	repo := f.session.API.Development.GitRepository
	if err := os.WriteFile(filepath.Join(repo, "source.txt"), []byte("target\n"), 0600); err != nil {
		t.Error(err)
		return
	}
	developmentGit(t, repo, "add", "source.txt")
	developmentGit(t, repo, "commit", "-qm", "parallel target input")
	developmentGit(t, repo, "push", f.target.GitRepository, "HEAD:"+f.target.BranchRef)
}

func waitSessionConflict(t *testing.T, f *sessionFixture) flow.IntegrationConflictNotification {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		ns, err := f.server.runtime.root.flow.QueryIntegrationConflicts(context.Background(), "project", false)
		if err != nil {
			t.Fatal(err)
		}
		if len(ns) == 1 {
			return ns[0]
		}
		state, err := f.server.runtime.root.flow.QueryRuntime(context.Background(), "project", f.bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		if state.Tasks[f.bundle.Tasks[0].ID] == flow.TaskSucceeded {
			t.Fatal("fixture completed without creating conflict")
		}
		var observation sessionObservation
		f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
		if observation.LastError != "" || observation.AdmissionError != "" {
			t.Fatal(observation)
		}
		time.Sleep(20 * time.Millisecond)
	}
	state, _ := f.server.runtime.root.flow.QueryRuntime(context.Background(), "project", f.bundle.ID)
	for _, node := range state.Nodes {
		if node.LatestRun != "" {
			detail, _ := f.server.runtime.root.flow.QueryRunDetail(context.Background(), "project", f.bundle.ID, node.LatestRun)
			t.Logf("phase %s state=%s class=%s reason=%s remaining=%s", detail.Stage, node.RunState, detail.Class, detail.Reason, detail.RemainingWork)
		}
	}
	t.Fatal("normal Prepare never observed the real Git conflict")
	return flow.IntegrationConflictNotification{}
}

func sessionProposal(t *testing.T, f *sessionFixture, mode flow.ConflictRepairAction) crew.RepairProposal {
	t.Helper()
	b, err := f.server.runtime.root.flow.QueryBundle(context.Background(), "project", f.bundle.ID, 0)
	if err != nil {
		t.Error(err)
		return crew.RepairProposal{}
	}
	for _, task := range b.Tasks {
		for _, node := range task.Graph.Nodes {
			if m := node.ConflictAnalysis; m != nil {
				n, e := m.Source, m.Source.Evidence
				return crew.RepairProposal{Contract: crew.OutputRepairProposal, Summary: "retain target contents", SourceNotification: n.Identity, ExpectedRevision: m.ExpectedRevision.Revision, Target: n.IntegrationGitTargetKey, Head: e.Head, Implementation: e.ImplementationCommit, MergeBases: e.MergeBases, EvidenceReference: e.Reference.Object, EffectState: e.Effect, Action: crew.RepairAction(mode), Rationale: "the task accepts target contents for conflict"}
			}
		}
	}
	t.Error("Conductor had no owner analysis input")
	return crew.RepairProposal{}
}

func waitSessionAnalysis(t *testing.T, f *sessionFixture, n flow.IntegrationConflictNotification) flow.ConflictAnalysisQuery {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		out, err := f.server.runtime.root.flow.QueryConflictAnalysis(context.Background(), n.Project, n.Identity)
		if err != nil {
			t.Fatal(err)
		}
		if out.State == flow.NodeSucceeded {
			return out
		}
		var observation sessionObservation
		f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
		if observation.LastError != "" {
			t.Fatal(observation)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("registered Conductor did not finish native loop")
	return flow.ConflictAnalysisQuery{}
}

func applySessionRepair(t *testing.T, f *sessionFixture, n flow.IntegrationConflictNotification, a flow.ConflictAnalysisReceipt, p flow.ConflictAnalysisQuery, previous studio.RunManifest, mode flow.ConflictRepairAction) flow.ConflictRepairReceipt {
	t.Helper()
	rt := f.server.runtime
	detail, err := rt.root.flow.QueryRunDetail(context.Background(), n.Project, n.Goal, previous.Admission.Origin.NodeRun.RunID)
	if err != nil {
		t.Fatal(err)
	}
	var digest [32]byte
	for _, artifact := range detail.Artifacts {
		if artifact.Binding.Type == "flow.development.implementation" {
			digest = artifact.Digest
		}
	}
	policy := f.bundle.Tasks[0].Graph.Development.ConflictRepair
	c := flow.ConflictRepairCommand{Project: n.Project, Goal: n.Goal, Task: n.Task, Incident: "fixture-maestro", Notification: n.Identity, SourceRevision: n.Revision, ExpectedRevision: a.Revision, Target: n.IntegrationGitTargetKey, ExpectedHead: n.Evidence.Head, AnalysisRun: p.AcceptedRun, ProposalArtifact: p.Proposal.Binding.ID, ProposalDigest: p.Proposal.Digest, PolicyReference: policy.PolicyReference, ScopeReference: policy.ScopeReference, AuthorityReference: policy.AuthorityReference, BudgetReference: policy.BudgetReference, Action: mode, Reason: "explicit fixture policy"}
	c.Assignment = &flow.ConflictFixAssignment{Mode: flow.FixMode(mode), Lineage: flow.FixLineage{Project: string(n.Project), Goal: string(n.Goal), Task: string(n.Task), SourceRun: p.AcceptedRun, PreviousRun: string(previous.ID), PreviousNodeRun: previous.Admission.Origin.NodeRun.RunID, ImplementationDigest: digest}}
	raw, _ := json.Marshal(c)
	c.Digest = sha256.Sum256(raw)
	c.CommandID = c.Incident + "/repair/" + hex.EncodeToString(c.Digest[:])
	receipt, err := rt.root.flow.ApplyConflictRepair(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func assertSessionConflictResult(t *testing.T, f *sessionFixture, n flow.IntegrationConflictNotification, r flow.ConflictRepairReceipt, old studio.RunManifest, mode flow.ConflictRepairAction) {
	t.Helper()
	ctx := context.Background()
	rt := f.server.runtime
	state, err := rt.root.flow.QueryRuntime(ctx, n.Project, n.Goal)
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
	if fixed.ID == "" || (fixed.Admission.Lane == old.Admission.Lane) != (mode == flow.ConflictOriginalImplementer) {
		t.Fatal("repair session lineage", fixed.ID)
	}
	assertSessionAccounting(t, f, old, fixed)
	if mode == flow.ConflictIsolatedFixer && fixed.Admission.Execution.Workspace == old.Admission.Execution.Workspace {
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
	t.Log("normal API/Flow/Studio native fixture -> real conflict -> canonical Conductor -> sealed repair -> normal session Fix -> fresh Gate/independent Review/exact local publication; isolated model transport, not a live provider run")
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
	for _, dimension := range []string{"input", "output"} {
		prior, current := before.InvocationMeterTotal(dimension), after.InvocationMeterTotal(dimension)
		if prior.Value == nil || current.Value == nil || *current.Value <= *prior.Value {
			t.Fatal("repair did not retain and extend reported usage", dimension, prior, current)
		}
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
