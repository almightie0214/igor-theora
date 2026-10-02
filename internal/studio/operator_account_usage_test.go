package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOperatorUsageIsBoundCachedAndRedacted(t *testing.T) {
	ctx := context.Background()
	db, s := openJournal(t, filepath.Join(t.TempDir(), "operator-usage.sqlite"))
	defer db.Close()
	a := AccountSnapshot{ID: "account-a", Revision: 1, ConfigurationRevision: 1, AuthGeneration: 1, PrincipalRef: "principal-private", CredentialRevision: "credential-private", Spec: AccountSpec{Provider: "openai", Name: "primary", Active: true, Auth: AuthReady}}
	insert := func(snapshot AccountSnapshot) {
		t.Helper()
		raw, _ := json.Marshal(snapshot)
		if _, err := db.Exec(`INSERT INTO studio_accounts VALUES(?,?,?,?,?)`, snapshot.ID, snapshot.Revision, fmt.Sprintf("fixture-%s-%d", snapshot.ID, snapshot.Revision), raw, raw); err != nil {
			t.Fatal(err)
		}
	}
	insert(a)
	now := time.Now().UTC().Add(-time.Minute)
	used := float64(28)
	q := QuotaObservation{Revision: "usage-1", Scope: ObservationScope{"openai", "oauth", CodexProfile().Endpoint, a.PrincipalRef}, Source: codexQuotaSource, ObservedAt: now, Binding: &ObservationBinding{Grant: GrantBinding{Account: a.ID, PrincipalRef: a.PrincipalRef, CredentialRevision: a.CredentialRevision, AuthGeneration: a.AuthGeneration}, ConfigurationRevision: 1}, Windows: []QuotaWindow{{Name: "primary", Duration: 5 * time.Hour, ResetAt: now.Add(time.Hour), UsedPercent: &used}, {Name: "secondary"}}}
	if err := s.recordQuota(ctx, q); err != nil {
		t.Fatal(err)
	}
	list, err := s.OperatorAccounts(ctx)
	if err != nil || len(list) != 1 || list[0].Usage == nil {
		t.Fatal(list, err)
	}
	assertOperatorUsage(t, list[0].Usage, now)
	q.Revision = "usage-wrong-binding"
	q.Binding.Grant.AuthGeneration = 2
	if err := s.recordQuota(ctx, q); err != nil {
		t.Fatal(err)
	}
	list, err = s.OperatorAccounts(ctx)
	if err != nil || list[0].Usage == nil {
		t.Fatal("stale binding hid valid observation", list, err)
	}
	assertOperatorUsage(t, list[0].Usage, now)
	a.Revision = 2
	a.Spec.Auth = AuthRevoked
	insert(a)
	list, err = s.OperatorAccounts(ctx)
	if err != nil || list[0].Usage != nil {
		t.Fatal("revoked usage reused", list, err)
	}
	var count int
	if err = db.QueryRow("SELECT count(*) FROM studio_observations WHERE kind='quota'").Scan(&count); err != nil || count != 2 {
		t.Fatal("read wrote an observation", count, err)
	}
}

func assertOperatorUsage(t *testing.T, usage *OperatorAccountUsage, now time.Time) {
	t.Helper()
	if !usage.ObservedAt.Equal(now) || *usage.Windows[0].UsedPercent != 28 || usage.Windows[1].UsedPercent != nil || !usage.Windows[1].ResetAt.IsZero() {
		t.Fatal(usage)
	}
	raw, _ := json.Marshal(usage)
	for _, secret := range []string{"principal-private", "credential-private", "Binding", "Grant"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private binding escaped", string(raw))
		}
	}
}
