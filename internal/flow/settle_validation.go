package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"unicode/utf8"
)

// Validate text before JSON encoding or receipt replay: encoding/json replaces
// malformed UTF-8 rather than reporting it as invalid executor evidence.
func validateResultUTF8(c SettleCommand) error {
	if c.FindingsResolved != nil {
		if err := validateUTF8Value(reflect.ValueOf(c.FindingsResolved), "findings_resolved"); err != nil {
			return ErrInvalidResult
		}
	}
	if c.Completion != nil {
		if err := validateCompletionEvidence(*c.Completion); err != nil {
			return ErrInvalidResult
		}
	}
	texts := []string{string(c.Project), c.CommandID, c.RunID, c.ClaimToken,
		c.ResultID, c.AgentRun, c.AssignedAgent, c.Class, c.Reason, c.Outcome, c.EffectState, string(c.ReplayClass),
		c.RemainingWork, c.BudgetEvidence, c.TokenAssessment}
	if v := c.ReviewIntegration; v != nil {
		texts = append(texts, v.IntegrationGitTargetKey, v.IntegrationBranchRef, v.ImplementationCommit, v.PrepareRun, v.Binding.Candidate.Object, v.Binding.Gate.Path, v.Binding.Head, v.Binding.Commit, v.Binding.Tree)
	}
	for _, a := range c.Outputs {
		texts = append(texts, a.Port, a.Type)
		texts = append(texts, a.Sources...)
	}
	for _, call := range c.Calls {
		texts = append(texts, call.AgentRun, call.Invocation, call.Dispatch, call.Provider, call.Group, call.Account, call.Model, call.Purpose, call.State, call.Reference)
	}
	for _, text := range texts {
		if !utf8.ValidString(text) {
			return ErrInvalidResult
		}
	}
	if c.Stop != nil {
		if err := validateUTF8Value(reflect.ValueOf(c.Stop), "stop"); err != nil {
			return ErrInvalidResult
		}
	}
	return nil
}

func validateResultIdentity(c SettleCommand) error {
	for _, s := range []string{c.RunID, c.ResultID, c.ClaimToken} {
		if blank(s) || !utf8.ValidString(s) {
			return ErrInvalidResult
		}
	}
	if c.Epoch <= 0 {
		return ErrInvalidResult
	}
	studioIdentity := c.AgentRun != "" || c.AssignedAgent != "" || c.CrewRevision != 0 || c.CrewDigest != [32]byte{} || c.ManifestDigest != [32]byte{}
	if studioIdentity && (blank(c.AgentRun) || blank(c.AssignedAgent) || c.CrewRevision == 0 || c.CrewDigest == [32]byte{} || c.ManifestDigest == [32]byte{}) {
		return ErrInvalidResult
	}
	return validateCallObservations(c.AgentRun, c.Calls)
}

func validateCallObservations(agentRun string, calls []ExecutionCallObservation) error {
	seen := make(map[string]bool, len(calls))
	for _, call := range calls {
		id := callObservationIdentity(call)
		if invalidCallObservation(agentRun, call, seen[id]) {
			return ErrInvalidResult
		}
		if call.State != "not_dispatched" && call.State != "terminated" && call.State != "effect_unknown" {
			return ErrInvalidResult
		}
		seen[id] = true
	}
	return nil
}

func invalidCallObservation(agentRun string, call ExecutionCallObservation, duplicate bool) bool {
	for _, invalid := range []bool{
		blank(call.AgentRun), call.AgentRun != agentRun, blank(call.Invocation), blank(call.Dispatch),
		blank(call.Provider), blank(call.Account), blank(call.Model), blank(call.Purpose),
		blank(call.Reference), call.EvidenceDigest == [32]byte{}, duplicate,
	} {
		if invalid {
			return true
		}
	}
	return false
}
func validateSettlement(c SettleCommand, n WorkUnit) error {
	if err := validatePrerequisiteResult(c); err != nil {
		return err
	}
	if err := validateWorkStopResult(c); err != nil {
		return err
	}
	if _, err := decideFailure(c, *n.Policy, 0); err != nil {
		return err
	}
	if c.Class == "success" && c.EffectState == "settled" {
		return validateSuccess(c, n)
	}
	if len(c.Outputs) != 0 && c.EffectState == "settled" && c.Class != "effect_unknown" {
		return ErrInvalidResult
	}
	return nil
}

func validateWorkStopResult(c SettleCommand) error {
	if c.Stop == nil {
		return validateAbsentWorkStop(c.Reason)
	}
	if c.Class != "parked" || c.EffectState != "settled" || len(c.Outputs) != 0 || c.Outcome != "" {
		return ErrInvalidResult
	}
	if err := validateWorkStopPrerequisite(c); err != nil {
		return err
	}
	return validateWorkStopContent(c.RemainingWork, c.Stop)
}

func validateAbsentWorkStop(reason string) error {
	if reason == "work_blocked" || reason == "missing_prerequisite" {
		return ErrInvalidResult
	}
	return nil
}

func validateWorkStopPrerequisite(c SettleCommand) error {
	if c.Reason != "work_blocked" && c.Reason != "missing_prerequisite" {
		return ErrInvalidResult
	}
	if c.Reason == "missing_prerequisite" && (c.Prerequisite == nil || c.Stop.MissingPrerequisite == nil || *c.Prerequisite != *c.Stop.MissingPrerequisite) {
		return ErrInvalidResult
	}
	if c.Reason == "work_blocked" && (c.Prerequisite != nil || c.Stop.MissingPrerequisite != nil) {
		return ErrInvalidResult
	}
	return nil
}

