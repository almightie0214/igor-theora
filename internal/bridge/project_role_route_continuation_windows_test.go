//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectReviewAndFixRouteContinuation(t *testing.T) {
	for _, stage := range []flow.DevelopmentStage{flow.DevelopmentReview, flow.DevelopmentFix} {
		t.Run(string(stage), func(t *testing.T) {
			f := productPipelineFixture(t)
			gates := 1
			if stage == flow.DevelopmentFix {
				f.findings.Store(1)
				gates = 2
			} else {
				installReviewerReadBeforeSubmission(t, f)
			}
			catalog := fixtureCurrentCatalog(t, f)
			withdrawRoleBeforeSend(t, f, catalog, stage)
			bundle := publishCatalogRecoveryTask(t, f)
			old := awaitRoleRouteStop(t, f, bundle)
			oldBudget := persistedRunBudget(t, f, old.ID)
			receipt := persistedToolReceipt(t, f, old.ID)
			wakeRoleRoute(t, f, bundle, old, catalog)
			next := awaitRoleRouteSuccess(t, f, bundle, old)
			waitProductCompletion(t, f, bundle, gates)
			assertRoleContinuationPreserved(t, f, old, next, oldBudget)
			if after := persistedToolReceipt(t, f, old.ID); !bytes.Equal(receipt.receipt, after.receipt) || !bytes.Equal(receipt.source, after.source) {
				t.Fatal("route recovery changed completed Tool evidence")
			}
		})
	}
}

func TestProjectIsolatedFixRouteContinuation(t *testing.T) {
	var peer bytes.Buffer
	f := newProductPipelineFixture(t, true, nil, func(c *LocalAPIConfig) { c.MaestroSession = &peer })
	installConflictModel(t, f, flow.ConflictIsolatedFixer)
	catalog := fixtureCurrentCatalog(t, f)
	withdrawRoleBeforeSend(t, f, catalog, flow.DevelopmentFix)
	registerConflictTask(t, f, flow.ConflictIsolatedFixer)
	startProductMaestroPeer(t, peer.Bytes(), prerequisiteTestLog{t})
	old := awaitRoleRouteStop(t, f, f.bundle)
	if old.Admission.Fix == nil || old.Admission.Fix.Mode != "isolated_fixer" {
		t.Fatal("test did not reach isolated Fixer")
	}
	budget := persistedRunBudget(t, f, old.ID)
	wakeRoleRoute(t, f, f.bundle, old, catalog)
	next := awaitRoleRouteSuccess(t, f, f.bundle, old)
	conflicts, err := f.server.runtime.root.flow.QueryIntegrationConflicts(t.Context(), "project", false)
	if err != nil || len(conflicts) != 1 {
		t.Fatal(conflicts, err)
	}
	waitConflictPublication(t, f, conflicts[0])
	assertRoleContinuationPreserved(t, f, old, next, budget)
	if body := developmentGit(t, f.target.GitRepository, "show", f.target.BranchRef+":source.txt"); body != "target" {
		t.Fatal("continued Fixer did not publish resolved content", body)
	}
}

