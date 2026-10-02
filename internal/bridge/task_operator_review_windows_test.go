//go:build theora_fixture && windows

package bridge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// This must execute the real Windows process/Gate owner. Do not replace Gate
// receipts or descendant-cleanup evidence to make this fixture run on Linux.
func TestProjectReviewClarificationResumesWithoutAmendment(t *testing.T) {
	f := productPipelineFixture(t)
	defer logReviewFixtureFailure(t, f)
	requests := installClarificationReviewModel(t, f)
	bundle := registerReviewPublicationTask(t, f)
	task := bundle.Tasks[0].ID
	first := waitClarificationReviewStop(t, f, bundle.ID, task, "")
	var requirements flow.TaskRequirementsQuery
	f.api(t, "/api/task/requirements/query", localTaskQuery{Project: "project", Goal: bundle.ID, Task: task}, &requirements)
	clarification := "CLARIFICATION_EXISTING_REQUIREMENT: evaluate the already supplied acceptance evidence; this corrects interpretation and does not amend requirements."
	var input studio.TaskMessageReceipt
	f.api(t, "/api/task/messages/submit", studio.TaskMessageCommand{Project: "project", Goal: string(bundle.ID), Task: string(task), Command: "review-clarification", Body: clarification, RequirementsRevision: strconv.FormatUint(requirements.RequirementsRevision, 10)}, &input)
	var preview flow.ExecutionStartPreview
	f.api(t, "/api/execution/control/preview", localExecutionStartPreview{Project: "project", Kind: flow.TargetTask, Goal: bundle.ID, Task: task}, &preview)
	start := localExecutionStartCommand{Project: "project", Kind: flow.TargetTask, Goal: bundle.ID, Task: task, CommandID: "review-clarification-start", Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.Digest, Reason: "continue with interpretation clarification"}
	var receipt flow.ExecutionStartReceipt
	f.api(t, "/api/execution/control/start", start, &receipt)
	second := waitClarificationReviewStop(t, f, bundle.ID, task, string(first.ID))
	assertClarificationReviewContinuity(t, f, first, second, requirements, input)
	found := false
	for len(requests) > 0 {
		if strings.Contains(string(<-requests), clarification) {
			found = true
		}
	}
	if !found {
		t.Fatal("resumed eligible Review invocation omitted ordinary clarification")
	}
}

func installClarificationReviewModel(t *testing.T, f *sessionFixture) <-chan []byte {
	t.Helper()
	requests := make(chan []byte, 16)
	model := httptest.NewServer(projectBudgetModel(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			http.Error(w, "read failure", 500)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		if sessionFixtureOutputContract(raw) != "findings_and_verdict" {
			f.model(w, r)
			return
		}
		select {
		case requests <- raw:
		default:
			t.Error("unexpected repeated Review requests")
		}
		// Deterministic provider fixture reports blocked work, never candidate pass.
		output := studio.LoopOutput{Contract: "findings_and_verdict", Summary: "Review awaits interpretation clarification", Stop: &studio.WorkStop{Reason: "acceptance interpretation needs clarification", Completed: []string{"read exact Review packet"}, Remaining: []string{"evaluate existing acceptance evidence"}, Evidence: []string{"registered specification"}, ResumeCondition: "operator clarifies existing interpretation", NextAction: "use clarification within existing requirements"}}
		body, err := json.Marshal(output)
		if err != nil {
			t.Error(err)
			return
		}
		fmt.Fprint(w, developmentStream(string(body), "", ""))
	}, nil))
	t.Cleanup(model.Close)
	wire := newProductionWireFixture(t)
	studio.UseCodexFixtureTransport(f.server.runtime.agents.store, &http.Client{Transport: developmentWire{wire, model.Client(), model.URL}})
	f.server.runtime.agents = newAgentRuntime(f.server.runtime.root)
	return requests
}

