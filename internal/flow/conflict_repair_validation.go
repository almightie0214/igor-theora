package flow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"
)

func applyInvestigationConflict(ctx context.Context, tx *sql.Tx, c InvestigationCommand, item InvestigationQuery, p InvestigationPlan, capacity int) error {
	n, _, material, analysis, b, g, snapshot, err := validateInvestigationConflict(ctx, tx, c, item, p, capacity)
	if err != nil {
		return err
	}
	material.Analysis = analysis
	next, plan, err := buildConflictRepair(b, g, snapshot, analysis, material)
	if err != nil {
		return err
	}
	q := ExecutionRequest{Project: n.Project, Goal: n.Goal, Task: n.Task, Node: n.Node, RunID: n.RunID, ExecutionGraph: g.Revision}
	if err = persistDevelopmentRevision(ctx, tx, q, next, plan); err != nil {
		return err
	}
	if err = settleProjections(ctx, tx, q, capacity); err != nil {
		return err
	}
	// The common Investigation decision/command receipt is the only progress
	// record for this application; no parallel conflict-progress lifecycle exists.
	return nil
}

func validateInvestigationConflict(ctx context.Context, tx *sql.Tx, c InvestigationCommand, item InvestigationQuery, p InvestigationPlan, capacity int) (IntegrationConflictNotification, ConflictRepairCommand, ConflictRepairMaterial, NodeID, GoalBundle, ExecutionGraph, DevelopmentExpansionSnapshot, error) {
	var emptyNotification IntegrationConflictNotification
	var emptyCommand ConflictRepairCommand
	var emptyMaterial ConflictRepairMaterial
	if err := validateConflictInvestigationEnvelope(c, item, p); err != nil {
		return emptyNotification, emptyCommand, emptyMaterial, "", GoalBundle{}, ExecutionGraph{}, DevelopmentExpansionSnapshot{}, ErrConflictRepair
	}
	n := *item.Source.Conflict
	q := ExecutionRequest{Project: item.Source.Project, Goal: item.Source.Goal, Task: item.Source.Task, Node: item.Source.Node, RunID: item.Source.Run}
	b, g, snapshot, err := loadDevelopmentSnapshot(ctx, tx, q, capacity)
	if err != nil {
		return emptyNotification, emptyCommand, emptyMaterial, "", b, g, snapshot, err
	}
	if err = authenticateConflictInvestigation(ctx, tx, item, p, n, b, g); err != nil {
		return emptyNotification, emptyCommand, emptyMaterial, "", b, g, snapshot, err
	}
	command, err := commonConflictRepairCommand(c, item, p, n, g)
	if err != nil {
		return emptyNotification, emptyCommand, emptyMaterial, "", b, g, snapshot, err
	}
	if err = authenticateConflictRepairCommand(ctx, tx, command, n, g, snapshot); err != nil {
		return emptyNotification, emptyCommand, emptyMaterial, "", b, g, snapshot, err
	}
	implementation, err := repairImplementation(ctx, tx, n)
	if err != nil {
		return emptyNotification, emptyCommand, emptyMaterial, "", b, g, snapshot, err
	}
	material := ConflictRepairMaterial{Command: command, Source: n, Implementation: implementation.Binding, ImplementationDigest: implementation.Digest}
	if err = validateConflictAssignment(command, implementation); err != nil {
		return emptyNotification, emptyCommand, emptyMaterial, "", b, g, snapshot, err
	}
	return n, command, material, item.Analysis.Node, b, g, snapshot, nil
}

func validateConflictInvestigationEnvelope(c InvestigationCommand, item InvestigationQuery, p InvestigationPlan) error {
	if item.Source.Conflict == nil || p.Conflict == nil || c.Conflict == nil || item.Analysis == nil || item.Proposal == nil || item.State != NodeSucceeded || item.Run != c.AnalysisRun {
		return ErrConflictRepair
	}
	return nil
}

func authenticateConflictInvestigation(ctx context.Context, tx *sql.Tx, item InvestigationQuery, p InvestigationPlan, n IntegrationConflictNotification, b GoalBundle, g ExecutionGraph) error {
	if TaskIntentDigest(b, lineageTask(b, n.Task)) != item.Source.Intent {
		return ErrConflictRepair
	}
	sourceIntent, err := repairSourceIntent(ctx, tx, n)
	if err != nil {
		return err
	}
	if sourceIntent != item.Source.Intent {
		return ErrConflictRepair
	}
	if p.Source != item.Source.Run || p.ResultDigest != item.Source.ResultDigest || p.ExpectedRevision != g.Revision || item.Analysis.Revision != g.Revision || blank(p.Guidance) {
		return ErrInvestigation
	}
	if err = validateCommonConflictAnalysis(g, item); err != nil {
		return err
	}
	if err = validateInvestigationEvidenceReferences(ctx, tx, item, p.Evidence); err != nil {
		return err
	}
	if err = investigationSourceCurrent(ctx, tx, item.Source, g); err != nil {
		return err
	}
	return validateStoredConflictSource(ctx, tx, item.Source, n)
}

