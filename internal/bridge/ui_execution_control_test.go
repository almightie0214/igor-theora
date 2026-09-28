package bridge

import (
	"github.com/almightie0214/igor-theora/internal/flow"
	"testing"
)

func TestUIExecutionControlRequiresLiveRunOrSelectedIntent(t *testing.T) {
	ref := flow.ScopeTaskRef{Goal: "g", Task: "t"}
	target := flow.ExecutionTarget{Kind: flow.TargetTask, Project: "p", Goal: "g", Task: "t"}
	states := map[flow.ScopeTaskRef]flow.TaskState{ref: flow.TaskActive}
	current := executionControlTaskStates([]flow.ScopeTaskRef{ref}, states, map[flow.ScopeTaskRef]bool{})
	idle := projectExecutionTargetControl(target, current, flow.ExecutionTargetQuery{}, false, false, false, ExecutionControlObservation{}, ExecutionControlObservation{})
	if idle.Action != "start" || idle.Local.State != "idle" {
		t.Fatal("latched lifecycle presented as running", idle)
	}
	selected := projectExecutionTargetControl(target, current, flow.ExecutionTargetQuery{}, true, false, false, ExecutionControlObservation{}, ExecutionControlObservation{})
	if selected.Action != "stop" {
		t.Fatal("selected recovery lost its intent", selected)
	}
	current = executionControlTaskStates([]flow.ScopeTaskRef{ref}, states, map[flow.ScopeTaskRef]bool{ref: true})
	live := projectExecutionTargetControl(target, current, flow.ExecutionTargetQuery{}, false, false, false, ExecutionControlObservation{}, ExecutionControlObservation{})
	if live.Action != "stop" || live.Local.State != "running" {
		t.Fatal(live)
	}
	if states[ref] != flow.TaskActive {
		t.Fatal("projection changed lifecycle state")
	}
}
