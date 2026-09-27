package bridge

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestLocalAPIExecutionControlRoutes(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	bundle := harnessBundle()
	localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", flow.PublishCommand{Project: bundle.Project, CommandID: "publish-control", Bundle: bundle})

	preview := localResult[flow.ExecutionStartPreview](t, api, token, "/api/execution/control/preview", localExecutionStartPreview{
		Project: bundle.Project, Kind: flow.TargetGoal, Goal: bundle.ID,
	})
	if preview.Target.Kind != flow.TargetGoal || len(preview.Members) != len(bundle.Tasks) {
		t.Fatal("Goal preview did not freeze every current Task", preview)
	}
	startCommand := localExecutionStartCommand{
		Project: bundle.Project, Kind: flow.TargetGoal, Goal: bundle.ID, CommandID: "start-goal", Mode: preview.Mode,
		ExpectedHoldGeneration: preview.HoldGeneration, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs,
		PreviewDigest: preview.Digest, Reason: "start current Goal inventory",
	}
	start := localResult[flow.ExecutionStartReceipt](t, api, token, "/api/execution/control/start", startCommand)
	if start.Target != preview.Target || !reflect.DeepEqual(start.Members, preview.Members) {
		t.Fatal("start receipt changed the frozen preview", start)
	}
	rt.root.crew.Shutdown()
	if replay := localResult[flow.ExecutionStartReceipt](t, api, token, "/api/execution/control/start", startCommand); !reflect.DeepEqual(replay, start) {
		t.Fatal("start receipt replay depended on current Crew state", replay, start)
	}

	stop := localResult[flow.ExecutionStopReceipt](t, api, token, "/api/execution/control/stop", localExecutionStopCommand{
		Project: bundle.Project, Kind: flow.TargetTask, Goal: bundle.ID, Task: bundle.Tasks[0].ID,
		CommandID: "stop-task", Reason: "operator stop",
	})
	projection := localResult[ExecutionControlProjection](t, api, token, "/api/execution/control/query", localQuery{Project: bundle.Project})
	task := findExecutionControlTarget(t, projection, stop.Target)
	if task.Action != "start" || task.Reason != "self_stopped" || task.Intent.State != "stopped" || task.Intent.Generation != stop.Generation {
		t.Fatal("projection lost owner action or intent", task)
	}
	if task.Local.State == "terminated" || task.Effects.State != "none" || task.Usage.State != "none" {
		t.Fatal("stop fabricated local termination or effect/usage settlement", task)
	}
	localResult[flow.ExecutionStopReceipt](t, api, token, "/api/execution/control/stop", localExecutionStopCommand{
		Project: bundle.Project, Kind: flow.TargetTask, Goal: bundle.ID, Task: bundle.Tasks[1].ID,
		CommandID: "stop-second-task", Reason: "operator stop",
	})
	projection = localResult[ExecutionControlProjection](t, api, token, "/api/execution/control/query", localQuery{Project: bundle.Project})
	assertStoppedDescendantsHideAggregateStop(t, projection, bundle)

	replay := localResult[flow.ExecutionStopReceipt](t, api, token, "/api/execution/control/stop", localExecutionStopCommand{
		Project: bundle.Project, Kind: flow.TargetTask, Goal: bundle.ID, Task: bundle.Tasks[0].ID,
		CommandID: "stop-task", Reason: "operator stop",
	})
	if !reflect.DeepEqual(replay, stop) {
		t.Fatal("exact stop replay changed receipt", replay, stop)
	}
}

func assertStoppedDescendantsHideAggregateStop(t *testing.T, projection ExecutionControlProjection, bundle flow.GoalBundle) {
	t.Helper()
	for _, target := range []flow.ExecutionTarget{
		{Kind: flow.TargetProject, Project: bundle.Project},
		{Kind: flow.TargetGoal, Project: bundle.Project, Goal: bundle.ID},
	} {
		control := findExecutionControlTarget(t, projection, target)
		if control.Action != "none" || control.Reason != "descendants_stopped" {
			t.Fatal("stopped descendants exposed an aggregate stop action", target, control)
		}
	}
	active := projectExecutionTargetControl(flow.ExecutionTarget{Kind: flow.TargetGoal, Project: bundle.Project, Goal: bundle.ID},
		[]flow.TaskState{flow.TaskActive}, flow.ExecutionTargetQuery{}, false, true, false, false, ExecutionControlObservation{}, ExecutionControlObservation{})
	if active.Action != "none" || active.Reason != "descendants_stopped" {
		t.Fatal("committed descendant stop exposed another stop while cancellation settled", active)
	}
}