func authenticateConflictRepairCommand(ctx context.Context, tx *sql.Tx, command ConflictRepairCommand, n IntegrationConflictNotification, g ExecutionGraph, snapshot DevelopmentExpansionSnapshot) error {
	if err := validateRepairSource(command, n, g); err != nil {
		return err
	}
	if err := validateRepairPolicy(ctx, tx, command, g); err != nil {
		return err
	}
	if !repairHeadBinding(command, n) {
		return ErrConflictRepair
	}
	if err := validateAnalysisSource(n, g, snapshot); err != nil {
		return err
	}
	return validateAnalysisEffects(ctx, tx, n, g)
}

func validateCommonConflictAnalysis(g ExecutionGraph, item InvestigationQuery) error {
	for _, node := range g.Nodes {
		if node.ID != item.Analysis.Node {
			continue
		}
		m := node.Investigation
		if m == nil || m.Generation != item.Analysis.Generation || !reflect.DeepEqual(m.Source, item.Source) {
			return ErrConflictRepair
		}
		return nil
	}
	return ErrConflictRepair
}

func validateStoredConflictSource(ctx context.Context, tx *sql.Tx, source InvestigationSource, n IntegrationConflictNotification) error {
	if n.Project != source.Project || n.Goal != source.Goal || n.Task != source.Task || n.Node != source.Node || n.RunID != source.Run || source.Incident != n.Identity || source.EffectState != n.EffectState {
		return ErrConflictRepair
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT evidence FROM flow_integration_conflicts WHERE project=? AND identity=?`, n.Project, n.Identity).Scan(&raw); err != nil {
		return err
	}
	var stored IntegrationConflictNotification
	if json.Unmarshal(raw, &stored) != nil || !reflect.DeepEqual(stored, n) {
		return ErrConflictRepair
	}
	return nil
}

func commonConflictRepairCommand(c InvestigationCommand, item InvestigationQuery, p InvestigationPlan, n IntegrationConflictNotification, g ExecutionGraph) (ConflictRepairCommand, error) {
	proof := c.Conflict
	if proof == nil || !reviewObjectID(proof.CurrentHead) || g.Development == nil || g.Development.ConflictRepair == nil {
		return ConflictRepairCommand{}, ErrConflictRepair
	}
	action := p.Conflict.Action
	if action != ConflictReprepare && action != ConflictOriginalImplementer && action != ConflictIsolatedFixer {
		return ConflictRepairCommand{}, ErrConflictRepair
	}
	policy := g.Development.ConflictRepair
	out := ConflictRepairCommand{
		Project: n.Project, Goal: n.Goal, Task: n.Task, Incident: item.Source.Incident, Notification: n.Identity,
		SourceRevision: n.Revision, ExpectedRevision: g.Revision, Target: n.IntegrationGitTargetKey, ExpectedHead: proof.CurrentHead,
		AnalysisRun: item.Run, ProposalArtifact: item.Proposal.Binding.ID, ProposalDigest: item.Proposal.Digest,
		PolicyReference: policy.PolicyReference, ScopeReference: policy.ScopeReference, AuthorityReference: policy.AuthorityReference, BudgetReference: policy.BudgetReference,
		Action: action, Reason: "common_investigation",
	}
	if action == ConflictReprepare {
		if proof.Lineage != nil {
			return ConflictRepairCommand{}, ErrConflictRepair
		}
	} else {
		if proof.Lineage == nil {
			return ConflictRepairCommand{}, ErrConflictRepair
		}
		out.Assignment = &ConflictFixAssignment{Mode: FixMode(action), Lineage: *proof.Lineage}
	}
	out.Digest = sha256.Sum256(canonicalJSON(out))
	out.CommandID = out.Incident + "/repair/" + hex.EncodeToString(out.Digest[:])
	if err := validateRepairCommand(out); err != nil {
		return ConflictRepairCommand{}, err
	}
	return out, nil
}

func validateConflictRepairGraph(g ExecutionGraph) error {
	if g.Development == nil || g.Development.ConflictRepair == nil {
		return nil
	}
	return validateRepairPolicyDefinition(*g.Development.ConflictRepair)
}

func validateRepairPolicyDefinition(p ConflictRepairPolicy) error {
	for _, ref := range []string{p.PolicyReference, p.ScopeReference, p.AuthorityReference, p.BudgetReference} {
		if !validIntegrationKey(ref) {
			return ErrConflictRepair
		}
	}
	if p.MaxRepairs == 0 || len(p.Allowed) == 0 {
		return ErrConflictRepair
	}
	seen := map[ConflictRepairAction]bool{}
	for _, action := range p.Allowed {
		if (action != ConflictReprepare && action != ConflictOriginalImplementer && action != ConflictIsolatedFixer) || seen[action] {
			return ErrConflictRepair
		}
		seen[action] = true
	}
	return nil
}

func repairHeadBinding(c ConflictRepairCommand, n IntegrationConflictNotification) bool {
	if n.EffectState != "settled" || !reviewObjectID(c.ExpectedHead) {
		return false
	}
	// A moved head invalidates the old conflict's fix packet. Only reprepare can
	// safely resolve a different observed H without a new conflict analysis.
	return c.Action == ConflictReprepare || c.ExpectedHead == n.Evidence.Head
}

func validateRepairSource(c ConflictRepairCommand, n IntegrationConflictNotification, g ExecutionGraph) error {
	if n.Project != c.Project || n.Goal != c.Goal || n.Task != c.Task || n.Identity != c.Notification || n.IntegrationGitTargetKey != c.Target || g.Development.IntegrationGitTargetKey != c.Target {
		return ErrConflictRepair
	}
	if n.Revision != c.SourceRevision || g.Revision != c.ExpectedRevision {
		return ErrRevisionConflict
	}
	return nil
}

func validateRepairPolicy(ctx context.Context, tx *sql.Tx, c ConflictRepairCommand, g ExecutionGraph) error {
	p := g.Development.ConflictRepair
	if p == nil || p.PolicyReference != c.PolicyReference || p.ScopeReference != c.ScopeReference || p.AuthorityReference != c.AuthorityReference || p.BudgetReference != c.BudgetReference || !slices.Contains(p.Allowed, c.Action) {
		return ErrConflictRepair
	}
	if c.Action != ConflictReprepare && g.Development.ReviewTriage == nil {
		return ErrConflictRepair
	}
	scope, err := loadExecutionScope(ctx, tx, c.Project)
	if err != nil {
		return err
	}
	if !slices.Contains(scope.Members, ScopeTaskRef{Goal: c.Goal, Task: c.Task}) {
		return ErrConflictRepair
	}
	count, err := conflictRepairUsage(ctx, tx, c.Project, c.Task)
	if err != nil {
		return err
	}
	if count >= uint64(p.MaxRepairs) {
		return ErrConflictRepair
	}
	return nil
}

func repairImplementation(ctx context.Context, tx *sql.Tx, n IntegrationConflictNotification) (ClaimArtifact, error) {
	return repairSourceInput(ctx, tx, n, "implementation")
}

func repairSourceInput(ctx context.Context, tx *sql.Tx, n IntegrationConflictNotification, port string) (ClaimArtifact, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT fixed_inputs FROM flow_runs WHERE project=? AND id=? AND node_id=?", n.Project, n.RunID, n.Node).Scan(&raw); err != nil {
		return ClaimArtifact{}, err
	}
	var inputs map[string]ArtifactBinding
	if err := json.Unmarshal(raw, &inputs); err != nil {
		return ClaimArtifact{}, err
	}
	return readClaimArtifact(ctx, tx, n.Project, inputs[port])
}

func validateConflictAssignment(c ConflictRepairCommand, implementation ClaimArtifact) error {
	if c.Action == ConflictReprepare {
		if c.Assignment != nil {
			return ErrConflictRepair
		}
		return nil
	}
	a := c.Assignment
	if a == nil || a.Mode != FixMode(c.Action) || !validFixLineage(a.Lineage) {
		return ErrConflictRepair
	}
	l := a.Lineage
	if l.Project != string(c.Project) || l.Goal != string(c.Goal) || l.Task != string(c.Task) || l.SourceRun != c.AnalysisRun || l.FinalizationNodeRun != implementation.Binding.ProducerRun || l.ImplementationDigest != implementation.Digest {
		return ErrConflictRepair
	}
	// PreviousRun is an opaque Studio identity. Flow seals it, but only Studio can
	// authenticate its exact NodeRun, Lane, manifest and cumulative usage binding.
	return nil
}
