//go:build windows

package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func activatedNativeSourceFixture(t *testing.T) (*bridgeRuntime, PreservedSourceActivationCommand, PreservedSourceActivationReceipt) {
	t.Helper()
	path := os.Getenv("THEORA_PRESERVED_SOURCE_FIXTURE")
	if path == "" {
		path, _ = filepath.Abs("../../.theora/scratch/issue-394/u5-native-original-attempt4/bridge.sqlite3")
	}
	if _, err := os.Stat(path); err != nil {
		t.Skip("native original source unavailable")
	}
	rt, err := openRuntime(t.Context(), resolvedTestConfig(t, filepath.Join(t.TempDir(), "current")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := rt.Close(); err != nil {
			t.Error(err)
		}
	})
	policy := flow.RetryPolicy{Revision: 1, OnExhausted: flow.ExhaustedPark}
	b := flow.GoalBundle{Project: "p", ID: "g", Key: "goal", Objective: "explicit fresh work with preserved source", Graph: flow.GraphRevision{ID: "tg", Revision: 1}, Tasks: []flow.Task{{ID: "t", Key: "task", Objective: "fresh work", Workflow: flow.WorkflowSpecification{WorkflowRun: "current-fresh", Units: []flow.WorkUnit{{ID: "blocked", Key: "a", ExecutorKey: "opaque", Policy: &policy, Outcomes: []string{"done"}}, {ID: "sibling", Key: "b", ExecutorKey: "opaque", Policy: &policy, Outcomes: []string{"done"}}}, Required: []flow.WorkID{"blocked", "sibling"}}}}}
	if _, err = rt.root.flow.Publish(t.Context(), flow.PublishCommand{Project: "p", CommandID: "publish-current", Bundle: b}); err != nil {
		t.Fatal(err)
	}
	current, err := rt.root.flow.QueryCurrentWorkflow(t.Context(), "p", "t")
	if err != nil {
		t.Fatal(err)
	}
	c := PreservedSourceActivationCommand{Source: "native-source", Command: "activate", Path: path, Project: "p", Workflow: current.ID, Task: "t", AccountingContext: "work:sibling"}
	_, before, err := studio.PreservedSourceFingerprint(path)
	if err != nil {
		t.Fatal(err)
	}
	activated, err := rt.root.ActivatePreservedSource(t.Context(), c)
	if err != nil {
		t.Fatal(activated.Seal.Limitations, err)
	}
	_, after, err := studio.PreservedSourceFingerprint(path)
	if err != nil || before != after {
		t.Fatal("original DB/WAL bytes changed", err)
	}
	return rt, c, activated
}
func TestPreservedSourceActivationRetainsNativeEvidenceWithoutLifecycleCopy(t *testing.T) {
	rt, c, activated := activatedNativeSourceFixture(t)
	if activated.Connection == nil || activated.Seal.ProgressContinuation || len(activated.Seal.Workspaces) != 1 {
		t.Fatal("native source proof incomplete")
	}
	workspace := activated.Seal.Workspaces[0]
	if workspace.Preservation.Commit == "" || workspace.Preservation.IndexCommit == "" {
		t.Fatal("original private Git/index preservation missing")
	}
	status, err := rt.root.flow.QueryPreservedSource(t.Context(), c.Source)
	if err != nil || len(status.HeldResources) != 1 || status.Connection == nil {
		t.Fatal("unknown native effect hold lost", err)
	}
	for _, table := range []string{"flow_executions", "studio_runs", "studio_sessions"} {
		var count int
		if err = rt.database.QueryRow(`SELECT count(*) FROM ` + table).Scan(&count); err != nil || count != 0 {
			t.Fatal("source fabricated lifecycle", table, count, err)
		}
	}
	raw, _ := json.Marshal(activated.Seal)
	query, err := rt.root.studio.QueryPreservedSource(t.Context(), c.Source)
	queried, _ := json.Marshal(query)
	if err != nil || string(raw) != string(queried) {
		t.Fatal("historical query changed source", err)
	}
}
func TestPreservedSourceActivationRequiresExplicitStartAndAllowsIndependentSibling(t *testing.T) {
	rt, _, _ := activatedNativeSourceFixture(t)
	scope, err := rt.root.flow.QueryExecutionScope(t.Context(), "p")
	if err != nil || scope.Active {
		t.Fatal("activation implicitly started", err)
	}
	caller := flow.ExecutionControlCaller{Project: "p", Principal: "fixture", Operator: true, AuthorityRevision: "fixture"}
	preview, err := rt.root.flow.PreviewExecutionStart(t.Context(), caller, flow.ExecutionStartPreviewRequest{Target: flow.ExecutionTarget{Kind: flow.TargetProject, Project: "p"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = rt.root.flow.StartExecution(t.Context(), caller, flow.StartExecutionCommand{Target: preview.Target, CommandID: "explicit-start", Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.Digest, Reason: "explicit native fixture Start"})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := rt.root.flow.Claim(t.Context(), flow.ClaimCommand{Project: "p", Goal: "g", CommandID: "independent-current", Resources: map[flow.WorkID]flow.ExecutionResources{"blocked": {EffectKeys: []string{"native-original-effect"}}, "sibling": {WritePaths: []string{t.TempDir()}}}})
	if err != nil || claim.Request == nil || claim.Request.WorkUnit != "sibling" {
		t.Fatal("unknown source effect blocked independent work", claim, err)
	}
	if claim.Request.PreservedSource == nil {
		t.Fatal("current immutable origin omitted authenticated source binding")
	}
}

func TestPreservedSourceActivationAndReconciliationReplayDoNotReopenOriginal(t *testing.T) {
	rt, c, first := activatedNativeSourceFixture(t)
	lease, _, err := preservedSourceLease(c.Path)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := rt.root.ActivatePreservedSource(t.Context(), c)
	if err != nil || replay.Connection.Digest != first.Connection.Digest {
		t.Fatal("activation replay reacquired original lease", err)
	}
	if err = lease.Close(); err != nil {
		t.Fatal(err)
	}
	command := PreservedSourceReconciliationCommand{Source: c.Source, Command: "observe-native", Path: c.Path, Project: c.Project}
	observed, err := rt.root.ReconcilePreservedSource(t.Context(), command)
	if err != nil || len(observed.Effects.Released) != 0 {
		t.Fatal("unknown original effect released", err)
	}
	lease, _, err = preservedSourceLease(c.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	reconciled, err := rt.root.ReconcilePreservedSource(t.Context(), command)
	if err != nil || reconciled.Effects.ReceiptDigest != observed.Effects.ReceiptDigest {
		t.Fatal("reconciliation replay reopened original", err)
	}
}
