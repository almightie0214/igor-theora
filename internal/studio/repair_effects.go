package studio

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
)

func (s *Store) repairEffectsSettled(ctx context.Context, m RunManifest) (bool, error) {
	for cursor := ""; ; {
		effects, err := s.ToolEffects(ctx, m.Admission.Lane, m.ID, cursor, 100)
		if err != nil {
			return false, err
		}
		for _, effect := range effects {
			if effect.Status == ToolEffectUnknown {
				return false, nil
			}
		}
		if len(effects) < 100 {
			break
		}
		cursor = effects[len(effects)-1].Dispatch
	}
	settled := false
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var e error
		settled, e = repairHTTPSettled(ctx, tx, m)
		return e
	})
	return settled, err
}

func repairHTTPSettled(ctx context.Context, tx *sql.Tx, m RunManifest) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT i.dispatch,r.evidence,r.digest FROM studio_http_intents i LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE json_extract(i.owner,'$.Studio.AgentRun')=? ORDER BY i.dispatch`, m.ID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var raw, digest []byte
		if err = rows.Scan(&id, &raw, &digest); err != nil {
			return false, err
		}
		item := SelectionObservation{Dispatch: id, Effect: "unknown"}
		if len(raw) > 0 {
			effect, err := repairResponseEffect(raw, digest, m, id)
			if err != nil {
				return false, err
			}
			item.Effect = effect
		}
		if err = applyCallConfirmations(ctx, tx, &item); err != nil {
			return false, err
		}
		if item.Effect != "ended" && item.Effect != "not_dispatched" {
			return false, nil
		}
	}
	return true, rows.Err()
}

func repairResponseEffect(raw, digest []byte, m RunManifest, id string) (string, error) {
	if !bytes.Equal(digest, responseDigest(raw)) {
		return "", ErrConflict
	}
	var out DispatchEvidence
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	if out.Dispatch != id || out.Operation.Binding.Project != m.Admission.Lane.Room.Project || out.Operation.Binding.AgentRun != string(m.ID) {
		return "", ErrConflict
	}
	if out.Invocation == nil {
		return "unknown", nil
	}
	if out.Invocation.NoDispatch {
		return "not_dispatched", nil
	}
	if out.Invocation.Result.Terminal.Effect == "ended" {
		return "ended", nil
	}
	return "unknown", nil
}
