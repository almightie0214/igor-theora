package studio

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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
	_, err = s.ConfigureOAuthOperations(ctx, OperatorAccountCommand{Command: "configure-" + name, ID: a.ID, ExpectedRevision: a.Revision}, 2, a.Spec.Priority)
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

func TestCodexObservationActualBindingAndIsolation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "observation.sqlite")
	db, s := openJournal(t, path)
	one, first := observedAccount(t, s, "one")
	two, second := observedAccount(t, s, "two")
	if one.Spec.QuotaGroup != two.Spec.QuotaGroup || first.Catalog.Scope.Principal == second.Catalog.Scope.Principal {
		t.Fatal("shared capacity/principal isolation")
	}
	if first.Catalog.Models[0].Snapshot != "" || first.Catalog.Models[0].Context == nil || *first.Catalog.Models[0].Context.Window != 128000 {
		t.Fatal("catalog metadata lost or alias upgraded")
	}
	if first.Catalog.Binding.Grant.CredentialRevision != one.CredentialRevision {
		t.Fatal("missing actual binding")
	}
	s.Shutdown()
	db.Close()
	db, s = openJournal(t, path)
	defer db.Close()
	var saved CatalogObservation
	if err := s.readObservation(ctx, "catalog", first.Catalog.Revision, &saved); err != nil || saved.Binding.Grant.Account != one.ID {
		t.Fatal("reopen binding", err)
	}
	_, err := s.observeCodex(ctx, one, observationClient(t, func(r *http.Request) {
		if r.URL.String() == codexQuotaSource {
			_, e := s.RenameAccount(ctx, OperatorAccountCommand{Command: "rename-race", ID: one.ID, ExpectedRevision: one.Revision, Name: "new"})
			if e != nil {
				t.Error(e)
			}
		}
	}))
	if !errors.Is(err, ErrConflict) {
		t.Fatal("stale configuration observation committed", err)
	}
	var count int
	if err = s.db.QueryRow(`SELECT count(*) FROM studio_observations`).Scan(&count); err != nil || count != 4 {
		t.Fatal("partial observation written", count, err)
	}
}

func TestCodexObservationRefreshRace(t *testing.T) {
	ctx := context.Background()
	_, s := openJournal(t, filepath.Join(t.TempDir(), "race.sqlite"))
	a, _ := observedAccount(t, s, "one")
	_, err := s.observeCodex(ctx, a, observationClient(t, func(r *http.Request) {
		if r.URL.String() == codexQuotaSource {
			if _, e := s.prepareGrant(ctx, a, func(context.Context, []byte) (verifiedGrant, error) { return fixtureGrant("one"), nil }); e != nil {
				t.Error(e)
			}
		}
	}))
	if !errors.Is(err, ErrConflict) {
		t.Fatal("old credential observation survived rotation", err)
	}
}

func TestCodexCatalogMetadataDoesNotDefault(t *testing.T) {
	o, _, now := catalogFixture()
	raw := []byte(`{"models":[{"slug":"observed-alias","display_name":"Observed Model","supported_reasoning_levels":[{"effort":"high"}]}]}`)
	got, err := decodeCodexCatalog(raw, "missing-fields", o.Scope, now)
	if err != nil {
		t.Fatal(err)
	}
	c := got.Models[0].Context
	if c.Window != nil || c.MaxWindow != nil || c.EffectiveInputPercent != nil || got.Models[0].DefaultEffort != "" {
		t.Fatal("reference defaults invented")
	}
	var normalized map[string]any
	encoded, _ := json.Marshal(got)
	if json.Unmarshal(encoded, &normalized) != nil {
		t.Fatal("catalog encoding")
	}
}

func TestCodexNativeCapabilityIgnoresModelToolMode(t *testing.T) {
	for _, mode := range []string{"direct", "code_mode", "code_mode_only", "unknown"} {
		m := CatalogModel{ToolMode: &mode}
		caps := codexObservedCapabilities(m)
		found := false
		for _, cap := range caps {
			found = found || cap == NativeTools
		}
		if !found {
			t.Fatal("client Tool mode restricted native function support", mode)
		}
	}
	if len(codexObservedCapabilities(CatalogModel{InputModalities: []string{"image"}})) != 0 {
		t.Fatal("non-text model admitted")
	}
}
