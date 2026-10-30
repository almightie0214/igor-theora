package store

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestJevSpend(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"ReopenAndKeys", spendReopenAndKeys},
		{"UTCAndWarnings", spendUTCAndWarnings},
		{"Invalid", spendInvalid},
		{"ConcurrentWriters", spendConcurrentWriters},
		{"Rollback", spendRollback},
		{"CommitFailure", spendCommitFailure},
		{"AuditIdentity", spendAuditIdentity},
		{"WarningReadOnly", spendWarningReadOnly},
		{"WarningReadErrors", spendWarningReadErrors},
	} {
		t.Run(tc.name, tc.run)
	}
}

func spendWarningReadOnly(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "home.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if rows, err := s.JevWarnings(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("empty warnings = %+v, %v", rows, err)
	}
	first := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)
	var want []JevSpend
	for _, month := range []int{1, 0} {
		row := spendRow(fmt.Sprintf("month-%d", month), 4.75)
		row.At = first.AddDate(0, month, 0)
		got, err := s.RecordJevSpend(ctx, []JevSpend{row}, row.At, 5)
		if err != nil || got.Warning == nil {
			t.Fatalf("record warning = %+v, %v", got, err)
		}
		want = append([]JevSpend{*got.Warning}, want...)
	}
	unobserved := spendRow("unobserved", 7)
	unobserved.At = first.AddDate(0, 2, 0)
	if _, err := s.RecordJevSpend(ctx, []JevSpend{unobserved}, unobserved.At, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	read, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	for range 2 {
		got, err := read.JevWarnings(ctx)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("durable warning snapshots = %+v, want %+v, %v", got, want, err)
		}
		var count int
		if err := read.db.QueryRow("SELECT COUNT(*) FROM jev_spend").Scan(&count); err != nil || count != 5 {
			t.Fatalf("warning read changed ledger = %d, %v", count, err)
		}
	}
}

func spendWarningReadErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		sql  string
	}{
		{"missing table", "DROP TABLE jev_spend"},
		{"invalid timestamp", `INSERT INTO jev_spend VALUES('jev-warning:2026-01','warning','2026-01-invalid','',0,4.5,5)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStore(t)
			if _, err := s.db.Exec(tc.sql); err != nil {
				t.Fatal(err)
			}
			if rows, err := s.JevWarnings(context.Background()); err == nil || len(rows) != 0 {
				t.Fatalf("warning read hid error = %+v, %v", rows, err)
			}
		})
	}
	s := newStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.JevWarnings(ctx); err == nil {
		t.Fatal("warning read ignored cancellation")
	}
}

func spendRow(key string, usd float64) JevSpend {
	return JevSpend{Key: key, Kind: "usage", Source: "typesafe", At: auditUsage().Spend.At,
		InputTokens: 17, EstimatedUSD: usd, CapUSD: 5}
}

func spendReopenAndKeys(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "home.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	row := spendRow("one", 1.25)
	if _, err := s.RecordJevSpend(ctx, []JevSpend{row}, row.At, 5); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	duplicate := row
	duplicate.Kind, duplicate.CapUSD = "import", 10
	duplicate.At = row.At.In(time.FixedZone("offset", 3600))
	got, err := s.RecordJevSpend(ctx, []JevSpend{duplicate}, row.At, 10)
	if err != nil || got.EstimatedUSD != 1.25 {
		t.Fatalf("duplicate = %+v, %v", got, err)
	}
	saved, err := s.FindJevSpend(ctx, row.Key)
	if err != nil || !reflect.DeepEqual(saved, &row) {
		t.Fatalf("first data changed: %+v, %v", saved, err)
	}
	spendKeyConflicts(t, s, row)
	other := row
	other.Key = "two"
	if _, err := s.RecordJevSpend(ctx, []JevSpend{other}, row.At, 5); err != nil {
		t.Fatal(err)
	}
	spendReadOnlyTotal(t, path, row.At)
}

func spendKeyConflicts(t *testing.T, s *Store, row JevSpend) {
	ctx := context.Background()
	for _, change := range []func(*JevSpend){
		func(r *JevSpend) { r.Source = "another" },
		func(r *JevSpend) { r.At = r.At.Add(time.Nanosecond) },
		func(r *JevSpend) { r.InputTokens++ },
		func(r *JevSpend) { r.EstimatedUSD++ },
	} {
		bad := row
		change(&bad)
		if _, err := s.RecordJevSpend(ctx, []JevSpend{bad}, row.At, 5); err == nil {
			t.Fatalf("accepted key conflict: %+v", bad)
		}
	}
}

func spendReadOnlyTotal(t *testing.T, path string, at time.Time) {
	ctx := context.Background()
	read, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	month, err := read.JevMonth(ctx, at)
	if err != nil || month.EstimatedUSD != 2.5 || month.Warning != nil {
		t.Fatalf("durable total = %+v, %v", month, err)
	}
	if missing, err := read.FindJevSpend(ctx, "missing"); err != nil || missing != nil {
		t.Fatalf("missing key = %+v, %v", missing, err)
	}
}

func spendUTCAndWarnings(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 1, 0, 30, 0, 0, time.FixedZone("east", 3600))
	row := spendRow("below", 4.499)
	row.At = now
	month, err := s.RecordJevSpend(ctx, []JevSpend{row}, now, 5)
	if err != nil || month.Month != "2026-10" || month.Warning != nil {
		t.Fatalf("below threshold = %+v, %v", month, err)
	}
	row.Key, row.EstimatedUSD = "threshold", 0.001
	month, err = s.RecordJevSpend(ctx, []JevSpend{row}, now, 5)
	if err != nil || month.EstimatedUSD != 4.5 || month.Warning == nil {
		t.Fatalf("90 percent = %+v, %v", month, err)
	}
	warning := *month.Warning
	if warning.Key != "jev-warning:2026-10" || warning.CapUSD != 5 || warning.EstimatedUSD != 4.5 || !warning.At.Equal(now) {
		t.Fatalf("warning snapshot = %+v", warning)
	}
	spendWarningChanges(t, s, now, warning)
	spendNextMonth(t, s)
}

func spendWarningChanges(t *testing.T, s *Store, now time.Time, warning JevSpend) {
	ctx := context.Background()
	for _, capUSD := range []float64{1, 0, 10} {
		month, err := s.RecordJevSpend(ctx, nil, now.Add(time.Minute), capUSD)
		if err != nil || !reflect.DeepEqual(month.Warning, &warning) || month.EstimatedUSD != 4.5 {
			t.Fatalf("changed cap %g = %+v, %v", capUSD, month, err)
		}
	}
}

func spendNextMonth(t *testing.T, s *Store) {
	ctx := context.Background()
	next := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	row := spendRow("next", 1)
	row.At = next
	month, err := s.RecordJevSpend(ctx, []JevSpend{row}, next, 0)
	if err != nil || month.Month != "2026-11" || month.EstimatedUSD != 1 || month.Warning != nil {
		t.Fatalf("unlimited next month = %+v, %v", month, err)
	}
	month, err = s.RecordJevSpend(ctx, nil, next, 1)
	if err != nil || month.Warning == nil || month.Warning.Key != "jev-warning:2026-11" {
		t.Fatalf("lower cap observation = %+v, %v", month, err)
	}
	month, err = s.JevMonth(ctx, next.AddDate(0, 1, 0))
	if err != nil || month.EstimatedUSD != 0 || month.Warning != nil {
		t.Fatalf("empty month = %+v, %v", month, err)
	}
}

func spendInvalid(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	row := spendRow("valid", 0)
	for _, change := range []func(*JevSpend){
		func(r *JevSpend) { r.Kind = "invalid" },
		func(r *JevSpend) { r.Kind = "warning" },
		func(r *JevSpend) { r.Key = " " },
		func(r *JevSpend) { r.Key = "jev-warning:2026-10" },
		func(r *JevSpend) { r.Source = "" },
		func(r *JevSpend) { r.At = time.Time{} },
		func(r *JevSpend) { r.InputTokens = -1 },
	} {
		bad := row
		change(&bad)
		if _, err := s.RecordJevSpend(ctx, []JevSpend{row, bad}, row.At, 5); err == nil {
			t.Fatalf("accepted invalid row: %+v", bad)
		}
	}
	for _, value := range []float64{-1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		bad := row
		bad.EstimatedUSD = value
		if _, err := s.RecordJevSpend(ctx, []JevSpend{bad}, row.At, 5); err == nil {
			t.Fatalf("accepted cost %g", value)
		}
		bad = row
		bad.CapUSD = value
		if _, err := s.RecordJevSpend(ctx, []JevSpend{bad}, row.At, 5); err == nil {
			t.Fatalf("accepted row cap %g", value)
		}
		if _, err := s.RecordJevSpend(ctx, []JevSpend{row}, row.At, value); err == nil {
			t.Fatalf("accepted observation cap %g", value)
		}
	}
	if _, err := s.RecordJevSpend(ctx, nil, time.Time{}, 5); err == nil {
		t.Fatal("accepted absent observation time")
	}
	month, err := s.JevMonth(ctx, row.At)
	if err != nil || month.EstimatedUSD != 0 {
		t.Fatalf("invalid writes changed total: %+v, %v", month, err)
	}
	if found, err := s.FindJevSpend(ctx, row.Key); err != nil || found != nil {
		t.Fatalf("invalid batch left a row: %+v, %v", found, err)
	}
	month, err = s.RecordJevSpend(ctx, []JevSpend{row}, row.At, 5)
	if err != nil || month.Warning != nil {
		t.Fatalf("zero cost = %+v, %v", month, err)
	}
}

func spendConcurrentWriters(t *testing.T) {
	deadline, ok := t.Deadline()
	if !ok {
		t.Fatal("test deadline required")
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	path := filepath.Join(t.TempDir(), "home.sqlite3")
	stores := make([]*Store, 2)
	for i := range stores {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		stores[i] = s
	}
	start, result := make(chan struct{}), make(chan error, 2)
	for i, s := range stores {
		go func() {
			<-start
			shared := spendRow("shared", 0.25)
			unique := spendRow(fmt.Sprintf("writer-%d", i), 0.5)
			_, err := s.RecordJevSpend(ctx, []JevSpend{shared, unique}, shared.At, 1)
			result <- err
		}()
	}
	close(start)
	for range stores {
		if err := <-result; err != nil {
			t.Error(err)
		}
	}
	for _, s := range stores {
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	spendConcurrentTotal(t, s, ctx)
}

func spendConcurrentTotal(t *testing.T, s *Store, ctx context.Context) {
	month, err := s.JevMonth(ctx, spendRow("", 0).At)
	if err != nil || month.EstimatedUSD != 1.25 || month.Warning == nil || month.Warning.EstimatedUSD != 1.25 {
		t.Fatalf("concurrent durable month = %+v, %v", month, err)
	}
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM jev_spend WHERE kind='warning'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("warning count = %d, %v", count, err)
	}
}

func spendRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "home.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	seed := spendRow("seed", 0.25)
	if _, err := s.RecordJevSpend(ctx, []JevSpend{seed}, seed.At, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER deny_warning BEFORE INSERT ON jev_spend
 WHEN NEW.kind='warning' BEGIN SELECT RAISE(ABORT,'warning write failed'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordJevSpend(ctx, []JevSpend{spendRow("failed", 1)}, seed.At, 1); err == nil {
		t.Fatal("warning failure ignored")
	}
	bad := seed
	bad.EstimatedUSD++
	if _, err := s.RecordJevSpend(ctx, []JevSpend{spendRow("before-conflict", 0.1), bad}, seed.At, 1); err == nil {
		t.Fatal("batch conflict ignored")
	}
	if _, err := s.RecordJevSpend(ctx, []JevSpend{spendRow("huge-a", math.MaxFloat64), spendRow("huge-b", math.MaxFloat64)}, seed.At, 0); err == nil {
		t.Fatal("nonfinite total accepted")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	spendAfterRollback(t, s, seed)
}

func spendAfterRollback(t *testing.T, s *Store, seed JevSpend) {
	ctx := context.Background()
	month, err := s.JevMonth(ctx, seed.At)
	var count int
	if err != nil || month.EstimatedUSD != 0.25 || month.Warning != nil {
		t.Fatalf("rollback durable month = %+v, %v", month, err)
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM jev_spend").Scan(&count); err != nil || count != 1 {
		t.Fatalf("partial writes persisted: %d, %v", count, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER deny_warning"); err != nil {
		t.Fatal(err)
	}
	month, err = s.RecordJevSpend(ctx, []JevSpend{spendRow("failed", 1)}, seed.At, 1)
	if err != nil || month.EstimatedUSD != 1.25 || month.Warning == nil {
		t.Fatalf("retry = %+v, %v", month, err)
	}
}

func spendCommitFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "home.sqlite3")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	row := spendRow("commit-failed", 5)
	if _, err := s.db.Exec(`CREATE TABLE spend_commit_check (
 key TEXT REFERENCES jev_spend(key) DEFERRABLE INITIALLY DEFERRED);
 CREATE TRIGGER reject_spend_commit AFTER INSERT ON jev_spend WHEN NEW.kind='warning'
 BEGIN INSERT INTO spend_commit_check VALUES('absent-key'); END`); err != nil {
		t.Fatal(err)
	}
	if month, err := s.RecordJevSpend(ctx, []JevSpend{row}, row.At, 5); err == nil || !strings.Contains(err.Error(), "FOREIGN KEY constraint failed") || !reflect.DeepEqual(month, JevSpendMonth{}) {
		t.Fatalf("failed commit reported success: %+v, %v", month, err)
	}
	if month, err := s.JevMonth(ctx, row.At); err != nil || month.EstimatedUSD != 0 || month.Warning != nil {
		t.Fatalf("failed commit left live transaction data: %+v, %v", month, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, table := range []string{"jev_spend", "spend_commit_check"} {
		var count int
		if err := s.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("failed commit left %s rows: %d, %v", table, count, err)
		}
	}
}

func spendAuditIdentity(t *testing.T) {
	for _, auditFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("audit_first=%t", auditFirst), func(t *testing.T) {
			spendAuditOrder(t, auditFirst)
		})
	}
}

func spendAuditOrder(t *testing.T, auditFirst bool) {
	ctx := context.Background()
	home := filepath.Join(t.TempDir(), "home.sqlite3")
	s, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	path := filepath.Join(t.TempDir(), "project.sqlite3")
	project, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer project.Close()
	u := auditUsage()
	u.Spend.At = u.Spend.At.Add(123456789 * time.Nanosecond)
	linked := spendRow(u.Spend.Key, u.Spend.EstimatedUSD)
	linked.At = u.Spend.At
	if !auditFirst {
		if _, err := s.RecordJevSpend(ctx, []JevSpend{linked}, linked.At, 5); err != nil {
			t.Fatal(err)
		}
	}
	for _, usage := range []JudgeUsage{u, {At: linked.At, Purpose: "memory", Model: "jev", InputTokens: 20}} {
		if err := project.AddJudgeUsage(ctx, usage); err != nil {
			t.Fatal(err)
		}
	}
	if err := project.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	audit, err := ReadJudgeAudit(ctx, path)
	if err != nil || len(audit) != 2 {
		t.Fatalf("audit = %+v, %v", audit, err)
	}
	imported := JevSpend{Key: fmt.Sprintf("%s:%d", path, audit[1].ID), Kind: "import", Source: path,
		At: audit[1].At, InputTokens: audit[1].InputTokens, EstimatedUSD: 0.5}
	fromAudit := linked
	fromAudit.At, fromAudit.EstimatedUSD = audit[0].Spend.At, audit[0].Spend.EstimatedUSD
	spendAuditTotals(t, home, linked, fromAudit, imported)
}

func spendAuditTotals(t *testing.T, home string, linked, fromAudit, imported JevSpend) {
	ctx := context.Background()
	for range 2 {
		s, err := Open(home)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		for _, rows := range [][]JevSpend{{imported, fromAudit}, {linked}} {
			month, err := s.RecordJevSpend(ctx, rows, linked.At, 5)
			if err != nil || month.EstimatedUSD != 0.625 {
				t.Fatalf("audit double counted or used audit at: %+v, %v", month, err)
			}
		}
		first, err := s.FindJevSpend(ctx, imported.Key)
		if err != nil || first == nil || first.EstimatedUSD != 0.5 || first.Kind != "import" {
			t.Fatalf("fixed import = %+v, %v", first, err)
		}
		bad := imported
		bad.EstimatedUSD = 1
		if _, err := s.RecordJevSpend(ctx, []JevSpend{bad}, linked.At, 5); err == nil {
			t.Fatal("repriced imported row")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
