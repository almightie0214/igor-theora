//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func registerReviewPublicationTask(t *testing.T, f *sessionFixture) flow.GoalBundle {
	t.Helper()
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("ad", 32), Title: "Review publication recovery", Template: "development", Tasks: []GoalDraftTask{{Title: "A", Content: "write a unique source record"}}}
	f.api(t, "/api/authoring/publish", draft, nil)
	f.api(t, "/api/flow/policy", flow.UpdateExecutionPolicyCommand{Project: "project", CommandID: "defaults", Limits: flow.ExecutionLimits{Concurrency: 1}, Reason: "product default"}, nil)
	var preview flow.ExecutionScopePreview
	f.api(t, "/api/flow/scope/preview", localScopePreview{Project: "project", Selection: flow.ExecutionScopeSelection{Mode: flow.ScopeProject}}, &preview)
	f.api(t, "/api/flow/scope/approve", localScopeApproval{Project: "project", CommandID: "scope", Selection: preview.Selection, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.CandidateDigest}, nil)
	var list flow.TaskListProjection
	f.api(t, "/api/flow/tasks/query", localQuery{Project: "project"}, &list)
	return list.Goals[0].Bundle
}

func TestProjectReviewReadinessAtomic(t *testing.T) {
	f := productPipelineFixture(t)
	// Fault injection aborts only the readiness receipt, never seeds lifecycle.
	_, err := f.server.runtime.database.Exec(`CREATE TRIGGER readiness_fail BEFORE INSERT ON flow_receipts WHEN NEW.command_id LIKE 'development-ready-%' BEGIN SELECT RAISE(ABORT,'readiness receipt interrupted'); END`)
	if err != nil {
		t.Fatal(err)
	}
	bundle := registerReviewPublicationTask(t, f)
	deadline := time.Now().Add(time.Minute)
	injected := false
	for time.Now().Before(deadline) {
		var observation sessionObservation
		f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
		if strings.Contains(observation.LastError, "readiness receipt interrupted") {
			injected = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !injected {
		t.Fatal("readiness fault was not reached")
	}
	var state flow.RuntimeQuery
	f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: bundle.ID}, &state)
	for _, node := range bundle.Tasks[0].Graph.Development.Nodes {
		if node.Stage == flow.DevelopmentReview || node.Stage == flow.DevelopmentPublish {
			t.Logf("after injected failure %s: %+v", node.Stage, state.Nodes[node.ID])
		}
	}
	if _, err := f.server.runtime.database.Exec("DROP TRIGGER readiness_fail"); err != nil {
		t.Fatal(err)
	}
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	f.api(t, "/api/development/wake", sessionWakeCommand{Project: "project"}, nil)
	time.Sleep(200 * time.Millisecond)
	f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: bundle.ID}, &state)
	for _, node := range bundle.Tasks[0].Graph.Development.Nodes {
		if node.Stage == flow.DevelopmentReview && state.Nodes[node.ID].RunState == "succeeded" {
			t.Fatalf("Review remained accepted after readiness rollback and reopen: %+v", state.Nodes)
		}
	}
}

func TestProjectReviewPublicationAfterReopen(t *testing.T) {
	f := productPipelineFixture(t)
	reviews := beforeProjectReviewSubmission(t, f, func(ctx context.Context) error {
		// An ordinary owner pause prevents Publish admission while the active
		// Review still drains. Reopen must retain its ready successor.
		_, err := f.server.runtime.root.flow.SetExecutionPaused(ctx, f.server.handler.flowCaller(), flow.SetExecutionPausedCommand{Project: "project", CommandID: "pause-review", ExpectedScopeRevision: 1, Paused: true, Reason: "restart after accepted review"})
		return err
	})
	bundle := registerReviewPublicationTask(t, f)
	f.bundle = bundle
	var reviewNode flow.NodeID
	for _, node := range bundle.Tasks[0].Graph.Development.Nodes {
		if node.Stage == flow.DevelopmentReview {
			reviewNode = node.ID
		}
	}
	state := waitProductReview(t, f, bundle.ID, reviewNode)
	gate, found := currentProductGate(t, f)
	if !found || gate.Observed.Receipt == nil {
		t.Fatal("accepted Review lacks its actual Gate receipt", gate)
	}
	var raw []byte
	if err := f.server.runtime.database.QueryRow("SELECT result FROM flow_runs WHERE id=?", state.Nodes[reviewNode].LatestRun).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var settled flow.SettleCommand
	if err := json.Unmarshal(raw, &settled); err != nil || settled.ReviewIntegration == nil {
		t.Fatal("missing atomic review evidence", err)
	}
	if reviews.Load() != 1 {
		t.Fatal("review was not independent and singular", reviews.Load())
	}
	if err := f.server.Close(); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	f.api(t, "/api/flow/control", flow.SetExecutionPausedCommand{Project: "project", CommandID: "resume-publication", ExpectedRevision: 1, ExpectedScopeRevision: 1, Reason: "continue after restart"}, nil)
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: bundle.ID}, &state)
		if state.Tasks[bundle.Tasks[0].ID] == flow.TaskSucceeded {
			assertReopenedReviewPublication(t, f, reviewNode, settled, gate)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("accepted Review did not continue automatically to confirmed publication", state.Nodes)
}

func waitProductReview(t *testing.T, f *sessionFixture, goal flow.GoalID, review flow.NodeID) flow.RuntimeQuery {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		var state flow.RuntimeQuery
		f.api(t, "/api/flow/runtime/query", localQuery{Project: "project", Goal: goal}, &state)
		if state.Nodes[review].RunState == "succeeded" {
			return state
		}
		var observation sessionObservation
		f.api(t, "/api/development/query", localQuery{Project: "project"}, &observation)
		if observation.LastError != "" {
			t.Fatal(observation)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("Review did not settle")
	return flow.RuntimeQuery{}
}

func assertReopenedReviewPublication(t *testing.T, f *sessionFixture, review flow.NodeID, settled flow.SettleCommand, gate productGateRun) {
	t.Helper()
	var count int
	if err := f.server.runtime.database.QueryRow("SELECT count(*) FROM flow_runs WHERE node_id=?", review).Scan(&count); err != nil || count != 1 {
		t.Fatal("Review was re-executed", count, err)
	}
	c := settled.ReviewIntegration
	if developmentGit(t, f.target.GitRepository, "rev-parse", f.target.BranchRef) != c.Binding.Commit || developmentGit(t, f.target.GitRepository, "rev-parse", f.target.BranchRef+"^{tree}") != c.Binding.Tree || c.Binding.Commit != gate.Observed.Receipt.Commit || c.Binding.Tree != gate.Observed.Receipt.Tree {
		t.Fatal("restarted publication differs from exact gated/reviewed candidate")
	}
	if err := f.server.runtime.database.QueryRow("SELECT count(*) FROM flow_integration_intents").Scan(&count); err != nil || count != 1 {
		t.Fatal("duplicate publication intent", count, err)
	}
	t.Logf("reopen continued Review %s to one exact publication: commit=%s tree=%s", settled.RunID, c.Binding.Commit, c.Binding.Tree)
}
