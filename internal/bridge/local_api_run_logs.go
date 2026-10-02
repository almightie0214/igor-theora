package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

const runLogsResponseBytes = 4 << 20

var (
	errRunLogScopeChanged = errors.New("run log scope changed")
	runLogSnapshotBytes   = runLogsResponseBytes
)

type localRunLogSnapshotCursor struct {
	Inputs           string
	Through          string
	CandidateThrough string
	Phase            string
	Candidate        string
	Dispatch         string
	Target           string
	Sequence         string
}

type localLogsQuery struct {
	Project  flow.ProjectKey
	Goal     flow.GoalID
	Task     flow.TaskID
	Scope    string
	After    string
	Snapshot *localRunLogSnapshotCursor `json:",omitempty"`
}

type localLogsResult struct {
	TaskInputs     []publicTaskInput
	Scope          string
	CoveredThrough string
	ReadyThrough   string
	Snapshot       *localRunLogSnapshotCursor `json:",omitempty"`
	Pages          []localRunLogPage
	Replay         localRunLogReplayPage
	Issues         []localRunLogIssue
}

type localRunLogIssue struct {
	Owner, Cause string
	Run          studio.AgentRunID `json:"-"`
}

// localRunLogBatch is the single public batch shape used by snapshot, replay,
// and live delivery. Internal ordering remains int64; the wire never rounds it.
type localRunLogBatch struct {
	Sequence     string
	RecordedAt   string
	Run          studio.AgentRunID
	Dispatch     string
	Target       string
	TargetID     string
	Constituents []string
	Observations []studio.RunLogPublicObservation
}

type localRunLogPage struct {
	Manifest       studio.ExecutionRun
	Executor       string
	Batches        []localRunLogBatch
	Next           string
	More           bool
	CoveredThrough string
}

type localRunLogReplayPage struct {
	Batches []localRunLogBatch
	Through string
	More    bool
}

func publicRunLogBatch(batch studio.RunLogBatch) localRunLogBatch {
	return localRunLogBatch{
		Sequence: formatRunLogPosition(batch.Sequence), RecordedAt: batch.RecordedAt, Run: batch.Run, Dispatch: batch.Dispatch,
		Target: batch.Target, TargetID: batch.TargetID, Constituents: batch.Constituents, Observations: studio.PublicRunLogObservations(batch.Observations),
	}
}

func publicRunLogPage(page studio.RunLogPage) localRunLogPage {
	batches := make([]localRunLogBatch, len(page.Batches))
	for i, batch := range page.Batches {
		batches[i] = publicRunLogBatch(batch)
	}
	return localRunLogPage{
		Manifest: page.Manifest, Executor: page.Executor, Batches: batches,
		Next: formatRunLogPosition(page.Next), More: page.More, CoveredThrough: formatRunLogPosition(page.CoveredThrough),
	}
}

func publicRunLogPages(pages []studio.RunLogPage) []localRunLogPage {
	out := make([]localRunLogPage, len(pages))
	for i, page := range pages {
		out[i] = publicRunLogPage(page)
	}
	return out
}

func publicRunLogReplay(page studio.RunLogReplayPage) localRunLogReplayPage {
	batches := make([]localRunLogBatch, len(page.Batches))
	for i, batch := range page.Batches {
		batches[i] = publicRunLogBatch(batch)
	}
	return localRunLogReplayPage{Batches: batches, Through: formatRunLogPosition(page.Through), More: page.More}
}

func queryRunLogs(ctx context.Context, rt *bridgeRuntime, q localLogsQuery) (localLogsResult, error) {
	if !localOwnerIdentity(string(q.Task)) {
		return localLogsResult{}, errLocalJSON
	}
	switch {
	case q.Scope == "" && q.After == "" && q.Snapshot == nil:
		return freshRunLogs(ctx, rt, q)
	case q.Scope != "" && q.After == "" && q.Snapshot != nil:
		return resumeRunLogSnapshot(ctx, rt, q)
	case q.Scope != "" && q.After != "" && q.Snapshot == nil:
		return reconnectRunLogs(ctx, rt, q)
	default:
		return localLogsResult{}, errLocalJSON
	}
}

