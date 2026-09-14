//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	maestro "github.com/almightie0214/igor-theora/internal/maestro/incident"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestMaestroProductAcceptedAssessmentDelivery(t *testing.T) {
	var session bytes.Buffer
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) { c.MaestroSession = &session })
	installConflictProductModel(t, f)
	incidents := startProductMaestroPeer(t, session.Bytes())
	bundle := publishConflictProductTask(t, f)
	delivery := waitProductRepairDelivery(t, f, incidents, bundle)
	if delivery.Command.Action != flow.ConflictOriginalImplementer || delivery.Command.Assignment == nil || delivery.Receipt.Action != delivery.Command.Action {
		t.Fatal("wrong bounded decision", delivery)
	}
	previous, err := f.server.runtime.agents.store.NodeRunManifest(context.Background(), "project", delivery.Command.Assignment.Lineage.PreviousNodeRun)
	if err != nil || string(previous.ID) != delivery.Command.Assignment.Lineage.PreviousRun {
		t.Fatal("unbound implementation lineage", err)
	}
	var state flow.RuntimeQuery
	f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: bundle.ID}, &state)
	if state.Tasks[bundle.Tasks[0].ID] == flow.TaskSucceeded {
		t.Fatal("repair decision completed Task")
	}
	if len(delivery.Receipt.Nodes) != 5 {
		t.Fatal("missing Fix/Prepare/Gate/Review/Publish branch")
	}
	t.Log("normal Task scope/delegation -> real native file edit -> actual Git conflict -> registered Conductor -> private Maestro HTTP current-owner assessment -> sealed decision and Flow delta; model transport is a fixture, new Fix dispatch intentionally paused")
}

func startProductMaestroPeer(t *testing.T, session []byte, observed ...io.Writer) *maestro.ConflictIncidents {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	store, err := maestro.OpenProcessStore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	logOutput := io.Discard
	if len(observed) != 0 {
		logOutput = observed[0]
	}
	go func() {
		done <- store.Incidents.RunProcessPeer(ctx, reader, slog.New(slog.NewTextHandler(logOutput, nil)))
	}()
	if _, err = writer.Write(session); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); writer.Close(); <-done; store.Close() })
	return store.Incidents
}

func publishConflictProductTask(t *testing.T, f *sessionFixture) flow.GoalBundle {
	t.Helper()
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("e7", 32), Title: "bounded conflict", Template: "development", Tasks: []GoalDraftTask{{Title: "repair source", Content: "modify source.txt and preserve the checker"}}}
	c, fields := authorGoal(draft, f.target.RepositoryRefKey, f.session.API.AuthorityRevision)
	if len(fields) != 0 {
		t.Fatal(fields)
	}
	task := &c.Bundle.Tasks[0]
	p := &flow.ConflictRepairPolicy{ScopeReference: fmt.Sprintf("%x", flow.TaskIntentDigest(c.Bundle, *task)), AuthorityReference: "product", BudgetReference: string(task.ID) + "/repair-admissions", MaxRepairs: 2, Allowed: []flow.ConflictRepairAction{flow.ConflictReprepare, flow.ConflictOriginalImplementer}}
	raw, _ := json.Marshal(p)
	p.PolicyReference = fmt.Sprintf("%x", sha256.Sum256(raw))
	task.Graph.Development.ConflictRepair = p
	f.api(t, "/api/flow/publish", c, nil)
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "repair-policy", Limits: flow.ExecutionLimits{Concurrency: 1}, Reason: "bounded fixture"}, nil)
	var grant permissionPreview
	f.api(t, "/api/development/delegation/preview", taskDelegationPreviewRequest{Project: "project", Goal: c.Bundle.ID, Task: task.ID, Hours: 1}, &grant)
	if grant.Approval.Scope.Repair == nil {
		t.Fatal("initial grant omitted repair policy")
	}
	f.api(t, "/api/development/permission/approve", permissionApproveRequest{Project: "project", Preview: grant.ID, Acknowledged: true}, nil)
	var preview flow.ExecutionScopePreview
	f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}, &preview)
	f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "repair-scope", Selection: preview.Selection, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}, nil)
	return c.Bundle
}

