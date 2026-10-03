package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

func sessionAdmissionTx(ctx context.Context, tx *sql.Tx, run AgentRunID) (AdmissionSnapshot, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT admission FROM studio_runs WHERE run_id=?`, run).Scan(&raw); err != nil {
		return AdmissionSnapshot{}, err
	}
	var admission AdmissionSnapshot
	err := json.Unmarshal(raw, &admission)
	return admission, err
}

// A preparation is a ledger position, not a delivery receipt. The invocation
// journal retains no-send, pending and settled states independently.
func validateSessionWriter(ctx context.Context, tx *sql.Tx, session string, run AgentRunID) error {
	var revision int64
	var writer AgentRunID
	err := tx.QueryRowContext(ctx, `SELECT h.revision,l.run_id FROM studio_session_heads h JOIN studio_session_ledger l ON l.session_id=h.session_id AND l.revision=h.revision WHERE h.session_id=?`, session).Scan(&revision, &writer)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	admission, err := sessionAdmissionTx(ctx, tx, run)
	if err != nil || admission.Session != session {
		return ErrConflict
	}
	if writer == run || (revision == 0 && admission.SessionSource == nil) {
		return nil
	}
	if source := admission.SessionSource; source != nil && source.Session == session && source.Run == writer && source.Revision == revision {
		return nil
	}
	return ErrConflict
}

func validateInitialSessionContext(ctx context.Context, tx *sql.Tx, next *ContextView) error {
	admission, err := sessionAdmissionTx(ctx, tx, next.Run)
	if err != nil {
		return err
	}
	if admission.SessionSource == nil {
		if next.PagingGeneration != 0 || next.ArchiveHead != "" {
			return ErrConflict
		}
		return nil
	}
	previous, err := loadContextView(ctx, tx, admission.SessionSource.Run, admission.SessionSource.View)
	if err != nil {
		return err
	}
	if next.PagingGeneration != previous.PagingGeneration || next.ArchiveHead != previous.ArchiveHead {
		return ErrConflict
	}
	return nil
}

// The last view holds the exact prepared input. Its settled response is the only
// suffix that has not yet been incorporated in a following prepared input.
func (s *Store) sessionHistory(ctx context.Context, current RunManifest) (ContextView, error) {
	head, err := s.sessionContext(ctx, current)
	if err != nil || head.Invocation == nil {
		return head, err
	}
	head.Invocation = new(cloneInvocationRequest(*head.Invocation))
	head.Mappings = slices.Clone(head.Mappings)
	var dispatch string
	err = s.db.QueryRowContext(ctx, `SELECT i.dispatch FROM studio_http_intents i JOIN studio_selections s ON s.id=i.selection JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response' WHERE json_extract(i.owner,'$.Studio.AgentRun')=? AND s.invocation=? AND json_extract(r.evidence,'$.OAuth.NoDispatch')=0`, head.Run, head.Invocation.ID).Scan(&dispatch)
	if errors.Is(err, sql.ErrNoRows) {
		return head, nil
	}
	if err != nil {
		return ContextView{}, err
	}
	origin, err := s.RunManifest(ctx, current.Admission.Lane.Room.Project, head.Run)
	if err != nil {
		return ContextView{}, err
	}
	_, common, result, err := s.invocationTurnEvidence(ctx, origin.Admission.Lane, head.Run, dispatch)
	if err != nil {
		return ContextView{}, err
	}
	if result.Terminal.Effect != "ended" {
		return head, nil
	}
	owned, err := s.privateReplayOwned(ctx, head.Run, dispatch, result)
	if err != nil {
		return ContextView{}, err
	}
	suffix := cloneInvocationRequest(*head.Invocation)
	suffix.Content, suffix.Retrieval = owned, nil
	projected, _, err := s.projectActiveContext(ctx, origin.Admission.Lane, head.Run, suffix)
	if err != nil {
		return ContextView{}, err
	}
	head.Invocation.Content = append(head.Invocation.Content, projected.Content...)
	head.Mappings = append(head.Mappings, common.Mappings...)
	return head, nil
}

func (s *Store) authorizeSessionReplaySource(ctx context.Context, current AgentRunID, source privateSource, common *InvocationDispatchEvidence, result InvocationResult) error {
	if source.Run == current || result.Terminal.Reason != "completed" {
		return s.authorizePrivateReplaySource(ctx, source.Run, source, common, result)
	}
	manifest, err := s.RunManifest(ctx, source.Lane.Room.Project, source.Run)
	if err != nil {
		return err
	}
	terminal, err := s.workSessionResult(ctx, manifest)
	if err != nil || terminal.Run != source.Run || result.Terminal.Effect != "ended" || !slices.Contains(terminal.Dispatches, source.Dispatch) {
		return ErrConflict
	}
	return nil
}

func loadSessionArchiveManifestTx(ctx context.Context, tx *sql.Tx, current RunManifest, source string) (ContextArchiveManifest, error) {
	var run AgentRunID
	err := tx.QueryRowContext(ctx, `SELECT a.run_id FROM studio_context_archives a JOIN studio_session_attempts s ON s.run_id=a.run_id WHERE a.source=? AND s.session_id=?`, source, current.Admission.Session).Scan(&run)
	if err != nil {
		return ContextArchiveManifest{}, err
	}
	return loadContextArchiveManifestTx(ctx, tx, run, source)
}
