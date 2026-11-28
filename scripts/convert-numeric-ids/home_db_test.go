package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

func verifyHomeDBConverted(t *testing.T, ctx context.Context, homeDB string) {
	t.Helper()
	verifyHomeDBReadOnly(t, ctx, homeDB)
	verifyHomeDBReadWrite(t, ctx, homeDB)
}

func verifyHomeDBReadOnly(t *testing.T, ctx context.Context, homeDB string) {
	t.Helper()
	// Read-only boundary used by usageHomeQuota (/api/usage) and homeQuotas (settings).
	ro, err := store.OpenReadOnly(homeDB)
	if err != nil {
		t.Fatalf("home store.OpenReadOnly after conversion: %v", err)
	}
	defer ro.Close()
	roQuotas, err := ro.Quotas(ctx)
	if err != nil || len(roQuotas) != 2 {
		t.Fatalf("home OpenReadOnly Quotas = %+v, %v; want 2", roQuotas, err)
	}
	roHist, err := ro.QuotaHistory(ctx, "", nil, nil)
	if err != nil || len(roHist.Observations) != 2 {
		t.Fatalf("home OpenReadOnly QuotaHistory = %+v, %v; want 2", roHist, err)
	}
}

func verifyHomeDBReadWrite(t *testing.T, ctx context.Context, homeDB string) {
	t.Helper()
	// Read-write boundary used by newEngineHost and agySlot.saveQuota.
	hs, err := store.Open(homeDB)
	if err != nil {
		t.Fatalf("home store.Open after conversion: %v", err)
	}
	defer hs.Close()
	quotas, err := hs.Quotas(ctx)
	if err != nil || len(quotas) != 2 {
		t.Fatalf("home Quotas = %+v, %v; want 2", quotas, err)
	}
	verifyPreservedHomeQuotas(t, quotas)
	nextAt := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)
	if err := hs.SaveQuota(ctx, "claude", store.Quota{Plan: "max", CreditState: "usable", Windows: []store.QuotaWindow{{Label: "5h", UsedPercent: 10}}}, nextAt); err != nil {
		t.Fatalf("SaveQuota on converted home DB: %v", err)
	}
	hist, err := hs.QuotaHistory(ctx, "", nil, nil)
	if err != nil || len(hist.Observations) != 3 {
		t.Fatalf("QuotaHistory after SaveQuota = %+v, %v; want 3", hist, err)
	}
	obs := hist.Observations
	if obs[0].Seq != 10 || obs[1].Seq != 11 || obs[2].Seq <= 11 {
		t.Fatalf("quota_observations seq not preserved: %+v", obs)
	}
}

func verifyPreservedHomeQuotas(t *testing.T, quotas []store.Quota) {
	t.Helper()
	byProvider := map[string]store.Quota{}
	for _, q := range quotas {
		byProvider[q.Provider] = q
	}
	codexQ := byProvider["codex"]
	if codexQ.Plan != "pro" || codexQ.Credits != "42" || codexQ.CreditState != "usable" {
		t.Fatalf("preserved codex quota metadata = %+v", codexQ)
	}
	if len(codexQ.Windows) != 1 || codexQ.Windows[0].UsedPercent != 35 {
		t.Fatalf("preserved codex quota windows = %+v", codexQ.Windows)
	}
	agyQ := byProvider["agy"]
	if agyQ.Error != "rate limited" || agyQ.CreditState != "empty" {
		t.Fatalf("preserved agy error quota = %+v", agyQ)
	}
	if !agyQ.ObservedAt.IsZero() || agyQ.ErrorAt.IsZero() {
		t.Fatalf("preserved agy quota timestamps = observed:%v error:%v", agyQ.ObservedAt, agyQ.ErrorAt)
	}
}

func TestConvertHomeDB(t *testing.T) {
	t.Run("standalone home flag and rerun rejection", testStandaloneHomeConversion)
	t.Run("multi project sharing already converted home", testMultiProjectSharedHome)
	t.Run("invalid home db version aborts before project mutation", testInvalidHomeVersionPreservesProject)
	t.Run("home db replace failure rolls back project db and assets", testHomeDBReplaceFailureRollback)
	t.Run("rejects project dot-theora as home and missing flags", testHomeFlagValidation)
}

