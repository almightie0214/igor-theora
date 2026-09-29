//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectTokenSupervisionPipeline(t *testing.T) {
	for _, state := range []string{"advancing", "repeated_error", "recovery_required", "complete"} {
		t.Run(state, func(t *testing.T) { testProjectTokenSupervision(t, state) })
	}
}

func TestProjectTokenMissingConductorBlocksOnlyNewAdmission(t *testing.T) {
	f := productPipelineFixture(t)
	removeProjectConductor(t, f)
	config := f.server.development.config.API.Development
	b := projectStageBinding("project", config, flow.DevelopmentImplement)
	if b.Budget.Allocation == nil || b.BudgetConductor == nil {
		t.Fatal("missing conductor silently disabled supervision")
	}
	if err := f.server.runtime.agents.bindBudgetConductor(context.Background(), &b); err == nil {
		t.Fatal("new worker admitted without a supervisor")
	}
	var calls int
	if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_http_intents`).Scan(&calls); err != nil || calls != 0 {
		t.Fatal("configuration failure dispatched a model call", calls, err)
	}
}

func TestSupportedRetainedSupervisorDoesNotRequireCurrentAgent(t *testing.T) {
	f := productPipelineFixture(t)
	var current crew.ConfigRevision
	f.api(t, "/api/crew/current", localQuery{Project: "project"}, &current)
	b := projectStageBinding("project", f.server.development.config.API.Development, flow.DevelopmentImplement)
	b.Crew = crew.ResolveRequest{Project: current.Project, Revision: current.Revision, ConfigDigest: current.Digest}
	b.BudgetConductor = &crew.ResolveRequest{Project: current.Project, Revision: current.Revision, ConfigDigest: current.Digest}
	if err := f.server.runtime.agents.bindBudgetConductor(t.Context(), &b); err != nil {
		t.Fatal(err)
	}
	previous := studio.RunManifest{Admission: studio.AdmissionSnapshot{Budget: b.Budget}}
	removeProjectConductor(t, f)
	f.api(t, "/api/crew/current", localQuery{Project: "project"}, &current)
	retained, err := f.server.runtime.agents.continuationSupervisorBudget(t.Context(), previous, b.Budget, current)
	if err != nil || !reflect.DeepEqual(retained, b.Budget) {
		t.Fatal("supported retained supervisor was replaced or blocked", err)
	}
}

func testProjectTokenSupervision(t *testing.T, state string) {
	var mu sync.Mutex
	var requests, implementation []budgetplan.Request
	var f *sessionFixture
	var restore func()
	f = productPipelineFixture(t, func(r budgetplan.Request) budgetplan.Assessment {
		mu.Lock()
		defer mu.Unlock()
		requests = append(requests, r)
		if !strings.Contains(string(r.Observation.Evidence), `development.implement`) {
			return projectAssessment(r, 1000)
		}
		implementation = append(implementation, r)
		a := projectAssessment(r, 1000)
		if len(implementation) == 1 {
			initial := uint64(4)
			if state == "complete" {
				initial = 5
			}
			return projectAssessment(r, initial)
		}
		if len(implementation) == 2 {
			a.State = state
			if state == "repeated_error" || state == "recovery_required" {
				a.Correction = "Inspect the retained source before changing the implementation approach."
			}
			if state == "complete" || state == "recovery_required" {
				a.Remaining, a.Margin = nil, 0
			}
			if state == "recovery_required" {
				a.Recovery = "The worker context is damaged; rebuild it from the retained worktree and checkpoint."
				restore = removeProjectConductor(t, f)
			}
		}
		if len(implementation) == 3 && restore != nil {
			restore()
		}
		return a
	})
	bundle := registerBudgetTask(t, f)
	waitProductCompletion(t, f, bundle)
	mu.Lock()
	all := append([]budgetplan.Request(nil), requests...)
	seen := append([]budgetplan.Request(nil), implementation...)
	mu.Unlock()
	want := 2
	if state == "recovery_required" {
		want = 3
	}
	if len(seen) != want || seen[0].Allocation.Position != 0 || *seen[0].Observation.Used != 0 || *seen[1].Observation.Used <= seen[1].Allocation.Total {
		t.Fatalf("missing initial/overrun assessments: %#v", seen)
	}
	assertProjectTokenLedger(t, f, all, state)
	assertProjectTokenSessions(t, f, bundle, seen, state)
}

func removeProjectConductor(t *testing.T, f *sessionFixture) func() {
	t.Helper()
	ctx := context.Background()
	owner := f.server.runtime.root.crew
	current, err := owner.QueryCurrent(ctx, "project")
	if err != nil {
		t.Error(err)
		return nil
	}
	original := current.Registry
	current.Registry.Agents = nil
	for _, agent := range original.Agents {
		if agent.Role != crew.RoleBudgetConductor {
			current.Registry.Agents = append(current.Registry.Agents, agent)
		}
	}
	command := crew.PublishCommand{Project: current.Project, Command: "remove-supervisor", ExpectedRevision: current.Revision, Registry: current.Registry, Contracts: current.Contracts, Routes: current.Routes}
	receipt, err := owner.Publish(ctx, command)
	if err != nil {
		t.Error(err)
		return nil
	}
	return func() {
		command.Command, command.ExpectedRevision, command.Registry = "restore-supervisor-for-new-review", receipt.Revision, original
		if _, err := owner.Publish(ctx, command); err != nil {
			t.Error(err)
		}
	}
}

func registerBudgetTask(t *testing.T, f *sessionFixture) flow.GoalBundle {
	t.Helper()
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("bd", 32), Title: "Supervised ordinary Task", Template: "development", Tasks: []GoalDraftTask{{Title: "Implement", Content: "Write one source record and verify it."}}}
	f.api(t, "/api/authoring/publish", draft, nil)
	startSessionExecution(t, f.server, sessionStartCommand(t, f.server, flow.ExecutionTarget{Project: "project"}, "budget-scope"))
	var list flow.TaskListProjection
	f.api(t, "/api/flow/tasks/query", localQuery{Project: "project"}, &list)
	if len(list.Goals) != 1 {
		t.Fatal(list)
	}
	return list.Goals[0].Bundle
}

func assertProjectTokenLedger(t *testing.T, f *sessionFixture, seen []budgetplan.Request, state string) {
	t.Helper()
	rows, err := f.server.runtime.database.Query(`SELECT request,receipt FROM flow_token_allocations WHERE account=? ORDER BY position`, seen[0].Observation.Account)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var request, receipt []byte
		if err := rows.Scan(&request, &receipt); err != nil {
			t.Fatal(err)
		}
		var r budgetplan.Request
		var g budgetplan.Grant
		if json.Unmarshal(request, &r) != nil || json.Unmarshal(receipt, &g) != nil {
			t.Fatal("invalid owner ledger")
		}
		if count >= len(seen) || r.ID != seen[count].ID || g.Allocation.Position != uint64(count+1) {
			t.Fatal("duplicate/replaced assessment event", g)
		}
		if g.Allocation.Decision == state && (state == "complete" || state == "recovery_required") && g.Added != 0 {
			t.Fatal("terminal advice granted more tokens")
		}
		count++
	}
	if rows.Err() != nil || count != len(seen) {
		t.Fatal("missing ledger receipts", count, rows.Err())
	}
}

func assertProjectTokenSessions(t *testing.T, f *sessionFixture, bundle flow.GoalBundle, seen []budgetplan.Request, state string) {
	t.Helper()
	authors, reviewers := projectTokenManifests(t, f, bundle)
	want := 1
	if state == "recovery_required" {
		want = 2
	}
	if len(authors) != want || len(reviewers) != 1 || reviewers[0].Admission.Lane == authors[0].Admission.Lane {
		t.Fatal("session/independent review boundary", len(authors), len(reviewers))
	}
	if want == 2 {
		assertProjectRecovery(t, f, authors, seen)
		for _, m := range authors {
			if string(m.ID) == seen[2].Observation.Run && projectRunBudget(t, f, m).TokenAssessment != "" {
				t.Fatal("new Run inherited its predecessor's terminal assessment")
			}
		}
	} else if seen[0].Observation.Run != seen[1].Observation.Run {
		t.Fatal("overrun alone replaced the worker Run")
	}
	if state == "repeated_error" {
		assertProjectCorrectionWire(t, f, authors[0])
	}
}

func projectTokenManifests(t *testing.T, f *sessionFixture, bundle flow.GoalBundle) (authors, reviewers []studio.RunManifest) {
	t.Helper()
	ctx := context.Background()
	query, err := f.server.runtime.agents.store.QueryExecution(ctx, "project", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range query.Runs {
		if run.Goal != string(bundle.ID) {
			continue
		}
		m, err := f.server.runtime.agents.store.Manifest(ctx, run.Lane, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if m.Admission.Budget.Allocation == nil || len(m.Admission.Budget.Supervisor) == 0 {
			t.Fatal("ordinary admission skipped token supervision")
		}
		var supervisor crew.SnapshotMaterial
		if json.Unmarshal(m.Admission.Budget.Supervisor, &supervisor) != nil || supervisor.Role.ID != crew.RoleBudgetConductor || len(supervisor.Tools) != 0 {
			t.Fatal("wrong supervisor snapshot")
		}
		if m.Admission.Review != nil {
			reviewers = append(reviewers, m)
		} else {
			authors = append(authors, m)
		}
	}
	return
}

func assertProjectRecovery(t *testing.T, f *sessionFixture, authors []studio.RunManifest, seen []budgetplan.Request) {
	t.Helper()
	first, err := f.server.runtime.agents.store.WorkSessionWorkspace(t.Context(), authors[0])
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.server.runtime.agents.store.WorkSessionWorkspace(t.Context(), authors[1])
	if err != nil {
		t.Fatal(err)
	}
	firstRun, secondRun := authors[0].Admission.Origin.WorkExecution, authors[1].Admission.Origin.WorkExecution
	if authors[0].Admission.Lane == authors[1].Admission.Lane || authors[0].Admission.Session != authors[1].Admission.Session || firstRun.WorkflowRun != secondRun.WorkflowRun || first.Path != second.Path || first.GitRepository != second.GitRepository {
		t.Fatal("recovery lost workflow Session or workspace")
	}
	if seen[2].Observation.Account != seen[0].Observation.Account || *seen[2].Observation.Used < *seen[1].Observation.Used || len(seen[2].History) != 2 {
		t.Fatal("recovery lost cumulative usage or failure/correction history")
	}
}

func assertProjectCorrectionWire(t *testing.T, f *sessionFixture, m studio.RunManifest) {
	t.Helper()
	evidence, err := f.server.runtime.agents.store.DispatchEvidence(context.Background(), m.Admission.Lane, m.ID, string(m.ID)+"-inv-2-http")
	if err != nil || evidence.OAuth == nil {
		t.Fatal("next worker dispatch is missing", err)
	}
	raw, _ := json.Marshal(evidence.Invocation.Request)
	if !strings.Contains(string(raw), "Inspect the retained source") {
		t.Fatal("supervisor correction did not reach the worker wire")
	}
}
