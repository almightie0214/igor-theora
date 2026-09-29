package bridge

import (
	"github.com/almightie0214/igor-theora/internal/flow"
	"testing"
)

func TestUIExecutionControlRequiresLiveRunOrSelectedIntent(t *testing.T) {
	target := flow.ExecutionTarget{Kind: flow.TargetTask, Project: "p", Goal: "g", Task: "t"}
	idle := projectExecutionTargetControl(flow.ExecutionTargetQuery{Target: target, Action: "start", Reason: "scope_required"}, ExecutionControlObservation{}, ExecutionControlObservation{})
	if idle.Action != "start" || idle.Local.State != "idle" {
		t.Fatal("latched lifecycle presented as running", idle)
	}
	selected := projectExecutionTargetControl(flow.ExecutionTargetQuery{Target: target, Action: "none", Reason: "preparing"}, ExecutionControlObservation{}, ExecutionControlObservation{})
	if selected.Action != "none" || selected.Reason != "preparing" {
		t.Fatal("pre-claim execution exposed Start or Stop", selected)
	}
	live := projectExecutionTargetControl(flow.ExecutionTargetQuery{Target: target, Action: "stop", Reason: "running"}, ExecutionControlObservation{}, ExecutionControlObservation{})
	if live.Action != "stop" || live.Local.State != "running" {
		t.Fatal(live)
	}
}
