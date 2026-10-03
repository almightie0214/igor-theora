package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

const (
	runLogSnapshotCandidates = "candidates"
	runLogSnapshotLegacy     = "legacy"
	runLogSnapshotJournal    = "journal"
)

type RunLogSnapshotPosition struct {
	Phase     string
	Candidate int64
	Dispatch  int64
	Target    int64
	Sequence  int64
}

type RunLogSnapshotPage struct {
	Pages []RunLogPage
	Next  RunLogSnapshotPosition
	More  bool
}

func (s *RunLogSnapshot) QueryPage(ctx context.Context, position RunLogSnapshotPosition, budget int) (out RunLogSnapshotPage, err error) {
	if budget < 1 || s.selected == nil || !validRunLogSnapshotPosition(position, s.high, s.candidateHigh) {
		return out, ErrConflict
	}
	if position.Phase == "" {
		position.Phase = runLogSnapshotCandidates
	}
	out.Next = position
	err = s.store.transaction(ctx, func(tx *sql.Tx) error {
		switch position.Phase {
		case runLogSnapshotCandidates:
			return s.snapshotCandidatePage(tx, budget, &out)
		case runLogSnapshotLegacy:
			return s.snapshotLegacyPage(ctx, tx, budget, &out)
		case runLogSnapshotJournal:
			return s.snapshotJournalPage(ctx, tx, budget, &out)
		default:
			return ErrConflict
		}
	})
	return out, err
}

func validRunLogSnapshotPosition(position RunLogSnapshotPosition, high, candidateHigh int64) bool {
	if position.Candidate < 0 || position.Candidate > candidateHigh || position.Dispatch < 0 || position.Target < 0 || position.Sequence < 0 || position.Sequence > high {
		return false
	}
	switch position.Phase {
	case "", runLogSnapshotCandidates:
		return position.Dispatch == 0 && position.Target == 0 && position.Sequence == 0
	case runLogSnapshotLegacy:
		return position.Candidate == 0 && position.Sequence == 0
	case runLogSnapshotJournal:
		return position.Candidate == 0 && position.Dispatch == 0 && position.Target == 0
	default:
		return false
	}
}

func (s *RunLogSnapshot) snapshotCandidatePage(_ *sql.Tx, budget int, out *RunLogSnapshotPage) error {
	used := 0
	for _, candidate := range s.candidates {
		if candidate.rowID <= out.Next.Candidate || !s.selected[candidate.Manifest.ID] {
			continue
		}
		page := RunLogPage{Manifest: candidate.Manifest, Executor: candidate.Executor, Batches: []RunLogBatch{}, CoveredThrough: s.high}
		accepted, err := appendRunLogSnapshotPage(out, page, &used, budget)
		if err != nil {
			return err
		}
		if !accepted {
			out.More = true
			return nil
		}
		out.Next.Candidate = candidate.rowID
	}
	out.Next = RunLogSnapshotPosition{Phase: runLogSnapshotLegacy}
	out.More = true
	return nil
}

func (s *RunLogSnapshot) snapshotLegacyPage(ctx context.Context, tx *sql.Tx, budget int, out *RunLogSnapshotPage) error {
	used := 0
	for {
		row, found, err := nextLegacyDispatch(ctx, tx, s, out.Next)
		if err != nil || !found {
			if err == nil {
				out.Next = RunLogSnapshotPosition{Phase: runLogSnapshotJournal}
				out.More = true
			}
			return err
		}
		candidate, selected := s.candidate(row.run)
		if !selected {
			out.Next.Dispatch, out.Next.Target = row.rowID, 0
			continue
		}
		groups := legacyPublicGroups(row.evidence, row.response)
		start := int64(0)
		if row.rowID == out.Next.Dispatch {
			start = out.Next.Target
		}
		for index := start; index < int64(len(groups)); index++ {
			observations := groups[index]
			previous := out.Next
			durable, err := runLogTargetExists(ctx, tx, row.run, row.dispatch, observations[0], s.high)
			if err != nil {
				return err
			}
			out.Next.Dispatch, out.Next.Target = row.rowID, index+1
			if durable {
				continue
			}
			batch, err := snapshotBatch(row.run, row.dispatch, observations)
			if err != nil {
				return err
			}
			page := RunLogPage{Manifest: candidate.Manifest, Executor: candidate.Executor, Batches: []RunLogBatch{batch}, CoveredThrough: s.high}
			accepted, err := appendRunLogSnapshotPage(out, page, &used, budget)
			if err != nil {
				return err
			}
			if !accepted {
				out.Next = previous
				out.More = true
				return nil
			}
		}
		out.Next.Dispatch, out.Next.Target = row.rowID, 0
	}
}

