package crew

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const temporaryToolSchema = `
CREATE TABLE IF NOT EXISTS crew_temporary_tools (
 project TEXT NOT NULL, command TEXT NOT NULL, payload BLOB NOT NULL,
 result BLOB NOT NULL, state TEXT NOT NULL, PRIMARY KEY(project,command)
);
CREATE TRIGGER IF NOT EXISTS crew_temporary_tools_result_immutable
 BEFORE UPDATE OF project,command,payload,result ON crew_temporary_tools
 BEGIN SELECT RAISE(ABORT,'immutable temporary Tool result'); END;
CREATE TRIGGER IF NOT EXISTS crew_temporary_tools_no_delete
 BEFORE DELETE ON crew_temporary_tools
 BEGIN SELECT RAISE(ABORT,'retained temporary Tool result'); END;
`

func (r Root) temporaryReplay(ctx context.Context, project ProjectKey, command string, payload Digest, out *TemporaryResult) (found bool, err error) {
	if err = addIdentity(map[string]bool{}, command, true, "temporary command"); err != nil {
		return
	}
	err = r.store.transaction(ctx, func(tx *sql.Tx) error {
		var digest, raw []byte
		e := tx.QueryRowContext(ctx, `SELECT payload,result FROM crew_temporary_tools WHERE project=? AND command=?`, project, command).Scan(&digest, &raw)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		found = true
		if string(digest) != string(payload[:]) {
			return ErrCommandConflict
		}
		return json.Unmarshal(raw, out)
	})
	return
}

func (r Root) saveTemporaryResult(ctx context.Context, payload Digest, out TemporaryResult) error {
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return r.store.transaction(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO crew_temporary_tools VALUES(?,?,?,?,?)`, out.Binding.Project, out.Command, payload[:], raw, out.Status)
		return err
	})
}

func (r Root) temporaryStates(ctx context.Context, project ProjectKey) (out []TemporaryToolState, err error) {
	out = []TemporaryToolState{}
	err = r.store.transaction(ctx, func(tx *sql.Tx) error {
		rows, e := tx.QueryContext(ctx, `SELECT result,state FROM crew_temporary_tools WHERE project=? ORDER BY command`, project)
		if e != nil {
			return e
		}
		for rows.Next() {
			var state TemporaryToolState
			var raw []byte
			if e = rows.Scan(&raw, &state.State); e != nil {
				break
			}
			if e = json.Unmarshal(raw, &state.Result); e != nil {
				break
			}
			out = append(out, state)
		}
		e = errors.Join(e, rows.Err(), rows.Close())
		if e != nil {
			return e
		}
		for i := range out {
			v := &out[i]
			if (v.State == "delegated" || v.State == "granted") && !v.Result.ExpiresAt.After(time.Now()) {
				v.State = "expired"
				if _, e := tx.ExecContext(ctx, `UPDATE crew_temporary_tools SET state='expired' WHERE project=? AND command=?`, project, v.Result.Command); e != nil {
					return e
				}
			}
		}
		return nil
	})
	return
}

// QueryTemporaryTools retains denials and revocations alongside original grant
// receipts. An authenticated lifecycle query closes ended work without backfill.
func (r Root) QueryTemporaryTools(ctx context.Context, project ProjectKey, current func(context.Context, TemporaryBinding) error) ([]TemporaryToolState, error) {
	if r.store == nil {
		return nil, ErrRuntimeUnavailable
	}
	r.store.temporary.Lock()
	defer r.store.temporary.Unlock()
	states, err := r.temporaryStates(ctx, project)
	if err != nil {
		return nil, err
	}
	if current != nil {
		for _, state := range states {
			if state.State != "delegated" && state.State != "granted" {
				continue
			}
			err := current(ctx, state.Result.Binding)
			if errors.Is(err, ErrTemporaryWorkEnded) {
				if err := r.endTemporaryBinding(ctx, state.Result.Binding, "ended"); err != nil {
					return nil, err
				}
			} else if err != nil {
				return nil, err
			}
		}
	}
	return r.temporaryStates(ctx, project)
}

func (r Root) endTemporaryBinding(ctx context.Context, b TemporaryBinding, state string) error {
	states, err := r.temporaryStates(ctx, b.Project)
	if err != nil {
		return err
	}
	return r.store.transaction(ctx, func(tx *sql.Tx) error {
		for _, v := range states {
			if v.Result.Binding != b || (v.State != "granted" && v.State != "delegated") {
				continue
			}
			if _, err := tx.ExecContext(ctx, `UPDATE crew_temporary_tools SET state=? WHERE project=? AND command=?`, state, b.Project, v.Result.Command); err != nil {
				return err
			}
		}
		return nil
	})
}

type RevokeToolCommand struct {
	Project                     ProjectKey
	Command, Delegation, Reason string
}

func (r Root) RevokeTool(ctx context.Context, c RevokeToolCommand) (out TemporaryResult, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	payload, err := temporaryPayload(c)
	if err != nil {
		return out, err
	}
	r.store.temporary.Lock()
	defer r.store.temporary.Unlock()
	if found, e := r.temporaryReplay(ctx, c.Project, c.Command, payload, &out); found || e != nil {
		return out, e
	}
	states, err := r.temporaryStates(ctx, c.Project)
	if err != nil {
		return out, err
	}
	for _, v := range states {
		if v.Result.Kind == "delegation" && v.Result.Delegation == c.Delegation {
			out = v.Result
			out.Command, out.Kind, out.Status, out.Reason = c.Command, "revoke", "revoked", c.Reason
			return out, r.revokeTemporaryResult(ctx, c, payload, out, states)
		}
	}
	return out, sql.ErrNoRows
}

func (r Root) revokeTemporaryResult(ctx context.Context, c RevokeToolCommand, payload Digest, out TemporaryResult, states []TemporaryToolState) error {
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return r.store.transaction(ctx, func(tx *sql.Tx) error {
		for _, v := range states {
			if v.Result.Delegation != c.Delegation || (v.State != "delegated" && v.State != "granted") {
				continue
			}
			if _, err := tx.ExecContext(ctx, `UPDATE crew_temporary_tools SET state='revoked' WHERE project=? AND command=?`, c.Project, v.Result.Command); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO crew_temporary_tools VALUES(?,?,?,?,?)`, c.Project, c.Command, payload[:], raw, out.Status)
		return err
	})
}
