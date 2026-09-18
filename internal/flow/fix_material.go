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
	err = r.store.write(ctx, func(tx *sql.Tx) error {
		if err := authenticateMaterialClaim(ctx, tx, q); err != nil {
			return err
		}
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT definition FROM flow_graphs WHERE project=? AND id=? AND revision=? AND task_id=?`, q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, q.Task).Scan(&raw); err != nil {
			return err
		}
		var g ExecutionGraph
		if json.Unmarshal(raw, &g) != nil {
			return ErrInvalidResult
		}
		binding, ok := developmentBinding(g, q.Node)
		if !ok || binding.Stage != DevelopmentFix || binding.Round != a.Round {
			return ErrInvalidResult
		}
		if a.Conflict != nil {
			return authenticateConflictFixSource(ctx, tx, q, g, binding, material, a)
		}
		if a.Review == nil {
			return ErrInvalidResult
		}
		var source NodeID
		var inputs []byte
		if err := tx.QueryRowContext(ctx, `SELECT node_id,result,fixed_inputs FROM flow_runs WHERE project=? AND id=? AND graph_id=? AND state='succeeded'`, q.Project, a.Lineage.SourceRun, q.ExecutionGraph.ID).Scan(&source, &raw, &inputs); err != nil {
			return err
		}
		prior, ok := developmentBinding(g, source)
		if !ok || prior.Stage != DevelopmentReview || prior.BranchID != binding.BranchID || prior.Round+1 != binding.Round {
			return ErrInvalidResult
		}
		return matchFixSource(raw, inputs, material.Inputs["implementation"].Binding, *a.Review)
	})
	if err != nil {
		return FixAssignment{}, err
	}
	return a, nil
}

func authenticateConflictFixSource(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, binding DevelopmentNodeBinding, material ClaimMaterial, a FixAssignment) error {
	source := a.Conflict
	if source == nil || a.Review != nil {
		return ErrInvalidResult
	}
	assignmentInput := material.Inputs["assignment"]
	implementation := material.Inputs["implementation"]
	var producer NodeID
	var fixedRaw []byte
	if err := tx.QueryRowContext(ctx, `SELECT node_id,fixed_inputs FROM flow_runs WHERE project=? AND id=? AND graph_id=? AND state='succeeded'`, q.Project, assignmentInput.Binding.ProducerRun, q.ExecutionGraph.ID).Scan(&producer, &fixedRaw); err != nil {
		return err
	}
	var producerState NodeState
	var accepted string
	if err := tx.QueryRowContext(ctx, `SELECT state,COALESCE(accepted_run_id,'') FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, producer).Scan(&producerState, &accepted); err != nil {
		return err
	}
	if producerState != NodeSucceeded || accepted != assignmentInput.Binding.ProducerRun {
		return ErrInvalidResult
	}
	var triage *ReviewTriageMaterial
	for i := range g.Nodes {
		if g.Nodes[i].ID == producer {
			triage = g.Nodes[i].ReviewTriage
			break
		}
	}
	if triage == nil || triage.Conflict == nil || triage.Round != binding.Round || !reflect.DeepEqual(triage.Conflict.Assignment, a) {
		return ErrInvalidResult
	}
	var fixed map[string]ArtifactBinding
	if json.Unmarshal(fixedRaw, &fixed) != nil || fixed["implementation"] != implementation.Binding {
		return ErrInvalidResult
	}
	proposalBinding, ok := fixed["proposal"]
	if !ok || proposalBinding.ID != source.ProposalArtifact || proposalBinding.ProducerRun != source.AnalysisRun {
		return ErrInvalidResult
	}
	proposal, err := readClaimArtifact(ctx, tx, q.Project, proposalBinding)
	if err != nil || proposal.Digest != source.ProposalDigest {
		return ErrInvalidResult
	}
	if implementation.Binding.ProducerRun != a.Lineage.FinalizationNodeRun || implementation.Digest != a.Lineage.ImplementationDigest {
		return ErrInvalidResult
	}
	return authenticateConflictInvestigationDecision(ctx, tx, q, g, triage.Conflict.Analysis, source)
}

func authenticateConflictInvestigationDecision(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, analysis NodeID, source *FixAssignmentConflict) error {
	var definition *InvestigationMaterial
	for i := range g.Nodes {
		if g.Nodes[i].ID == analysis {
			definition = g.Nodes[i].Investigation
			break
		}
	}
	if definition == nil || definition.Source.Conflict == nil || definition.Source.Run != source.Source || definition.Source.Incident != source.Incident || definition.Source.Conflict.Identity != source.Notification {
		return ErrInvalidResult
	}
	var state NodeState
	var accepted string
	if err := tx.QueryRowContext(ctx, `SELECT state,COALESCE(accepted_run_id,'') FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?`, q.Project, q.ExecutionGraph.ID, q.ExecutionGraph.Revision, analysis).Scan(&state, &accepted); err != nil {
		return err
	}
	if state != NodeSucceeded || accepted != source.AnalysisRun {
		return ErrInvalidResult
	}
	outputs, err := readRunArtifacts(ctx, tx, q.Project, accepted)
	if err != nil {
		return err
	}
	proposal, err := readClaimArtifact(ctx, tx, q.Project, outputs["repair_proposal"])
	if err != nil || proposal.Binding.ID != source.ProposalArtifact || proposal.Digest != source.ProposalDigest {
		return ErrInvalidResult
	}
	var evidenceRaw, decisionRaw []byte
	if err = tx.QueryRowContext(ctx, `SELECT evidence,decision FROM flow_investigations WHERE project=? AND source=?`, q.Project, source.Source).Scan(&evidenceRaw, &decisionRaw); err != nil {
		return err
	}
	var evidence InvestigationSource
	var decision InvestigationDecision
	if json.Unmarshal(evidenceRaw, &evidence) != nil || json.Unmarshal(decisionRaw, &decision) != nil || !decision.Resumed || decision.Action != "continue_work" || evidence.Conflict == nil || evidence.Incident != source.Incident || evidence.Conflict.Identity != source.Notification {
		return ErrInvalidResult
	}
	var conflictRaw []byte
	if err = tx.QueryRowContext(ctx, `SELECT evidence FROM flow_integration_conflicts WHERE project=? AND identity=?`, q.Project, source.Notification).Scan(&conflictRaw); err != nil {
		return err
	}
	var stored IntegrationConflictNotification
	if json.Unmarshal(conflictRaw, &stored) != nil || !reflect.DeepEqual(stored, *evidence.Conflict) {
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
