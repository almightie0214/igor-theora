package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
)

// CompletedLoop reads sealed execution evidence without acquiring or resuming a Run.
// A missing or nonterminal loop has no completed result to observe.
func (s *Store) CompletedLoop(ctx context.Context, m RunManifest) (out LoopResult, found bool, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var admission, raw []byte
		var state string
		e := tx.QueryRowContext(ctx, `SELECT r.admission,l.state,l.result FROM studio_runs r JOIN studio_loops l ON l.run_id=r.run_id WHERE r.run_id=? AND r.project=?`, m.ID, m.Admission.Lane.Room.Project).Scan(&admission, &state, &raw)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if state != "terminal" {
			return nil
		}
		if sha256.Sum256(admission) != m.Digest {
			return ErrConflict
		}
		if e = json.Unmarshal(raw, &out); e != nil {
			return e
		}
		if out.Run != m.ID || out.ManifestDigest != m.Digest {
			return ErrConflict
		}
		var digest [32]byte
		if out.Output != nil {
			output, e := json.Marshal(out.Output)
			if e != nil {
				return e
			}
			digest = sha256.Sum256(output)
		}
		if out.OutputDigest != digest {
			return ErrConflict
		}
		found = true
		return nil
	})
	return
}
