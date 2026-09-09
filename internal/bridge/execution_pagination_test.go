package bridge

import (
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestExecutionProjectionPaginationAndReadOnlyFence(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	for i, command := range []string{"first", "second", "third"} {
		bundle := harnessBundle()
		bundle.Graph.Revision = uint64(i + 1)
		for j := range bundle.Tasks {
			bundle.Tasks[j].Graph.Revision.Revision = uint64(i + 1)
		}
		localResult[flow.PublishReceipt](t, api, token, "/api/flow/publish", flow.PublishCommand{Project: "project", CommandID: command, ExpectedCurrentRevision: uint64(i), Bundle: bundle})
	}
	cfg := api.config
	cfg.Mutations = false
	reader, bearer, err := rt.newLocalAPI(cfg, api.session.origin)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	request := ExecutionProjectionRequest{Project: "project", Goal: "goal", Limit: 1}
	page := localResult[ExecutionProjection](t, reader, bearer, "/api/execution/query", request)
	if !page.Flow.Data.More || len(page.Flow.Data.Events) != 1 {
		t.Fatal(page)
	}
	first := page.Cursor.Flow
	request.Cursor = &page.Cursor
	next := localResult[ExecutionProjection](t, reader, bearer, "/api/execution/query", request)
	if next.Cursor.Flow <= first || next.Flow.Revision != page.Flow.Revision {
		t.Fatal("snapshot revision depended on page", next)
	}
	replay := localResult[ExecutionProjection](t, reader, bearer, "/api/execution/query", request)
	if replay.Cursor.Flow != next.Cursor.Flow {
		t.Fatal("lost-response replay changed event", replay)
	}
	request.Project = "other"
	if w := localRequest(t, reader, bearer, "/api/execution/query", request); w.Code != 403 {
		t.Fatal(w.Code)
	}
}
