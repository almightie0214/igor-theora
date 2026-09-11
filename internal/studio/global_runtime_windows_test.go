package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func automaticRuntime(t *testing.T, modes ...RotationMode) (*Store, LoopCommand, ReservationPort) {
	t.Helper()
	s, c, port := productionRouteSetup(t, false)
	observedAccount(t, s, "two")
	m, err := s.Manifest(context.Background(), c.Lane, c.Run)
	if err != nil {
		t.Fatal(err)
	}
	var material map[string]any
	if err := json.Unmarshal(m.Admission.Crew, &material); err != nil {
		t.Fatal(err)
	}
	route := material["Route"].(map[string]any)
	route["FixedAccount"], route["ApprovedPool"], route["CatalogRevisions"] = "", nil, nil
	raw, _ := json.Marshal(material)
	captured, err := CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(modes) > 0 {
		if _, err := s.PublishRotation(context.Background(), PolicyCaller{"operator", true}, RotationCommand{Command: "test-mode", Provider: "openai", ExpectedRevision: 1, Mode: modes[0]}); err != nil {
			t.Fatal(err)
		}
	}
	origin := m.Admission.Origin
	origin.NodeRun.RunID += "-automatic"
	next, err := s.Admit(context.Background(), AdmissionCommand{Lane: c.Lane, Origin: origin, Crew: captured, Execution: m.Admission.Execution, ContextView: m.Admission.ContextView, Budget: m.Admission.Budget})
	if err != nil {
		t.Fatal(err)
	}
	return s, LoopCommand{Lane: c.Lane, Run: next.ID, Progress: ProgressPolicy{Revision: "global-test", WindowSteps: 10}}, port
}
func TestGlobalRuntimeRotatesWithCanonicalTools(t *testing.T) {
	s, c, port := automaticRuntime(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			fmt.Fprint(w, codecStream())
			return
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	defer server.Close()
	executor := newTestCodexExecutor(s, fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	executor.transport.endpoint = server.URL
	result, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, executor)
	if err != nil || result.Outcome != "completed" || calls != 2 || len(result.Calls) != 1 {
		t.Fatalf("outcome=%s calls=%d tools=%d err=%v", result.Outcome, calls, len(result.Calls), err)
	}
	one, err := s.DispatchEvidence(context.Background(), c.Lane, c.Run, result.Dispatches[0])
	if err != nil {
		t.Fatal(err)
	}
	two, err := s.DispatchEvidence(context.Background(), c.Lane, c.Run, result.Dispatches[1])
	if err != nil {
		t.Fatal(err)
	}
	if one.OAuth.Grant.Account == two.OAuth.Grant.Account || one.OAuth.Request.Scope.Principal == two.OAuth.Request.Scope.Principal {
		t.Fatal("sequential policy pinned first account")
	}
	if two.OAuth.Request.Scope.Principal != two.OAuth.Grant.PrincipalRef {
		t.Fatal("wire/grant binding mismatch")
	}
}
func TestSameRunWaitReopenPreservesToolsAndBudget(t *testing.T) {
	s, c, port := automaticRuntime(t)
	calls := 0
	available := true
	port.Availability = func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{available, 0, 2}, nil
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			available = false
			fmt.Fprint(w, codecStream())
			return
		}
		fmt.Fprint(w, nativeFinalStream())
	}))
	defer server.Close()
	dispatch := fixtureDispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }}
	executor := newTestCodexExecutor(s, dispatch)
	executor.transport.endpoint = server.URL
	first, err := NewAgentExecutor(s, port).ExecuteCodex(context.Background(), c, executor)
	if !errors.Is(err, ErrRunWaiting) || first.Outcome != "waiting" || len(first.Calls) != 1 {
		t.Fatalf("wait=%s calls=%d err=%v", first.Outcome, len(first.Calls), err)
	}
	reopened, err := OpenStore(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	available = true
	executor = newTestCodexExecutor(reopened, dispatch)
	executor.transport.endpoint = server.URL
	result, err := NewAgentExecutor(reopened, port).ExecuteCodex(context.Background(), c, executor)
	if err != nil || result.Outcome != "completed" || calls != 2 || len(result.Calls) != 1 || result.Run != first.Run || result.Budget.Steps != 2 {
		t.Fatalf("resumed=%s calls=%d tools=%d err=%v", result.Outcome, calls, len(result.Calls), err)
	}
}
