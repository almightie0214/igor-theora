package bridge

import (
	"errors"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestSessionMetadataProjectionDependencies(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "session-dependencies")
	admitDetailFixture(t, rt, run)
	s := &developmentSession{rt: rt}
	api.developmentRoutes(s)
	controls := localResult[ExecutionControlProjection](t, api, token, "/api/execution/control/query", localQuery{Project: run.Project})
	request := ExecutionProjectionRequest{Project: run.Project, Goal: run.Goal, Limit: 100}
	detail := localResult[ExecutionProjection](t, api, token, "/api/execution/query", request)
	s.record("runner_error", &sessionResult{Request: run, Err: errors.New("isolated failure")}, nil, 1)
	// These session collections also wake the stream but are not dependencies
	// of execution controls or detail; their own routes remain observable.
	s.gates = map[string]*sessionGate{run.RunID: {Run: run.RunID, Goal: run.Goal, Task: run.Task}}
	s.processes = map[string]*sessionProcess{run.RunID: {Run: run.RunID, Goal: run.Goal, Task: run.Task}}
	s.metadata.wake()
	observation := localResult[sessionObservation](t, api, token, "/api/development/query", localQuery{Project: run.Project})
	if observation.LastError != "isolated failure" || observation.LastRun != run.RunID || observation.Active != 1 {
		t.Fatal("session failure observation was lost")
	}
	if after := localResult[ExecutionControlProjection](t, api, token, "/api/execution/control/query", localQuery{Project: run.Project}); !reflect.DeepEqual(controls, after) {
		t.Fatal("session-only change affected execution controls")
	}
	if after := localResult[ExecutionProjection](t, api, token, "/api/execution/query", request); !reflect.DeepEqual(detail.Cursor.Revisions, after.Cursor.Revisions) {
		t.Fatal("session-only change affected execution detail revisions")
	}
}

func TestSettlementObservationMustInvalidateBeforeAcceptance(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "observation-before-acceptance")
	admitDetailFixture(t, rt, run)
	changed, cancel, err := rt.root.flow.SubscribeMetadataChanges()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	result := fakeResult(run)
	result.Outputs[0].Digest = [32]byte{} // Business rejection after durable observation.
	if _, err := rt.root.flow.ObserveExecution(t.Context(), result); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	default:
		t.Fatal("committed observation did not invalidate execution views")
	}
	if _, err := rt.root.flow.AcceptExecution(t.Context(), result); !errors.Is(err, flow.ErrInvalidResult) {
		t.Fatal("expected business rejection", err)
	}
	detail := localResult[ExecutionProjection](t, api, token, "/api/execution/query", ExecutionProjectionRequest{Project: run.Project, Goal: run.Goal, Limit: 100})
	if detail.Flow.Status != "ok" || detail.Flow.Data == nil {
		t.Fatal("execution evidence unavailable")
	}
	found := false
	for _, history := range detail.Flow.Data.Runs {
		found = found || history.Run == run.RunID && history.State == "observed"
	}
	if !found {
		t.Fatal("failed business acceptance hid the independently committed observation")
	}
}