func freshRunLogs(ctx context.Context, rt *bridgeRuntime, q localLogsQuery) (localLogsResult, error) {
	cut, err := rt.agents.store.OpenRunLogSnapshot(ctx, string(q.Project), string(q.Goal), string(q.Task))
	if err != nil {
		return localLogsResult{}, err
	}
	return readRunLogSnapshotPage(ctx, rt, q, cut)
}

func resumeRunLogSnapshot(ctx context.Context, rt *bridgeRuntime, q localLogsQuery) (localLogsResult, error) {
	position, high, candidateHigh, err := parseSnapshotCursor(*q.Snapshot)
	if err != nil {
		return localLogsResult{}, errLocalJSON
	}
	cut, err := rt.agents.store.ResumeRunLogSnapshot(ctx, string(q.Project), string(q.Goal), string(q.Task), high, candidateHigh)
	if err != nil {
		return localLogsResult{}, err
	}
	return readRunLogSnapshotPageAt(ctx, rt, q, cut, position)
}

func readRunLogSnapshotPage(ctx context.Context, rt *bridgeRuntime, q localLogsQuery, cut *studio.RunLogSnapshot) (localLogsResult, error) {
	return readRunLogSnapshotPageAt(ctx, rt, q, cut, studio.RunLogSnapshotPosition{})
}

func readRunLogSnapshotPageAt(ctx context.Context, rt *bridgeRuntime, q localLogsQuery, cut *studio.RunLogSnapshot, position studio.RunLogSnapshotPosition) (localLogsResult, error) {
	receipt, err := rt.root.flow.QueryTaskLineage(ctx, q.Project, q.Goal, q.Task)
	if err != nil {
		return localLogsResult{}, err
	}
	if q.Scope != "" && q.Scope != runLogScope(receipt) {
		return localLogsResult{}, errRunLogScopeChanged
	}
	if position.Phase == "inputs" {
		return readTaskInputSnapshot(ctx, rt, q, cut, receipt)
	}
	candidates, issues := reconcileRunLogCandidates(receipt, cut.Candidates())
	if err = cut.SelectCandidates(candidates); err != nil {
		return localLogsResult{}, err
	}
	page, err := cut.QueryPage(ctx, position, runLogSnapshotBytes)
	if err != nil {
		return localLogsResult{}, err
	}
	out := localLogsResult{
		Scope: runLogScope(receipt), CoveredThrough: formatRunLogPosition(cut.HighWater()), Pages: publicRunLogPages(page.Pages),
		Replay: localRunLogReplayPage{Batches: []localRunLogBatch{}}, Issues: issues,
	}
	if page.More {
		cursor := formatSnapshotCursor(cut, page.Next)
		out.Snapshot = &cursor
		return out, nil
	}
	inputs, _, _, err := taskInputLogPage(ctx, rt, q, 0, cut.HighWater())
	if err != nil {
		return localLogsResult{}, err
	}
	if len(inputs) > 0 {
		cursor := formatSnapshotCursor(cut, studio.RunLogSnapshotPosition{Phase: "inputs"})
		cursor.Inputs = "0"
		out.Snapshot = &cursor
		return out, nil
	}
	return catchUpRunLogs(ctx, rt, q, receipt, candidates, &out, cut.HighWater())
}

func reconnectRunLogs(ctx context.Context, rt *bridgeRuntime, q localLogsQuery) (localLogsResult, error) {
	after, err := parseRunLogPosition(q.After)
	if err != nil {
		return localLogsResult{}, errLocalJSON
	}
	receipt, err := rt.root.flow.QueryTaskLineage(ctx, q.Project, q.Goal, q.Task)
	if err != nil {
		return localLogsResult{}, err
	}
	if q.Scope != runLogScope(receipt) {
		return localLogsResult{}, errRunLogScopeChanged
	}
	return catchUpRunLogs(ctx, rt, q, receipt, nil, nil, after)
}

