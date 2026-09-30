package flow

import (
	"crypto/sha256"
	"reflect"
	"testing"
)

func TestBindWorkContextPinsAdmittedSessionWithoutNewSelection(t *testing.T) {
	r, q := settlementFixture(t)
	selectInitialContextFixture(t, r, q)
	command := BindWorkContextCommand{Project: q.Project, CommandID: "bind-context", Request: q, Session: "admitted-session", WorkspaceSourceRun: q.RunID, AccountingSourceRun: q.RunID}
	bound, err := r.BindWorkContext(t.Context(), command)
	if err != nil || bound.WorkflowRun != q.WorkflowRun || bound.ContextKey != q.ContextKey || bound.Execution != q.RunID || bound.Session != command.Session {
		t.Fatal("admitted Session was not bound to exact current work", bound, err)
	}
	before := contextBindingFixtureSnapshot(t, r, q)
	for _, name := range []string{"owner", "session", "captured-source"} {
		assertWorkContextRejectsForeignBinding(t, r, command, name, before)
	}
	refresh := command
	refresh.CommandID = "bind-context-again"
	again, err := r.BindWorkContext(t.Context(), refresh)
	if err != nil || again != bound || contextBindingFixtureSnapshot(t, r, q) != before {
		t.Fatal("ordinary binding minted a perspective selection", again, err)
	}
	stop := successResult(q)
	stop.Class, stop.Outcome, stop.Outputs = "parked", "", nil
	if _, err = r.Settle(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	counts := developmentCounts(t, r)
	replay, err := r.BindWorkContext(t.Context(), command)
	if err != nil || replay != bound || !reflect.DeepEqual(counts, developmentCounts(t, r)) {
		t.Fatal("expired owner receipt replay changed context", replay, err)
	}
	if contextBindingFixtureSnapshot(t, r, q) != before {
		t.Fatal("result acceptance changed selected perspective")
	}
}

func selectInitialContextFixture(t *testing.T, r Root, q ExecutionRequest) {
	t.Helper()
	if _, err := r.SelectWorkContext(t.Context(), SelectWorkContextCommand{Project: q.Project, CommandID: "select-initial-context", Request: q, Session: "admitted-session", Preparation: "preparation", HandoffDigest: sha256.Sum256([]byte("sealed-handoff"))}); err != nil {
		t.Fatal(err)
	}
}

func assertWorkContextRejectsForeignBinding(t *testing.T, r Root, command BindWorkContextCommand, name, before string) {
	t.Helper()
	bad := command
	bad.CommandID = "bind-invalid-" + name
	switch name {
	case "owner":
		bad.Request.ClaimToken = "stale-owner"
	case "session":
		bad.Session = "different-perspective"
	case "captured-source":
		bad.Request.ContextSourceRun = "foreign-execution"
	}
	counts := developmentCounts(t, r)
	if _, err := r.BindWorkContext(t.Context(), bad); err == nil {
		t.Fatal("foreign context binding accepted", name)
	}
	if !reflect.DeepEqual(counts, developmentCounts(t, r)) || contextBindingFixtureSnapshot(t, r, command.Request) != before {
		t.Fatal("rejected binding changed selection or command evidence", name)
	}
}

func contextBindingFixtureSnapshot(t *testing.T, r Root, q ExecutionRequest) string {
	t.Helper()
	var raw string
	if err := r.store.db.QueryRow(`SELECT json_array(execution_id,session_id,selection_revision,workspace_source,accounting_source) FROM flow_workflow_session_sources WHERE project=? AND workflow_id=? AND context_key=?`, q.Project, q.WorkflowRun, q.ContextKey).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	return raw
}
