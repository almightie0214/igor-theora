package bridge

import (
	"bufio"
	"context"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func operatorInput(t *testing.T, api *LocalAPI, token, id, body string) studio.TaskMessageReceipt {
	t.Helper()
	return localResult[studio.TaskMessageReceipt](t, api, token, "/api/task/messages/submit", studio.TaskMessageCommand{Project: "project", Goal: "goal", Task: "A", Command: id, Body: body, RequirementsRevision: "1"})
}

func TestTaskOperatorInputRunlessReplayAndFences(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	first := operatorInput(t, api, token, "input-original", "keep this exact original")
	if first.Run != "" || first.State != "waiting" || first.TimelineSequence == 0 {
		t.Fatal(first)
	}
	if replay := operatorInput(t, api, token, "input-original", "keep this exact original"); !reflect.DeepEqual(first, replay) {
		t.Fatal("replay changed original", replay)
	}
	if w := localRequest(t, api, token, "/api/task/messages/submit", studio.TaskMessageCommand{Project: "project", Goal: "goal", Task: "A", Command: "input-original", Body: "changed", RequirementsRevision: "1"}); w.Code != 409 {
		t.Fatalf("changed replay %d %s", w.Code, w.Body.String())
	}
	for _, test := range []struct {
		project, goal, task, token string
		status                     int
	}{
		{"foreign", "goal", "A", token, 403}, {"project", "foreign", "A", token, 404}, {"project", "goal", "foreign", token, 404}, {"project", "goal", "A", "wrong", 401},
	} {
		q := localTaskQuery{Project: flow.ProjectKey(test.project), Goal: flow.GoalID(test.goal), Task: flow.TaskID(test.task), Command: first.Command}
		for _, route := range []string{"/api/task/messages/query", "/api/task/requirements/query"} {
			if w := localRequest(t, api, test.token, route, q); w.Code != test.status {
				t.Fatalf("%s %d %s", route, w.Code, w.Body.String())
			}
		}
	}
	q := localTaskQuery{Project: "project", Goal: "goal", Task: "B", Command: first.Command}
	if w := localRequest(t, api, token, "/api/task/messages/query", q); w.Code == 200 {
		t.Fatal("cross Task receipt exposed")
	}
	run := harnessClaim(t, rt.root.flow, "claim-input")
	harnessSettle(t, rt.root.flow, run)
	later := operatorInput(t, api, token, "after-end", "saved after old execution ended")
	if later.Run != "" || later.State != "waiting" {
		t.Fatal(later)
	}
	query := localResult[localTaskMessages](t, api, token, "/api/task/messages/query", localTaskQuery{Project: "project", Goal: "goal", Task: "A", Command: first.Command})
	if len(query.Entries) != 1 || query.Entries[0].Body != first.Body || len(query.Candidates) != 0 {
		t.Fatal(query)
	}
}

func TestTaskOperatorRequirementsIndependentApprovalAdoptionAndStartFailure(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	q := localTaskQuery{Project: "project", Goal: "goal", Task: "A"}
	original := localResult[flow.TaskRequirementsQuery](t, api, token, "/api/task/requirements/query", q)
	input := operatorInput(t, api, token, "old-baseline", "normal clarification remains available")
	approve := func(id, body string) flow.TaskRequirementsReceipt {
		preview := localResult[flow.TaskRequirementsPreview](t, api, token, "/api/task/requirements/preview", localRequirementsPreview{Project: "project", Goal: "goal", Task: "A", Proposed: body})
		return localResult[flow.TaskRequirementsReceipt](t, api, token, "/api/task/requirements/approve", localRequirementsApproval{Project: "project", CommandID: id, Preview: preview})
	}
	a, b := approve("amend-one", "new exact requirements"), approve("amend-two", "independent change")
	pending := localResult[flow.TaskRequirementsQuery](t, api, token, "/api/task/requirements/query", q)
	if a.State != "approved_pending" || b.State != "approved_pending" || pending.Effective != original.Effective || len(pending.Amendments) != 2 {
		t.Fatal(pending)
	}
	command := localRequirementsApply{Project: "project", Goal: "goal", Task: "A", CommandID: a.CommandID}
	adopted := localResult[flow.TaskRequirementsReceipt](t, api, token, "/api/task/requirements/apply", command)
	if adopted.State != "adopted" || adopted.RequirementsRevision != original.RequirementsRevision+1 {
		t.Fatal(adopted)
	}
	if replay := localResult[flow.TaskRequirementsReceipt](t, api, token, "/api/task/requirements/apply", command); !reflect.DeepEqual(adopted, replay) {
		t.Fatal("apply replay changed", replay)
	}
	command.CommandID = b.CommandID
	if w := localRequest(t, api, token, "/api/task/requirements/apply", command); w.Code != 409 {
		t.Fatalf("same-base change applied: %d %s", w.Code, w.Body.String())
	}
	// A stale Start is a real owner rejection; it cannot undo an adoption receipt.
	if w := localRequest(t, api, token, "/api/execution/control/start", localExecutionStartCommand{Project: "project", Goal: "goal", Task: "A", Kind: flow.TargetTask, CommandID: "bad-start", Mode: flow.StartExact, Reason: "old preview"}); w.Code == 200 {
		t.Fatal("invalid Start accepted")
	}
	assertOperatorAmendmentState(t, api, token, original, adopted, a, b)
	if replay := operatorInput(t, api, token, input.Command, input.Body); !reflect.DeepEqual(input, replay) {
		t.Fatal("old baseline overwritten", replay)
	}
}

func TestTaskOperatorInputTimelinePaginationReconnectAndStream(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	const secret = "sk-supersecretoperatorinput01234567890123456789"
	for i := 0; i < 35; i++ {
		operatorInput(t, api, token, fmt.Sprintf("timeline-%02d", i), "public input Authorization: Bearer "+secret)
	}
	localResult[studio.TaskMessageReceipt](t, api, token, "/api/task/messages/submit", studio.TaskMessageCommand{Project: "project", Goal: "goal", Task: "B", Command: "other-task", Body: "PRIVATE_OTHER_TASK", RequirementsRevision: "1"})
	query := localLogsQuery{Project: "project", Goal: "goal", Task: "A"}
	result := operatorInputSnapshot(t, api, token, query, secret)
	operatorInput(t, api, token, "after-snapshot", "late public input")
	query.Scope, query.Snapshot, query.After = result.Scope, nil, result.ReadyThrough
	replay := localResult[localLogsResult](t, api, token, "/api/run/logs/query", query)
	if len(replay.TaskInputs) != 1 || replay.TaskInputs[0].Command != "after-snapshot" {
		t.Fatal("reconnect lost input", replay)
	}
	server := httptest.NewUnstartedServer(api)
	origin := "http://" + server.Listener.Addr().String()
	api.session.origin, api.session.host = origin, server.Listener.Addr().String()
	server.Start()
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	response := requestRunLogStream(t, ctx, origin, token, localRunLogStreamQuery{Project: "project", Goal: "goal", Task: "A", Scope: result.Scope, After: "0"})
	defer response.Body.Close()
	var wire strings.Builder
	reader := bufio.NewReader(response.Body)
	readStreamEvent(t, reader, &wire, "ready")
	if strings.Contains(wire.String(), secret) || strings.Contains(wire.String(), "PRIVATE_OTHER_TASK") || strings.Count(wire.String(), "event: input\n") != 36 {
		t.Fatal("unsafe or missing stream input", wire.String())
	}
	// The live owner publication takes the same public projection as replay.
	_, err := rt.agents.store.SubmitTaskMessage(t.Context(), studio.TaskMessageCommand{Project: "project", Goal: "goal", Task: "A", Command: "live-subscription", Body: "live Authorization: Bearer " + secret, RequirementsRevision: "1"})
	if err != nil {
		t.Fatal(err)
	}
	wire.Reset()
	readStreamEvent(t, reader, &wire, "input")
	if strings.Contains(wire.String(), secret) || !strings.Contains(wire.String(), "live-subscription") {
		t.Fatal("live publication differs from public replay", wire.String())
	}
}

func TestTaskOperatorRequirementsParkedAdmissionPreservesHistory(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "parked-input-source")
	manifest := admitDetailFixture(t, rt, run)
	// No provider request or tool effect is synthesized: this admission stops on
	// unavailable input before dispatch. Flow stores the explicit parked result.
	settleBriefingStop(t, rt, run)
	saved := operatorInput(t, api, token, "parked-explanation", "new input without silently rewriting old instructions")
	preview := localResult[flow.TaskRequirementsPreview](t, api, token, "/api/task/requirements/preview", localRequirementsPreview{Project: "project", Goal: "goal", Task: "A", Proposed: "explicit new requirements after parked work"})
	if len(preview.Sources) == 0 {
		t.Fatal("parked execution omitted from accounting fence")
	}
	approval := localResult[flow.TaskRequirementsReceipt](t, api, token, "/api/task/requirements/approve", localRequirementsApproval{Project: "project", CommandID: "parked-amend", Preview: preview})
	adopted := localResult[flow.TaskRequirementsReceipt](t, api, token, "/api/task/requirements/apply", localRequirementsApply{Project: "project", Goal: "goal", Task: "A", CommandID: approval.CommandID})
	if adopted.State != "adopted" {
		t.Fatal(adopted)
	}
	prior, err := rt.agents.store.Manifest(t.Context(), manifest.Admission.Lane, manifest.ID)
	if err != nil || !reflect.DeepEqual(prior, manifest) {
		t.Fatal("old admission changed", err)
	}
	historical := localResult[studio.RunDetail](t, api, token, "/api/run/agent/query", localRunQuery{Project: "project", Goal: "goal", Run: run.RunID, Agent: manifest.ID, Limit: 10})
	if historical.Manifest.ManifestDigest != manifest.Digest {
		t.Fatal("old manifest history changed", historical)
	}
	query := localResult[localTaskMessages](t, api, token, "/api/task/messages/query", localTaskQuery{Project: "project", Goal: "goal", Task: "A", Command: saved.Command})
	if len(query.Entries) != 1 || query.Entries[0].RequirementsRevision != "1" || query.RequirementsRevision != "2" {
		t.Fatal("old input/current requirements collapsed", query)
	}
}

