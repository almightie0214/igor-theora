//go:build theora_fixture && windows

package bridge

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func startStoppedConcurrentReplay(t *testing.T, f *sessionFixture, command flow.StartExecutionCommand) (flow.ExecutionStartReceipt, error) {
	t.Helper()
	type result struct {
		receipt flow.ExecutionStartReceipt
		err     error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			receipt, err := f.server.development.startExecution(t.Context(), f.server.handler.flowCaller(), command)
			results <- result{receipt, err}
		}()
	}
	first, second := <-results, <-results
	if err := errors.Join(first.err, second.err); err != nil {
		return first.receipt, err
	}
	if !reflect.DeepEqual(first.receipt, second.receipt) {
		t.Fatal("concurrent exact Start replay changed its receipt")
	}
	return first.receipt, nil
}

// Interrupt the ordinary owner handoff after Studio commits but before Flow
// accepts recovery. A later Stop must fence that old Start; a new preview and
// Start must recover the same consumption rather than dispatch the old call.
func stoppedSealFailureThenStop(t *testing.T, f *sessionFixture, start flow.StartExecutionCommand) flow.StartExecutionCommand {
	t.Helper()
	s, owner := f.server.development, f.server.runtime.root.flow
	if _, err := owner.StartExecution(t.Context(), f.server.handler.flowCaller(), start); err != nil {
		t.Fatal(err)
	}
	c, err := owner.PlanTaskCompletionRecovery(t.Context(), start.Target.Project, start.Target.Goal, start.Target.Task)
	if err != nil {
		t.Fatal(err)
	}
	b, err := owner.QueryTaskCompletionRecoveryBinding(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	injected := errors.New("fixture failure after durable Studio seal")
	_, err = s.rt.agents.store.ReconcileStoppedWork(t.Context(), studioRecoveryBinding(b), func(ctx context.Context, stopped studio.StoppedWorkEvidence, apply func() error) error {
		proof, err := s.stoppedTaskCompletionProof(ctx, c, stopped)
		if err != nil {
			return err
		}
		return owner.GuardTaskCompletionRecovery(ctx, c, proof, func() error {
			if err := apply(); err != nil {
				return err
			}
			return injected
		})
	})
	if !errors.Is(err, injected) {
		t.Fatal("did not reach post-seal fault", err)
	}
	evidence, name, err := s.taskCompletionOwnerEvidence(t.Context(), c)
	if err != nil || evidence.StoppedProcess == nil || evidence.FreshEligible {
		t.Fatal("sealed retry lost narrow continuation", name, err)
	}
	c.OwnerEvidence = &evidence
	preview, err := owner.PreviewExecutionStart(t.Context(), f.server.handler.flowCaller(), flow.ExecutionStartPreviewRequest{Target: start.Target, Mode: flow.StartExact})
	if err != nil {
		t.Fatal(err)
	}
	f.api(t, "/api/execution/control/stop", localExecutionStopCommand{Project: start.Target.Project, Kind: flow.TargetTask, Goal: start.Target.Goal, Task: start.Target.Task, ExpectedGeneration: preview.HoldGeneration, CommandID: "stop-after-seal", Reason: "fence stale recovery"}, nil)
	if _, err = owner.RecoverTaskCompletion(t.Context(), c); err == nil {
		t.Fatal("recovery bypassed Stop after Studio seal")
	}
	t.Log("post-seal failure retained evidence; intervening Stop rejected stale Flow recovery")
	return sessionStartCommand(t, f.server, start.Target, "resume-after-seal-failure")
}
