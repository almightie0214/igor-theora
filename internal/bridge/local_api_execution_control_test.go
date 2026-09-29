package bridge

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestLocalAPIExecutionControlRoutes(t *testing.T) {
	api, token, rt := localAPIFixture(t)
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
	assertStoppedControlEvidence(t, task, stop)

	replay := localResult[flow.ExecutionStopReceipt](t, api, token, "/api/execution/control/stop", localExecutionStopCommand{
		Project: bundle.Project, Kind: flow.TargetTask, Goal: bundle.ID, Task: bundle.Tasks[0].ID,
		CommandID: "stop-task", Reason: "operator stop",
	})
	if !reflect.DeepEqual(replay, stop) {
		t.Fatal("exact stop replay changed receipt", replay, stop)
	}
}

func assertStoppedControlEvidence(t *testing.T, task ExecutionTargetControl, stop flow.ExecutionStopReceipt) {
	t.Helper()
	if task.Action == "stop" || task.Reason == "self_stopped" {
		t.Fatal("projection lost owner action or intent", task)
	}
	if task.Shape == nil || task.Shape.Selected || task.Shape.Lifecycle != flow.TaskRegistered {
		t.Fatal("control API lost independent execution facts", task.Shape)
	}
	if task.Local.State == "terminated" || task.Effects.State != "none" || task.Usage.State != "none" {
		t.Fatal("stop fabricated local termination or effect/usage settlement", task)
	}
}

func TestRuntimeRecoveryControlPreservesSelectedIntent(t *testing.T) {
	item := projectExecutionTargetControl(flow.ExecutionTargetQuery{Target: flow.ExecutionTarget{Kind: flow.TargetTask, Project: "project", Goal: "goal", Task: "task"}, Action: "fresh_start", Reason: "fresh_start"}, ExecutionControlObservation{}, ExecutionControlObservation{})
	if item.Action != "fresh_start" || item.Reason != "fresh_start" {
		t.Fatal("incomplete history did not offer fresh Start", item)
	}
}
func TestLocalAPIExecutionControlRejectsStaleAndForgedTargets(t *testing.T) {
	api, token, _ := localAPIFixture(t)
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

	for _, field := range []string{"WorkUnit", "Run", "PID"} {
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