func (s *RunLogSnapshot) snapshotJournalPage(ctx context.Context, tx *sql.Tx, budget int, out *RunLogSnapshotPage) error {
	used := 0
	selectedRuns := s.selectedRunIDs()
	if len(selectedRuns) == 0 {
		return nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(selectedRuns)), ",")
	args := make([]any, 0, len(selectedRuns)+3)
	args = append(args, s.project, out.Next.Sequence, s.high)
	for _, run := range selectedRuns {
		args = append(args, run)
	}
	query := `SELECT o.sequence,COALESCE(t.recorded_at,''),e.run_id,o.dispatch,o.target,o.target_id,o.constituents,o.payload,o.payload_bytes,e.kind,e.digest,r.project
	 FROM studio_run_log_observations o JOIN studio_run_evidence e ON e.sequence=o.sequence LEFT JOIN studio_run_log_times t ON t.sequence=o.sequence JOIN studio_runs r ON r.run_id=e.run_id
 WHERE r.project=? AND o.sequence>? AND o.sequence<=? AND e.run_id IN (` + placeholders + `) ORDER BY o.sequence`
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	candidates := s.selectedCandidates()
	for rows.Next() {
		previous := out.Next.Sequence
		batch := RunLogBatch{}
		var stored storedRunLogBatch
		if err := rows.Scan(&batch.Sequence, &batch.RecordedAt, &batch.Run, &batch.Dispatch, &batch.Target, &batch.TargetID, &stored.constituents, &stored.payload, &batch.bytes, &stored.kind, &stored.digest, &batch.project); err != nil {
			return err
		}
		if err := decodeRunLogBatch(&batch, stored); err != nil {
			return err
		}
		out.Next.Sequence = batch.Sequence
		candidate, selected := candidates[batch.Run]
		if !selected {
			return ErrConflict
		}
		page := RunLogPage{Manifest: candidate.Manifest, Executor: candidate.Executor, Batches: []RunLogBatch{batch}, Next: batch.Sequence, CoveredThrough: s.high}
		accepted, err := appendRunLogSnapshotPage(out, page, &used, budget)
		if err != nil {
			return err
		}
		if !accepted {
			out.Next.Sequence = previous
			out.More = true
			return nil
		}
	}
	return rows.Err()
}

func (s *RunLogSnapshot) selectedRunIDs() []AgentRunID {
	runs := make([]AgentRunID, 0, len(s.selected))
	for run := range s.selected {
		runs = append(runs, run)
	}
	slices.Sort(runs)
	return runs
}

func (s *RunLogSnapshot) selectedCandidates() map[AgentRunID]RunLogCandidate {
	out := make(map[AgentRunID]RunLogCandidate, len(s.selected))
	for _, candidate := range s.candidates {
		if s.selected[candidate.Manifest.ID] {
			out[candidate.Manifest.ID] = candidate.RunLogCandidate
		}
	}
	return out
}

func (s *RunLogSnapshot) candidate(run AgentRunID) (RunLogCandidate, bool) {
	if !s.selected[run] {
		return RunLogCandidate{}, false
	}
	for _, candidate := range s.candidates {
		if candidate.Manifest.ID == run {
			return candidate.RunLogCandidate, true
		}
	}
	return RunLogCandidate{}, false
}

func appendRunLogSnapshotPage(out *RunLogSnapshotPage, page RunLogPage, used *int, budget int) (bool, error) {
	raw, err := json.Marshal(page)
	if err != nil {
		return false, err
	}
	if len(out.Pages) != 0 && *used+len(raw) > budget {
		return false, nil
	}
	out.Pages = append(out.Pages, page)
	*used += len(raw)
	return true, nil
}

type legacyDispatchRow struct {
	rowID    int64
	run      AgentRunID
	dispatch string
	evidence DispatchEvidence
	response bool
}

func nextLegacyDispatch(ctx context.Context, tx *sql.Tx, cut *RunLogSnapshot, position RunLogSnapshotPosition) (out legacyDispatchRow, found bool, err error) {
	runs := cut.selectedRunIDs()
	if len(runs) == 0 {
		return out, false, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(runs)), ",")
	args := make([]any, 0, len(runs)+7)
	args = append(args, cut.high, cut.high, cut.project, position.Dispatch, position.Dispatch, position.Target)
	for _, run := range runs {
		args = append(args, run)
	}
	var raw []byte
	query := `SELECT i.rowid,json_extract(i.owner,'$.Studio.AgentRun'),i.dispatch,CASE WHEN re.sequence IS NULL THEN i.evidence ELSE r.evidence END,re.sequence IS NOT NULL
 FROM studio_http_intents i JOIN studio_runs sr ON sr.run_id=json_extract(i.owner,'$.Studio.AgentRun')
 JOIN studio_run_evidence ie ON ie.run_id=json_extract(i.owner,'$.Studio.AgentRun') AND ie.reference='dispatch/'||i.dispatch||'/intent' AND ie.sequence<=?
 LEFT JOIN studio_http_responses r ON r.dispatch=i.dispatch AND r.kind='response'
 LEFT JOIN studio_run_evidence re ON re.run_id=json_extract(i.owner,'$.Studio.AgentRun') AND re.reference='dispatch/'||i.dispatch||'/response' AND re.sequence<=?
 WHERE sr.project=? AND (i.rowid>? OR (i.rowid=? AND ?>0)) AND json_extract(i.owner,'$.Studio.AgentRun') IN (` + placeholders + `) ORDER BY i.rowid LIMIT 1`
	err = tx.QueryRowContext(ctx, query, args...).Scan(&out.rowID, &out.run, &out.dispatch, &raw, &out.response)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if err = json.Unmarshal(raw, &out.evidence); err != nil {
		return out, false, err
	}
	return out, true, nil
}

func runLogTargetExists(ctx context.Context, tx *sql.Tx, run AgentRunID, dispatch string, observation RunLogPublicObservation, high int64) (bool, error) {
	var found bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM studio_run_log_observations o JOIN studio_run_evidence e ON e.sequence=o.sequence WHERE e.run_id=? AND o.dispatch=? AND o.target=? AND o.target_id=? AND o.sequence<=?)`, run, dispatch, observation.Target, observation.TargetID, high).Scan(&found)
	return found, err
}
