package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"strings"
	"unicode/utf8"
)

func (s *store) validateIntegrationAdmission(ctx context.Context, tx *sql.Tx, c AdmitIntegrationCommand) error {
	q := c.Request
	if err := s.authenticateIntegrationClaim(ctx, tx, q); err != nil {
		return err
	}
	snapshot, _, err := loadClaimSnapshot(ctx, tx, ClaimCommand{Project: q.Project, Goal: q.Goal}, s.runtime.policy.Capacity)
	if err != nil {
		return err
	}
	task := lineageTask(snapshot.Bundle, q.Task)
	if err := validateIntegrationReservation(ctx, tx, q, task); err != nil {
		return err
	}
	material, err := readClaimDefinition(ctx, tx, q)
	if err != nil {
		return err
	}
	material, err = readClaimInputs(ctx, tx, q, material)
	if err != nil {
		return err
	}
	if err := validateIntegrationEvidence(c.Candidate, *q.Integration, material.Inputs); err != nil {
		return err
	}
	if err := validateIntegrationProducers(ctx, tx, q, task, material.Inputs); err != nil {
		return err
	}
	return validateIntegrationReadiness(ctx, tx, c)
}

func (s *store) authenticateIntegrationClaim(ctx context.Context, tx *sql.Tx, q ExecutionRequest) error {
	if s.runtime.epoch == 0 || q.Epoch != s.runtime.epoch || q.Integration == nil {
		return ErrStaleRun
	}
	held, err := effectiveExecutionHoldForRun(ctx, tx, q.Project, q.RunID)
	if err != nil {
		return err
	}
	if held {
		return ErrExecutionHeld
	}
	deadline, ok := s.runtime.deadlines[q.RunID]
	if !ok || !s.runtime.policy.Now().Before(deadline) {
		return ErrStaleRun
	}
	if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
		return err
	}
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM flow_tasks t JOIN flow_nodes n ON n.project=t.project AND n.task_id=t.id AND n.graph_id=t.graph_id AND n.graph_revision=t.graph_revision WHERE t.project=? AND t.id=? AND t.state='active' AND n.id=? AND n.state='running')`, q.Project, q.Task, q.Node).Scan(&active); err != nil {
		return err
	}
	if !active {
		return ErrStaleRun
	}
	return nil
}

func validateIntegrationReservation(ctx context.Context, tx *sql.Tx, q ExecutionRequest, task Task) error {
	binding, ok := developmentBinding(task.Graph, q.Node)
	if !ok || binding.Retired || binding.Stage != DevelopmentPublish {
		return ErrStaleRun
	}
	entry, allowed, err := integrationClaimEntry(ctx, tx, task, q.Project, q.Node)
	if err != nil {
		return err
	}
	if !allowed || entry == nil || !reflect.DeepEqual(entry, q.Integration) {
		return ErrStaleRun
	}
	return nil
}

func validateIntegrationEvidence(c IntegrationCandidateEvidence, entry IntegrationEntry, inputs map[string]ClaimArtifact) error {
	if !validReviewBinding(c.Binding) || !reviewObjectID(c.ImplementationCommit) || c.IntegrationGitTargetKey != entry.IntegrationGitTargetKey || !validIntegrationRef(c.IntegrationBranchRef) || c.PrepareRun != inputs["preparation"].Binding.ProducerRun {
		return ErrInvalidResult
	}
	var prepared struct {
		Candidate *ReviewCandidateReference
		Conflict  any
	}
	if err := decodeReviewJSON(inputs["preparation"].Payload, &prepared); err != nil {
		return err
	}
	if prepared.Candidate == nil || prepared.Conflict != nil || *prepared.Candidate != c.Binding.Candidate {
		return ErrInvalidResult
	}
	var gate ReviewGateEvidence
	if err := decodeReviewJSON(inputs["gate"].Payload, &gate); err != nil {
		return err
	}
	if gate.Binding != c.Binding || gate.Outcome != "pass" {
		return ErrInvalidResult
	}
	return validateReviewVerdict(inputs["review"].Payload, string(DevelopmentReviewPassed), gate)
}

func validateIntegrationProducerResult(raw, fixed []byte, stage DevelopmentStage, outcome DevelopmentOutcome, inputs map[string]ClaimArtifact) error {
	var result SettleCommand
	var bound map[string]ArtifactBinding
	if json.Unmarshal(raw, &result) != nil || json.Unmarshal(fixed, &bound) != nil || result.Outcome != string(outcome) || result.Class != "success" || result.EffectState != "settled" {
		return ErrInvalidResult
	}
	if stage != DevelopmentPrepare && bound["preparation"] != inputs["preparation"].Binding {
		return ErrInvalidResult
	}
	if stage == DevelopmentReview && bound["gate"] != inputs["gate"].Binding {
		return ErrInvalidResult
	}
	return nil
}

func validIntegrationRef(ref string) bool {
	if !utf8.ValidString(ref) || !strings.HasPrefix(ref, "refs/heads/") || strings.ContainsAny(ref, " ~^:?*[\\\x00\r\n\t") || strings.Contains(ref, "..") || strings.Contains(ref, "@{") || strings.HasSuffix(ref, ".") {
		return false
	}
	for _, part := range strings.Split(ref, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	for _, r := range ref {
		if r < 32 || r == 127 {
			return false
		}
	}
	return true
}

// Payload equality alone is insufficient: all producers must be accepted runs
// of the reserved round, and Gate/Review must have consumed these exact inputs.
func validateIntegrationProducers(ctx context.Context, tx *sql.Tx, q ExecutionRequest, task Task, inputs map[string]ClaimArtifact) error {
	stages := []struct {
		port    string
		stage   DevelopmentStage
		outcome DevelopmentOutcome
	}{
		{"preparation", DevelopmentPrepare, DevelopmentClean},
		{"gate", DevelopmentGate, DevelopmentGatePassed},
		{"review", DevelopmentReview, DevelopmentReviewPassed},
	}
	for _, stage := range stages {
		artifact := inputs[stage.port]
		var node NodeID
		var graph GraphID
		var state string
		var raw, fixed []byte
		err := tx.QueryRowContext(ctx, `SELECT r.node_id,r.graph_id,r.state,r.result,r.fixed_inputs FROM flow_runs r JOIN flow_nodes n ON n.project=r.project AND n.graph_id=r.graph_id AND n.id=r.node_id AND n.accepted_run_id=r.id WHERE r.project=? AND r.id=? AND n.graph_revision=?`, q.Project, artifact.Binding.ProducerRun, task.Graph.Revision.Revision).Scan(&node, &graph, &state, &raw, &fixed)
		if err != nil {
			return err
		}
		raw, accepted, err := operationProducerResult(ctx, tx, q.Project, artifact.Binding.ProducerRun, state, raw)
		if err != nil {
			return err
		}
		b, ok := developmentBinding(task.Graph, node)
		if !ok || b.Retired || b.Stage != stage.stage || !integrationOwnsStage(*q.Integration, q.Project, task, b) || graph != q.ExecutionGraph.ID || !accepted {
			return ErrInvalidResult
		}
		if err := validateIntegrationProducerResult(raw, fixed, stage.stage, stage.outcome, inputs); err != nil {
			return err
		}
	}
	return nil
}
