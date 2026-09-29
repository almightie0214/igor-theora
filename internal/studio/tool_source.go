package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

type durableToolEvidence struct {
	result ToolResult
	body   []byte
	kind   string
}

// reopenToolSource is the source-authorization seam for durable Tool evidence.
// Cross-Run reads stay closed until a current Context View can bind the exact
// origin, range, execution scopes, Crew authority and reviewer isolation.
func (s *Store) reopenToolSource(ctx context.Context, current RunManifest, origin AgentRunID, call string, offset, limit int) (out []byte, err error) {
	if current.ID == "" || origin == "" || !validKey(call) || offset < 0 || limit < 1 || limit > MaxToolOutputBytes {
		return nil, ErrConflict
	}
	var binding *InvocationToolResult
	if origin != current.ID {
		binding, err = s.authorizedContinuationToolSource(ctx, current, origin, call)
		if err != nil {
			return nil, err
		}
	}
	allowed, err := s.toolSourceAvailable(ctx, current, false)
	if err != nil || !allowed {
		if err != nil {
			return nil, err
		}
		return nil, permissionDeniedError(errors.New("source Tool denied"))
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		evidence, e := loadStoredToolEvidence(ctx, tx, origin, call)
		if e != nil {
			return e
		}
		if !settledToolStatus(evidence.result.Status) {
			return ErrConflict
		}
		if binding != nil && !boundProjectionMatchesEvidence(*binding, evidence) {
			return ErrConflict
		}
		if offset > len(evidence.body) {
			return ErrConflict
		}
		out = slices.Clone(evidence.body[offset : offset+min(limit, len(evidence.body)-offset)])
		return nil
	})
	return out, err
}

func (s *Store) reopenContextArchive(ctx context.Context, current RunManifest, source string, offset, limit int) (out []byte, err error) {
	if current.ID == "" || current.Admission.Review != nil || !strings.HasPrefix(source, contextArchivePrefix) || offset < 0 || limit < 1 || limit > MaxToolOutputBytes {
		return nil, ErrConflict
	}
	allowed, err := s.toolSourceAvailable(ctx, current, true)
	if err != nil || !allowed {
		if err != nil {
			return nil, err
		}
		return nil, permissionDeniedError(errors.New("source Tool denied"))
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var readErr error
		out, readErr = readContextArchiveTx(ctx, tx, current, source, offset, limit)
		return readErr
	})
	return out, err
}

func readContextArchiveTx(ctx context.Context, tx *sql.Tx, current RunManifest, source string, offset, limit int) ([]byte, error) {
	archive, err := loadContextArchiveTx(ctx, tx, current, source)
	if err != nil {
		return nil, err
	}
	predecessor, err := loadContextView(ctx, tx, archive.Run, archive.PredecessorView)
	if err != nil || predecessor.Invocation == nil || archive.ItemEnd > len(predecessor.Invocation.Content) {
		return nil, ErrConflict
	}
	retired := predecessor.Invocation.Content[archive.ItemStart:archive.ItemEnd]
	if slices.ContainsFunc(retired, contextPagingItemProtected) {
		return nil, ErrConflict
	}
	projection, digest, err := canonicalContextContent(retired)
	if err != nil || digest != archive.Digest || len(projection) != archive.Bytes || offset > len(projection) || limit > len(projection)-offset {
		return nil, ErrConflict
	}
	return slices.Clone(projection[offset : offset+limit]), nil
}

func loadContextArchiveTx(ctx context.Context, tx *sql.Tx, current RunManifest, source string) (ContextArchiveManifest, error) {
	if err := checkRun(ctx, tx, current.Admission.Lane, current.ID); err != nil {
		return ContextArchiveManifest{}, err
	}
	var headID string
	if err := tx.QueryRowContext(ctx, `SELECT view_id FROM studio_context_heads WHERE run_id=?`, current.ID).Scan(&headID); err != nil {
		return ContextArchiveManifest{}, err
	}
	head, err := loadContextView(ctx, tx, current.ID, headID)
	if err != nil {
		return ContextArchiveManifest{}, err
	}
	for cursor, remaining := head.ArchiveHead, head.PagingGeneration; cursor != "" && remaining > 0; remaining-- {
		archive, err := loadSessionArchiveManifestTx(ctx, tx, current, cursor)
		if err != nil || archive.Project != current.Admission.Lane.Room.Project {
			return ContextArchiveManifest{}, ErrConflict
		}
		if archive.Source == source {
			return archive, nil
		}
		cursor = archive.PreviousSource
	}
	return ContextArchiveManifest{}, ErrConflict
}

