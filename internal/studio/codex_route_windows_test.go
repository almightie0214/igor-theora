package studio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"

	"testing"
	"time"
)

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
	e := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { return nil }, Settle: func(context.Context, CallOperation, DispatchEvidence) error { return nil }})
	e.transport.endpoint = server.URL
	out, err := e.Dispatch(ctx, c)
	if err != nil || out.Context.Policy != "codex-serialized-system-reserve" || out.Context.EstimatedInputTokens == out.Context.EnvelopeBytes {
		t.Fatal("production dispatch/admission", err)
	}
	reopened, err := OpenStore(ctx, s.db)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := reopened.DispatchEvidence(ctx, c.Lane, c.Run, out.Dispatch)
	if err != nil || saved.Invocation.Request.Effort != "high" || saved.RequestDigest != out.RequestDigest {
		t.Fatal("readback identity", err)
	}
	e.store = reopened
	if _, err = e.Dispatch(ctx, c); err == nil || calls != 1 {
		t.Fatal("replayed sent request")
	}
}

func TestCodexStaleCatalogCanDispatchWithCurrentAuthority(t *testing.T) {
	s, c, _ := productionRouteSetup(t, false)
	ctx := context.Background()
	choice, err := s.RoleAccounts(ctx)
	if err != nil || len(choice.Accounts) != 1 || choice.Accounts[0].CatalogRevision == "" {
		t.Fatal(choice, err)
	}
	revision := choice.Accounts[0].CatalogRevision
	var catalog CatalogObservation
	if err := s.readObservation(ctx, "catalog", revision, &catalog); err != nil {
		t.Fatal(err)
	}
	catalog.ObservedAt = time.Now().Add(-catalogMaxAge - time.Hour)
	catalog.Revision = "expired-catalog-observation"
	if err := s.recordCatalog(ctx, catalog); err != nil {
		t.Fatal(err)
	}
	choices, err := s.RoleAccounts(ctx)
	if err != nil || len(choices.Accounts) != 1 || !choices.Accounts[0].CatalogStale {
		t.Fatal("stale catalog age was hidden", choices, err)
	}
	selected, _, err := s.SelectCall(ctx, SelectionCommand{Lane: c.Lane, Run: c.Run, Invocation: "stale-inv", Dispatch: "stale-inv-http"})
	if err != nil {
		t.Fatal("stale observation blocked current authority", err)
	}
	request, err := s.ComposeCodexRequest(ctx, c.Lane, c.Run, selected, CodexRequestInput{Content: []InvocationContent{{ID: "user", Kind: "text", Role: "user", Text: "continue"}}})
	if err != nil {
		t.Fatal(err)
	}
	view, err := s.ComposeInvocationContext(ctx, InvocationContextCommand{Lane: c.Lane, Run: c.Run, Checkpoint: "checkpoint", RemainingWork: "continue", Request: request})
	if err != nil || view.State != "ready" {
		t.Fatal(view.State, err)
	}
	c.Selection, c.Request, c.ContextView = selected.ID, *view.Invocation, view.ID
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(nativeFinalStream()))
	}))
	defer server.Close()
	e := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { return nil }, Settle: func(context.Context, CallOperation, DispatchEvidence) error { return nil }})
	e.transport.endpoint = server.URL
	if _, err := e.Dispatch(ctx, c); err != nil || calls != 1 {
		t.Fatal("stale metadata prevented a proven dispatch", calls, err)
	}
}

func TestCodexRefreshRevokesOldModelBeforeDispatch(t *testing.T) {
	s, c, _ := productionRouteFixture(t)
	ctx := context.Background()
	var newest CatalogObservation
	if err := s.readObservation(ctx, "catalog", c.Request.RouteRevision, &newest); err != nil {
		t.Fatal(err)
	}
	newest.Revision = "new-catalog-without-selected-model"
	newest.ObservedAt = time.Now()
	newest.Models[0].ID = "replacement-model"
	if err := s.recordCatalog(ctx, newest); err != nil {
		t.Fatal(err)
	}
	calls := 0
	e := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { calls++; return nil }, Settle: func(context.Context, CallOperation, DispatchEvidence) error { return nil }})
	if _, err := e.Dispatch(ctx, c); err == nil || calls != 0 {
		t.Fatal("retired model reached dispatch", calls, err)
	}
}