func TestTaskOperatorInputSettlementRace(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "racing-settlement")
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); operatorInput(t, api, token, "racing-input", "preserve across termination") }()
	go func() { defer wg.Done(); harnessSettle(t, rt.root.flow, run) }()
	wg.Wait()
	got := localResult[localTaskMessages](t, api, token, "/api/task/messages/query", localTaskQuery{Project: "project", Goal: "goal", Task: "A", Command: "racing-input"})
	if len(got.Entries) != 1 || got.Entries[0].Body != "preserve across termination" || got.Entries[0].State != "waiting" || got.Entries[0].Run != "" {
		t.Fatal(got)
	}
}

func TestTaskOperatorMutationAuthAndTargetFences(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	valid := studio.TaskMessageCommand{Project: "project", Goal: "goal", Task: "A", Command: "fenced-input", Body: "original", RequirementsRevision: "1"}
	if w := localRequest(t, api, "wrong", "/api/task/messages/submit", valid); w.Code != 401 {
		t.Fatal(w.Code)
	}
	invalid := valid
	invalid.Project = "foreign"
	if w := localRequest(t, api, token, "/api/task/messages/submit", invalid); w.Code != 403 {
		t.Fatal(w.Code)
	}
	invalid = valid
	invalid.Target = "finish" // Work belongs to Task B in the same immutable graph.
	if w := localRequest(t, api, token, "/api/task/messages/submit", invalid); w.Code != 404 {
		t.Fatalf("cross Task target accepted: %d %s", w.Code, w.Body.String())
	}
	invalid = valid
	invalid.RequirementsRevision = "999"
	if w := localRequest(t, api, token, "/api/task/messages/submit", invalid); w.Code == 200 {
		t.Fatal("nonexistent baseline accepted")
	}
	got := localResult[localTaskMessages](t, api, token, "/api/task/messages/query", localTaskQuery{Project: "project", Goal: "goal", Task: "A", Limit: 10})
	if len(got.Entries) != 0 {
		t.Fatal("rejected command saved input", got)
	}
	preview := localResult[flow.TaskRequirementsPreview](t, api, token, "/api/task/requirements/preview", localRequirementsPreview{Project: "project", Goal: "goal", Task: "A", Proposed: "new explicit input"})
	approval := localRequirementsApproval{Project: "project", CommandID: "auth-amend", Preview: preview}
	if w := localRequest(t, api, "wrong", "/api/task/requirements/approve", approval); w.Code != 401 {
		t.Fatal(w.Code)
	}
	localResult[flow.TaskRequirementsReceipt](t, api, token, "/api/task/requirements/approve", approval)
	if w := localRequest(t, api, token, "/api/task/requirements/apply", localRequirementsApply{Project: "project", Goal: "goal", Task: "B", CommandID: approval.CommandID}); w.Code != 404 {
		t.Fatalf("cross Task adoption: %d %s", w.Code, w.Body.String())
	}
	current := localResult[flow.TaskRequirementsQuery](t, api, token, "/api/task/requirements/query", localTaskQuery{Project: "project", Goal: "goal", Task: "A"})
	if current.RequirementsRevision != 1 {
		t.Fatal("rejected cross Task command adopted", current)
	}
}