func installReviewerReadBeforeSubmission(t *testing.T, f *sessionFixture) {
	t.Helper()
	model := httptest.NewServer(projectBudgetModel(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		write, done, _ := parseSessionModelRequest(raw)
		if !write && !done {
			fmt.Fprint(w, developmentStream("", "workspace_read", `{"path":"source.txt"}`))
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		f.model(w, r)
	}, nil))
	t.Cleanup(model.Close)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{newProductionWireFixture(t), model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
}

func withdrawRoleBeforeSend(t *testing.T, f *sessionFixture, catalog studio.CatalogObservation, stage flow.DevelopmentStage) {
	t.Helper()
	port := selectionReservationPort(f.server.runtime.root.flow)
	reserve := port.Reserve
	var once sync.Once
	port.Reserve = func(ctx context.Context, binding studio.CallBinding, claim studio.CallExecutionClaim) (studio.ReservationResult, error) {
		var raw []byte
		err := f.server.runtime.database.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE project=? AND node_run=?`, "project", binding.RunID).Scan(&raw)
		if err != nil {
			return studio.ReservationResult{}, err
		}
		var admission studio.AdmissionSnapshot
		if err = json.Unmarshal(raw, &admission); err != nil {
			return studio.ReservationResult{}, err
		}
		matches := stage == flow.DevelopmentReview && admission.Review != nil || stage == flow.DevelopmentFix && admission.Fix != nil
		if matches && !strings.HasPrefix(binding.Invocation, "supervisor-") && strings.HasSuffix(binding.Invocation, "-inv-2") {
			once.Do(func() {
				t.Logf("withdraw %s route at %s", stage, binding.Invocation)
				catalog.Revision, catalog.ObservedAt = "role-route-withdrawn", time.Now().UTC()
				catalog.Models = append([]studio.CatalogModel(nil), catalog.Models...)
				catalog.Models[0].ID = "unsupported-model"
				err = insertFixtureCatalog(ctx, f, catalog)
			})
		}
		if err != nil {
			return studio.ReservationResult{}, err
		}
		return reserve(ctx, binding, claim)
	}
	f.server.runtime.agents.executor = studio.NewAgentExecutor(f.server.runtime.agents.store, port)
}

func awaitRoleRouteStop(t *testing.T, f *sessionFixture, bundle flow.GoalBundle) studio.RunManifest {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range state.Nodes {
			if node.RunState != "suspended" {
				continue
			}
			detail, err := f.server.runtime.root.flow.QueryRunDetail(t.Context(), "project", bundle.ID, node.LatestRun)
			if err != nil {
				t.Fatal(err)
			}
			if detail.Reason != "model_capability_options_unavailable" {
				continue
			}
			m, err := f.server.runtime.agents.store.NodeRunManifest(t.Context(), "project", node.LatestRun)
			if err != nil {
				t.Fatal(err)
			}
			return m
		}
		time.Sleep(100 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, bundle)
	t.Fatal("Role did not reach a settled catalog stop", f.server.development.observe())
	return studio.RunManifest{}
}

func wakeRoleRoute(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, old studio.RunManifest, catalog studio.CatalogObservation) {
	t.Helper()
	replacement := catalog.Models[0]
	replacement.ID = "unsupported-model"
	catalog.Revision, catalog.ObservedAt = "role-route-repaired", time.Now().UTC()
	catalog.Models = append(append([]studio.CatalogModel(nil), catalog.Models...), replacement)
	if err := insertFixtureCatalog(t.Context(), f, catalog); err != nil {
		t.Fatal(err)
	}
	var previous crew.SnapshotMaterial
	if err := json.Unmarshal(old.Admission.Crew, &previous); err != nil {
		t.Fatal(err)
	}
	var current crew.ConfigRevision
	f.api(t, "/api/crew/current", localQuery{Project: "project"}, &current)
	for i := range current.Routes {
		if current.Routes[i].Role == previous.Role.ID || current.Routes[i].Role == crew.RoleBudgetConductor {
			current.Routes[i].Model = "unsupported-model"
		}
	}
	f.api(t, "/api/crew/publish", crew.PublishCommand{Project: current.Project, Command: "repair-role-route", ExpectedRevision: current.Revision, Registry: current.Registry, Contracts: current.Contracts, Routes: current.Routes}, nil)
	projection := localExecutionProjection(t, f, bundle.ID)
	state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", bundle.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project", Goal: bundle.ID, Task: bundle.Tasks[0].ID, CommandID: "resume-role-route", ResumeStopped: true,
		ExpectedRevision: state.Snapshot.Bundle.Tasks[0].Graph.Revision, ExpectedScopeRevision: projection.Flow.Data.Scope.Revision, ExpectedControlRevision: projection.Flow.Data.Control.Revision}, nil)
}

func awaitRoleRouteSuccess(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, old studio.RunManifest) studio.RunManifest {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", bundle.ID)
		if err != nil {
			t.Fatal(err)
		}
		node := state.Nodes[flow.NodeID(old.Admission.Origin.NodeRun.Node)]
		if node.LatestRun != old.Admission.Origin.NodeRun.RunID && node.RunState == "succeeded" {
			m, err := f.server.runtime.agents.store.NodeRunManifest(t.Context(), "project", node.LatestRun)
			if err != nil {
				t.Fatal(err)
			}
			return m
		}
		time.Sleep(20 * time.Millisecond)
	}
	logProductCompletionDiagnostics(t, f, bundle)
	t.Fatal("approved Role route did not finish retained work", f.server.development.observe())
	return studio.RunManifest{}
}

func assertRoleContinuationPreserved(t *testing.T, f *sessionFixture, old, next studio.RunManifest, budget studio.BudgetSummary) {
	t.Helper()
	var material crew.SnapshotMaterial
	if json.Unmarshal(next.Admission.Crew, &material) != nil || material.Route.Model != "unsupported-model" {
		t.Fatal("replacement route was not admitted")
	}
	if next.Admission.Lane != old.Admission.Lane || next.Admission.Execution.Workspace != old.Admission.Execution.Workspace || next.Admission.Budget.PreviousRun != old.ID {
		t.Fatal("route correction replaced Lane, workspace or budget predecessor")
	}
	current, err := f.server.runtime.agents.store.RunManifest(t.Context(), "project", old.ID)
	if err != nil || current.Digest != old.Digest || !bytes.Equal(current.Admission.Crew, old.Admission.Crew) {
		t.Fatal("route correction rewrote original admission", err)
	}
	if after := persistedRunBudget(t, f, next.ID); !preservedBudgetLineage(budget, after) {
		t.Fatal("route correction reset accounting", budget, after)
	}
	before, _ := json.Marshal(old.Admission.Review)
	after, _ := json.Marshal(next.Admission.Review)
	if !bytes.Equal(before, after) {
		t.Fatal("route correction changed exact Reviewer packet")
	}
	if old.Admission.Fix != nil && next.Admission.Fix.AssignmentDigest != old.Admission.Fix.AssignmentDigest {
		t.Fatal("route correction changed Fix assignment")
	}
	var repeated int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, next.ID).Scan(&repeated); err != nil || repeated != 0 {
		t.Fatal("continuation repeated completed Tool work", repeated, err)
	}
}
