package studio

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestQuotaObservationDoesNotGrantCapacity(t *testing.T) {
	ctx := context.Background()
	db, s := openJournal(t, filepath.Join(t.TempDir(), "quota.sqlite"))
	defer db.Close()
	catalog, _, now := catalogFixture()
	q := QuotaObservation{Revision: "quota-1", Scope: catalog.Scope, Source: codexQuotaSource, ObservedAt: now, Windows: []QuotaWindow{{Name: "primary", Duration: 5 * time.Hour, ResetAt: now.Add(time.Hour), UsedPercent: percent(0)}}}
	if err := s.recordQuota(ctx, q); err != nil {
		t.Fatal(err)
	}
	projection, err := s.quotaProjection(ctx, q.Revision, q.Scope, now)
	if err != nil || !projection.Known || *projection.Windows[0].UsedPercent != 0 {
		t.Fatalf("projection: %+v %v", projection, err)
	}
	if candidateCapacityAvailable(AccountSnapshot{Spec: AccountSpec{Concurrency: 1}}, SelectionCapacity{Used: 1, Capacity: 1}) {
		t.Fatal("quota released Flow hold")
	}
	stale, err := s.quotaProjection(ctx, q.Revision, q.Scope, now.Add(catalogMaxAge+time.Second))
	if err != nil || stale.Known {
		t.Fatalf("stale quota: %+v %v", stale, err)
	}
	q.Revision = "quota-unknown"
	q.Windows[0].UsedPercent = nil
	if err := s.recordQuota(ctx, q); err != nil {
		t.Fatal(err)
	}
	unknown, err := s.quotaProjection(ctx, q.Revision, q.Scope, now)
	if err != nil || unknown.Known {
		t.Fatalf("missing quota became zero: %+v %v", unknown, err)
	}
	q.Source = codexModelsSource
	if err := s.recordQuota(ctx, q); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("wrong source: %v", err)
	}
}
func percent(v float64) *float64 { return &v }

func TestCatalogRejectsWrongSource(t *testing.T) {
	db, s := openJournal(t, filepath.Join(t.TempDir(), "source.sqlite"))
	defer db.Close()
	o, _, _ := catalogFixture()
	o.Source = codexQuotaSource
	if err := s.recordCatalog(context.Background(), o); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("wrong source: %v", err)
	}
	if canonicalQuotaGroup("openai", "issuer", "workspace") == canonicalQuotaGroup("openai", "issuer", "other") {
		t.Fatal("workspace collision")
	}
}
