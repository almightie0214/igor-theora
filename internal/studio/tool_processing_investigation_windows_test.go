package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestLoopTemporaryQueryFailureNeedsInvestigation(t *testing.T) {
	s, c, port, executor, calls := temporaryQueryInvestigationFixture(t)
	result, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, executor)
	assertTemporaryQueryInvestigation(t, s, c, result, err, *calls)
}

func requireToolInvestigation(t *testing.T, err error) {
	t.Helper()
	if classified := classifyToolError(err); err == nil || classified.Code != ToolCodeInvestigationRequired || len(toolWaitReasons(err)) != 0 {
		t.Fatal(err)
	}
}

func temporaryQueryInvestigationFixture(t *testing.T) (*Store, LoopCommand, ReservationPort, *CodexExecutor, *int) {
	t.Helper()
	s, c, port := nativeToolsRuntime(t, []string{"workspace.read", "workspace.write", "tool.request"})
	failQuery := false
	s.BindTemporaryTools(TemporaryToolPort{
		Request: func(context.Context, RunManifest, string, string, string, string) (TemporaryToolDecision, error) {
			return TemporaryToolDecision{Grant: "grant", Tool: "workspace.patch", Status: "granted"}, nil
		},
		Use: func(_ context.Context, _ RunManifest, _ string, apply func() error) error {
			if failQuery {
				return errors.New("private temporary states query failed")
			}
			return apply()
		},
	})
	request := ToolCall{Lane: c.Lane, Run: c.Run, Invocation: "inv", ID: "request", Tool: "tool.request", RequestedTool: "workspace.patch", Reason: "edit existing file", Impact: "assigned workspace"}
	if _, err := s.DispatchTool(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		fmt.Fprint(w, nativeItemsStream(
			nativeFunctionItem("f1", "c1", "workspace_write", `{"path":"y","content":"z"}`),
			nativeFunctionItem("f2", "c2", "workspace_patch", `{"files":[{"path":"p.txt","operation":"create","content":"n"}]}`),
		))
	}))
	t.Cleanup(server.Close)
	executor := newTestCodexExecutor(s, fixtureDispatchPort{
		Validate: func(context.Context, ReservationResult) error { return nil },
		Settle: func(context.Context, ReservationResult, DispatchEvidence) error {
			failQuery = true
			return nil
		},
	})
	executor.transport.endpoint = server.URL
	return s, c, port, executor, &calls
}

func assertTemporaryQueryInvestigation(t *testing.T, s *Store, c LoopCommand, result LoopResult, err error, calls int) {
	t.Helper()
	if err == nil || errors.Is(err, ErrRunWaiting) || result.Outcome != "execution_investigation_required" || calls != 1 || len(result.Dispatches) != 1 {
		t.Fatal(result.Outcome, calls, result.Dispatches, err)
	}
	assertInvestigationProjection(t, s, c)
	assertNoRejectedTurnEffects(t, s, c)
}

func assertInvestigationProjection(t *testing.T, s *Store, c LoopCommand) {
	t.Helper()
	page, queryErr := s.QueryExecution(context.Background(), c.Lane.Room.Project, 0, 10)
	var observed *ExecutionRun
	for i := range page.Runs {
		if page.Runs[i].ID == c.Run {
			observed = &page.Runs[i]
			break
		}
	}
	if queryErr != nil || observed == nil || observed.Loop == nil || observed.Loop.State != "terminal" || observed.Loop.Wait != nil {
		t.Fatal("Tool investigation did not seal a terminal execution", queryErr, observed)
	}
	raw, _ := json.Marshal(page)
	if strings.Contains(string(raw), "private temporary states query failed") {
		t.Fatal("private Tool failure escaped in the public projection")
	}
}

func assertNoRejectedTurnEffects(t *testing.T, s *Store, c LoopCommand) {
	t.Helper()
	var receipts int
	if queryErr := s.db.QueryRow(`SELECT count(*) FROM studio_tool_calls WHERE run_id=?`, c.Run).Scan(&receipts); queryErr != nil || receipts != 1 {
		t.Fatal("Tool preflight created receipts", receipts, queryErr)
	}
	m, manifestErr := s.Manifest(context.Background(), c.Lane, c.Run)
	if manifestErr != nil {
		t.Fatal(manifestErr)
	}
	for _, name := range []string{"y", "p.txt"} {
		if _, err := os.Stat(m.Admission.Execution.Workspace + string(os.PathSeparator) + name); err == nil {
			t.Fatal("sibling Tool effect executed", name)
		}
	}
}
