package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestEngineHostHomeStoreVersion(t *testing.T) {
	testHome(t)
	home, err := config.HomeDir()
	designOK(t, err)
	homeDB := filepath.Join(home, "data", "core.sqlite3")
	designOK(t, os.MkdirAll(filepath.Dir(homeDB), 0700))

	// A v3 home DB must be rejected across host startup and read-only quota boundaries (DESIGN §0).
	v3, err := sql.Open("sqlite", homeDB)
	designOK(t, err)
	_, err = v3.Exec(`CREATE TABLE quotas(provider TEXT PRIMARY KEY); PRAGMA user_version = 3;`)
	designOK(t, err)
	designOK(t, v3.Close())

	ctx := contractContext(t)
	if _, err := newEngineHost(quietLogger()); err == nil || !strings.Contains(err.Error(), "user_version=3") {
		t.Fatalf("newEngineHost on v3 home DB = %v; want user_version=3 error", err)
	}
	if _, err := homeQuotas(ctx); err == nil || !strings.Contains(err.Error(), "user_version=3") {
		t.Fatalf("homeQuotas on v3 home DB = %v; want user_version=3 error", err)
	}
	if _, _, err := usageHomeQuota(ctx, nil, nil); err == nil || !strings.Contains(err.Error(), "user_version=3") {
		t.Fatalf("usageHomeQuota on v3 home DB = %v; want user_version=3 error", err)
	}

	// Once replaced with a v4 home DB carrying quotas and observations, host and console reads open cleanly.
	designOK(t, os.Remove(homeDB))
	s, err := store.Open(homeDB)
	designOK(t, err)
	at := time.Date(2026, 1, 2, 1, 0, 0, 0, time.UTC)
	designOK(t, s.SaveQuota(ctx, "codex", store.Quota{
		Plan:        "pro",
		Credits:     "42",
		CreditState: "usable",
		Windows:     []store.QuotaWindow{{Label: "5h", UsedPercent: 35, ResetsAt: at.Add(5 * time.Hour)}},
	}, at))
	designOK(t, s.Close())

	h, err := newEngineHost(quietLogger())
	designOK(t, err)
	t.Cleanup(func() { designOK(t, h.quota.Close()) })

	quotas, err := homeQuotas(ctx)
	designOK(t, err)
	if len(quotas) != 1 || quotas[0].Provider != "codex" || quotas[0].Plan != "pro" {
		t.Fatalf("homeQuotas on v4 home DB = %+v", quotas)
	}
	usageQ, hist, err := usageHomeQuota(ctx, nil, nil)
	designOK(t, err)
	if len(usageQ) != 1 || len(hist.Observations) != 1 || hist.Observations[0].AccountKey != "codex" {
		t.Fatalf("usageHomeQuota on v4 home DB = (%+v, %+v)", usageQ, hist)
	}
}
