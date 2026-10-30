package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

type JevSpend struct {
	Key, Kind, Source string
	At                time.Time
	InputTokens       int64
	EstimatedUSD      float64
	CapUSD            float64
}

type JevSpendMonth struct {
	Month        string
	EstimatedUSD float64
	Warning      *JevSpend
}

const jevSpendColumns = "key,kind,at,source,input_tokens,estimated_usd,cap_usd"

func finiteJevUSD(value float64) bool {
	return value >= 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func checkJevSpend(row JevSpend) error {
	if row.Kind != "usage" && row.Kind != "import" {
		return fmt.Errorf("invalid Jev spend kind %q", row.Kind)
	}
	if err := checkJudgeSpend(&JudgeSpend{Key: row.Key, At: row.At, EstimatedUSD: row.EstimatedUSD}); err != nil {
		return err
	}
	if strings.HasPrefix(row.Key, "jev-warning:") || strings.TrimSpace(row.Source) == "" || row.InputTokens < 0 || !finiteJevUSD(row.CapUSD) {
		return fmt.Errorf("Jev spend requires a usage key, source and nonnegative input tokens")
	}
	return nil
}

// The caller supplies the fixed price and source identity; no source DB is opened here.
func (s *Store) RecordJevSpend(ctx context.Context, rows []JevSpend, now time.Time, capUSD float64) (month JevSpendMonth, err error) {
	if now.IsZero() || !finiteJevUSD(capUSD) {
		return month, fmt.Errorf("Jev observation requires time and finite nonnegative cap")
	}
	for _, row := range rows {
		if err := checkJevSpend(row); err != nil {
			return month, err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return month, err
	}
	defer rollback(tx, &err)
	for _, row := range rows {
		if err := putJevSpend(ctx, tx, row); err != nil {
			return JevSpendMonth{}, err
		}
	}
	month, err = jevSpendMonth(ctx, tx, now)
	if err != nil {
		return JevSpendMonth{}, err
	}
	if capUSD > 0 && month.EstimatedUSD >= capUSD*0.9 && month.Warning == nil {
		warning := JevSpend{Key: "jev-warning:" + month.Month, Kind: "warning", At: now.UTC(), EstimatedUSD: month.EstimatedUSD, CapUSD: capUSD}
		if err := insertJevSpend(ctx, tx, warning); err != nil {
			return JevSpendMonth{}, err
		}
		month.Warning = &warning
	}
	if err := tx.Commit(); err != nil {
		return JevSpendMonth{}, err
	}
	return month, nil
}

func putJevSpend(ctx context.Context, tx *sql.Tx, row JevSpend) error {
	old, err := scanJevSpend(tx.QueryRowContext(ctx, "SELECT "+jevSpendColumns+" FROM jev_spend WHERE key=?", row.Key))
	if err != nil {
		return err
	}
	if old == nil {
		return insertJevSpend(ctx, tx, row)
	}
	// Import and usage can describe the same logical call. The cap is policy, not cost data.
	if old.Kind == "warning" || !old.At.Equal(row.At) || old.Source != row.Source || old.InputTokens != row.InputTokens || old.EstimatedUSD != row.EstimatedUSD {
		return fmt.Errorf("Jev spend key %q has different cost data", row.Key)
	}
	return nil
}

func insertJevSpend(ctx context.Context, tx *sql.Tx, row JevSpend) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO jev_spend("+jevSpendColumns+") VALUES(?,?,?,?,?,?,?)",
		row.Key, row.Kind, row.At.UTC().Format(time.RFC3339Nano), row.Source, row.InputTokens, row.EstimatedUSD, row.CapUSD)
	return err
}

// A missing key is nil; callers can retain the first import price without repricing it.
func (s *Store) FindJevSpend(ctx context.Context, key string) (*JevSpend, error) {
	return scanJevSpend(s.db.QueryRowContext(ctx, "SELECT "+jevSpendColumns+" FROM jev_spend WHERE key=?", key))
}

func scanJevSpend(row interface{ Scan(...any) error }) (*JevSpend, error) {
	var spend JevSpend
	var at string
	err := row.Scan(&spend.Key, &spend.Kind, &at, &spend.Source, &spend.InputTokens, &spend.EstimatedUSD, &spend.CapUSD)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	spend.At, err = time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return nil, err
	}
	return &spend, nil
}

// Warnings remain deliverable across UTC months while the UI is not running.
func (s *Store) JevWarnings(ctx context.Context) ([]JevSpend, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+jevSpendColumns+" FROM jev_spend WHERE kind='warning' ORDER BY at,key")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var warnings []JevSpend
	for rows.Next() {
		warning, err := scanJevSpend(rows)
		if err != nil {
			return nil, err
		}
		warnings = append(warnings, *warning)
	}
	return warnings, rows.Err()
}

func (s *Store) JevMonth(ctx context.Context, now time.Time) (month JevSpendMonth, err error) {
	if now.IsZero() {
		return month, fmt.Errorf("Jev month requires observation time")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return month, err
	}
	defer rollback(tx, &err)
	return jevSpendMonth(ctx, tx, now)
}

func jevSpendMonth(ctx context.Context, tx *sql.Tx, now time.Time) (month JevSpendMonth, err error) {
	month.Month = now.UTC().Format("2006-01")
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(estimated_usd),0) FROM jev_spend
 WHERE kind IN ('usage','import') AND substr(at,1,7)=?`, month.Month).Scan(&month.EstimatedUSD)
	if err != nil {
		return JevSpendMonth{}, err
	}
	if !finiteJevUSD(month.EstimatedUSD) {
		return JevSpendMonth{}, fmt.Errorf("nonfinite Jev monthly total")
	}
	month.Warning, err = scanJevSpend(tx.QueryRowContext(ctx, "SELECT "+jevSpendColumns+" FROM jev_spend WHERE key=?", "jev-warning:"+month.Month))
	return month, err
}
