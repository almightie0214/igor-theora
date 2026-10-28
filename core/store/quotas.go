package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// A provider observation, independent of the network client package. CreditState is "usable", "none", or "" before any source stated it.
type Quota struct {
	Provider    string        `json:"provider"`
	Plan        string        `json:"plan"`
	Credits     string        `json:"credits"`
	CreditState string        `json:"credit_state"`
	Windows     []QuotaWindow `json:"windows"`
	ObservedAt  time.Time     `json:"observed_at"`
	Error       string        `json:"error"`
	ErrorAt     time.Time     `json:"error_at"`
}

type QuotaWindow struct {
	Label       string    `json:"label"`
	UsedPercent float64   `json:"used_percent"`
	ResetsAt    time.Time `json:"resets_at"`
	Severity    string    `json:"severity"`
}

func quotaJSON(q Quota) ([]byte, error) {
	if q.Windows == nil {
		q.Windows = []QuotaWindow{}
	}
	return json.Marshal(q.Windows)
}

// An empty credit state keeps the stored one: a source without the field says nothing about credits.
func (s *Store) SaveQuota(ctx context.Context, provider string, q Quota, at time.Time) (err error) {
	windows, err := quotaJSON(q)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	_, err = tx.ExecContext(ctx, `INSERT INTO quotas(provider,observed_at,plan,credits,windows,credit_state) VALUES(?,?,?,?,?,?)
 ON CONFLICT(provider) DO UPDATE SET observed_at=excluded.observed_at,plan=excluded.plan,
 credits=excluded.credits,windows=excluded.windows,error='',error_at=NULL,
 credit_state=CASE WHEN excluded.credit_state='' THEN quotas.credit_state ELSE excluded.credit_state END`,
		provider, timestamp(at), q.Plan, q.Credits, string(windows), q.CreditState)
	if err != nil {
		return err
	}
	// Only the incoming fields are direct observations, including an empty replacement.
	q.Error = ""
	if err = appendQuotaObservation(ctx, tx, provider, "replace", q, at); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SaveQuotaError(ctx context.Context, provider, msg string, at time.Time) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx, &err)
	_, err = tx.ExecContext(ctx, `INSERT INTO quotas(provider,error,error_at) VALUES(?,?,?)
 ON CONFLICT(provider) DO UPDATE SET error=excluded.error,error_at=excluded.error_at`, provider, msg, timestamp(at))
	if err != nil {
		return err
	}
	if err = appendQuotaObservation(ctx, tx, provider, "error", Quota{Error: msg}, at); err != nil {
		return err
	}
	return tx.Commit()
}

func mergeWindows(current, incoming []QuotaWindow) ([]QuotaWindow, bool) {
	changed := false
	for _, next := range incoming {
		index := -1
		for i, old := range current {
			if old.Label == next.Label {
				index = i
				break
			}
		}
		if index < 0 {
			current = append(current, next)
			changed = true
			continue
		}
		old := current[index]
		if old.UsedPercent != next.UsedPercent || !old.ResetsAt.Equal(next.ResetsAt) || old.Severity != next.Severity {
			current[index] = next
			changed = true
		}
	}
	return current, changed
}

func mergeQuotaFields(old *Quota, q Quota) (changed bool) {
	old.Windows, changed = mergeWindows(old.Windows, q.Windows)
	for _, field := range []struct {
		to   *string
		from string
	}{{&old.Plan, q.Plan}, {&old.Credits, q.Credits}, {&old.CreditState, q.CreditState}} {
		if field.from != "" && field.from != *field.to {
			*field.to = field.from
			changed = true
		}
	}
	return changed
}

func (s *Store) MergeQuota(ctx context.Context, provider string, q Quota, at time.Time) (changed bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer rollback(tx, &err)
	if len(q.Windows) == 0 && q.Plan == "" && q.Credits == "" && q.CreditState == "" {
		return false, nil
	}
	q.Error = ""
	if err = appendQuotaObservation(ctx, tx, provider, "merge", q, at); err != nil {
		return false, err
	}
	var old Quota
	var windows string
	err = tx.QueryRowContext(ctx, "SELECT plan,credits,windows,credit_state FROM quotas WHERE provider=?", provider).Scan(&old.Plan, &old.Credits, &windows, &old.CreditState)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if err == nil {
		if err = json.Unmarshal([]byte(windows), &old.Windows); err != nil {
			return false, err
		}
	}
	changed = mergeQuotaFields(&old, q)
	if !changed {
		return false, tx.Commit()
	}
	data, err := quotaJSON(old)
	if err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO quotas(provider,observed_at,plan,credits,windows,credit_state) VALUES(?,?,?,?,?,?)
 ON CONFLICT(provider) DO UPDATE SET observed_at=excluded.observed_at,plan=excluded.plan,
 credits=excluded.credits,windows=excluded.windows,credit_state=excluded.credit_state`, provider, timestamp(at), old.Plan, old.Credits, string(data), old.CreditState)
	if err != nil {
		return false, err
	}
	err = tx.Commit()
	return err == nil, err
}

func (s *Store) Quotas(ctx context.Context) ([]Quota, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT provider,observed_at,plan,credits,windows,error,error_at,credit_state FROM quotas ORDER BY provider")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Quota{}
	for rows.Next() {
		var q Quota
		var observed, failed sql.NullString
		var windows string
		if err := rows.Scan(&q.Provider, &observed, &q.Plan, &q.Credits, &windows, &q.Error, &failed, &q.CreditState); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(windows), &q.Windows); err != nil {
			return nil, err
		}
		if observed.Valid {
			if q.ObservedAt, err = time.Parse(time.RFC3339, observed.String); err != nil {
				return nil, err
			}
		}
		if failed.Valid {
			if q.ErrorAt, err = time.Parse(time.RFC3339, failed.String); err != nil {
				return nil, err
			}
		}
		result = append(result, q)
	}
	return result, rows.Err()
}
