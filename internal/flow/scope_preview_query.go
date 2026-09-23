package flow

import (
	"context"
	"database/sql"
	"errors"
	"time"
	"unicode/utf8"
)

// PreviewExecutionScope reads all admitted current Goals, Run/effect evidence and
// shared capacity in one transaction. It never invokes Claim, reserves resources,
// refreshes an integration queue or persists a receipt. The result grants no
// execution authority. Scope revision and membership come from durable approval
// in the same transaction; revision zero denotes no approved scope.
func (r Root) PreviewExecutionScope(ctx context.Context, request ScopePreviewRequest) (out ExecutionScopePreview, err error) {
	if blank(request.Project) || !utf8.ValidString(string(request.Project)) {
		return out, invalid(InvalidScope, "preview.project", "valid Project identity required")
	}
	request.Resources, err = normalizePreviewResources(request.Resources)
	if err != nil {
		return out, err
	}
	if r.store == nil {
		return out, ErrRuntimeUnavailable
	}
	s := r.store
	s.admission.Lock()
	defer s.admission.Unlock()
	s.writer.Lock()
	defer s.writer.Unlock()
	if s.closed || s.runtime.epoch == 0 {
		return out, ErrRuntimeUnavailable
	}
	conn, err := s.connection(ctx)
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() {
		if e := tx.Rollback(); !errors.Is(e, sql.ErrTxDone) {
			err = errors.Join(err, e)
		}
	}()
	snapshot, err := loadScopePreviewSnapshot(ctx, tx, request.Project, request.Selection, &s.runtime)
	if err != nil {
		return out, err
	}
	out, err = buildScopePreview(request, snapshot)
	if err != nil {
		return ExecutionScopePreview{}, err
	}
	if err = observeScopeCandidates(ctx, tx, request, snapshot, &out); err != nil {
		return ExecutionScopePreview{}, err
	}
	return out, nil
}

func normalizePreviewResources(in map[GoalID]map[NodeID]ExecutionResources) (map[GoalID]map[NodeID]ExecutionResources, error) {
	if in == nil {
		return nil, nil
	}
	out := make(map[GoalID]map[NodeID]ExecutionResources, len(in))
	for goal, nodes := range in {
		if blank(goal) || !utf8.ValidString(string(goal)) || nodes == nil {
			return nil, invalid(InvalidScope, "preview.resources", "explicit Goal resource map required")
		}
		normalized, err := normalizeExecutionResources(nodes)
		if err != nil {
			return nil, err
		}
		out[goal] = normalized
	}
	return out, nil
}

func loadScopePreviewSnapshot(ctx context.Context, tx *sql.Tx, project ProjectKey, selection ExecutionScopeSelection, rt *runtimeState) (scopePreviewSnapshot, error) {
	s := scopePreviewSnapshot{Observation: DecisionObservation{Capacity: rt.policy.Capacity}}
	active, err := loadExecutionScope(ctx, tx, project)
	if err != nil {
		return s, err
	}
	s.Revision, s.Members = active.Revision, active.Members
	if selection.Mode == "" {
		selection = scopeSelectionForMembers(s.Members)
	}
	s.Policy, s.ProjectAvailable, err = loadExecutionPolicyAvailability(ctx, tx, project)
	if err != nil {
		return s, err
	}
	s.Control, err = loadExecutionControl(ctx, tx, project)
	if err != nil {
		return s, err
	}
	graphs, err := loadScopeGoalInventory(ctx, tx, project)
	if err != nil {
		return s, err
	}
	s.Graphs = graphs
	// Freeze the monotonic observation once across Goals without resetting retry
	// anchors. The shallow copy intentionally shares the runtime's retry map.
	clock := *rt
	now := rt.policy.Now()
	clock.policy.Now = func() time.Time { return now }
	for _, graph := range graphs {
		if !scopeGoalSelected(selection, graph.Goal) {
			continue
		}
		goal := graph.Goal
		var q RuntimeQuery
		q.Snapshot, q.Observation, err = loadClaimSnapshot(ctx, tx, ClaimCommand{Project: project, Goal: goal}, rt.policy.Capacity)
		if err != nil {
			return s, err
		}
		if err = loadRuntimeEvidence(ctx, tx, &q); err != nil {
			return s, err
		}
		clock.observeRetries(&q.Snapshot)
		q.RetryAfter = clock.nextRetryDelay(q.Snapshot)
		s.Goals = append(s.Goals, q)
	}
	s.Observation.ActiveSlots, err = activeExecutionSlots(ctx, tx, "", "", 0)
	if err != nil {
		return s, err
	}
	err = tx.QueryRowContext(ctx, "SELECT count(*) FROM flow_slots WHERE state='quarantined'").Scan(&s.Observation.QuarantinedSlots)
	if err != nil {
		return s, err
	}
	if err = validateObservation(s.Observation); err != nil {
		return s, err
	}
	s.Runs, err = loadScopeExistingRuns(ctx, tx, project)
	return s, err
}

