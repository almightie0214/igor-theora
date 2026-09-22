package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
)

// ReadFixAssignment authenticates the active Fix claim and its sealed assignment
// against its exact source, branch round and implementation input. Review-backed
// and common-Investigation-backed assignments share this boundary; neither may be
// synthesized from Node metadata at Studio/Bridge admission time.
func (r Root) ReadFixAssignment(ctx context.Context, q ExecutionRequest) (FixAssignment, error) {
	material, err := r.ReadClaimMaterial(ctx, q)
	if err != nil {
		return FixAssignment{}, err
	}
	a, err := DecodeFixAssignment(material.Inputs["assignment"].Payload)
	if err != nil {
		return a, err
	}
	if a.Lineage.Project != string(q.Project) || a.Lineage.Goal != string(q.Goal) || a.Lineage.Task != string(q.Task) || a.Lineage.FinalizationNodeRun != material.Inputs["implementation"].Binding.ProducerRun || a.Lineage.ImplementationDigest != material.Inputs["implementation"].Digest {
		return FixAssignment{}, ErrInvalidResult
	}
	err = r.store.write(ctx, func(tx *sql.Tx) error { return authenticateFixAssignment(ctx, tx, q, material, a) })
	if err != nil {
		return FixAssignment{}, err
	}
	return a, nil
}

func authenticateFixAssignment(ctx context.Context, tx *sql.Tx, q ExecutionRequest, material ClaimMaterial, a FixAssignment) error {
	if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
		return err
	}
	g, err := readFixGraph(ctx, tx, q)
	if err != nil {
		return err
	}
	binding, ok := developmentBinding(g, q.Node)
	if !ok || binding.Stage != DevelopmentFix || binding.Round != a.Round {
		return ErrInvalidResult
	}
	if a.Conflict != nil {
		return authenticateConflictFixSource(ctx, tx, q, g, binding, material, a)
	}
	return authenticateReviewOrGateFix(ctx, tx, q, g, binding, material, a)
}

func readFixGraph(ctx context.Context, tx *sql.Tx, q ExecutionRequest) (ExecutionGraph, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT definition FROM flow_graphs WHERE project=? AND id=? AND revision=? AND task_id=?`, q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Task).Scan(&raw); err != nil {
		return ExecutionGraph{}, err
	}
	var g ExecutionGraph
	if json.Unmarshal(raw, &g) != nil {
		return ExecutionGraph{}, ErrInvalidResult
	}
	return g, nil
}

func authenticateReviewOrGateFix(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, binding DevelopmentNodeBinding, material ClaimMaterial, a FixAssignment) error {
	if a.Review == nil && a.Gate == nil {
		return ErrInvalidResult
	}
	var source NodeID
	var raw, inputs []byte
	if err := tx.QueryRowContext(ctx, `SELECT node_id,result,fixed_inputs FROM flow_runs WHERE project=? AND id=? AND graph_id=? AND state='succeeded'`, q.Project, a.Lineage.SourceRun, q.ExecutionGraph.ID).Scan(&source, &raw, &inputs); err != nil {
		return err
	}
	prior, ok := developmentBinding(g, source)
	expectedStage := DevelopmentReview
	if a.Gate != nil {
		expectedStage = DevelopmentGate
	}
	if !ok || prior.Stage != expectedStage || prior.BranchID != binding.BranchID || prior.Round+1 != binding.Round {
		return ErrInvalidResult
	}
	implementation := material.Inputs["implementation"].Binding
	if a.Gate != nil {
		return matchGateFixSource(raw, inputs, implementation, *a.Gate)
	}
	return matchFixSource(raw, inputs, implementation, *a.Review)
}

func authenticateConflictFixSource(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, binding DevelopmentNodeBinding, material ClaimMaterial, a FixAssignment) error {
	source := a.Conflict
	if source == nil || a.Review != nil || a.Gate != nil {
		return ErrInvalidResult
	}
	assignmentInput := material.Inputs["assignment"]
	implementation := material.Inputs["implementation"]
	producer, fixed, err := conflictFixProducerInputs(ctx, tx, q, assignmentInput.Binding.ProducerRun)
	if err != nil {
		return err
	}
	if err = authenticateConflictFixProducer(ctx, tx, q, producer, assignmentInput.Binding.ProducerRun); err != nil {
		return err
	}
	triage := conflictFixTriage(g, producer)
	if triage == nil || triage.Conflict == nil || triage.Round != binding.Round || !reflect.DeepEqual(triage.Conflict.Assignment, a) {
		return ErrInvalidResult
	}
	if err = authenticateConflictFixInputs(ctx, tx, q.Project, fixed, implementation, a, source); err != nil {
		return err
	}
	return authenticateConflictInvestigationDecision(ctx, tx, q, g, triage.Conflict.Analysis, source)
}

func conflictFixProducerInputs(ctx context.Context, tx *sql.Tx, q ExecutionRequest, run string) (NodeID, map[string]ArtifactBinding, error) {
	var producer NodeID
	var fixedRaw []byte
	if err := tx.QueryRowContext(ctx, `SELECT node_id,fixed_inputs FROM flow_runs WHERE project=? AND id=? AND graph_id=? AND state='succeeded'`, q.Project, run, q.ExecutionGraph.ID).Scan(&producer, &fixedRaw); err != nil {
		return "", nil, err
	}
	var fixed map[string]ArtifactBinding
	if json.Unmarshal(fixedRaw, &fixed) != nil {
		return "", nil, ErrInvalidResult
	}
	return producer, fixed, nil
}

func authenticateConflictFixProducer(ctx context.Context, tx *sql.Tx, q ExecutionRequest, producer NodeID, run string) error {
	var state NodeState
	var accepted string
	if err := tx.QueryRowContext(ctx, `SELECT state,COALESCE(accepted_run_id,'') FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, producer).Scan(&state, &accepted); err != nil {
		return err
	}
	if state != NodeSucceeded || accepted != run {
		return ErrInvalidResult
	}
	return nil
}