func assertOperatorAmendmentState(t *testing.T, api *LocalAPI, token string, original flow.TaskRequirementsQuery, adopted, a, b flow.TaskRequirementsReceipt) {
	t.Helper()
	current := localResult[flow.TaskRequirementsQuery](t, api, token, "/api/task/requirements/query", localTaskQuery{Project: "project", Goal: "goal", Task: "A"})
	if current.Effective != a.Preview.Proposed || current.Original != original.Original || current.RequirementsRevision != adopted.RequirementsRevision {
		t.Fatal(current)
	}
	states := map[string]string{}
	for _, r := range current.Amendments {
		states[r.CommandID] = r.State
	}
	if states[a.CommandID] != "adopted" || states[b.CommandID] != "confirmation_required" {
		t.Fatal(states)
	}
}

func operatorInputSnapshot(t *testing.T, api *LocalAPI, token string, query localLogsQuery, secret string) localLogsResult {
	t.Helper()
	result := localResult[localLogsResult](t, api, token, "/api/run/logs/query", query)
	seen := map[string]bool{}
	for pages := 0; ; pages++ {
		if pages > 10 {
			t.Fatal("snapshot never finished")
		}
		for _, input := range result.TaskInputs {
			if seen[input.Command] || input.Task != "A" || strings.Contains(input.Body, secret) {
				t.Fatal("duplicate or unsafe public input", input)
			}
			seen[input.Command] = true
		}
		if result.Snapshot == nil && result.ReadyThrough != "" {
			break
		}
		query.Scope, query.Snapshot = result.Scope, result.Snapshot
		result = localResult[localLogsResult](t, api, token, "/api/run/logs/query", query)
	}
	if len(seen) != 35 {
		t.Fatal("lost paged input", len(seen))
	}
	return result
}
