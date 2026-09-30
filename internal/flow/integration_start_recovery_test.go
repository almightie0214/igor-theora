package flow

import (
	"errors"
	"reflect"
	"testing"
)

func TestIntegrationPendingIntentPreventsFreshTaskRecovery(t *testing.T) {
	for _, reserved := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-operation", true: "lost-operation-response"}[reserved], func(t *testing.T) {
			r, intent := integrationRetryFixture(t, reserved)
			q := intent.Request
			caller := ownerWakeCaller(q)
			preview := mustStartPreview(t, r, caller, ExecutionTarget{Project: q.Project, Goal: q.Goal, Task: q.Task}, StartExact)
			startFromPreview(t, r, caller, preview, "publication-recovery-start")
			command, err := r.PlanTaskCompletionRecovery(t.Context(), q.Project, q.Goal, q.Task)
			if err != nil {
				t.Fatal(err)
			}
			binding, err := r.QueryTaskCompletionRecoveryBinding(t.Context(), command)
			if err != nil {
				t.Fatal(err)
			}
			command.OwnerEvidence = &TaskCompletionOwnerEvidence{FreshEligible: true, Sources: binding.Sources}
			if _, err := r.RecoverTaskCompletion(t.Context(), command); !errors.Is(err, ErrIntegrationReconciliationRequired) {
				t.Fatal("pending publication replaced by fresh workflow", err)
			}
			after := mustQueryBundle(t, r, q.Project, q.Goal)
			if lineageTask(after, q.Task).Workflow.WorkflowRun != q.WorkflowRun {
				t.Fatal("publication recovery changed original graph")
			}
			source, err := r.PrepareIntegrationRetry(t.Context(), intent)
			if err != nil || !reflect.DeepEqual(source.Request, q) {
				t.Fatal("fresh fallback destroyed retained publication authority", source, err)
			}
		})
	}
}
