package studio

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func catalogFixture() (CatalogObservation, CatalogRequest, time.Time) {
	now := time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)
	scope := ObservationScope{Provider: "openai", Auth: "oauth", Endpoint: CodexProfile().Endpoint, Principal: "principal-fixture"}
	observation := CatalogObservation{Revision: "catalog-fixture-1", Profile: CodexProtocol, Scope: scope, Source: codexModelsSource, ObservedAt: now, Models: []CatalogModel{{ID: "fixture-alias", Efforts: []string{"medium"}, Tiers: []string{""}, Capabilities: []Capability{Text, "native_tools"}}}}
	request := CatalogRequest{Revision: observation.Revision, Scope: scope, Model: "fixture-alias", Effort: "medium", Required: []Capability{Text}}
	return observation, request, now
}

func TestCatalogLifetimeDoesNotExtendQuota(t *testing.T) {
	now := time.Now()
	if !freshCatalogObservation(now, now.Add(24*time.Hour)) || freshObservation(now, now.Add(16*time.Minute)) {
		t.Fatal("catalog lifetime and quota freshness were coupled")
	}
	if !freshCatalogObservation(now, now.Add(1500*time.Minute)) || freshCatalogObservation(now, now.Add(1500*time.Minute+time.Second)) {
		t.Fatal("catalog lifetime must be 1500 minutes")
	}
}

func TestCatalogObservationAdmission(t *testing.T) {
	ctx := context.Background()
	db, s := openJournal(t, filepath.Join(t.TempDir(), "catalog.sqlite"))
	defer db.Close()
	observation, request, now := catalogFixture()
	if err := s.recordCatalog(ctx, observation); err != nil {
		t.Fatal(err)
	}
	route, err := s.admitCatalog(ctx, request, now, []Capability{Text})
	if err != nil {
		t.Fatal(err)
	}
	if route.Snapshot != "" || route.Model != request.Model || route.CatalogRevision != observation.Revision {
		t.Fatalf("alias or revision changed: %+v", route)
	}
	for _, test := range []struct {
		name   string
		change func(*CatalogRequest)
	}{
		{"model", func(r *CatalogRequest) { r.Model = "unknown" }},
		{"effort", func(r *CatalogRequest) { r.Effort = "high" }},
		{"tier", func(r *CatalogRequest) { r.Tier = "priority" }},
		{"scope", func(r *CatalogRequest) { r.Scope.Principal = "other" }},
		{"auth", func(r *CatalogRequest) { r.Scope.Auth = "api_key" }},
		{"endpoint", func(r *CatalogRequest) { r.Scope.Endpoint = "https://example.org" }},
		{"unimplemented", func(r *CatalogRequest) { r.Required = []Capability{"native_tools"} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			bad := request
			test.change(&bad)
			if _, err := s.admitCatalog(ctx, bad, now, []Capability{Text}); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("admitted: %v", err)
			}
		})
	}
	for _, at := range []time.Time{now.Add(-time.Second)} {
		if _, err := s.admitCatalog(ctx, request, at, []Capability{Text}); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("future admitted: %v", err)
		}
	}
	if _, err := s.admitCatalog(ctx, request, now.Add(catalogMaxAge+time.Second), []Capability{Text}); err != nil {
		t.Fatalf("last valid catalog blocked solely by age: %v", err)
	}
	if err := s.recordCatalog(ctx, observation); err != nil {
		t.Fatal(err)
	}
	observation.Models[0].Efforts = []string{"high"}
	if err := s.recordCatalog(ctx, observation); !errors.Is(err, ErrConflict) {
		t.Fatalf("revision overwritten: %v", err)
	}
	s.Shutdown()
	reopened, err := OpenStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	again, err := reopened.admitCatalog(ctx, request, now, []Capability{Text})
	if err != nil || again != route {
		t.Fatalf("reopen drift: %+v %v", again, err)
	}
}
