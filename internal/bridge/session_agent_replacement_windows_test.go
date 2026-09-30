//go:build theora_fixture && windows

package bridge

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/internal/budgetplan"
	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestProjectContinuationReplacesRemovedAgentKeepsSession(t *testing.T) {
	var f *sessionFixture
	var mu sync.Mutex
	var requests []budgetplan.Request
	f = productPipelineFixture(t, func(r budgetplan.Request) budgetplan.Assessment {
		if !strings.Contains(string(r.Observation.Evidence), "development.implement") {
			return projectAssessment(r, 1000)
		}
		mu.Lock()
		defer mu.Unlock()
		requests = append(requests, r)
		if len(requests) == 1 {
			return projectAssessment(r, 4)
		}
		a := projectAssessment(r, 1000)
		if len(requests) == 2 {
			replaceProjectImplementer(t, f)
			a.State, a.Remaining, a.Margin = "recovery_required", nil, 0
			a.Correction = "Continue from the stored workspace and delivered context."
			a.Recovery = "Resume the same work with the currently configured worker."
		}
		return a
	})
	bundle := registerBudgetTask(t, f)
	waitProductCompletion(t, f, bundle)
	authors, reviewers := projectTokenManifests(t, f, bundle)
	if len(authors) != 2 || len(reviewers) != 1 {
		t.Fatal("missing continuation or independent review", len(authors), len(reviewers))
	}
	assertReplacementSession(t, authors, reviewers[0])
	assertReplacementRecoverySource(t, f, authors)
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 3 || requests[2].Observation.Account != requests[0].Observation.Account || *requests[2].Observation.Used < *requests[1].Observation.Used {
		t.Fatal("replacement reset cumulative accounting", requests)
	}
}

func assertReplacementRecoverySource(t *testing.T, f *sessionFixture, authors []studio.RunManifest) {
	t.Helper()
	first := authors[0]
	if first.Admission.Budget.PreviousRun == authors[1].ID {
		first = authors[1]
	}
	q := first.Admission.Origin.WorkExecution
	evidence, ready, err := f.server.development.currentSessionRecovery(t.Context(), "project", flow.ExecutionTargetRun{Run: q.RunID, WorkflowRun: q.WorkflowRun})
	if err != nil || !ready || evidence.Session != first.Admission.Session {
		t.Fatal("removed Agent invalidated portable Start source", evidence, ready, err)
	}
	current, err := f.server.runtime.root.crew.QueryCurrent(t.Context(), "project")
	if err != nil {
		t.Fatal(err)
	}
	if ready, err = f.server.development.completionContinuationReady(t.Context(), current, first); err != nil || !ready {
		t.Fatal("removed Agent invalidated completion repair Session", ready, err)
	}
}

func replaceProjectImplementer(t *testing.T, f *sessionFixture) {
	t.Helper()
	owner := f.server.runtime.root.crew
	current, err := owner.QueryCurrent(t.Context(), "project")
	if err != nil {
		t.Error(err)
		return
	}
	for i := range current.Registry.Agents {
		if current.Registry.Agents[i].Role == crew.RoleImplementer {
			current.Registry.Agents[i].ID = "replacement-implementer"
		}
	}
	_, err = owner.Publish(t.Context(), crew.PublishCommand{Project: current.Project, Command: "replace-session-implementer", ExpectedRevision: current.Revision, Registry: current.Registry, Contracts: current.Contracts, Routes: current.Routes})
	if err != nil {
		t.Error(err)
	}
}

func assertReplacementSession(t *testing.T, authors []studio.RunManifest, reviewer studio.RunManifest) {
	t.Helper()
	first, next := authors[0], authors[1]
	if first.Admission.Budget.PreviousRun == next.ID {
		first, next = next, first
	}
	var before, after crew.SnapshotMaterial
	if json.Unmarshal(first.Admission.Crew, &before) != nil || json.Unmarshal(next.Admission.Crew, &after) != nil {
		t.Fatal("invalid admitted Crew")
	}
	if before.Agent.ID == after.Agent.ID || after.Agent.ID != "replacement-implementer" || after.ConfigRevision <= before.ConfigRevision {
		t.Fatal("replacement used stale Crew", before.Agent.ID, after.Agent.ID)
	}
	if first.Admission.Session != next.Admission.Session || first.Admission.Origin.WorkExecution.WorkflowRun != next.Admission.Origin.WorkExecution.WorkflowRun || next.Admission.Budget.PreviousRun != first.ID {
		t.Fatal("worker replacement abandoned Session/workflow/budget")
	}
	if first.Admission.Execution.Workspace != next.Admission.Execution.Workspace || first.Admission.Lane.Agent == next.Admission.Lane.Agent {
		t.Fatal("workspace or current Agent authority lost")
	}
	if reviewer.Admission.Session == next.Admission.Session || reviewer.Admission.Lane.Agent == next.Admission.Lane.Agent {
		t.Fatal("replacement author reviewed own work")
	}
}
