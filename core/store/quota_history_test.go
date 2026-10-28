package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestQuotaHistory(t *testing.T) {
	t.Run("incoming_and_reopen", quotaHistoryIncoming)
	t.Run("atomic_writers", quotaHistoryAtomic)
	t.Run("installation_and_read_only", quotaHistoryInstallation)
	t.Run("range_and_errors", quotaHistoryQueries)
}

func quotaHistoryIncoming(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	q := Quota{Plan: "pro", Credits: "5", CreditState: "usable", Windows: []QuotaWindow{{Label: "week", UsedPercent: 30, ResetsAt: at.AddDate(0, 0, 7)}, {Label: "5h", UsedPercent: 2}}}
	designError(t, s.SaveQuota(ctx, "codex-2", q, at), nil)
	header := Quota{Windows: []QuotaWindow{q.Windows[1]}}
	if changed, err := s.MergeQuota(ctx, "codex-2", header, at.Add(time.Minute)); err != nil || changed {
		t.Fatal(changed, err)
	}
	q.Provider, q.ObservedAt = "codex-2", at
	checkQuotaRows(t, s, []Quota{q})
	header.Windows[0].UsedPercent = 4
	if changed, err := s.MergeQuota(ctx, "codex-2", header, at.Add(time.Minute)); err != nil || !changed {
		t.Fatal(changed, err)
	}
	q.Windows[1], q.ObservedAt = header.Windows[0], at.Add(time.Minute)
	checkQuotaRows(t, s, []Quota{q})
	designError(t, s.SaveQuotaError(ctx, "codex-2", "offline", at.Add(2*time.Minute)), nil)
	q.Error, q.ErrorAt = "offline", at.Add(2*time.Minute)
	checkQuotaRows(t, s, []Quota{q})
	if changed, err := s.MergeQuota(ctx, "unsupported", Quota{}, at); err != nil || changed {
		t.Fatal(changed, err)
	}
	designError(t, s.SaveQuota(ctx, "codex-2", Quota{}, at.Add(3*time.Minute)), nil)
	latest := Quota{Provider: "codex-2", CreditState: "usable", ObservedAt: at.Add(3 * time.Minute), Windows: []QuotaWindow{}}
	checkQuotaRows(t, s, []Quota{latest})
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	checkQuotaRows(t, s, []Quota{latest})
	got := mustQuotaHistory(t, s, "", nil, nil)
	want := []QuotaObservation{
		{Seq: 1, AccountKey: "codex-2", At: at, Kind: "replace", Plan: "pro", Credits: "5", CreditState: "usable", Windows: q.Windows},
		{Seq: 2, AccountKey: "codex-2", At: at.Add(time.Minute), Kind: "merge", Windows: []QuotaWindow{{Label: "5h", UsedPercent: 2}}},
		{Seq: 3, AccountKey: "codex-2", At: at.Add(time.Minute), Kind: "merge", Windows: header.Windows},
		{Seq: 4, AccountKey: "codex-2", At: at.Add(2 * time.Minute), Kind: "error", Error: "offline", Windows: []QuotaWindow{}},
		{Seq: 5, AccountKey: "codex-2", At: at.Add(3 * time.Minute), Kind: "replace", Windows: []QuotaWindow{}},
	}
	want[0].Windows = append([]QuotaWindow(nil), q.Windows...)
	want[0].Windows[1].UsedPercent = 2
	if !got.HistoryAvailable || got.CollectedSince == nil || !got.CollectedSince.Equal(at) || !reflect.DeepEqual(got.Observations, want) {
		t.Fatalf("history=%+v; observations=%+v; want=%+v", got, got.Observations, want)
	}
}

func quotaHistoryAtomic(t *testing.T) {
	for _, target := range []string{"quotas", "quota_observations"} {
		for _, kind := range []string{"replace", "merge", "error", "unchanged"} {
			if target == "quotas" && kind == "unchanged" {
				continue // An unchanged merge does not write the latest row.
			}
			t.Run(target+"/"+kind, func(t *testing.T) {
				s := quotaStore(t)
				ctx := context.Background()
				at := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
				q := Quota{Plan: "pro", Windows: []QuotaWindow{{Label: "5h", UsedPercent: 3}}}
				if err := s.SaveQuota(ctx, "a", q, at); err != nil {
					t.Fatal(err)
				}
				before := mustQuotaHistory(t, s, "", nil, nil)
				if _, err := s.db.Exec(`CREATE TRIGGER fail_quota BEFORE INSERT ON ` + target + ` BEGIN SELECT RAISE(ABORT,'injected quota failure'); END`); err != nil {
					t.Fatal(err)
				}
				var err error
				switch kind {
				case "replace":
					err = s.SaveQuota(ctx, "a", Quota{}, at.Add(time.Minute))
				case "merge":
					_, err = s.MergeQuota(ctx, "a", Quota{Credits: "new"}, at.Add(time.Minute))
				case "error":
					err = s.SaveQuotaError(ctx, "a", "offline", at.Add(time.Minute))
				case "unchanged":
					var changed bool
					changed, err = s.MergeQuota(ctx, "a", q, at.Add(time.Minute))
					if changed {
						t.Error("failed merge reported changed")
					}
				}
				if err == nil {
					t.Fatal("injected failure was ignored")
				}
				q.Provider, q.ObservedAt = "a", at
				checkQuotaRows(t, s, []Quota{q})
				after := mustQuotaHistory(t, s, "", nil, nil)
				if !reflect.DeepEqual(before, after) {
					t.Fatalf("failed write changed history: before=%+v after=%+v", before, after)
				}
			})
		}
	}
}