func TestCodexRefreshShrinksContextBeforeDispatch(t *testing.T) {
	s, c, _ := productionRouteFixture(t)
	ctx := context.Background()
	var newest CatalogObservation
	if err := s.readObservation(ctx, "catalog", c.Request.RouteRevision, &newest); err != nil {
		t.Fatal(err)
	}
	newest.Revision = "new-catalog-with-smaller-window"
	newest.ObservedAt = time.Now()
	window := int64(32)
	newest.Models[0].Context = &CatalogContext{Window: &window}
	if err := s.recordCatalog(ctx, newest); err != nil {
		t.Fatal(err)
	}
	calls := 0
	e := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { calls++; return nil }, Settle: func(context.Context, CallOperation, DispatchEvidence) error { return nil }})
	if _, err := e.Dispatch(ctx, c); !errors.Is(err, ErrContextCapacity) || calls != 0 {
		t.Fatal("old context window admitted oversized wire", calls, err)
	}
}

func TestCodexGenericNoSendRefusalIsNotAccountUnavailable(t *testing.T) {
	if reason, unavailable := codexRefusalClassification(errors.New("fixture encoding failure")); reason != "invocation_unavailable" || unavailable {
		t.Fatal("generic refusal became account cancellation", reason, unavailable)
	}
	if reason, unavailable := codexRefusalClassification(selectionFailure(ErrAccountUnavailable, "catalog_refresh_required")); reason != "catalog_refresh_required" || !unavailable {
		t.Fatal("account refusal lost its classification", reason, unavailable)
	}
}

func TestCodexProductionRejectsOptionsAndStaleAuthority(t *testing.T) {
	for _, mode := range []string{"effort", "tier", "required", "protected", "private", "refresh", "configure", "disable", "foreign-catalog", "stale-catalog", "missing-view"} {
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
			case "protected":
				c.Request.Instructions = nil
			case "private":
				c.Request.Private = []InvocationPrivateRef{{Scope: c.Request.Scope, Reference: "unresolved"}}
			case "refresh":
				_, _ = s.prepareGrant(ctx, c.Prepared, func(context.Context, []byte) (verifiedGrant, error) { return fixtureGrant("one"), nil })
				c.Prepared, _ = s.Account(ctx, c.Prepared.ID)
			case "configure":
				_, _ = s.ConfigureOAuthOperations(ctx, OperatorAccountCommand{Command: "config-race", ID: c.Prepared.ID, ExpectedRevision: c.Prepared.Revision}, c.Prepared.Spec.Priority)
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
					o.ObservedAt = time.Now().Add(-catalogMaxAge - time.Hour)
				}
				s.recordCatalog(ctx, o)
				c.Request.RouteRevision = o.Revision
			case "missing-view":
				c.ContextView = ""
			}
			calls := 0
			e := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { calls++; return nil }, Settle: func(context.Context, CallOperation, DispatchEvidence) error { return nil }})
			e.transport.client = &http.Client{Transport: codexKeysRoundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("fixture forbids network") })}
			if _, err := e.Dispatch(ctx, c); err == nil || calls != 0 {
				t.Fatal("unadmitted request reached dispatch", err)
			}
		})
	}
}

func TestCodexRejectsRetiredContractsBeforeAnyTransport(t *testing.T) {
	_, s, c := oauthDispatchFixture(t)
	e := newTestCodexExecutor(s, fixtureCallObserver{Validate: func(context.Context, CallOperation) error { t.Fatal("retired contract dispatched"); return nil }, Settle: func(context.Context, CallOperation, DispatchEvidence) error {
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
