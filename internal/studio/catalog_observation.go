package studio

import (
	"context"
	"slices"
	"strings"
	"time"
)

const (
	codexModelsSource = "https://chatgpt.com/backend-api/codex/models?client_version=0.146.0"
	codexQuotaSource  = "https://chatgpt.com/backend-api/wham/usage"
	catalogMaxAge     = 15 * time.Minute
)

// ObservationScope binds evidence to an authenticated principal, not a display alias.
// Principal is Studio's opaque verified principal reference; no token is persisted.
type ObservationScope struct{ Provider, Auth, Endpoint, Principal string }
type CatalogModel struct {
	ID, Snapshot   string
	Efforts, Tiers []string
	Capabilities   []Capability
}
type CatalogObservation struct {
	Revision, Profile string
	Scope             ObservationScope
	Source            string
	ObservedAt        time.Time
	Models            []CatalogModel
}
type CatalogRequest struct {
	Revision            string
	Scope               ObservationScope
	Model, Effort, Tier string
	Required            []Capability
}

// CatalogRoute is immutable selection material, not dispatch permission. An empty
// Snapshot explicitly means the provider supplied an alias without a snapshot.
// Credential/configuration revisions are intentionally not catalog revisions.
type CatalogRoute struct {
	CatalogRevision, Profile      string
	Scope                         ObservationScope
	Model, Snapshot, Effort, Tier string
}

func validObservationScope(scope ObservationScope) bool {
	return scope.Provider == "openai" && scope.Auth == "oauth" && scope.Endpoint == CodexProfile().Endpoint && validKey(scope.Principal)
}

func validateCatalog(o CatalogObservation) error {
	if !validObservationScope(o.Scope) || o.Profile != CodexProfileRevision || o.Source != codexModelsSource || o.ObservedAt.IsZero() {
		return ErrUnavailable
	}
	if !validKey(o.Revision) || len(o.Models) == 0 || len(o.Models) > 1000 {
		return ErrConflict
	}
	seen := map[string]bool{}
	for _, m := range o.Models {
		if !validCatalogModel(m) || seen[m.ID] {
			return ErrConflict
		}
		seen[m.ID] = true
	}
	return nil
}

func validCatalogModel(m CatalogModel) bool {
	if !validKey(m.ID) || len(m.Efforts) == 0 || len(m.Tiers) == 0 || len(m.Capabilities) > 32 {
		return false
	}
	// Missing/null wire values normalize to empty strings, not permission
	// to omit effort. Shared validation also fences stored observations.
	for _, effort := range m.Efforts {
		if !validKey(effort) || strings.ContainsAny(effort, " \t") {
			return false
		}
	}
	return true
}

// recordCatalog accepts only trusted adapter observations, never operator/model
// metadata. Transport activation is deferred until the bounded OAuth composition.
func (s *Store) recordCatalog(ctx context.Context, o CatalogObservation) error {
	if err := validateCatalog(o); err != nil {
		return err
	}
	return s.recordObservation(ctx, "catalog", o.Revision, o)
}

func (s *Store) admitCatalog(ctx context.Context, r CatalogRequest, now time.Time, implemented []Capability) (CatalogRoute, error) {
	var o CatalogObservation
	if err := s.readObservation(ctx, "catalog", r.Revision, &o); err != nil {
		return CatalogRoute{}, err
	}
	if err := validateCatalog(o); err != nil {
		return CatalogRoute{}, err
	}
	if o.Scope != r.Scope || !freshObservation(o.ObservedAt, now) {
		return CatalogRoute{}, ErrUnavailable
	}
	for _, m := range o.Models {
		if m.ID != r.Model {
			continue
		}
		if !slices.Contains(m.Efforts, r.Effort) || !slices.Contains(m.Tiers, r.Tier) {
			return CatalogRoute{}, ErrUnavailable
		}
		for _, capability := range r.Required {
			if !slices.Contains(m.Capabilities, capability) || !slices.Contains(implemented, capability) {
				return CatalogRoute{}, ErrUnavailable
			}
		}
		return CatalogRoute{o.Revision, o.Profile, o.Scope, m.ID, m.Snapshot, r.Effort, r.Tier}, nil
	}
	return CatalogRoute{}, ErrUnavailable
}

func freshObservation(observed, now time.Time) bool {
	return !observed.IsZero() && !now.Before(observed) && now.Sub(observed) <= catalogMaxAge
}