func loadContextArchiveManifestTx(ctx context.Context, tx *sql.Tx, run AgentRunID, source string) (ContextArchiveManifest, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT manifest FROM studio_context_archives WHERE run_id=? AND source=?`, run, source).Scan(&raw); err != nil {
		return ContextArchiveManifest{}, err
	}
	var archive ContextArchiveManifest
	if json.Unmarshal(raw, &archive) != nil || !validContextArchiveManifest(archive) || archive.Run != run || archive.Source != source {
		return ContextArchiveManifest{}, ErrConflict
	}
	return archive, nil
}

func validContextArchiveManifest(archive ContextArchiveManifest) bool {
	return validKey(archive.Source) && archive.Source == contextArchiveSource(archive) && (archive.PreviousSource == "" || validKey(archive.PreviousSource)) && validKey(archive.Project) && validKey(string(archive.Lane)) && archive.Run != "" && validKey(archive.PredecessorView) && archive.ItemStart >= 0 && archive.ItemEnd > archive.ItemStart && archive.Digest != ([32]byte{}) && archive.Bytes > 0 && archive.Generation > 0
}

func (s *Store) authorizeContinuationProjection(ctx context.Context, current RunManifest, result InvocationToolResult) error {
	if result.Projection == nil {
		return ErrConflict
	}
	originHead, err := s.authorizedContinuationOrigin(ctx, current, result.Projection.OriginRun)
	if err != nil {
		return err
	}
	bound, err := s.boundContinuationProjection(ctx, current, originHead, result.Projection.OriginRun, result.Call)
	if err != nil || !reflect.DeepEqual(*bound, result) {
		return ErrConflict
	}
	return nil
}

func (s *Store) authorizedContinuationToolSource(ctx context.Context, current RunManifest, origin AgentRunID, call string) (*InvocationToolResult, error) {
	originHead, err := s.authorizedContinuationOrigin(ctx, current, origin)
	if err != nil {
		return nil, err
	}
	originManifest, err := s.authorizedOriginManifest(ctx, current, origin)
	if err != nil || !sameContinuationExecution(current.Admission.Execution, originManifest.Admission.Execution) || !s.continuationSourceToolsAllowed(ctx, current, originManifest) {
		return nil, ErrConflict
	}
	bound, err := s.boundContinuationProjection(ctx, current, originHead, origin, call)
	if err != nil {
		return nil, err
	}
	want := fmt.Sprintf("source.read origin_run=%s source=%s (bounded offset/limit)", origin, bound.Source)
	if bound.Projection.Visibility != InvocationSourceExactOpen || bound.Projection.ExactOpen != want {
		return nil, ErrConflict
	}
	return bound, nil
}

func (s *Store) authorizedContinuationOrigin(ctx context.Context, current RunManifest, origin AgentRunID) (ContextView, error) {
	if current.Admission.Review != nil || origin == "" || origin == current.ID {
		return ContextView{}, ErrConflict
	}
	originHead, eligible, err := s.workContinuationContext(ctx, current)
	if err != nil || !eligible || originHead.Invocation == nil {
		return ContextView{}, ErrConflict
	}
	_, err = s.authorizedOriginManifest(ctx, current, origin)
	if err != nil {
		return ContextView{}, ErrConflict
	}
	return originHead, nil
}

func (s *Store) authorizedOriginManifest(ctx context.Context, current RunManifest, origin AgentRunID) (RunManifest, error) {
	originManifest, err := s.RunManifest(ctx, current.Admission.Lane.Room.Project, origin)
	if err != nil || originManifest.Admission.Session != current.Admission.Session {
		return RunManifest{}, ErrConflict
	}
	if current.Admission.SessionSource == nil {
		return RunManifest{}, ErrConflict
	}
	var revision int64
	err = s.db.QueryRowContext(ctx, `SELECT MAX(revision) FROM studio_session_ledger WHERE session_id=? AND run_id=? AND revision<=?`, current.Admission.Session, origin, current.Admission.SessionSource.Revision).Scan(&revision)
	if err != nil || revision == 0 {
		return RunManifest{}, ErrConflict
	}
	return originManifest, nil
}

func (s *Store) continuationSourceToolsAllowed(ctx context.Context, current, origin RunManifest) bool {
	currentAllowed, currentErr := s.toolSourceAvailable(ctx, current, true)
	originAllowed, originErr := s.toolSourceAvailable(ctx, origin, false)
	return currentErr == nil && originErr == nil && currentAllowed && originAllowed
}

func (s *Store) boundContinuationProjection(ctx context.Context, current RunManifest, originHead ContextView, origin AgentRunID, call string) (*InvocationToolResult, error) {
	currentHead, err := s.ContextHead(ctx, current.Admission.Lane, current.ID)
	if errors.Is(err, sql.ErrNoRows) {
		currentHead, err = s.sessionHistory(ctx, current)
	}
	if err != nil || currentHead.Invocation == nil {
		return nil, ErrConflict
	}
	prior, err := retainedContinuationProjection(originHead.Invocation.Content, origin, call)
	if err != nil {
		return nil, err
	}
	bound, err := retainedContinuationProjection(currentHead.Invocation.Content, origin, call)
	if err != nil || !reflect.DeepEqual(*prior, *bound) {
		return nil, ErrConflict
	}
	return bound, nil
}

func retainedContinuationProjection(content []InvocationContent, origin AgentRunID, call string) (*InvocationToolResult, error) {
	var found *InvocationToolResult
	for i := range content {
		result := content[i].Result
		if result == nil || result.Call != call || result.Projection == nil || result.Projection.OriginRun != origin {
			continue
		}
		if found != nil || validateInvocationToolResult(*result) != nil {
			return nil, ErrConflict
		}
		found = result
	}
	if found == nil {
		return nil, ErrConflict
	}
	return found, nil
}

func boundProjectionMatchesEvidence(result InvocationToolResult, evidence durableToolEvidence) bool {
	p := result.Projection
	return p != nil && evidence.result.Run == p.OriginRun && evidence.result.Call == p.Call && evidence.result.Invocation == p.Invocation && evidence.result.Status == result.Status && uint64(len(evidence.body)) == p.OriginalSize && p.OutputDigest == sha256.Sum256(evidence.body) && p.PublicDigest == sha256.Sum256(evidence.result.Output)
}

func (s *Store) toolSourceAvailable(ctx context.Context, current RunManifest, requireCurrent bool) (bool, error) {
	if current.Admission.Review != nil {
		return false, nil
	}
	names, err := s.admittedToolNames(ctx, current, requireCurrent)
	return slices.Contains(names, "source.read"), err
}

func loadStoredToolEvidence(ctx context.Context, tx *sql.Tx, run AgentRunID, call string) (durableToolEvidence, error) {
	var raw, body []byte
	err := tx.QueryRowContext(ctx, `SELECT receipt,source FROM studio_tool_calls WHERE run_id=? AND call_id=?`, run, call).Scan(&raw, &body)
	if err == nil {
		return validateStoredToolEvidence(run, call, "file", raw, body)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return durableToolEvidence{}, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT receipt FROM studio_process_calls WHERE run_id=? AND call_id=?`, run, call).Scan(&raw); err != nil {
		return durableToolEvidence{}, err
	}
	result, err := consumptionOriginal("process", raw)
	if err != nil {
		return durableToolEvidence{}, ErrConflict
	}
	return validateStoredToolEvidence(run, call, "process", raw, result.Output)
}

func validateStoredToolEvidence(run AgentRunID, call, kind string, raw, body []byte) (durableToolEvidence, error) {
	result, err := consumptionOriginal(kind, raw)
	if err != nil || result.Run != run || result.Call != call || !validStoredToolStatus(result.Status) {
		return durableToolEvidence{}, ErrConflict
	}
	if settledToolStatus(result.Status) && !validSettledToolEvidence(result, body) {
		return durableToolEvidence{}, ErrConflict
	}
	return durableToolEvidence{result: result, body: body, kind: kind}, nil
}

func validSettledToolEvidence(result ToolResult, body []byte) bool {
	return result.Size == len(body) && result.Digest == sha256.Sum256(body) && bytes.HasPrefix(body, result.Output)
}

func settledToolStatus(status ToolStatus) bool {
	return status == ToolSucceeded || status == ToolFailed
}

func validStoredToolStatus(status ToolStatus) bool {
	return settledToolStatus(status) || status == ToolEffectUnknown
}
