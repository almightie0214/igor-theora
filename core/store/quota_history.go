package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

type QuotaObservation struct {
	Seq         int64         `json:"seq"`
	AccountKey  string        `json:"account_key"`
	At          time.Time     `json:"at"`
	Kind        string        `json:"kind"`
	Windows     []QuotaWindow `json:"windows"`
	Plan        string        `json:"plan"`
	Credits     string        `json:"credits"`
	CreditState string        `json:"credit_state"`
	Error       string        `json:"error"`
}

type QuotaHistory struct {
	HistoryAvailable bool               `json:"history_available"`
	CollectedSince   *time.Time         `json:"collected_since"`
	Observations     []QuotaObservation `json:"observations"`
}

func appendQuotaObservation(ctx context.Context, tx *sql.Tx, account, kind string, q Quota, at time.Time) error {
	windows, err := quotaJSON(q)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO quota_observations(account_key,at,kind,windows,plan,credits,credit_state,error)
 VALUES(?,?,?,?,?,?,?,?)`, account, timestamp(at), kind, string(windows), q.Plan, q.Credits, q.CreditState, q.Error)
	return err
}

// Zero time bounds are unbounded; an empty account selects all accounts.
func (s *Store) QuotaHistory(ctx context.Context, account string, from, to time.Time) (result QuotaHistory, err error) {
	result.Observations = []QuotaObservation{}
	if !from.IsZero() && !to.IsZero() && !from.Before(to) {
		return result, fmt.Errorf("quota history: from must be before to")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, err
	}
	defer rollback(tx, &err)
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='quota_observations')`).Scan(&result.HistoryAvailable); err != nil {
		return result, err
	}
	if !result.HistoryAvailable {
		return result, tx.Commit()
	}
	var since sql.NullString
	if err = tx.QueryRowContext(ctx, `SELECT MIN(at) FROM quota_observations WHERE (?='' OR account_key=?)`, account, account).Scan(&since); err != nil {
		return result, err
	}
	if since.Valid {
		at, parseErr := time.Parse(time.RFC3339, since.String)
		if parseErr != nil {
			return result, parseErr
		}
		result.CollectedSince = &at
	}
	query := `SELECT seq,account_key,at,kind,windows,plan,credits,credit_state,error FROM quota_observations WHERE (?='' OR account_key=?)`
	args := []any{account, account}
	if !from.IsZero() {
		query += " AND at>=?"
		args = append(args, quotaHistoryBound(from))
	}
	if !to.IsZero() {
		query += " AND at<?"
		args = append(args, quotaHistoryBound(to))
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY at,seq", args...)
	if err != nil {
		return result, err
	}
	result.Observations, err = scanQuotaObservations(rows)
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}

// Stored instants are whole seconds, so both >= and < bounds use the next
// whole second when fractional: this preserves comparison with the original bound.
func quotaHistoryBound(at time.Time) string {
	if part := at.Nanosecond(); part != 0 {
		at = at.Add(time.Second - time.Duration(part))
	}
	return timestamp(at)
}

func scanQuotaObservations(rows *sql.Rows) ([]QuotaObservation, error) {
	defer rows.Close()
	result := []QuotaObservation{}
	for rows.Next() {
		var q QuotaObservation
		var at, windows string
		if err := rows.Scan(&q.Seq, &q.AccountKey, &at, &q.Kind, &windows, &q.Plan, &q.Credits, &q.CreditState, &q.Error); err != nil {
			return nil, err
		}
		var err error
		if q.At, err = time.Parse(time.RFC3339, at); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(windows), &q.Windows); err != nil {
			return nil, err
		}
		result = append(result, q)
	}
	return result, rows.Err()
}