func conflictFixTriage(g ExecutionGraph, producer NodeID) *ReviewTriageMaterial {
	for i := range g.Nodes {
		if g.Nodes[i].ID == producer {
			return g.Nodes[i].ReviewTriage
		}
	}
	return nil
}

func authenticateConflictFixInputs(ctx context.Context, tx *sql.Tx, project ProjectKey, fixed map[string]ArtifactBinding, implementation ClaimArtifact, a FixAssignment, source *FixAssignmentConflict) error {
	if fixed["implementation"] != implementation.Binding {
		return ErrInvalidResult
	}
	proposalBinding, ok := fixed["proposal"]
	if !ok || proposalBinding.ID != source.ProposalArtifact || proposalBinding.ProducerRun != source.AnalysisRun {
		return ErrInvalidResult
	}
	proposal, err := readClaimArtifact(ctx, tx, project, proposalBinding)
	if err != nil || proposal.Digest != source.ProposalDigest {
		return ErrInvalidResult
	}
	if implementation.Binding.ProducerRun != a.Lineage.FinalizationNodeRun || implementation.Digest != a.Lineage.ImplementationDigest {
		return ErrInvalidResult
	}
	return nil
}

func authenticateConflictInvestigationDecision(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, analysis NodeID, source *FixAssignmentConflict) error {
	definition := conflictInvestigationMaterial(g, analysis)
	if definition == nil || definition.Source.Conflict == nil || definition.Source.Run != source.Source || definition.Source.Incident != source.Incident || definition.Source.Conflict.Identity != source.Notification {
		return ErrInvalidResult
	}
	accepted, err := authenticatedConflictAnalysisRun(ctx, tx, q, analysis, source.AnalysisRun)
	if err != nil {
		return err
	}
	if err = authenticateConflictProposal(ctx, tx, q.Project, accepted, source); err != nil {
		return err
	}
	evidence, err := authenticatedConflictDecision(ctx, tx, q.Project, source)
	if err != nil {
		return err
	}
	return authenticateStoredConflict(ctx, tx, q.Project, source.Notification, evidence)
}

