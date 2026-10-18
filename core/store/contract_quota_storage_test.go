package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestQuotaStorage(t *testing.T) {
	for _, scenario := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"StoreMergeQuotaKeepsOtherWindows", checkStoreMergeQuotaKeepsOtherWindows},
		{"StoreQuotaKeepsLastGoodOnError", checkStoreQuotaKeepsLastGoodOnError},
	} {
		t.Run(scenario.name, scenario.check)
	}
}

func checkStoreMergeQuotaKeepsOtherWindows(t *testing.T) {
	s := quotaStore(t)
	ctx := context.Background()
	at := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	q := Quota{Plan: "test-plan", Credits: "12", Windows: []QuotaWindow{{Label: "1주", UsedPercent: 1, ResetsAt: at}}}
	if err := s.SaveQuota(ctx, "xai", q, at); err != nil {
		t.Fatal(err)
	}
	header := Quota{Windows: []QuotaWindow{{Label: "요청", UsedPercent: 50}, {Label: "토큰", UsedPercent: 5}}}
	changed, err := s.MergeQuota(ctx, "xai", header, at.Add(time.Minute))
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	changed, err = s.MergeQuota(ctx, "xai", header, at.Add(2*time.Minute))
	if err != nil || changed {
		t.Fatal(changed, err)
	}
	q.Provider, q.ObservedAt = "xai", at.Add(time.Minute)
	q.Windows = append(q.Windows, header.Windows...)
	checkQuotaRows(t, s, []Quota{q})
	header.Windows = []QuotaWindow{{Label: "요청", UsedPercent: 55, Severity: "warning", ResetsAt: at}}
	if changed, err = s.MergeQuota(ctx, "xai", header, at.Add(3*time.Minute)); err != nil || !changed {
		t.Fatal(changed, err)
	}
	q.Windows[1], q.ObservedAt = header.Windows[0], at.Add(3*time.Minute)
	checkQuotaRows(t, s, []Quota{q})
	header.Windows[0].ResetsAt = at.In(time.FixedZone("test", 3600))
	if changed, err = s.MergeQuota(ctx, "xai", header, at.Add(4*time.Minute)); err != nil || changed {
		t.Fatal(changed, err)
	}
}

func checkStoreQuotaKeepsLastGoodOnError(t *testing.T) {
	s := quotaStore(t)
	ctx := context.Background()
	at := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	q := Quota{Plan: "pro", Credits: "5", Windows: []QuotaWindow{{Label: "1주 · Fable", UsedPercent: 82}}}
	if err := s.SaveQuota(ctx, "claude", q, at); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveQuotaError(ctx, "claude", "test error", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveQuotaError(ctx, "codex", "no value yet", at); err != nil {
		t.Fatal(err)
	}
	q.Provider, q.ObservedAt, q.Error, q.ErrorAt = "claude", at, "test error", at.Add(time.Minute)
	empty := Quota{Provider: "codex", Error: "no value yet", ErrorAt: at, Windows: []QuotaWindow{}}
	checkQuotaRows(t, s, []Quota{q, empty})
	header := Quota{Windows: []QuotaWindow{{Label: "5h", UsedPercent: 9}}}
	if changed, err := s.MergeQuota(ctx, "claude", header, at.Add(2*time.Minute)); err != nil || !changed {
		t.Fatal(changed, err)
	}
	q.Windows = append(q.Windows, header.Windows...)
	q.ObservedAt = at.Add(2 * time.Minute)
	checkQuotaRows(t, s, []Quota{q, empty})
	if err := s.SaveQuota(ctx, "claude", Quota{}, at.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	checkQuotaRows(t, s, []Quota{{Provider: "claude", ObservedAt: at.Add(3 * time.Minute), Windows: []QuotaWindow{}}, empty})
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM pragma_table_info('telegram_messages')").Scan(&n); err != nil || n != 6 {
		t.Fatal(n, err)
	}
}

func checkQuotaRows(t *testing.T, s *Store, want []Quota) {
	rows, err := s.Quotas(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("got %+v; want %+v", rows, want)
	}
}

func quotaStore(t *testing.T) *Store {
	s, err := Open(filepath.Join(t.TempDir(), "quota.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}