func loadScopeGoalInventory(ctx context.Context, tx *sql.Tx, project ProjectKey) ([]ScopeGraphRevision, error) {
	rows, err := tx.QueryContext(ctx, `SELECT o.id,o.graph_id,o.graph_revision,g.content_digest,o.state
 FROM flow_goals o LEFT JOIN flow_graphs g ON g.project=o.project AND g.id=o.graph_id AND g.revision=o.graph_revision
 WHERE o.project=? AND o.graph_id IS NOT NULL ORDER BY o.id`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var graphs []ScopeGraphRevision
	for rows.Next() {
		var graph ScopeGraphRevision
		var digest []byte
		var state string
		if err := rows.Scan(&graph.Goal, &graph.Graph.ID, &graph.Graph.Revision, &digest, &state); err != nil {
			return nil, err
		}
		if len(digest) != len(graph.Graph.ContentDigest) {
			return nil, &IntegrityError{Detail: "current Goal Graph missing from scope inventory"}
		}
		copy(graph.Graph.ContentDigest[:], digest)
		switch state {
		case string(GoalActive), string(GoalParked), string(GoalSucceeded), string(GoalFailed):
			graphs = append(graphs, graph)
		case "draft", "canceled", "superseded":
		default:
			return nil, &IntegrityError{Detail: "unknown current Goal state in scope preview"}
		}
	}
	return graphs, rows.Err()
}

func scopeGoalSelected(selection ExecutionScopeSelection, goal GoalID) bool {
	if selection.Mode == ScopeProject {
		return true
	}
	for _, selected := range selection.Goals {
		if selected == goal {
			return true
		}
	}
	for _, endpoint := range selection.Endpoints {
		if endpoint.Goal == goal {
			return true
		}
	}
	return false
}

func scopeSelectionForMembers(members []ScopeTaskRef) ExecutionScopeSelection {
	selection := ExecutionScopeSelection{Mode: ScopeGoals}
	seen := map[GoalID]bool{}
	for _, member := range members {
		if !seen[member.Goal] {
			selection.Goals = append(selection.Goals, member.Goal)
			seen[member.Goal] = true
		}
	}
	return selection
}

func loadScopeExistingRuns(ctx context.Context, tx *sql.Tx, project ProjectKey) ([]ScopeExistingRun, error) {
	// Historical graph joins preserve excluded/old-revision Runs and unknown
	// effects even when they no longer appear in a current Node projection.
	rows, err := tx.QueryContext(ctx, `SELECT g.goal_id,g.task_id,r.graph_id,r.graph_revision,g.content_digest,r.node_id,r.id,r.state,COALESCE(s.state,'')
 FROM flow_runs r JOIN flow_graphs g ON g.project=r.project AND g.id=r.graph_id AND g.revision=r.graph_revision
 LEFT JOIN flow_slots s ON s.project=r.project AND s.run_id=r.id
 WHERE r.project=? AND (r.state='running' OR s.state IN ('active','quarantined'))
 ORDER BY g.goal_id,g.task_id,r.node_id,r.id`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []ScopeExistingRun
	for rows.Next() {
		var run ScopeExistingRun
		var digest []byte
		if err := rows.Scan(&run.Ref.Goal, &run.Ref.Task, &run.Graph.ID, &run.Graph.Revision, &digest, &run.Node, &run.Run, &run.State, &run.SlotState); err != nil {
			return nil, err
		}
		if len(digest) != 32 {
			return nil, &IntegrityError{Detail: "invalid existing Run Graph digest"}
		}
		copy(run.Graph.ContentDigest[:], digest)
		runs = append(runs, run)
	}
	return runs, rows.Err()
}
