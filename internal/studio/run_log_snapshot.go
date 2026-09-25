package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
)

// RunLogCandidate is immutable Studio admission identity. Flow remains the
// authority that decides which candidates belong to the current Task Graph.
type RunLogCandidate struct {
	Manifest      ExecutionRun
	Executor      string
	GraphID       string
	GraphRevision uint64
}

type RunLogSnapshot struct {
	store         *Store
	project       string
	goal          string
	task          string
	high          int64
	candidateHigh int64
	candidates    []runLogSnapshotCandidate
	selected      map[AgentRunID]bool
}

type runLogSnapshotCandidate struct {
	RunLogCandidate
	rowID int64
}

type RunLogReplaySource struct {
	Candidate RunLogCandidate
	After     int64
}

type RunLogReplayPage struct {
	Batches []RunLogBatch
	Through int64
	More    bool
}

func (s *Store) OpenRunLogSnapshot(ctx context.Context, project, goal, task string) (out *RunLogSnapshot, err error) {
	if !validKey(project) || !validKey(goal) || !validKey(task) {
		return nil, ErrConflict
	}
	out = &RunLogSnapshot{store: s, project: project, goal: goal, task: task}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(e.sequence),0) FROM studio_run_evidence e JOIN studio_runs r ON r.run_id=e.run_id WHERE r.project=?`, project).Scan(&out.high); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(rowid),0) FROM studio_runs WHERE project=?`, project).Scan(&out.candidateHigh); err != nil {
			return err
		}
		candidates, err := snapshotCandidates(ctx, tx, project, goal, task, out.candidateHigh)
		if err != nil {
			return err
		}
		out.candidates = candidates
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *RunLogSnapshot) Close()                    {}
func (s *RunLogSnapshot) HighWater() int64          { return s.high }
func (s *RunLogSnapshot) CandidateHighWater() int64 { return s.candidateHigh }
func (s *RunLogSnapshot) Candidates() []RunLogCandidate {
	out := make([]RunLogCandidate, len(s.candidates))
	for i, candidate := range s.candidates {
		out[i] = candidate.RunLogCandidate
	}
	return out
}

func (s *RunLogSnapshot) SelectCandidates(candidates []RunLogCandidate) error {
	available := make(map[AgentRunID]RunLogCandidate, len(s.candidates))
	for _, candidate := range s.candidates {
		available[candidate.Manifest.ID] = candidate.RunLogCandidate
	}
	selected := make(map[AgentRunID]bool, len(candidates))
	for _, candidate := range candidates {
		stored, ok := available[candidate.Manifest.ID]
		if !ok || !sameRunLogCandidate(stored, candidate) || selected[candidate.Manifest.ID] {
			return ErrConflict
		}
		selected[candidate.Manifest.ID] = true
	}
	s.selected = selected
	return nil
}

func sameRunLogCandidate(a, b RunLogCandidate) bool {
	return a.Manifest.ID == b.Manifest.ID && a.Manifest.NodeRun == b.Manifest.NodeRun && a.Manifest.Goal == b.Manifest.Goal && a.Manifest.Task == b.Manifest.Task && a.Manifest.Node == b.Manifest.Node && a.Manifest.Lane == b.Manifest.Lane && a.Executor == b.Executor && a.GraphID == b.GraphID && a.GraphRevision == b.GraphRevision
}

func (s *Store) ResumeRunLogSnapshot(ctx context.Context, project, goal, task string, high, candidateHigh int64) (*RunLogSnapshot, error) {
	if high < 0 || candidateHigh < 0 {
		return nil, ErrConflict
	}
	cut, err := s.OpenRunLogSnapshot(ctx, project, goal, task)
	if err != nil {
		return nil, err
	}
	if high > cut.high || candidateHigh > cut.candidateHigh {
		return nil, ErrConflict
	}
	cut.high, cut.candidateHigh = high, candidateHigh
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		cut.candidates, err = snapshotCandidates(ctx, tx, project, goal, task, candidateHigh)
		return err
	})
	return cut, err
}

func (s *RunLogSnapshot) QueryRunLogPage(ctx context.Context, run AgentRunID, after int64, budget int) (RunLogPage, error) {
	if after < 0 || after > s.high || budget < 1 {
		return RunLogPage{}, ErrConflict
	}
	var candidate RunLogCandidate
	found := false
	for _, item := range s.candidates {
		if item.Manifest.ID == run {
			candidate, found = item.RunLogCandidate, true
			break
		}
	}
	if !found {
		return RunLogPage{}, ErrConflict
	}
	var batches []RunLogBatch
	err := s.store.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		batches, err = snapshotRunLogBatches(ctx, tx, run, s.high)
		return err
	})
	if err != nil {
		return RunLogPage{}, err
	}
	page := RunLogPage{Manifest: candidate.Manifest, Executor: candidate.Executor, Next: after, CoveredThrough: s.high, Batches: []RunLogBatch{}}
	used := 0
	for _, batch := range batches {
		if batch.Sequence != 0 && batch.Sequence <= after {
			continue
		}
		if len(page.Batches) != 0 && used+batch.bytes > budget {
			page.More = true
			break
		}
		page.Batches = append(page.Batches, batch)
		page.Next, used = batch.Sequence, used+batch.bytes
	}
	if !page.More {
		page.Next = s.high
	}
	return page, nil
}

