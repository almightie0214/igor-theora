package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Quota is a provider observation, independent of the network client package.
type Quota struct {
	Provider   string        `json:"provider"`
	Plan       string        `json:"plan"`
	Credits    string        `json:"credits"`
	Windows    []QuotaWindow `json:"windows"`
	ObservedAt time.Time     `json:"observed_at"`
	Error      string        `json:"error"`
	ErrorAt    time.Time     `json:"error_at"`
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

func (s *Store) SaveQuota(ctx context.Context, provider string, q Quota, at time.Time) error {
	windows, err := quotaJSON(q)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO quotas(provider,observed_at,plan,credits,windows) VALUES(?,?,?,?,?)
 ON CONFLICT(provider) DO UPDATE SET observed_at=excluded.observed_at,plan=excluded.plan,
 credits=excluded.credits,windows=excluded.windows,error='',error_at=NULL`, provider, timestamp(at), q.Plan, q.Credits, string(windows))
	return err
}

func (s *Store) SaveQuotaError(ctx context.Context, provider, msg string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO quotas(provider,error,error_at) VALUES(?,?,?)
 ON CONFLICT(provider) DO UPDATE SET error=excluded.error,error_at=excluded.error_at`, provider, msg, timestamp(at))
	return err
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

func (s *Store) MergeQuota(ctx context.Context, provider string, q Quota, at time.Time) (changed bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer rollback(tx, &err)
	var old Quota
	var windows string
	err = tx.QueryRowContext(ctx, "SELECT plan,credits,windows FROM quotas WHERE provider=?", provider).Scan(&old.Plan, &old.Credits, &windows)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if err == nil {
		if err = json.Unmarshal([]byte(windows), &old.Windows); err != nil {
			return false, err
		}
	}
	old.Windows, changed = mergeWindows(old.Windows, q.Windows)
	if q.Plan != "" && q.Plan != old.Plan {
		old.Plan = q.Plan
		changed = true
	}
	if q.Credits != "" && q.Credits != old.Credits {
		old.Credits = q.Credits
		changed = true
	}
	if !changed {
		return false, nil
	}
	data, err := quotaJSON(old)
	if err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO quotas(provider,observed_at,plan,credits,windows) VALUES(?,?,?,?,?)
 ON CONFLICT(provider) DO UPDATE SET observed_at=excluded.observed_at,plan=excluded.plan,
 credits=excluded.credits,windows=excluded.windows`, provider, timestamp(at), old.Plan, old.Credits, string(data))
	if err != nil {
		return false, err
	}
	err = tx.Commit()
	return err == nil, err
}

func (s *Store) Quotas(ctx context.Context) ([]Quota, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT provider,observed_at,plan,credits,windows,error,error_at FROM quotas ORDER BY provider")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Quota{}
	for rows.Next() {
		var q Quota
		var observed, failed sql.NullString
		var windows string
		if err := rows.Scan(&q.Provider, &observed, &q.Plan, &q.Credits, &windows, &q.Error, &failed); err != nil {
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
