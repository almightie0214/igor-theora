//go:build theora_fixture && windows

package bridge

import (
	"context"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestSessionTwoFindingRounds(t *testing.T) {
	f := newSessionFixture(t)
	f.findings.Store(2)
	f.bundle.Tasks = f.bundle.Tasks[:1]
	f.bundle.Edges = nil
	f.api(t, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "triage-publish", Bundle: f.bundle}, nil)
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "triage-policy", Limits: flow.ExecutionLimits{Concurrency: 2}, Reason: "fixture"}, nil)
	var preview flow.ExecutionScopePreview
	f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}, &preview)
	var initial permissionPreview
	f.api(t, "/api/development/delegation/preview", taskDelegationPreviewRequest{Project: "project", Goal: "goal", Task: "A", Hours: 1}, &initial)
	f.api(t, "/api/development/permission/approve", permissionApproveRequest{Project: "project", Preview: initial.ID, Acknowledged: true}, nil)
	f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "triage-scope", Selection: preview.Selection, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}, nil)
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		var observation sessionObservation
		f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
		if observation.LastError != "" {
			t.Fatal(observation)
		}
		state, err := f.server.runtime.root.flow.QueryRuntime(context.Background(), "project", "goal")
		if err != nil {
			t.Fatal(err)
		}
		if state.Tasks["A"] == flow.TaskSucceeded {
			var grants, exact int
			if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_process_delegations`).Scan(&grants); err != nil || grants != 1 {
				t.Fatal("repeated operator grant", grants, err)
			}
			if err := f.server.runtime.database.QueryRow(`SELECT count(*) FROM studio_process_approvals WHERE json_extract(payload,'$.Binding.Kind')='gate'`).Scan(&exact); err != nil || exact != 3 {
				t.Fatal("exact Gate round counts", exact, err)
			}
			assertAutomaticCorrectionEvidence(t, f)
			t.Log("two automatic correction rounds with durable finding evidence and independent review")
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("triage fixture timeout")
}

func assertAutomaticCorrectionEvidence(t *testing.T, f *sessionFixture) {
	t.Helper()
	store := f.server.runtime.agents.store
	history, err := store.QueryExecution(context.Background(), "project", 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, run := range history.Runs {
		m, err := store.Manifest(context.Background(), run.Lane, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if m.Admission.Review == nil || m.Admission.Review.Implementation.Corrections == nil {
			continue
		}
		evidence := m.Admission.Review.Implementation.Corrections
		if evidence.SourceReview == "" || len(evidence.Dispositions) != 1 || evidence.Dispositions[0].Finding != "finding" || evidence.Dispositions[0].Evidence == "" {
			t.Fatal("missing reviewer evidence", evidence)
		}
		seen++
	}
	if seen != 2 {
		t.Fatal("correction Reviewer count", seen)
	}
}