func TestRuntimeRecoveryControlOffersExplicitStart(t *testing.T) {
	ref := flow.ScopeTaskRef{Goal: "goal", Task: "task"}
	for _, reason := range []string{"runtime_source_missing", "waiting"} {
		runs := map[flow.ScopeTaskRef][]flow.ExecutionTargetRun{ref: {{Run: "source", Class: "parked", Reason: reason, EffectState: "settled"}}}
		if !runtimeRecoveryAvailable([]flow.ScopeTaskRef{ref}, runs) {
			t.Fatal("settled runtime failure was not recoverable", reason)
		}
		runs[ref][0].EffectState = "unknown"
		if runtimeRecoveryAvailable([]flow.ScopeTaskRef{ref}, runs) {
			t.Fatal("unsettled runtime failure exposed recovery", reason)
		}
	}
	item := projectExecutionTargetControl(flow.ExecutionTarget{Kind: flow.TargetTask, Project: "project", Goal: ref.Goal, Task: ref.Task},
		[]flow.TaskState{flow.TaskParked}, flow.ExecutionTargetQuery{}, true, false, true, false, ExecutionControlObservation{}, ExecutionControlObservation{})
	if item.Action != "start" || item.Reason != "runtime_recovery_required" || item.Recovery.State != "waiting_for_start" {
		t.Fatal("runtime failure did not expose explicit recovery", item)
	}
}

func TestLocalAPIExecutionControlRejectsStaleAndForgedTargets(t *testing.T) {
	api, token, _ := localAPIFixture(t, true)
	bundle := harnessBundle()
	localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", flow.PublishCommand{Project: bundle.Project, CommandID: "publish-control-safety", Bundle: bundle})
	preview := localResult[flow.ExecutionStartPreview](t, api, token, "/api/execution/control/preview", localExecutionStartPreview{Project: bundle.Project, Kind: flow.TargetProject})

	stale := localExecutionStartCommand{Project: bundle.Project, Kind: flow.TargetProject, CommandID: "stale-start", Mode: preview.Mode,
		ExpectedHoldGeneration: preview.HoldGeneration, ExpectedScopeRevision: preview.ScopeRevision + 1, ExpectedGraphs: preview.Graphs,
		PreviewDigest: preview.Digest, Reason: "stale preview"}
	w := localRequest(t, api, token, "/api/execution/control/start", stale)
	var failure struct{ Error string }
	if json.Unmarshal(w.Body.Bytes(), &failure) != nil || w.Code != http.StatusConflict || failure.Error != "execution_start_stale" {
		t.Fatalf("unsafe stale error mapping: %d %s", w.Code, w.Body.String())
	}

	for _, field := range []string{"Node", "Run", "PID"} {
		w = localRequest(t, api, token, "/api/execution/control/stop", map[string]any{
			"Project": bundle.Project, "Kind": "task", "Goal": bundle.ID, "Task": bundle.Tasks[0].ID,
			"CommandID": "forged-" + field, "Reason": "forged target", field: "forged",
		})
		if json.Unmarshal(w.Body.Bytes(), &failure) != nil || w.Code != http.StatusBadRequest || failure.Error != "invalid_command_json" {
			t.Fatalf("%s target was not rejected: %d %s", field, w.Code, w.Body.String())
		}
	}
	if w = localRequest(t, api, token, "/api/execution/control/query", localQuery{Project: "foreign"}); w.Code != http.StatusForbidden {
		t.Fatalf("foreign project query: %d", w.Code)
	}
}

func findExecutionControlTarget(t *testing.T, projection ExecutionControlProjection, target flow.ExecutionTarget) ExecutionTargetControl {
	t.Helper()
	for _, item := range projection.Targets {
		if item.Target == target {
			return item
		}
	}
	t.Fatalf("missing target %+v in %+v", target, projection.Targets)
	return ExecutionTargetControl{}
}

func localStartTarget(t *testing.T, api *LocalAPI, token string, target flow.ExecutionTarget, id string, mode flow.ExecutionStartMode) flow.ExecutionStartReceipt {
	t.Helper()
	preview := localResult[flow.ExecutionStartPreview](t, api, token, "/api/execution/control/preview", localExecutionStartPreview{
		Project: target.Project, Kind: target.Kind, Goal: target.Goal, Task: target.Task, Mode: mode,
	})
	return localResult[flow.ExecutionStartReceipt](t, api, token, "/api/execution/control/start", localExecutionStartCommand{
		Project: target.Project, Kind: target.Kind, Goal: target.Goal, Task: target.Task, CommandID: id, Mode: preview.Mode,
		ExpectedHoldGeneration: preview.HoldGeneration, ExpectedScopeRevision: preview.ScopeRevision, ExpectedGraphs: preview.Graphs,
		PreviewDigest: preview.Digest, Reason: "test scoped start",
	})
}
