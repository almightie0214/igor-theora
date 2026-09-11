package flow

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// RegisterCallWait preserves a nonterminal NodeRun while Studio holds its exact
// continuation. A restart may transfer the claim, never invent a replacement Run.
func (r Root) RegisterCallWait(ctx context.Context, q ExecutionRequest, agent string) error {
	if r.store == nil || !validCallText(agent) {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return err
		}
		binding := ReserveCallCommand{Project: q.Project, RunID: q.RunID, ClaimToken: q.ClaimToken, Epoch: q.Epoch}
		if err := r.store.validateCallOrigin(ctx, tx, binding); err != nil {
			return err
		}
		var previous string
		err := tx.QueryRowContext(ctx, `SELECT agent_run FROM flow_run_call_waits WHERE project=? AND run_id=?`, q.Project, q.RunID).Scan(&previous)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if previous != "" && previous != agent {
			return ErrStaleRun
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO flow_run_call_waits VALUES(?,?,?,?,'waiting') ON CONFLICT(project,run_id) DO UPDATE SET state='waiting',request=excluded.request`, q.Project, q.RunID, agent, canonicalJSON(q))
		return err
	})
}

// Transfer only an expired owner at the existing Project claim boundary. Original
// policy, inputs, Node identity, resources and budget provenance remain intact.
func prepareWaitingCallClaim(ctx context.Context, tx *sql.Tx, c ClaimCommand, scope ExecutionScopeReceipt, rt *runtimeState) (ExecutionRequest, bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT w.request,w.agent_run FROM flow_run_call_waits w JOIN flow_runs r ON r.project=w.project AND r.id=w.run_id WHERE w.project=? AND r.state='running' ORDER BY w.run_id`, c.Project)
	if err != nil {
		return ExecutionRequest{}, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var agent string
		if err := rows.Scan(&raw, &agent); err != nil {
			return ExecutionRequest{}, false, err
		}
		var q ExecutionRequest
		if err := json.Unmarshal(raw, &q); err != nil {
			return q, false, err
		}
		if q.Epoch == rt.epoch && rt.policy.Now().Before(rt.deadlines[q.RunID]) {
			continue
		}
		if !slices.Contains(scope.Members, ScopeTaskRef{Goal: q.Goal, Task: q.Task}) {
			continue
		}
		var entropy [32]byte
		if _, err := rand.Read(entropy[:]); err != nil {
			return q, false, err
		}
		q.ResumeAgentRun, q.Epoch, q.ClaimToken = agent, rt.epoch, hex.EncodeToString(entropy[:])
		return q, true, nil
	}
	return ExecutionRequest{}, false, rows.Err()
}
func persistWaitingCallClaim(ctx context.Context, tx *sql.Tx, q ExecutionRequest, p RuntimePolicy, now time.Time) error {
	result, err := tx.ExecContext(ctx, `UPDATE flow_runs SET epoch=?,claim_token=? WHERE project=? AND id=? AND state='running' AND EXISTS(SELECT 1 FROM flow_run_call_waits WHERE project=? AND run_id=? AND agent_run=?)`, q.Epoch, q.ClaimToken, q.Project, q.RunID, q.Project, q.RunID, q.ResumeAgentRun)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrStaleRun
	}
	if _, err = tx.ExecContext(ctx, `UPDATE flow_slots SET epoch=?,claim_token=?,lease_duration_ns=?,lease_observed_utc=? WHERE project=? AND run_id=? AND state='active'`, q.Epoch, q.ClaimToken, int64(p.LeaseDuration), now.UTC().Format(time.RFC3339Nano), q.Project, q.RunID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE flow_run_call_waits SET state='executing',request=? WHERE project=? AND run_id=?`, canonicalJSON(q), q.Project, q.RunID)
	return err
}

// CurrentCallOrigin is a trusted composition query. Only current Flow authority
// supplies epoch/token for a new invocation; an old dispatch retains its binding.
func (r Root) CurrentCallOrigin(ctx context.Context, project ProjectKey, run string) (out ReserveCallCommand, err error) {
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	out.Project, out.RunID = project, run
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT epoch,claim_token FROM flow_runs WHERE project=? AND id=? AND state='running'`, project, run).Scan(&out.Epoch, &out.ClaimToken); err != nil {
			return err
		}
		return r.store.validateCallOrigin(ctx, tx, out)
	})
	return
}

// Mark execution before the owner starts a new attempt. Replays of waiting
// registration are not permission to dispatch under a replaced claim.
func (r Root) ContinueCallWait(ctx context.Context, q ExecutionRequest) error {
	if r.store == nil {
		return ErrRuntimeUnavailable
	}
	r.store.admission.Lock()
	defer r.store.admission.Unlock()
	return r.store.write(ctx, func(tx *sql.Tx) error {
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return err
		}
		if err := r.store.validateCallOrigin(ctx, tx, ReserveCallCommand{Project: q.Project, RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE flow_run_call_waits SET state='executing' WHERE project=? AND run_id=?`, q.Project, q.RunID)
		return err
	})
}