func installConflictProductModel(t *testing.T, f *sessionFixture) {
	t.Helper()
	change := t.TempDir()
	developmentGit(t, change, "clone", "--no-local", f.target.GitRepository, ".")
	if err := os.WriteFile(filepath.Join(change, "source.txt"), []byte("target change\n"), 0600); err != nil {
		t.Fatal(err)
	}
	developmentGit(t, change, "add", "source.txt")
	developmentGit(t, change, "commit", "-qm", "external target change")
	var moved sync.Once
	handler := func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var input struct {
			Tools []struct{ Name string }
			Input []struct{ Type string }
		}
		if err := json.Unmarshal(raw, &input); err != nil {
			t.Error(err)
			return
		}
		if len(input.Tools) == 0 {
			serveProductRepairAdvice(t, f, w, raw)
			return
		}
		done := false
		for _, item := range input.Input {
			done = done || item.Type == "function_call_output"
		}
		if !done {
			moved.Do(func() { developmentGit(t, change, "push", f.target.GitRepository, "HEAD:refs/heads/main") })
			args, _ := json.Marshal(map[string]any{"files": []studio.PatchFile{{Path: "source.txt", Operation: "update", Hunks: []studio.PatchHunk{{Old: "base", New: "implementation change"}}}}})
			fmt.Fprint(w, developmentStream("", "workspace_patch", string(args)))
			return
		}
		fmt.Fprint(w, developmentStream(`{"contract":"implementation_result","summary":"modified source","reference":"captured by owner"}`, "", ""))
	}
	model := httptest.NewServer(projectBudgetModel(t, handler, nil))
	t.Cleanup(model.Close)
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
}

func serveProductRepairAdvice(t *testing.T, f *sessionFixture, w http.ResponseWriter, raw []byte) {
	t.Helper()
	notifications, err := f.server.runtime.root.flow.QueryIntegrationConflicts(context.Background(), "project", false)
	if err != nil || len(notifications) != 1 {
		t.Error("missing real conflict", err)
		return
	}
	n := notifications[0]
	bundle, err := f.server.runtime.root.flow.QueryBundle(context.Background(), "project", n.Goal, 0)
	if err != nil {
		t.Error(err)
		return
	}
	var material *flow.ConflictAnalysisMaterial
	for _, task := range bundle.Tasks {
		for _, node := range task.Graph.Nodes {
			if node.ConflictAnalysis != nil && node.ConflictAnalysis.Source.Identity == n.Identity {
				material = node.ConflictAnalysis
			}
		}
	}
	if material == nil || !bytes.Contains(raw, []byte(n.Identity)) {
		t.Error("Conductor did not receive source evidence")
		return
	}
	f.api(t, "/api/flow/control", flow.SetExecutionPausedCommand{Project: "project", CommandID: "pause-repair-observation", ExpectedScopeRevision: 1, Paused: true, Reason: "observe decision before Fix dispatch"}, nil)
	e := n.Evidence
	p := crew.RepairProposal{Contract: crew.OutputRepairProposal, Summary: "resolve original conflict", SourceNotification: n.Identity, ExpectedRevision: material.ExpectedRevision.Revision, Target: n.IntegrationGitTargetKey, Head: e.Head, Implementation: e.ImplementationCommit, MergeBases: e.MergeBases, EvidenceReference: e.Reference.Object, EffectState: e.Effect, Action: crew.RepairOriginalImplementer, Rationale: "within original Task and available owner authority"}
	body, _ := json.Marshal(p)
	fmt.Fprint(w, developmentStream(string(body), "", ""))
}

func waitProductRepairDelivery(t *testing.T, f *sessionFixture, s *maestro.ConflictIncidents, b flow.GoalBundle) maestro.RepairDelivery {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	var last error
	for time.Now().Before(deadline) {
		ns, err := f.server.runtime.root.flow.QueryIntegrationConflicts(context.Background(), "project", false)
		if err != nil {
			t.Fatal(err)
		}
		if len(ns) == 1 {
			out, err := s.QueryRepair(context.Background(), "project", ns[0].Identity)
			last = err
			if err == nil && out.Receipt != nil {
				return out
			}
			assertProductAnalysisProgress(t, f, ns[0])
		}
		time.Sleep(50 * time.Millisecond)
	}
	state, err := f.server.runtime.root.flow.QueryRuntime(context.Background(), "project", b.ID)
	t.Fatalf("repair delivery absent: %v %v nodes=%+v", last, err, state.Nodes)
	return maestro.RepairDelivery{}
}

func assertProductAnalysisProgress(t *testing.T, f *sessionFixture, n flow.IntegrationConflictNotification) {
	t.Helper()
	q, err := f.server.runtime.root.flow.QueryConflictAnalysis(context.Background(), n.Project, n.Identity)
	if err != nil || q.State != flow.NodeParked {
		return
	}
	state, err := f.server.runtime.root.flow.QueryRuntime(context.Background(), n.Project, n.Goal)
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err = f.server.runtime.database.QueryRow(`SELECT result FROM flow_runs WHERE project=? AND id=?`, n.Project, state.Nodes[q.Receipt.Node].LatestRun).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var result flow.SettleCommand
	if err = json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	t.Fatalf("Conductor stopped: class=%s reason=%s remaining=%s observation=%+v", result.Class, result.Reason, result.RemainingWork, f.server.development.observe())
}
