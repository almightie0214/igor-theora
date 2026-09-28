//go:build theora_fixture && windows

package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/crew"
	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

type implementWireFixture struct{ *productionWireFixture }

func (f implementWireFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := f.productionWireFixture.RoundTrip(r)
	if err != nil || r.URL.String() != studio.CodexProfile().Endpoint {
		return response, err
	}
	raw, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		return nil, err
	}
	body := strings.ReplaceAll(string(raw), `findings_and_verdict`, `implementation_result`)
	body = strings.ReplaceAll(body, `\"verdict\":\"pass\",\"findings\":[]`, `\"reference\":\"artifact:implementation\",\"dispositions\":[{\"finding\":\"f\",\"status\":\"applied\",\"evidence\":\"verified fixture correction\"}]`)
	response.Body = io.NopCloser(strings.NewReader(body))
	return response, nil
}

func fixtureOperatorCall(t *testing.T, h *OperatorCommands, token string, c operatorCommand, out any) {
	t.Helper()
	raw, _ := json.Marshal(c)
	r := httptest.NewRequest(http.MethodPost, h.origin+"/operator/accounts", strings.NewReader(string(raw)))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Origin", h.origin)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("operator %s status %d", c.Action, w.Code)
	}
	if out != nil && json.Unmarshal(w.Body.Bytes(), out) != nil {
		t.Fatal("invalid operator response")
	}
}

func fixtureOperatorAccount(t *testing.T, rt *bridgeRuntime, name string, priority ...uint32) (studio.AccountSnapshot, studio.CodexObservations) {
	t.Helper()
	h, token, err := NewOperatorCommands(rt.agents.store, "http://127.0.0.1:1456")
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	var account studio.OperatorAccount
	fixtureOperatorCall(t, h, token, operatorCommand{RequestID: "create", Action: "create", Name: name}, &account)
	var login loginHandoff
	fixtureOperatorCall(t, h, token, operatorCommand{RequestID: "begin", Action: "begin", Account: account.ID, Revision: account.Revision}, &login)
	u, err := url.Parse(login.URL)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Get(u.Query().Get("redirect_uri") + "?state=" + url.QueryEscape(u.Query().Get("state")) + "&code=" + name)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	for i := 0; ; i++ {
		var status studio.OAuthAttemptStatus
		fixtureOperatorCall(t, h, token, operatorCommand{RequestID: fmt.Sprintf("status-%d", i), Action: "status", Attempt: login.ID}, &status)
		if status.State == "activated" {
			break
		}
		if i >= 100 || status.State != "waiting" && status.State != "verifying" {
			t.Fatal("activation", status.State)
		}
		time.Sleep(10 * time.Millisecond)
	}
	current, err := rt.agents.store.Account(t.Context(), account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(priority) != 0 {
		fixtureOperatorCall(t, h, token, operatorCommand{RequestID: "configure", Action: "configure", Account: current.ID, Revision: current.Revision, Priority: int(priority[0])}, &account)
	}
	var observed studio.CodexObservations
	fixtureOperatorCall(t, h, token, operatorCommand{RequestID: "observe", Action: "observe", Account: current.ID}, &observed)
	current, err = rt.agents.store.Account(t.Context(), current.ID)
	if err != nil {
		t.Fatal(err)
	}
	return current, observed
}

func fixtureProductionBinding(t *testing.T, rt *bridgeRuntime, _ []studio.AccountSnapshot, _ []studio.CodexObservations) AgentBinding {
	t.Helper()
	ctx := context.Background()
	if _, err := rt.agents.store.PublishRotation(ctx, studio.PolicyCaller{Principal: "operator", Administrator: true}, studio.RotationCommand{Command: "rotation", Provider: "openai", Mode: studio.RotationSequential}); err != nil {
		t.Fatal(err)
	}
	publication := crewRuntimeFixture(t)
	for i := range publication.Registry.Roles {
		publication.Registry.Roles[i].RequiredCapabilities = []crew.Capability{"text", "tool_call"}
	}
	for i := range publication.Routes {
		publication.Routes[i] = crew.RoleRoutePreference{Role: publication.Routes[i].Role, Provider: "openai", Model: "fixture-model", Protocol: studio.CodexProtocol, Effort: "high"}
	}
	revision, err := rt.root.crew.Publish(ctx, publication)
	if err != nil {
		t.Fatal(err)
	}
	return AgentBinding{ExecutorKey: "test-script", Crew: crew.ResolveRequest{Project: "project", Revision: revision.Revision, ConfigDigest: revision.Digest, Agent: crew.AgentID(crew.RoleReviewer), Tools: []crew.ToolID{"workspace.read"}}, Execution: studio.ExecutionScope{Workspace: t.TempDir(), ScopeDigest: [32]byte{1}}, ContextView: "initial", Budget: studio.BudgetSnapshot{Source: "fixture-policy"}, Progress: studio.ProgressPolicy{Revision: "fixture", WindowSteps: 10}, Output: flow.Port{Name: "out", Type: "text"}, Outcome: "done"}
}

func productionPrivateStream(input string, compact bool) string {
	item := map[string]any{"type": "reasoning", "id": "private-item", "summary": []any{}, "encrypted_content": "fixture-private-cipher"}
	var out strings.Builder
	for _, line := range strings.Split(input, "\n\n") {
		if line == "" {
			continue
		}
		var event map[string]any
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event) != nil {
			panic("invalid fixture")
		}
		if index, ok := event["output_index"].(float64); ok {
			event["output_index"] = index + 1
		}
		if event["type"] == "response.completed" {
			response := event["response"].(map[string]any)
			response["output"] = append([]any{item}, response["output"].([]any)...)
			if compact {
				delete(response, "status")
				delete(response, "output")
			}
		}
		raw, _ := json.Marshal(event)
		fmt.Fprintf(&out, "data: %s\n\n", raw)
		if event["type"] == "response.created" {
			for _, private := range []any{map[string]any{"type": "response.output_item.added", "output_index": 0, "item": map[string]any{"id": "private-item", "type": "reasoning"}}, map[string]any{"type": "response.output_item.done", "output_index": 0, "item": item}} {
				raw, _ = json.Marshal(private)
				fmt.Fprintf(&out, "data: %s\n\n", raw)
			}
		}
	}
	return out.String()
}