func validateWorkStopContent(remainingWork string, stop *WorkStop) error {
	if blank(stop.Reason) || stop.Completed == nil || blank(stop.ResumeCondition) || blank(stop.NextAction) || len(stop.Remaining) == 0 || len(stop.Evidence) == 0 {
		return ErrInvalidResult
	}
	if remainingWork != strings.Join(stop.Remaining, "\n") {
		return ErrInvalidResult
	}
	for _, values := range [][]string{stop.Completed, stop.Remaining, stop.Evidence} {
		for _, value := range values {
			if blank(value) {
				return ErrInvalidResult
			}
		}
	}
	return nil
}

func validateSuccess(c SettleCommand, n WorkUnit) error {
	if c.Class != "success" || c.EffectState != "settled" {
		return ErrUnsupportedResult
	}
	if c.ReplayClass != ReplayUnknown && c.ReplayClass != ReplaySideEffectFree {
		return ErrInvalidResult
	}
	declared := false
	for _, s := range n.Outcomes {
		if s == c.Outcome {
			declared = true
		}
	}
	if !declared || len(c.Outputs) != len(n.Outputs) {
		return ErrInvalidResult
	}
	ports := make(map[string]Port)
	for _, p := range n.Outputs {
		ports[p.Name] = p
	}
	for _, a := range c.Outputs {
		p, ok := ports[a.Port]
		if !ok {
			return ErrInvalidResult
		}
		delete(ports, a.Port)
		if err := validateArtifact(a, p); err != nil {
			return err
		}
	}
	return nil
}
func validateArtifact(a ArtifactOutput, p Port) error {
	if a.Type != p.Type {
		return ErrInvalidResult
	}
	if len(a.Payload) > 1048576 || sha256.Sum256(a.Payload) != a.Digest {
		return ErrInvalidResult
	}
	seen := make(map[string]bool)
	for _, s := range a.Sources {
		if blank(s) || !utf8.ValidString(s) || seen[s] {
			return ErrInvalidResult
		}
		seen[s] = true
	}
	return nil
}
func (s *store) settlementRun(ctx context.Context, tx *sql.Tx, c SettleCommand) (ExecutionRequest, WorkUnit, error) {
	q, err := s.observationRun(ctx, tx, c)
	if err != nil {
		return q, WorkUnit{}, err
	}
	snapshot, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: c.Project, Goal: q.Goal})
	if err != nil {
		return q, WorkUnit{}, err
	}
	return settlementLineage(ctx, tx, q, snapshot)
}

// Occupancy belongs to the immutable execution, even after a newer Start.
// Business acceptance separately requires the current workflow above.
func (s *store) observationRun(ctx context.Context, tx *sql.Tx, c SettleCommand) (ExecutionRequest, error) {
	var q ExecutionRequest
	if s.runtime.epoch == 0 {
		return q, ErrStaleRun
	}
	var state, token string
	var epoch int64
	var current bool
	var resultID sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT r.state,r.epoch,r.claim_token,r.result_id,r.workflow_id,r.work_unit,r.task_graph_id,r.task_graph_revision,t.goal_id,t.task_id,
 EXISTS(SELECT 1 FROM flow_current_workflows current WHERE current.project=r.project AND current.workflow_id=r.workflow_id)
 FROM flow_execution_records r JOIN flow_workflows t ON t.project=r.project AND t.id=r.workflow_id
 WHERE r.project=? AND r.id=?`, c.Project, c.RunID).Scan(&state, &epoch, &token, &resultID, &q.WorkflowRun, &q.WorkUnit, &q.TaskGraph.ID, &q.TaskGraph.Revision, &q.Goal, &q.Task, &current)
	if errors.Is(err, sql.ErrNoRows) {
		return q, ErrStaleRun
	}
	if err != nil {
		return q, err
	}
	if resultID.Valid {
		return q, ErrIdempotencyConflict
	}
	if err = s.validateObservationClaim(c, state, epoch, token, current); err != nil {
		return q, err
	}
	q.Project, q.RunID = c.Project, c.RunID
	u, err := readWorkUnit(ctx, tx, q.Project, q.WorkflowRun, q.WorkUnit)
	if err != nil {
		return q, err
	}
	return authenticateExecutionOriginMaterial(ctx, tx, q, u)
}

// A retired execution can report its exact old receipt after restart, but can
// neither renew a claim nor gain dispatch authority. Current claims keep leases.
func (s *store) validateObservationClaim(c SettleCommand, state string, epoch int64, token string, current bool) error {
	if epoch != c.Epoch || token != c.ClaimToken {
		return ErrStaleRun
	}
	if state != "running" && state != "observed" && (current || state != "interrupted") {
		return ErrStaleRun
	}
	if current && state == "running" && (c.Epoch != s.runtime.epoch || s.runtime.policy.Now == nil || !s.runtime.policy.Now().Before(s.runtime.deadlines[c.RunID])) {
		return ErrStaleRun
	}
	return nil
}
func settlementDefinition(b GoalBundle, q ExecutionRequest) (WorkUnit, error) {
	if b.Graph.ID != q.TaskGraph.ID || b.Graph.Revision != q.TaskGraph.Revision {
		return WorkUnit{}, ErrStaleRun
	}
	for _, t := range b.Tasks {
		if t.ID != q.Task {
			continue
		}
		if t.Workflow.WorkflowRun != q.WorkflowRun {
			return WorkUnit{}, ErrStaleRun
		}
		for _, node := range t.Workflow.Units {
			if node.ID == q.WorkUnit {
				return node, nil
			}
		}
	}
	return WorkUnit{}, ErrStaleRun
}
