package flow

import (
	"errors"
	"reflect"
	"testing"
)

// Adoption can make the old active scope quiescent while its task is held.
// The runner may observe that after a browser has already obtained a preview.
func TestTaskRequirementsRunnerQuiescenceInvalidatesStartPreview(t *testing.T) {
	r, b, caller, _, _ := amendedParkedRequirementsFixture(t)
	target := ExecutionTarget{Project: b.Project, Goal: b.ID, Task: b.Tasks[0].ID}
	preview := mustStartPreview(t, r, caller, target, StartExact)
	scope, err := r.QueryExecutionScope(t.Context(), b.Project)
	if err != nil || !scope.Active {
		t.Fatal(scope, err)
	}
	runner := &ExecutionRunner{root: r, project: b.Project, ctx: t.Context()}
	if err = runner.finishExecution(scope, "quiescent"); err != nil {
		t.Fatal(err)
	}
	if _, err = r.StartExecution(t.Context(), caller, startCommand(preview, "stale-after-quiescence")); !errors.Is(err, ErrExecutionStartStale) {
		t.Fatal(err)
	}
	fresh := mustStartPreview(t, r, caller, target, StartExact)
	if fresh.ScopeRevision != preview.ScopeRevision+1 || fresh.HoldGeneration != preview.HoldGeneration || !reflect.DeepEqual(fresh.Graphs, preview.Graphs) {
		t.Fatal(preview, fresh)
	}
	startFromPreview(t, r, caller, fresh, "confirmed-after-quiescence")
}