func testStandaloneHomeConversion(t *testing.T) {
	ctx := context.Background()
	homeDir := t.TempDir()
	seedV3HomeDatabase(t, homeDir)
	homeDB := filepath.Join(homeDir, "data", "core.sqlite3")

	var stdout, stderr bytes.Buffer
	if code := runCLI(ctx, []string{"--home", homeDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("standalone --home exited %d: stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "2 quotas, 2 quota observations") {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}
	verifyHomeDBConverted(t, ctx, homeDB)

	stdout.Reset()
	stderr.Reset()
	code := runCLI(ctx, []string{"--home", homeDir}, &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "user_version=4") {
		t.Fatalf("re-run --home on v4 = code %d stderr=%q; want user_version=4 error", code, stderr.String())
	}
}

func testMultiProjectSharedHome(t *testing.T) {
	ctx := context.Background()
	f1 := setupV3Fixture(t)
	var stdout, stderr bytes.Buffer
	if code := runCLI(ctx, []string{"--project", f1.projectDir, "--home", f1.homeDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("project 1 conversion exited %d: stderr=%s", code, stderr.String())
	}

	// Second v3 project shares the already-v4 home directory from project 1.
	f2 := setupV3Fixture(t)
	sharedPairs := filepath.Join(f1.homeDir, "lessons", "pairs.md")
	f2Lesson := "\n## " + f2.projectKey + "/L20.0\n- task: alpha/step-a attempt 1\n- file: core/a.go:10\n"
	existing, err := os.ReadFile(sharedPairs)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sharedPairs, append(existing, []byte(f2Lesson)...), 0600); err != nil {
		t.Fatal(err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runCLI(ctx, []string{"--project", f2.projectDir, "--home", f1.homeDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("project 2 conversion against v4 home exited %d: stderr=%s", code, stderr.String())
	}
	s2, err := store.Open(filepath.Join(f2.projectDir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatalf("project 2 store.Open: %v", err)
	}
	s2.Close()
	updatedShared, err := os.ReadFile(sharedPairs)
	if err != nil || !strings.Contains(string(updatedShared), "## "+f2.projectKey+"/L20.0\n- task: G-4/T-4 attempt 1") {
		t.Fatalf("project 2 shared lesson not rewritten: %q (%v)", string(updatedShared), err)
	}
	verifyHomeDBConverted(t, ctx, filepath.Join(f1.homeDir, "data", "core.sqlite3"))
}

func testInvalidHomeVersionPreservesProject(t *testing.T) {
	ctx := context.Background()
	f := setupV3Fixture(t)
	homeDB := filepath.Join(f.homeDir, "data", "core.sqlite3")
	db, err := sql.Open("sqlite", sqliteDSN(homeDB, "busy_timeout(5000)"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA user_version = 2`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	beforeLocal, err := os.ReadFile(filepath.Join(f.projectDir, ".theora", "lessons", "alpha.pairs.md"))
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runCLI(ctx, []string{"--project", f.projectDir, "--home", f.homeDir}, &stdout, &stderr)
	if code == 0 || !strings.Contains(stderr.String(), "user_version=2") {
		t.Fatalf("expected failure on home user_version=2, got code=%d stderr=%q", code, stderr.String())
	}
	verifyV3OriginalsIntact(t, ctx, f, beforeLocal)
}

func testHomeDBReplaceFailureRollback(t *testing.T) {
	ctx := context.Background()
	f := setupV3Fixture(t)
	beforeLocal, err := os.ReadFile(filepath.Join(f.projectDir, ".theora", "lessons", "alpha.pairs.md"))
	if err != nil {
		t.Fatal(err)
	}
	beforeShared, err := os.ReadFile(filepath.Join(f.homeDir, "lessons", "pairs.md"))
	if err != nil {
		t.Fatal(err)
	}
	homeDB := filepath.Join(f.homeDir, "data", "core.sqlite3")
	// Project DB replacement succeeds first; home DB replacement then fails.
	// Every change — including the already-replaced project DB — must roll back to v3.
	err = convertProjectWith(ctx, f.projectDir, f.homeDir, io.Discard, migrationHooks{
		replaceDB: func(_, target string) error {
			if sameFilePath(target, homeDB) {
				return errors.New("simulated home database file lock")
			}
			return nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "simulated home database file lock") {
		t.Fatalf("expected home DB replace failure, got %v", err)
	}
	verifyV3OriginalsIntact(t, ctx, f, beforeLocal)
	verifyV3AllAssetsRestored(t, f, beforeShared)
	if ver, err := readSQLiteUserVersion(ctx, homeDB); err != nil || ver != 3 {
		t.Fatalf("home DB user_version after rollback = %d (%v); want 3", ver, err)
	}
	// Clean retry after rollback must convert both project DB and home DB.
	if err := convertProject(ctx, f.projectDir, f.homeDir, io.Discard); err != nil {
		t.Fatalf("retry after home DB replace rollback failed: %v", err)
	}
	verifyHomeDBConverted(t, ctx, homeDB)
}

func testHomeFlagValidation(t *testing.T) {
	ctx := context.Background()
	var stdout, stderr bytes.Buffer
	if code := runCLI(ctx, nil, &stdout, &stderr); code != 2 {
		t.Fatalf("no flags exit = %d; want 2", code)
	}
	f := setupV3Fixture(t)
	stdout.Reset()
	stderr.Reset()
	code := runCLI(ctx, []string{"--project", f.projectDir, "--home", filepath.Join(f.projectDir, ".theora")}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), ".theora") {
		t.Fatalf("same-dir guard exit=%d stderr=%q; want error", code, stderr.String())
	}
}
