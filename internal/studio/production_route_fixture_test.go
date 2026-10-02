package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func productionRouteFixture(t *testing.T, history ...string) (*Store, CodexDispatchCommand, ExecutionAuthority) {
	t.Helper()
	return productionRouteSetup(t, true, history...)
}

func productionRouteSetup(t *testing.T, compose bool, history ...string) (*Store, CodexDispatchCommand, ExecutionAuthority) {
	return configuredProductionRoute(t, compose, func(*AdmissionCommand, *admittedRoute) {}, history...)
}

func configuredProductionRoute(t *testing.T, compose bool, configure func(*AdmissionCommand, *admittedRoute), history ...string) (*Store, CodexDispatchCommand, ExecutionAuthority) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "production.sqlite"))
	ctx := context.Background()
	a, _ := observedAccount(t, s, "one")
	c := manifestFixture(t, s)
	if !compose && len(history) > 0 {
		c.Origin.WorkExecution.Material.TaskObjective = history[0]
	}
	c.Execution.Workspace = t.TempDir()
	if err := os.WriteFile(filepath.Join(c.Execution.Workspace, "x"), []byte("production read fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	route := admittedRoute{Provider: "openai", Model: "observed-alias", Protocol: CodexProtocol, Effort: "high", Tier: "priority", RequiredCapabilities: []Capability{Text, NativeTools}}
	configure(&c, &route)
	material["Route"], material["Tools"] = route, []string{"workspace.read"}
	material["Role"].(map[string]any)["RequiredCapabilities"] = []string{"text", "tool_call"}
	raw, _ := json.Marshal(material)
	var err error
	c.Crew, err = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.PublishRotation(ctx, PolicyCaller{"admin", true}, RotationCommand{Command: "policy", Provider: "openai", Mode: RotationSequential})
	if err != nil {
		t.Fatal(err)
	}
	m, err := admitSessionFixture(s, ctx, c)
	if err != nil {
		t.Fatal(err)
	}

	port := ExecutionAuthority{}
	if !compose {
		return s, CodexDispatchCommand{Lane: c.Lane, Run: m.ID, Prepared: a}, port
	}
	firstID := fmt.Sprintf("%s-inv-1", m.ID)
	selected, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: m.ID, Invocation: firstID, Dispatch: firstID + "-http"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.ComposeCodexRequest(ctx, c.Lane, m.ID, selected, CodexRequestInput{Content: []InvocationContent{{ID: "user", Kind: "text", Role: "user", Text: "review"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(history) > 0 {
		r.Content[0].Text = history[0]
	}
	v, err := s.ComposeInvocationContext(ctx, InvocationContextCommand{Lane: c.Lane, Run: m.ID, Checkpoint: "checkpoint", RemainingWork: "work", Request: r})
	if err != nil || (len(history) == 0 && v.State != "ready") {
		t.Fatalf("context %s/%s: %v", v.State, v.Reason, err)
	}
	return s, CodexDispatchCommand{Lane: c.Lane, Run: m.ID, Selection: selected.ID, Prepared: a, Request: *v.Invocation, ContextView: v.ID}, port
}

// Small-window refusal fixtures require the selected maximum to stay at 128k.
const productionCatalogFixture = `{"models":[{"slug":"observed-alias","display_name":"Observed Model","supported_reasoning_levels":[{"effort":"high"},{"effort":"low"}],"service_tiers":[{"id":"priority","name":"Fast","description":"Increased usage"}],"context_window":128000,"effective_context_window_percent":90,"max_context_window":128000,"auto_compact_token_limit":100000}]}`
const productionQuotaFixture = `{"rate_limit":{"primary_window":{"used_percent":12.5,"limit_window_seconds":18000,"reset_at":2000000000}}}`

func observationClient(t *testing.T, hook func(*http.Request), workspaces ...string) *http.Client {
	workspace := "workspace"
	if len(workspaces) > 0 {
		workspace = workspaces[0]
	}
	t.Helper()
	return &http.Client{Transport: codexKeysRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer fixture-access" || r.Header.Get("ChatGPT-Account-ID") != workspace {
			t.Error("actual verified grant headers")
		}
		body := productionCatalogFixture
		if r.URL.String() == codexQuotaSource {
			body = productionQuotaFixture
		} else if r.URL.String() != codexModelsSource {
			return nil, errors.New("foreign destination")
		}
		if hook != nil {
			hook(r)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
}

func observedAccount(t *testing.T, s *Store, name string, workspaces ...string) (AccountSnapshot, CodexObservations) {
	workspace := "workspace"
	if len(workspaces) > 0 {
		workspace = workspaces[0]
	}
	t.Helper()
	ctx := context.Background()
	op, err := s.CreateOAuthAccount(ctx, OperatorAccountCommand{Command: "create-" + name, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.Account(ctx, op.ID)
	grant := fixtureGrant(name)
	grant.workspace = workspace
	payload, _ := json.Marshal(codexGrantPayload{Access: "fixture-access", Refresh: "fixture-refresh", RefreshedAt: time.Now().Unix()})
	grant.payload = NewCredentialInput(payload)
	a, err = s.activateVerifiedGrant(ctx, activationFor(a, "activate-"+name), grant)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.ConfigureOAuthOperations(ctx, OperatorAccountCommand{Command: "configure-" + name, ID: a.ID, ExpectedRevision: a.Revision}, a.Spec.Priority)
	if err != nil {
		t.Fatal(err)
	}
	a, _ = s.Account(ctx, a.ID)
	out, err := s.observeCodex(ctx, a, observationClient(t, nil, workspace))
	if err != nil {
		t.Fatal(err)
	}
	return a, out
}

func fixtureGrant(subject string) verifiedGrant {
	return verifiedGrant{provider: "openai", issuer: CodexProfile().Issuer, subject: subject, workspace: "workspace", payload: NewCredentialInput([]byte(`{"access_token":"fixture-access","refresh_token":"fixture-refresh"}`))}
}
func activationFor(a AccountSnapshot, command string) grantActivation {
	return grantActivation{Command: command, Account: a.ID, ExpectedRevision: a.Revision, AuthGeneration: a.AuthGeneration, CredentialRevision: a.CredentialRevision}
}
