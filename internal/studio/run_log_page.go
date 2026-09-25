package studio

import "context"

// RunLogPage contains only the public observation DTO used by live delivery.
// Legacy fields remain empty until the browser reader moves to Batches in U5.
type RunLogPage struct {
	Manifest       ExecutionRun
	Executor       string
	Batches        []RunLogBatch
	Next           int64
	More           bool
	CoveredThrough int64
	Events         []ExecutionEvidence `json:"-"`
	Logs           []RunLogDetail      `json:"-"`
	Refreshed      int                 `json:"-"`
}

// QueryRunLogPage is the exact-Run compatibility entry point. Task readers use
// one RunLogSnapshot so every source page comes from the same immutable cut.
func (s *Store) QueryRunLogPage(ctx context.Context, lane LaneRef, run AgentRunID, after int64, _ []string, budget int) (RunLogPage, error) {
	manifest, err := s.Manifest(ctx, lane, run)
	if err != nil {
		return RunLogPage{}, err
	}
	origin := manifest.Admission.Origin.NodeRun
	if origin == nil {
		return RunLogPage{}, ErrConflict
	}
	cut, err := s.OpenRunLogSnapshot(ctx, lane.Room.Project, origin.Goal, origin.Task)
	if err != nil {
		return RunLogPage{}, err
	}
	defer cut.Close()
	return cut.QueryRunLogPage(ctx, run, after, budget)
}
