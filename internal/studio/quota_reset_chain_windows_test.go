package studio

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestQuotaErrorRecoveryRetainsLongVerifiedReset(t *testing.T) {
	_, s := openJournal(t, filepath.Join(t.TempDir(), "reset.sqlite"))
	ctx := context.Background()
	seedSelectionAccount(t, s, "account")
	a, err := s.Account(ctx, "account")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := s.BindPreparedGrant(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	baseline := time.Now().Add(-2 * time.Hour)
	if err := s.recordObservation(ctx, "quota_limit", "failure", quotaLimitObservation{Group: a.Spec.QuotaGroup, Dispatch: "failed-http", ObservedAt: baseline}); err != nil {
		t.Fatal(err)
	}
	full := 100.0
	q := QuotaObservation{Revision: "long-reset", Scope: ObservationScope{"openai", "oauth", CodexProfile().Endpoint, a.PrincipalRef}, Source: codexQuotaSource, ObservedAt: baseline.Add(time.Minute), Binding: &ObservationBinding{grant, a.ConfigurationRevision}, Windows: []QuotaWindow{{Name: "primary", Duration: time.Hour, UsedPercent: &full, ResetAt: baseline.Add(61 * time.Minute)}}}
	if err := s.recordQuota(ctx, q); err != nil {
		t.Fatal(err)
	}
	if err := s.quotaAvailable(ctx, a, baseline.Add(time.Hour)); !errors.Is(err, ErrAccountUnavailable) {
		t.Fatal("reset applied early", err)
	}
	if err := s.quotaAvailable(ctx, a, baseline.Add(62*time.Minute)); err != nil {
		t.Fatal("aged verified reset discarded", err)
	}
	q.Revision = "unknown-reset"
	q.ObservedAt = baseline.Add(63 * time.Minute)
	q.Windows[0].ResetAt = time.Time{}
	if err := s.recordQuota(ctx, q); err != nil {
		t.Fatal(err)
	}
	if err := s.quotaAvailable(ctx, a, baseline.Add(64*time.Minute)); !errors.Is(err, ErrAccountUnavailable) {
		t.Fatal("missing reset cleared limit", err)
	}
}
