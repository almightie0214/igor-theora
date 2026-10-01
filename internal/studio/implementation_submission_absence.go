package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
)

// AbsentImplementationSubmissionDigest proves that sealing never crossed its
// durable submission boundary or began the subsequent Git preservation. It
// does not settle Tool effects or a preservation with missing completion. Flow
// separately fences the original executor before accepting this observation.
func (s *Store) AbsentImplementationSubmissionDigest(ctx context.Context, m RunManifest, w WorktreeReceipt, workflow, contextKey string) (out [32]byte, err error) {
	q := m.Admission.Origin.WorkExecution
	if q == nil || !validKey(workflow) || !validIdentityText(contextKey) {
		return out, ErrConflict
	}
	stored, err := s.WorkExecutionManifest(ctx, q.Project, q.RunID)
	if err != nil || stored.ID != m.ID || stored.Digest != m.Digest {
		return out, errors.Join(ErrConflict, err)
	}
	owned, err := s.WorkSessionWorkspace(ctx, m)
	if err != nil || owned != w {
		return out, errors.Join(ErrConflict, err)
	}
	if err = validateOwnedWorktree(ctx, w); err != nil {
		return out, err
	}
	if _, err = os.Lstat(workflowPreservationSlot(w, workflow, contextKey, q.RunID)); !errors.Is(err, os.ErrNotExist) {
		return out, errors.Join(ErrGitOwnerUnknown, err)
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkRun(ctx, tx, m.Admission.Lane, m.ID); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM studio_implementation_submissions WHERE source_work_execution=? OR source_agent_run=?`, q.RunID, m.ID).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return ErrConflict
		}
		raw, err := json.Marshal(struct {
			Run, Workflow, ContextKey, WorkspaceOwner string
			AgentRun                                  AgentRunID
			Manifest                                  [32]byte
		}{q.RunID, workflow, contextKey, w.Owner, m.ID, m.Digest})
		if err == nil {
			out = sha256.Sum256(raw)
		}
		return err
	})
	return out, err
}
