package bridge

import (
	"context"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestLocalAPIFileOwnerConfirmation(t *testing.T) {
	api, token, rt := localAPIFixture(t, true)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "file-claim")
	m := admitDetailFixture(t, rt, run, "workspace.read")
	call := studio.ToolCall{Lane: m.Admission.Lane, Run: m.ID, Invocation: "inv", ID: "file", Tool: "workspace.read", Path: "missing"}
	if _, err := rt.database.Exec(`CREATE TRIGGER lose_file_result BEFORE UPDATE ON studio_tool_calls BEGIN SELECT RAISE(ABORT,'lost receipt publish'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.agents.store.DispatchTool(context.Background(), call); err == nil {
		t.Fatal("expected lost publication")
	} else {
		t.Logf("dispatch: %v", err)
	}
	if _, err := rt.database.Exec(`DROP TRIGGER lose_file_result`); err != nil {
		t.Fatal(err)
	}
	q := localFileToolRecovery{localRunQuery: localRunQuery{Project: "project", Goal: "goal", Run: run.RunID, Agent: m.ID, Limit: 10}, Call: call.ID}
	evidence := localResult[studio.FileToolRecovery](t, api, token, "/api/run/file-tool/query", q)
	if !evidence.ExecutorReturned || evidence.Original.Status != studio.ToolEffectUnknown {
		t.Fatalf("missing evidence: %+v", evidence)
	}
	q.OriginalDigest = evidence.OriginalDigest
	before, err := rt.root.flow.CurrentCallOrigin(context.Background(), "project", run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	r := localResult[studio.ToolResult](t, api, token, "/api/run/file-tool/confirm", q)
	if r.Status != studio.ToolFailed {
		t.Fatal(r)
	}
	after, err := rt.root.flow.CurrentCallOrigin(context.Background(), "project", run.RunID)
	if err != nil || after.ClaimToken != before.ClaimToken || after.Epoch != before.Epoch {
		t.Fatal("confirmation changed Flow claim", err)
	}
	evidence = localResult[studio.FileToolRecovery](t, api, token, "/api/run/file-tool/query", q)
	if !evidence.Confirmed || evidence.Original.Status != studio.ToolEffectUnknown {
		t.Fatal("original changed", evidence)
	}
	assertFileRecoveryAPIAuthority(t, api, token, q)
}

func assertFileRecoveryAPIAuthority(t *testing.T, api *LocalAPI, token string, q localFileToolRecovery) {
	t.Helper()
	agent := q.Agent
	q.Agent = "foreign"
	if w := localRequest(t, api, token, "/api/run/file-tool/confirm", q); w.Code == 200 {
		t.Fatal("foreign run accepted")
	}
	q.Agent = agent
	if w := localRequest(t, api, "wrong", "/api/run/file-tool/confirm", q); w.Code != 401 {
		t.Fatal("authentication bypass")
	}
	api.config.Mutations = false
	if w := localRequest(t, api, token, "/api/run/file-tool/confirm", q); w.Code != 403 {
		t.Fatal("read-only session allowed mutation")
	}
}
