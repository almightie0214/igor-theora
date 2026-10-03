package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Normal calls do not fetch quota. A failed call gets one durable provider check
// before the next reservation; unrelated runs do not inherit its exclusion.
func (s *Store) quotaAvailable(ctx context.Context, c SelectionCommand, a AccountSnapshot, now time.Time) error {
	dispatch, observation, err := s.quotaFailure(ctx, c.Run, a.Spec.QuotaGroup)
	if err != nil {
		return err
	}
	if dispatch != "" && observation == nil {
		observed, err := s.ObserveCodex(ctx, a.ID)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return selectionFailure(ErrAccountUnavailable, "quota_observation_required")
		}
		if quotaExhausted(observed.Quota) {
			if err := s.refreshQuotaAccounts(ctx, c, a.ID); err != nil {
				return err
			}
		}
		raw, err := json.Marshal(observed.Quota)
		if err != nil {
			return err
		}
		if err := s.transaction(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO studio_observations(kind,revision,evidence) VALUES('quota_check',?,?)`, dispatch, raw)
			return err
		}); err != nil {
			return err
		}
		now = time.Now()
	}
	// A new failed response during the query needs its own check. This path
	// never loops or retries the model request on the strength of a quota read.
	reason, err := s.quotaStatus(ctx, c.Run, a.Spec.QuotaGroup, now)
	if err != nil || reason == "" {
		return err
	}
	return selectionFailure(ErrAccountUnavailable, reason)
}

func (s *Store) quotaStatus(ctx context.Context, run AgentRunID, group string, now time.Time) (string, error) {
	dispatch, q, err := s.quotaFailure(ctx, run, group)
	if err != nil {
		return "", err
	}
	if dispatch != "" && q == nil {
		return "quota_observation_required", nil
	}
	return s.sharedQuotaStatus(ctx, group, now, dispatch != "")
}

// Confirmed exhaustion is shared only through its provider reset boundary.
// A historical error or a missing reset cannot permanently fence other runs.
func (s *Store) sharedQuotaStatus(ctx context.Context, group string, now time.Time, failed bool) (string, error) {
	var latest QuotaObservation
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT o.evidence FROM studio_observations o
 JOIN studio_http_responses r ON r.dispatch=o.revision AND r.kind='response'
 WHERE o.kind='quota_check' AND json_extract(CAST(r.evidence AS TEXT),'$.Operation.Binding.Route.Group')=?
 UNION ALL SELECT o.evidence FROM studio_observations o WHERE o.kind='quota'
 AND json_extract(CAST(o.evidence AS TEXT),'$.Binding.Grant.Account') IN
 (SELECT DISTINCT id FROM studio_accounts WHERE json_extract(CAST(snapshot AS TEXT),'$.Spec.QuotaGroup')=?)`, group, group)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var q QuotaObservation
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &q); err != nil {
				return err
			}
			if q.ObservedAt.After(latest.ObservedAt) {
				latest = q
			}
		}
		return rows.Err()
	})
	if err != nil {
		return "", err
	}
	status := checkedQuotaStatus(latest, now)
	if status == "quota_unavailable" || status == "quota_reset_required" || failed {
		return status, nil
	}
	return "", nil
}

func quotaExhausted(q QuotaObservation) bool {
	for _, w := range q.Windows {
		if w.UsedPercent != nil && *w.UsedPercent >= 100 {
			return true
		}
	}
	return false
}

// Exhaustion is the refresh event. Reuse the just-read source account and fetch
// every other connected account, including those previously marked exhausted.
func (s *Store) refreshQuotaAccounts(ctx context.Context, c SelectionCommand, source AccountID) error {
	var ids []AccountID
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		ids, err = globalAccountIDs(ctx, tx)
		return err
	})
	if err != nil {
		return err
	}
	for _, id := range ids {
		if id == source {
			continue
		}
		a, err := s.Account(ctx, id)
		if err != nil {
			return err
		}
		if !a.Spec.Active || a.Spec.Auth != AuthReady {
			continue
		}
		if _, err := s.ObserveCodex(ctx, id); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			cause := accountSelectionError(a, selectionFailure(ErrAccountUnavailable, "quota_observation_required"))
			if err := s.persistSelectionFailure(ctx, c, cause); err != nil {
				return err
			}
		}
	}
	return nil
}

// A later actual response supersedes the previous attempt. Unsent refusals do
// not erase the failed call, and a failed call in another run is only history.
func (s *Store) quotaFailure(ctx context.Context, run AgentRunID, group string) (dispatch string, observation *QuotaObservation, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT r.evidence FROM studio_http_intents i
 JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response'
 WHERE json_extract(i.owner,'$.Studio.AgentRun')=? AND json_extract(CAST(r.evidence AS TEXT),'$.Operation.Binding.Route.Group')=?
 AND COALESCE(json_extract(CAST(r.evidence AS TEXT),'$.OAuth.NoDispatch'),0)=0
 AND json_extract(CAST(r.evidence AS TEXT),'$.Status')>0 ORDER BY i.rowid DESC LIMIT 1`, run, group).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var response DispatchEvidence
		if err := json.Unmarshal(raw, &response); err != nil {
			return err
		}
		if !quotaDispatch(response) {
			return nil
		}
		dispatch = response.Dispatch
		err = tx.QueryRowContext(ctx, `SELECT evidence FROM studio_observations WHERE kind='quota_check' AND revision=?`, dispatch).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		observation = new(QuotaObservation)
		return json.Unmarshal(raw, observation)
	})
	return
}

func checkedQuotaStatus(q QuotaObservation, now time.Time) string {
	if q.ObservedAt.IsZero() || q.ObservedAt.After(now) || len(q.Windows) == 0 {
		return "quota_observation_required"
	}
	unknown, resetUnknown := false, false
	for _, w := range q.Windows {
		if w.UsedPercent == nil {
			unknown = true
			continue
		}
		if *w.UsedPercent >= 100 {
			if w.ResetAt.IsZero() || !w.ResetAt.After(q.ObservedAt) {
				resetUnknown = true
				continue
			}
			if now.Before(w.ResetAt) {
				return "quota_unavailable"
			}
		}
	}
	if resetUnknown {
		return "quota_reset_required"
	}
	if unknown {
		return "quota_observation_required"
	}
	return ""
}