func conflictInvestigationMaterial(g ExecutionGraph, analysis NodeID) *InvestigationMaterial {
	for i := range g.Nodes {
		if g.Nodes[i].ID == analysis {
			return g.Nodes[i].Investigation
		}
	}
	return nil
}

func authenticatedConflictAnalysisRun(ctx context.Context, tx *sql.Tx, q ExecutionRequest, analysis NodeID, expected string) (string, error) {
	var state NodeState
	var accepted string
	if err := tx.QueryRowContext(ctx, `SELECT state,COALESCE(accepted_run_id,'') FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, analysis).Scan(&state, &accepted); err != nil {
		return "", err
	}
	if state != NodeSucceeded || accepted != expected {
		return "", ErrInvalidResult
	}
	return accepted, nil
}

func authenticateConflictProposal(ctx context.Context, tx *sql.Tx, project ProjectKey, run string, source *FixAssignmentConflict) error {
	outputs, err := readRunArtifacts(ctx, tx, project, run)
	if err != nil {
		return err
	}
	proposal, err := readClaimArtifact(ctx, tx, project, outputs["repair_proposal"])
	if err != nil || proposal.Binding.ID != source.ProposalArtifact || proposal.Digest != source.ProposalDigest {
		return ErrInvalidResult
	}
	return nil
}

func authenticatedConflictDecision(ctx context.Context, tx *sql.Tx, project ProjectKey, source *FixAssignmentConflict) (*IntegrationConflictNotification, error) {
	var evidenceRaw, decisionRaw []byte
	if err := tx.QueryRowContext(ctx, `SELECT evidence,decision FROM flow_investigations WHERE project=? AND source=?`, project, source.Source).Scan(&evidenceRaw, &decisionRaw); err != nil {
		return nil, err
	}
	var evidence InvestigationSource
	var decision InvestigationDecision
	if json.Unmarshal(evidenceRaw, &evidence) != nil || json.Unmarshal(decisionRaw, &decision) != nil || !decision.Resumed || decision.Action != "continue_work" || evidence.Conflict == nil || evidence.Incident != source.Incident || evidence.Conflict.Identity != source.Notification {
		return nil, ErrInvalidResult
	}
	return evidence.Conflict, nil
}

func authenticateStoredConflict(ctx context.Context, tx *sql.Tx, project ProjectKey, notification string, evidence *IntegrationConflictNotification) error {
	var conflictRaw []byte
	if err := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_integration_conflicts WHERE project=? AND identity=?`, project, notification).Scan(&conflictRaw); err != nil {
		return err
	}
	var stored IntegrationConflictNotification
	if json.Unmarshal(conflictRaw, &stored) != nil || !reflect.DeepEqual(stored, *evidence) {
		return ErrInvalidResult
	}
	return nil
}

func matchFixSource(raw, inputs []byte, implementation ArtifactBinding, expected ReviewVerdict) error {
	var fixed map[string]ArtifactBinding
	if json.Unmarshal(inputs, &fixed) != nil || fixed["implementation"] != implementation {
		return ErrInvalidResult
	}
	var result SettleCommand
	if json.Unmarshal(raw, &result) != nil || result.Outcome != string(DevelopmentChangesRequested) || len(result.Outputs) != 1 {
		return ErrInvalidResult
	}
	var verdict ReviewVerdict
	if decodeReviewJSON(result.Outputs[0].Payload, &verdict) != nil || !reflect.DeepEqual(verdict, expected) {
		return ErrInvalidResult
	}
	return nil
}

func matchGateFixSource(raw, inputs []byte, implementation ArtifactBinding, expected ReviewGateEvidence) error {
	var fixed map[string]ArtifactBinding
	if json.Unmarshal(inputs, &fixed) != nil || fixed["implementation"] != implementation {
		return ErrInvalidResult
	}
	var result SettleCommand
	if json.Unmarshal(raw, &result) != nil || result.Outcome != string(DevelopmentGateViolation) || len(result.Outputs) != 1 {
		return ErrInvalidResult
	}
	var report ReviewGateEvidence
	if decodeReviewJSON(result.Outputs[0].Payload, &report) != nil || !reflect.DeepEqual(report, expected) {
		return ErrInvalidResult
	}
	return nil
}