func catchUpRunLogs(ctx context.Context, rt *bridgeRuntime, q localLogsQuery, receipt flow.TaskLineageReceipt, base []studio.RunLogCandidate, out *localLogsResult, after int64) (localLogsResult, error) {
	if out == nil {
		out = &localLogsResult{
			Scope: runLogScope(receipt), CoveredThrough: formatRunLogPosition(after), Pages: []localRunLogPage{},
			Replay: localRunLogReplayPage{Batches: []localRunLogBatch{}}, Issues: []localRunLogIssue{},
		}
	}
	subscription, high, err := rt.agents.store.SubscribeProjectRunLog(ctx, string(q.Project), runLogsResponseBytes)
	if err != nil {
		return localLogsResult{}, err
	}
	defer func() { subscription.Cancel(); subscription.Wait() }()
	if after > high {
		return localLogsResult{}, errLocalJSON
	}
	verified, err := rt.root.flow.QueryTaskLineage(ctx, q.Project, q.Goal, q.Task)
	if err != nil || !sameTaskLineage(receipt, verified) {
		return localLogsResult{}, errors.Join(err, errRunLogScopeChanged)
	}
	tail, err := rt.agents.store.OpenRunLogSnapshot(ctx, string(q.Project), string(q.Goal), string(q.Task))
	if err != nil {
		return localLogsResult{}, err
	}
	candidates, issues := reconcileRunLogCandidates(verified, tail.Candidates())
	out.Issues = appendRunLogIssues(out.Issues, issues...)
	inputs, inputThrough, inputMore, err := taskInputLogPage(ctx, rt, q, after, high)
	if err != nil {
		return localLogsResult{}, err
	}
	if inputMore {
		high = inputThrough
	}
	sources := runLogReplaySources(candidates, base, out, after, high)
	if len(sources) != 0 {
		var replay studio.RunLogReplayPage
		replay, err = rt.agents.store.ReplayRunLogs(ctx, sources, high, runLogsResponseBytes)
		if err != nil {
			return localLogsResult{}, err
		}
		out.Replay = publicRunLogReplay(replay)
	} else {
		out.Replay.Through = formatRunLogPosition(high)
	}
	mergeTaskInputReplay(out, inputs, inputMore)
	finalReceipt, err := rt.root.flow.QueryTaskLineage(ctx, q.Project, q.Goal, q.Task)
	if err != nil || !sameTaskLineage(verified, finalReceipt) {
		return localLogsResult{}, errors.Join(err, errRunLogScopeChanged)
	}
	out.ReadyThrough = out.Replay.Through
	return *out, nil
}

func runLogReplaySources(candidates, base []studio.RunLogCandidate, out *localLogsResult, after, high int64) []studio.RunLogReplaySource {
	baseRuns := candidateIDs(base)
	sources := make([]studio.RunLogReplaySource, 0, len(candidates))
	for _, candidate := range candidates {
		start := after
		if base != nil && !baseRuns[candidate.Manifest.ID] {
			start = 0
			out.Pages = append(out.Pages, localRunLogPage{Manifest: candidate.Manifest, Executor: candidate.Executor, Batches: []localRunLogBatch{}, Next: formatRunLogPosition(high), CoveredThrough: formatRunLogPosition(high)})
		}
		sources = append(sources, studio.RunLogReplaySource{Candidate: candidate, After: start})
	}
	return sources
}

func candidateIDs(candidates []studio.RunLogCandidate) map[studio.AgentRunID]bool {
	out := make(map[studio.AgentRunID]bool, len(candidates))
	for _, candidate := range candidates {
		out[candidate.Manifest.ID] = true
	}
	return out
}

