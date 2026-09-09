package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"

	"testing"
	"time"
)

func productionRouteFixture(t *testing.T, history ...string) (*Store, CodexDispatchCommand, ReservationPort) {
	t.Helper()
	return productionRouteSetup(t, true, history...)
}

func productionRouteSetup(t *testing.T, compose bool, history ...string) (*Store, CodexDispatchCommand, ReservationPort) {
	return configuredProductionRoute(t, compose, func(*AdmissionCommand, *admittedRoute) {}, history...)
}

func configuredProductionRoute(t *testing.T, compose bool, configure func(*AdmissionCommand, *admittedRoute), history ...string) (*Store, CodexDispatchCommand, ReservationPort) {
	t.Helper()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "production.sqlite"))
	ctx := context.Background()
	a, observed := observedAccount(t, s, "one")
	c := manifestFixture(t, s)
	if !compose && len(history) > 0 {
		c.Origin.NodeRun.Material.TaskObjective = history[0]
	}
	c.Execution.Workspace = t.TempDir()
	if err := os.WriteFile(filepath.Join(c.Execution.Workspace, "x"), []byte("production read fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	var material map[string]any
	if err := json.Unmarshal([]byte(c.Crew.content), &material); err != nil {
		t.Fatal(err)
	}
	route := admittedRoute{Provider: "openai", Model: "observed-alias", Protocol: CodexProtocol, Effort: "high", Tier: "priority", LocalReserveTokens: 16000, FixedAccount: a.ID, CatalogRevisions: map[AccountID]string{a.ID: observed.Catalog.Revision}, RequiredCapabilities: []Capability{Text, NativeTools}}
	route.Policy.ID, route.Policy.Revision = "openai", "1"
	c.Budget.WallMilliseconds = &BudgetLimit{Value: 120000, Source: "fixture", Principal: "fixture", Reason: "bounded test"}
	configure(&c, &route)
	material["Route"], material["Tools"] = route, []string{"workspace.read"}
	material["Role"].(map[string]any)["RequiredCapabilities"] = []string{"text", "tool_call"}
	raw, _ := json.Marshal(material)
	var err error
	c.Crew, err = CaptureCrewMaterial(raw, sha256.Sum256(raw))
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.Admit(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.PublishRotation(ctx, PolicyCaller{"admin", true}, RotationCommand{Command: "policy", Provider: "openai", Mode: RotationSequential})
	if err != nil {
		t.Fatal(err)
	}
	port := ReservationPort{Availability: func(context.Context, SelectionRoute) (SelectionCapacity, error) {
		return SelectionCapacity{true, 0, 2}, nil
	}, Reserve: func(_ context.Context, b CallBinding) (ReservationResult, error) {
		return ReservationResult{ReservationID: "reserve-" + b.Dispatch, Binding: b}, nil
	}}
	if !compose {
		return s, CodexDispatchCommand{Lane: c.Lane, Run: m.ID, Prepared: a}, port
	}
	firstID := fmt.Sprintf("%s-inv-1", m.ID)
	selected, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: m.ID, Invocation: firstID, Dispatch: firstID + "-http"}, port)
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

func TestCodexProductionExactWireAndReopen(t *testing.T) {
	s, c, _ := productionRouteFixture(t)
	ctx := context.Background()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body struct {
			Model     string
			Reasoning struct{ Effort string }
			Tier      string `json:"service_tier"`
			Parallel  bool   `json:"parallel_tool_calls"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "observed-alias" || body.Reasoning.Effort != "high" || body.Tier != "priority" || body.Parallel {
			t.Error("exact options not encoded")
		}
		w.Write([]byte(nativeFinalStream()))
	}))
	defer server.Close()
	e := NewCodexExecutor(s, DispatchPort{Validate: func(context.Context, ReservationResult) error { return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
	e.transport.endpoint = server.URL
	out, err := e.Dispatch(ctx, c)
	if err != nil || out.Context.Policy != "codex-serialized-local-reserve" || out.Context.EstimatedInputTokens == out.Context.EnvelopeBytes {
		t.Fatal("production dispatch/admission", err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := reopened.DispatchEvidence(ctx, c.Lane, c.Run, out.Dispatch)
	if err != nil || saved.OAuth.Request.Effort != "high" || saved.RequestDigest != out.RequestDigest {
		t.Fatal("readback identity", err)
	}
	e.store = reopened
	if _, err = e.Dispatch(ctx, c); err == nil || calls != 1 {
		t.Fatal("replayed sent request")
	}
}

func TestCodexProductionRejectsOptionsAndStaleAuthority(t *testing.T) {
	for _, mode := range []string{"effort", "tier", "required", "context-policy", "protected", "private", "refresh", "configure", "disable", "foreign-catalog", "stale-catalog", "missing-view"} {
		t.Run(mode, func(t *testing.T) {
			s, c, _ := productionRouteFixture(t)
			ctx := context.Background()
			switch mode {
			case "effort":
				c.Request.Effort = "low"
			case "tier":
				c.Request.Tier = ""
			case "required":
				c.Request.Required = nil
			case "context-policy":
				c.Request.LocalReserveTokens = 0
			case "protected":
				c.Request.Instructions = nil
			case "private":
				c.Request.Private = []InvocationPrivateRef{{Scope: c.Request.Scope, Reference: "unresolved"}}
			case "refresh":
				_, _ = s.prepareGrant(ctx, c.Prepared, func(context.Context, []byte) (verifiedGrant, error) { return fixtureGrant("one"), nil })
				c.Prepared, _ = s.Account(ctx, c.Prepared.ID)
			case "configure":
				_, _ = s.ConfigureOAuthOperations(ctx, OperatorAccountCommand{Command: "config-race", ID: c.Prepared.ID, ExpectedRevision: c.Prepared.Revision}, 1, c.Prepared.Spec.Priority)
				c.Prepared, _ = s.Account(ctx, c.Prepared.ID)
			case "disable":
				_, _ = s.AccountLifecycle(ctx, AccountLifecycleCommand{Command: "disable", ID: c.Prepared.ID, ExpectedRevision: c.Prepared.Revision, Action: "disable"})
			case "foreign-catalog", "stale-catalog":
				var o CatalogObservation
				s.readObservation(ctx, "catalog", c.Request.RouteRevision, &o)
				o.Revision = "bad-catalog"
				if mode == "foreign-catalog" {
					o.Scope.Principal = "foreign"
				} else {
					o.ObservedAt = time.Now().Add(-time.Hour)
				}
				s.recordCatalog(ctx, o)
				c.Request.RouteRevision = o.Revision
			case "missing-view":
				c.ContextView = ""
			}
			calls := 0
			e := NewCodexExecutor(s, DispatchPort{Validate: func(context.Context, ReservationResult) error { calls++; return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error { return nil }})
			e.transport.client = &http.Client{Transport: codexKeysRoundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("fixture forbids network") })}
			if _, err := e.Dispatch(ctx, c); err == nil || calls != 0 {
				t.Fatal("unadmitted request reached dispatch", err)
			}
		})
	}
}

func TestCodexRejectsRetiredContractsBeforeAnyTransport(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	e := NewCodexExecutor(s, DispatchPort{Validate: func(context.Context, ReservationResult) error { t.Fatal("retired contract dispatched"); return nil }, Settle: func(context.Context, ReservationResult, DispatchEvidence) error {
		t.Fatal("retired contract settled")
		return nil
	}})
	for _, protocol := range []string{"codex-oauth-profile-v1", "codex-oauth-profile-v2", ""} {
		c.Request.Scope.Protocol, c.Request.CapabilityRevision = protocol, protocol
		if _, err := EncodeCodexInvocation(c.Request, nil, nil); err == nil {
			t.Fatal("retired encoder accepted", protocol)
		}
		if _, err := DecodeCodexInvocation(c.Request, []byte(codecStream())); err == nil {
			t.Fatal("retired decoder accepted", protocol)
		}
		if _, err := e.Dispatch(context.Background(), c); err == nil {
			t.Fatal("retired dispatcher accepted", protocol)
		}
	}
}