func waitClarificationReviewStop(t *testing.T, f *sessionFixture, goal flow.GoalID, task flow.TaskID, previous string) studio.RunManifest {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for time.Now().Before(deadline) {
		state, err := f.server.runtime.root.flow.QueryRuntime(t.Context(), "project", goal)
		if err != nil {
			t.Fatal(err)
		}
		for _, unit := range state.Units {
			if unit.RunState != "suspended" || unit.LatestRun == "" {
				continue
			}
			manifest, err := f.server.runtime.agents.store.WorkExecutionManifest(t.Context(), "project", unit.LatestRun)
			if err != nil || manifest.Admission.Review == nil || string(manifest.ID) == previous || manifest.Admission.Origin.WorkExecution.Task != string(task) {
				continue
			}
			var detail flow.RunDetail
			f.api(t, "/api/run/query", localRunQuery{Project: "project", Goal: goal, Run: unit.LatestRun}, &detail)
			if detail.Reason != "work_blocked" || detail.EffectState != "settled" {
				t.Fatal("Review did not settle explicit work stop", detail)
			}
			return manifest
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("real Gate/Review did not reach settled work_blocked")
	return studio.RunManifest{}
}

func assertClarificationReviewContinuity(t *testing.T, f *sessionFixture, first, second studio.RunManifest, requirements flow.TaskRequirementsQuery, input studio.TaskMessageReceipt) {
	t.Helper()
	if first.Admission.Review.Candidate != second.Admission.Review.Candidate || first.Admission.Review.Gate != second.Admission.Review.Gate {
		t.Fatal("ordinary clarification changed exact candidate/Gate")
	}
	old, err := f.server.runtime.agents.store.Manifest(t.Context(), first.Admission.Lane, first.ID)
	if err != nil || !reflect.DeepEqual(old, first) {
		t.Fatal("old independent Review packet overwritten", err)
	}
	var current flow.TaskRequirementsQuery
	q := localTaskQuery{Project: requirements.Project, Goal: requirements.Goal, Task: requirements.Task, Command: input.Command}
	f.api(t, "/api/task/requirements/query", q, &current)
	if current.RequirementsRevision != requirements.RequirementsRevision || current.Effective != requirements.Effective || len(current.Amendments) != 0 {
		t.Fatal("ordinary interpretation was treated as amendment", current)
	}
	var messages localTaskMessages
	f.api(t, "/api/task/messages/query", q, &messages)
	if len(messages.Entries) != 1 || messages.Entries[0].State != "invocation_received" || messages.Entries[0].Run != second.ID || messages.Entries[0].Invocation == "" {
		t.Fatal("clarification missing exact resumed inclusion receipt", messages)
	}
	// Admission itself authenticates recovery accounting; the successor must keep
	// the same budget identity and previous receipt, not a newly reset account.
	if second.Admission.Budget.PreviousRun != first.ID {
		t.Fatal("resumed Review reset cumulative accounting", second.Admission.Budget)
	}
}

// True changes use the separate approved amendment admission. This scenario
// deliberately differs from the ordinary interpretation correction above.
func TestProjectReviewApprovedAmendmentRequiresSeparateStart(t *testing.T) {
	f := productPipelineFixture(t)
	defer logReviewFixtureFailure(t, f)
	requests := installClarificationReviewModel(t, f)
	bundle := registerReviewPublicationTask(t, f)
	task := bundle.Tasks[0].ID
	first := waitClarificationReviewStop(t, f, bundle.ID, task, "")
	q := localTaskQuery{Project: "project", Goal: bundle.ID, Task: task}
	var before flow.TaskRequirementsQuery
	f.api(t, "/api/task/requirements/query", q, &before)
	oldRun := localRunQuery{Project: "project", Goal: bundle.ID, Run: first.Admission.Origin.WorkExecution.RunID}
	var oldDetail flow.RunDetail
	f.api(t, "/api/run/query", oldRun, &oldDetail)
	proposed := before.Effective + "\nAPPROVED_NEW_ACCEPTANCE: include a second independently named source record."
	adopted := approveReviewRequirements(t, f, q, before, proposed)
	// A committed amendment is not a Start command and cannot admit a worker.
	claim, err := f.server.runtime.root.flow.Claim(t.Context(), flow.ClaimCommand{Project: "project", Goal: bundle.ID, CommandID: "before-amendment-start", ReplayClass: flow.ReplaySideEffectFree})
	if err != nil || claim.Request != nil || claim.Reason != "execution_held" {
		t.Fatal("amendment implicitly started a worker", claim, err)
	}
	// Adoption retired the old graph. Let its live scheduler finish that scope
	// before displaying the next Start preview; a preview racing that completion
	// must remain stale (covered separately by the Flow owner regression).
	waitAmendedReviewScopeEnd(t, f)
	var preview flow.ExecutionStartPreview
	f.api(t, "/api/execution/control/preview", localExecutionStartPreview{Project: "project", Kind: flow.TargetTask, Goal: bundle.ID, Task: task}, &preview)
	var started flow.ExecutionStartReceipt
	f.api(t, "/api/execution/control/start", localExecutionStartCommand{Project: "project", Kind: flow.TargetTask, Goal: bundle.ID, Task: task, CommandID: "start-approved-review-amendment", Mode: preview.Mode, ExpectedHoldGeneration: preview.HoldGeneration, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs, PreviewDigest: preview.Digest, Reason: "execute explicitly adopted requirements"}, &started)
	second := waitClarificationReviewStop(t, f, bundle.ID, task, string(first.ID))
	assertAmendedReviewHistory(t, f, first, second, oldRun, oldDetail)
	var after flow.TaskRequirementsQuery
	f.api(t, "/api/task/requirements/query", q, &after)
	if after.RequirementsRevision != adopted.RequirementsRevision || after.Effective != proposed || after.Original != before.Original {
		t.Fatal("Start changed adopted requirements receipt", after)
	}
	found := false
	for len(requests) > 0 {
		if strings.Contains(string(<-requests), "APPROVED_NEW_ACCEPTANCE") {
			found = true
		}
	}
	if !found {
		t.Fatal("new Review invocation did not receive adopted requirements")
	}
}

func waitAmendedReviewScopeEnd(t *testing.T, f *sessionFixture) {
	t.Helper()
	f.server.development.signal.wake()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		scope, err := f.server.runtime.root.flow.QueryExecutionScope(t.Context(), "project")
		if err != nil {
			t.Fatal(err)
		}
		if !scope.Active {
			if scope.EndReason != "quiescent" {
				t.Fatalf("adopted graph ended old scope unexpectedly: %+v", scope)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("retired Review scope did not reach owner quiescence")
}

// Keep safe owner facts when the public API intentionally returns a bounded
// error. Never log raw model packets, credentials or protected authority data.
func logReviewFixtureFailure(t *testing.T, f *sessionFixture) {
	t.Helper()
	if !t.Failed() {
		return
	}
	scope, err := f.server.runtime.root.flow.QueryExecutionScope(t.Context(), "project")
	t.Logf("failure scope: command=%s revision=%d epoch=%d active=%t end_reason=%s error=%v", scope.CommandID, scope.Revision, scope.Epoch, scope.Active, scope.EndReason, err)
	rows, err := f.server.runtime.database.Query(`SELECT entity_id, json_extract(evidence,'$.Failure.ChildCall'), json_extract(evidence,'$.Failure.Owner'), json_extract(evidence,'$.Failure.ErrorKind') FROM flow_events WHERE project='project' AND json_extract(evidence,'$.Kind')='execution_start_aborted'`)
	if err != nil {
		t.Logf("failure receipt query: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var command string
		var child, owner, kind *string
		if err := rows.Scan(&command, &child, &owner, &kind); err != nil {
			t.Logf("failure receipt decode: %v", err)
			return
		}
		if child != nil && owner != nil && kind != nil {
			t.Logf("Start failure: command=%s child=%s owner=%s kind=%s", command, *child, *owner, *kind)
		}
	}
}

func approveReviewRequirements(t *testing.T, f *sessionFixture, q localTaskQuery, before flow.TaskRequirementsQuery, proposed string) flow.TaskRequirementsReceipt {
	t.Helper()
	var preview flow.TaskRequirementsPreview
	f.api(t, "/api/task/requirements/preview", localRequirementsPreview{Project: q.Project, Goal: q.Goal, Task: q.Task, Proposed: proposed}, &preview)
	var approval flow.TaskRequirementsReceipt
	f.api(t, "/api/task/requirements/approve", localRequirementsApproval{Project: q.Project, CommandID: "approve-review-requirements", Preview: preview}, &approval)
	var pending flow.TaskRequirementsQuery
	f.api(t, "/api/task/requirements/query", q, &pending)
	if approval.State != "approved_pending" || pending.Effective != before.Effective {
		t.Fatal("approval silently adopted requirements", approval, pending)
	}
	var adopted flow.TaskRequirementsReceipt
	f.api(t, "/api/task/requirements/apply", localRequirementsApply{Project: q.Project, Goal: q.Goal, Task: q.Task, CommandID: approval.CommandID}, &adopted)
	if adopted.State != "adopted" || adopted.RequirementsRevision != before.RequirementsRevision+1 {
		t.Fatal("missing separate adoption receipt", adopted)
	}
	return adopted
}

func assertAmendedReviewHistory(t *testing.T, f *sessionFixture, first, second studio.RunManifest, oldRun localRunQuery, oldDetail flow.RunDetail) {
	t.Helper()
	if second.Admission.Review.Candidate == first.Admission.Review.Candidate || second.Admission.Review.Gate == first.Admission.Review.Gate {
		t.Fatal("new requirements reused the old candidate/Gate as new evidence")
	}
	if second.Admission.Origin.WorkExecution.WorkUnit == first.Admission.Origin.WorkExecution.WorkUnit {
		t.Fatal("amendment overwrote immutable Review work identity")
	}
	old, err := f.server.runtime.agents.store.Manifest(t.Context(), first.Admission.Lane, first.ID)
	if err != nil || !reflect.DeepEqual(old, first) {
		t.Fatal("old Review packet changed after amendment", err)
	}
	var historical flow.RunDetail
	f.api(t, "/api/run/query", oldRun, &historical)
	// Adoption changes the projection's current/historical classification,
	// while the recorded execution and result must remain unchanged.
	oldDetail.AttemptState = "historical"
	oldDetail.Run.AttemptState = "historical"
	if !reflect.DeepEqual(historical, oldDetail) {
		t.Fatal("prior parked Review result changed after amendment", historical)
	}
	if second.Admission.Budget.PreviousRun != first.ID {
		t.Fatal("amended Review reset cumulative accounting", second.Admission.Budget)
	}
}
