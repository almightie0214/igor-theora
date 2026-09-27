//go:build theora_fixture && windows

package bridge

import (
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestCompletionDeliveryRevalidatesHoldAndReplay(t *testing.T) {
	f := productPipelineFixture(t)
	source, _ := seedCompletionFailure(t, f)
	target := flow.ExecutionTarget{Kind: flow.TargetTask, Project: source.Project, Goal: source.Goal, Task: source.Task}
	startSessionExecution(t, f.server, sessionStartCommand(t, f.server, target, "delivery-start"))
	items, err := f.server.queryCompletionRecovery(t.Context(), source.Project, nil)
	if err != nil || len(items) != 1 || items[0].Command == nil {
		t.Fatal(items, err)
	}
	c := *items[0].Command
	assertCompletionDeliveryHold(t, f, target, c)
	startSessionExecution(t, f.server, sessionStartCommand(t, f.server, target, "delivery-new-intent"))
	raw, err := f.server.applyCompletionRecovery(t.Context(), c)
	if err != nil || !raw.(flow.TaskCompletionRecoveryDelivery).Obsolete {
		t.Fatal("old intent command retained", raw, err)
	}
	items, err = f.server.queryCompletionRecovery(t.Context(), source.Project, nil)
	if err != nil || len(items) != 1 || items[0].Command == nil {
		t.Fatal(items, err)
	}
	assertCompletionDeliveryReplay(t, f, *items[0].Command)
}

func assertCompletionDeliveryHold(t *testing.T, f *sessionFixture, target flow.ExecutionTarget, c flow.TaskCompletionRecoveryCommand) {
	t.Helper()
	if _, err := f.server.runtime.root.flow.StopExecution(t.Context(), f.server.handler.flowCaller(), flow.StopExecutionCommand{Target: target, CommandID: "delivery-stop", Reason: "hold during command delivery"}); err != nil {
		t.Fatal(err)
	}
	raw, err := f.server.applyCompletionRecovery(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	wait := raw.(flow.TaskCompletionRecoveryDelivery)
	if wait.Receipt != nil || wait.Owner != "flow" || wait.Reason != "execution_held" {
		t.Fatal("delivery bypassed concurrent hold", wait)
	}
}

func assertCompletionDeliveryReplay(t *testing.T, f *sessionFixture, c flow.TaskCompletionRecoveryCommand) {
	t.Helper()
	raw, err := f.server.applyCompletionRecovery(t.Context(), c)
	if err != nil || raw.(flow.TaskCompletionRecoveryDelivery).Receipt == nil {
		t.Fatal("current intent blocked", raw, err)
	}
	store := f.server.runtime.agents.store
	f.server.runtime.agents.store = unavailableCompletionStore(t)
	replay, replayErr := f.server.applyCompletionRecovery(t.Context(), c)
	f.server.runtime.agents.store = store
	if replayErr != nil || !reflect.DeepEqual(raw, replay) {
		t.Fatal("lost response reopened mutable owner", replay, replayErr)
	}
}