func reconcileRunLogCandidates(receipt flow.TaskLineageReceipt, candidates []studio.RunLogCandidate) ([]studio.RunLogCandidate, []localRunLogIssue) {
	allowed := make(map[string]flow.TaskLineageExecution, len(receipt.AllowedExecutions))
	for _, run := range receipt.AllowedExecutions {
		allowed[run.Run] = run
	}
	out := make([]studio.RunLogCandidate, 0, len(candidates))
	issues := []localRunLogIssue{}
	for _, candidate := range candidates {
		manifest := candidate.Manifest
		run, ok := allowed[manifest.Execution]
		if !ok {
			continue
		}
		if manifest.Lane.Room.Project != string(receipt.Project) || manifest.Goal != string(receipt.Goal) || manifest.Task != string(receipt.Task) || manifest.WorkUnit != string(run.WorkUnit) || candidate.WorkflowRun != run.WorkflowRun {
			issues = appendRunLogIssues(issues, localRunLogIssue{"studio", "manifest_identity_mismatch", manifest.ID})
			continue
		}
		out = append(out, candidate)
	}
	return out, issues
}

func appendRunLogIssues(current []localRunLogIssue, additions ...localRunLogIssue) []localRunLogIssue {
	for _, addition := range additions {
		if !slices.Contains(current, addition) {
			current = append(current, addition)
		}
	}
	return current
}

func (h *LocalAPI) streamRunLogCandidates(ctx context.Context, q localRunLogStreamQuery, receipt flow.TaskLineageReceipt) ([]studio.RunLogCandidate, []localRunLogIssue, error) {
	cut, err := h.streamRT.agents.store.OpenRunLogSnapshot(ctx, string(q.Project), string(q.Goal), string(q.Task))
	if err != nil {
		return nil, nil, err
	}
	candidates, issues := reconcileRunLogCandidates(receipt, cut.Candidates())
	return candidates, issues, nil
}

func runLogCandidateHasIssue(issues []localRunLogIssue, run studio.AgentRunID) bool {
	return slices.ContainsFunc(issues, func(issue localRunLogIssue) bool { return issue.Run == run })
}

func runLogScope(receipt flow.TaskLineageReceipt) string {
	raw, _ := json.Marshal(struct {
		Project  flow.ProjectKey
		Goal     flow.GoalID
		Task     flow.TaskID
		Revision [32]byte
	}{receipt.Project, receipt.Goal, receipt.Task, receipt.Revision})
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func sameTaskLineage(a, b flow.TaskLineageReceipt) bool {
	return a.Project == b.Project && a.Goal == b.Goal && a.Task == b.Task && a.Revision == b.Revision
}

func parseRunLogPosition(value string) (int64, error) {
	if value == "" || value != "0" && value[0] == '0' {
		return 0, errLocalJSON
	}
	position, err := strconv.ParseInt(value, 10, 64)
	if err != nil || position < 0 || strconv.FormatInt(position, 10) != value {
		return 0, errLocalJSON
	}
	return position, nil
}

func formatRunLogPosition(position int64) string { return strconv.FormatInt(position, 10) }

func parseSnapshotCursor(cursor localRunLogSnapshotCursor) (studio.RunLogSnapshotPosition, int64, int64, error) {
	if cursor.Phase == "" {
		return studio.RunLogSnapshotPosition{}, 0, 0, errLocalJSON
	}
	values := []*string{&cursor.Through, &cursor.CandidateThrough, &cursor.Candidate, &cursor.Dispatch, &cursor.Target, &cursor.Sequence}
	parsed := make([]int64, len(values))
	for i, value := range values {
		position, err := parseRunLogPosition(*value)
		if err != nil {
			return studio.RunLogSnapshotPosition{}, 0, 0, err
		}
		parsed[i] = position
	}
	return studio.RunLogSnapshotPosition{Phase: cursor.Phase, Candidate: parsed[2], Dispatch: parsed[3], Target: parsed[4], Sequence: parsed[5]}, parsed[0], parsed[1], nil
}

func formatSnapshotCursor(cut *studio.RunLogSnapshot, position studio.RunLogSnapshotPosition) localRunLogSnapshotCursor {
	return localRunLogSnapshotCursor{
		Through: formatRunLogPosition(cut.HighWater()), CandidateThrough: formatRunLogPosition(cut.CandidateHighWater()), Phase: position.Phase,
		Candidate: formatRunLogPosition(position.Candidate), Dispatch: formatRunLogPosition(position.Dispatch), Target: formatRunLogPosition(position.Target), Sequence: formatRunLogPosition(position.Sequence),
	}
}
