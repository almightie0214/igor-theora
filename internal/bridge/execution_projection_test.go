package bridge

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestExecutionProjectionReconnect(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "publish", Bundle: harnessBundle()})
	seed := crewRuntimeFixture(t)
	seed.Routes = nil
	config := localResult[crew.ConfigRevision](t, api, token, "/api/crew/publish", seed)
	request := ExecutionProjectionRequest{Project: "project", Goal: "goal", Limit: 1}
	first := localResult[ExecutionProjection](t, api, token, "/api/execution/query", request)
	if first.Flow.Status != "ok" || first.Crew.Data.Revision != config.Revision || first.Studio.Status != "ok" || first.Maestro.Status != "unavailable" {
		t.Fatal(first)
	}
	request.Cursor = &first.Cursor
	next := localResult[ExecutionProjection](t, api, token, "/api/execution/query", request)
	if len(next.Flow.Data.Events) != 0 || next.Flow.Changed || next.Crew.Changed {
		t.Fatal("reconnect did not reconcile", next)
	}
	// A new authenticated session consumes the same durable owner cursor.
	reopened, bearer, err := rt.newLocalAPI(api.config, api.session.origin)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	again := localResult[ExecutionProjection](t, reopened, bearer, "/api/execution/query", request)
	if again.Flow.Revision != next.Flow.Revision || again.Cursor.Flow != next.Cursor.Flow {
		t.Fatal("session-dependent cursor", again)
	}
	request.Cursor.Goal = "other"
	if w := localRequest(t, api, token, "/api/execution/query", request); w.Code != 400 {
		t.Fatal("foreign cursor", w.Code)
	}
}

func TestExecutionProjectionPartialFailureAndMaestro(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: "publish", Bundle: harnessBundle()})
	available := true
	cfg := api.config
	cfg.MaestroQuery = func(_ context.Context, p flow.ProjectKey) ([]MaestroObservation, error) {
		if p != "project" {
			t.Fatal("wrong Maestro Project")
		}
		if !available {
			return nil, errors.New("private/path secret-detail")
		}
		return []MaestroObservation{{Identity: "incident", State: "open"}}, nil
	}
	connected, bearer, err := rt.newLocalAPI(cfg, api.session.origin)
	if err != nil {
		t.Fatal(err)
	}
	defer connected.Close()
	request := ExecutionProjectionRequest{Project: "project", Goal: "goal", Limit: 10}
	first := localResult[ExecutionProjection](t, connected, bearer, "/api/execution/query", request)
	if first.Maestro.Status != "ok" || len(*first.Maestro.Data) != 1 {
		t.Fatal("peer disconnected by config copy", first)
	}
	available = false
	rt.root.flow.Shutdown()
	request.Cursor = &first.Cursor
	failed := localResult[ExecutionProjection](t, connected, bearer, "/api/execution/query", request)
	if failed.Flow.Status != "query_failed" || !failed.Flow.Stale || !failed.Flow.Retryable || failed.Flow.Data != nil {
		t.Fatal(failed.Flow)
	}
	if failed.Maestro.Status != "query_failed" || !failed.Maestro.Stale || strings.Contains(failed.Maestro.Error, "private") {
		t.Fatal(failed.Maestro)
	}
	if failed.Studio.Status != "ok" || failed.Cursor.Flow != first.Cursor.Flow {
		t.Fatal("partial failure lost cursor", failed)
	}
}