func snapshotCandidates(ctx context.Context, tx *sql.Tx, project, goal, task string, candidateHigh int64) ([]runLogSnapshotCandidate, error) {
	rows, err := tx.QueryContext(ctx, `SELECT rowid,run_id,admission FROM studio_runs WHERE project=? AND rowid<=? ORDER BY rowid`, project, candidateHigh)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []runLogSnapshotCandidate{}
	for rows.Next() {
		var rowID int64
		var id AgentRunID
		var raw []byte
		if err := rows.Scan(&rowID, &id, &raw); err != nil {
			return nil, err
		}
		var admission AdmissionSnapshot
		if err := json.Unmarshal(raw, &admission); err != nil {
			return nil, err
		}
		n := admission.Origin.NodeRun
		if n == nil || n.Project != project {
			return nil, ErrConflict
		}
		if n.Goal != goal || n.Task != task {
			continue
		}
		var graph struct {
			ID       string
			Revision uint64
		}
		if len(n.ExecutionGraph) != 0 && json.Unmarshal(n.ExecutionGraph, &graph) != nil {
			return nil, ErrConflict
		}
		manifest := ExecutionRun{ID: id, NodeRun: n.RunID, Goal: n.Goal, Task: n.Task, Node: n.Node, Lane: admission.Lane}
		out = append(out, runLogSnapshotCandidate{RunLogCandidate: RunLogCandidate{Manifest: manifest, Executor: n.ExecutorKey, GraphID: graph.ID, GraphRevision: graph.Revision}, rowID: rowID})
	}
	return out, rows.Err()
}

func snapshotRunLogBatches(ctx context.Context, tx *sql.Tx, run AgentRunID, high int64) ([]RunLogBatch, error) {
	out, err := storedRunLogBatches(ctx, tx, run, high)
	if err != nil {
		return nil, err
	}
	legacy, err := legacyRunLogBatches(ctx, tx, run, out)
	if err != nil {
		return nil, err
	}
	return append(legacy, out...), nil
}

func storedRunLogBatches(ctx context.Context, tx *sql.Tx, run AgentRunID, high int64) ([]RunLogBatch, error) {
	rows, err := tx.QueryContext(ctx, `SELECT o.sequence,o.dispatch,o.target,o.target_id,o.constituents,o.payload,o.payload_bytes,e.kind,e.digest,r.project FROM studio_run_log_observations o JOIN studio_run_evidence e ON e.sequence=o.sequence JOIN studio_runs r ON r.run_id=e.run_id WHERE e.run_id=? AND o.sequence<=? ORDER BY o.sequence`, run, high)
	if err != nil {
		return nil, err
	}
	out := []RunLogBatch{}
	for rows.Next() {
		batch := RunLogBatch{Run: run}
		var stored storedRunLogBatch
		if err := rows.Scan(&batch.Sequence, &batch.Dispatch, &batch.Target, &batch.TargetID, &stored.constituents, &stored.payload, &batch.bytes, &stored.kind, &stored.digest, &batch.project); err != nil {
			return nil, err
		}
		if err := decodeRunLogBatch(&batch, stored); err != nil {
			return nil, err
		}
		out = append(out, batch)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) ReplayRunLogs(ctx context.Context, sources []RunLogReplaySource, through int64, budget int) (out RunLogReplayPage, err error) {
	if through < 0 || budget < 1 || len(sources) == 0 {
		return out, ErrConflict
	}
	wanted := make(map[AgentRunID]int64, len(sources))
	project := ""
	for _, source := range sources {
		manifest := source.Candidate.Manifest
		if source.After < 0 || source.After > through || manifest.ID == "" || !validKey(manifest.Lane.Room.Project) {
			return out, ErrConflict
		}
		if project == "" {
			project = manifest.Lane.Room.Project
		}
		if project != manifest.Lane.Room.Project {
			return out, ErrConflict
		}
		if _, duplicate := wanted[manifest.ID]; duplicate {
			return out, ErrConflict
		}
		wanted[manifest.ID] = source.After
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		out, err = replayRunLogsTx(ctx, tx, project, sources, wanted, through, budget)
		return err
	})
	return out, err
}

func replayRunLogsTx(ctx context.Context, tx *sql.Tx, project string, sources []RunLogReplaySource, wanted map[AgentRunID]int64, through int64, budget int) (out RunLogReplayPage, err error) {
	var high int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(e.sequence),0) FROM studio_run_evidence e JOIN studio_runs r ON r.run_id=e.run_id WHERE r.project=?`, project).Scan(&high); err != nil {
		return out, err
	}
	if through > high {
		return out, ErrConflict
	}
	var batches []RunLogBatch
	for _, source := range sources {
		if err := checkRun(ctx, tx, source.Candidate.Manifest.Lane, source.Candidate.Manifest.ID); err != nil {
			return out, err
		}
		items, err := storedRunLogBatches(ctx, tx, source.Candidate.Manifest.ID, through)
		if err != nil {
			return out, err
		}
		for _, batch := range items {
			if batch.Sequence > wanted[batch.Run] {
				batches = append(batches, batch)
			}
		}
	}
	slices.SortFunc(batches, compareRunLogBatchSequence)
	used := 0
	for _, batch := range batches {
		if len(out.Batches) != 0 && used+batch.bytes > budget {
			out.More = true
			break
		}
		out.Batches = append(out.Batches, batch)
		out.Through, used = batch.Sequence, used+batch.bytes
	}
	if !out.More {
		out.Through = through
	}
	return out, nil
}

func compareRunLogBatchSequence(a, b RunLogBatch) int {
	if a.Sequence < b.Sequence {
		return -1
	}
	if a.Sequence > b.Sequence {
		return 1
	}
	return 0
}