func quotaHistoryInstallation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(`DROP TABLE quota_observations;
 INSERT INTO quotas(provider,observed_at,plan,windows) VALUES('old','2026-01-01T00:00:00Z','old-plan','[]')`)
	designError(t, err, nil)
	designError(t, s.Close(), nil)
	s, err = OpenReadOnly(path)
	designError(t, err, nil)
	got := mustQuotaHistory(t, s, "", nil, nil)
	if got.HistoryAvailable || got.CollectedSince != nil || len(got.Observations) != 0 {
		t.Fatalf("missing history=%+v", got)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='quota_observations'`).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	designError(t, s.Close(), nil)
	s, err = Open(path)
	designError(t, err, nil)
	defer s.Close()
	got = mustQuotaHistory(t, s, "", nil, nil)
	if !got.HistoryAvailable || got.CollectedSince != nil || len(got.Observations) != 0 {
		t.Fatalf("installed history must not backfill: %+v", got)
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	checkQuotaRows(t, s, []Quota{{Provider: "old", ObservedAt: at, Plan: "old-plan", Windows: []QuotaWindow{}}})
	if changed, err := s.MergeQuota(context.Background(), "old", Quota{Plan: "old-plan"}, at.AddDate(0, 1, 0)); err != nil || changed {
		t.Fatal(changed, err)
	}
	got = mustQuotaHistory(t, s, "old", nil, nil)
	if got.CollectedSince == nil || !got.CollectedSince.Equal(at.AddDate(0, 1, 0)) || len(got.Observations) != 1 {
		t.Fatalf("first actual observation=%+v", got)
	}
}

func quotaHistoryQueries(t *testing.T) {
	s := quotaStore(t)
	ctx := context.Background()
	at := time.Time{}.Add(-time.Minute)
	for i, account := range []string{"a", "b", "a"} {
		if err := s.SaveQuotaError(ctx, account, "offline", at.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	quotaHistoryRanges(t, s, at)
	if _, err := s.QuotaHistory(ctx, "", new(at.Add(time.Minute)), &at); err == nil {
		t.Fatal("inverted range accepted")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.QuotaHistory(cancelled, "", nil, nil); err == nil {
		t.Fatal("cancelled read succeeded")
	}
	_, err := s.db.Exec(`UPDATE quota_observations SET windows='invalid' WHERE seq=1`)
	designError(t, err, nil)
	if _, err := s.QuotaHistory(ctx, "a", nil, nil); err == nil {
		t.Fatal("malformed history hidden")
	}
	if _, err := s.db.Exec(`ALTER TABLE quota_observations RENAME COLUMN windows TO broken`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.QuotaHistory(ctx, "", nil, nil); err == nil {
		t.Fatal("read failure hidden")
	}
}

func quotaHistoryRanges(t *testing.T, s *Store, at time.Time) {
	for _, row := range []struct {
		name     string
		from, to *time.Time
		seqs     []int64
	}{
		{"account_and_range", &at, new(at.Add(2 * time.Minute)), []int64{1}},
		{"empty_range", new(at.Add(3 * time.Minute)), nil, []int64{}},
		{"fractional_lower", new(at.Add(500 * time.Millisecond)), new(at.Add(2 * time.Minute)), []int64{}},
		{"fractional_upper", new(at.Add(-time.Minute)), new(at.Add(500 * time.Millisecond)), []int64{1}},
		{"unbounded", nil, nil, []int64{1, 3}},
		{"zero_time_lower", new(time.Time{}), nil, []int64{3}},
		{"zero_time_upper", nil, new(time.Time{}), []int64{1}},
		{"offset_zero_time_upper", nil, new(time.Time{}.In(time.FixedZone("offset", 9*3600))), []int64{1}},
	} {
		t.Run(row.name, func(t *testing.T) {
			got := mustQuotaHistory(t, s, "a", row.from, row.to)
			seqs := []int64{}
			for _, q := range got.Observations {
				seqs = append(seqs, q.Seq)
			}
			if !reflect.DeepEqual(seqs, row.seqs) || got.CollectedSince == nil || !got.CollectedSince.Equal(at) {
				t.Fatalf("seqs=%v want=%v; history=%+v", seqs, row.seqs, got)
			}
		})
	}
}

func mustQuotaHistory(t *testing.T, s *Store, account string, from, to *time.Time) QuotaHistory {
	got, err := s.QuotaHistory(context.Background(), account, from, to)
	if err != nil {
		t.Fatal(err)
	}
	return got
}
