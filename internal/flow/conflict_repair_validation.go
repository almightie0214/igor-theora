package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
)

func validateConflictRepairGraph(g ExecutionGraph) error {
	if g.Development == nil || g.Development.ConflictRepair == nil {
		for _, n := range g.Nodes {
			if n.ConflictRepair != nil {
				return ErrConflictRepair
			}
		}
		return nil
	}
	if err := validateRepairPolicyDefinition(*g.Development.ConflictRepair); err != nil {
		return err
	}
	return validateRepairNodeDefinitions(g)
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

func validateRepairNodeDefinitions(g ExecutionGraph) error {
	for _, n := range g.Nodes {
		if n.ConflictRepair == nil {
			continue
		}
		binding, ok := developmentBinding(g, n.ID)
		if !ok || binding.Stage != DevelopmentFix || n.ConflictRepair.Command.Assignment == nil {
			return ErrConflictRepair
		}
		if err := validateRepairCommand(n.ConflictRepair.Command); err != nil {
			return err
		}
	}
	return nil
}

func validateRepairAdmission(ctx context.Context, tx *sql.Tx, c ConflictRepairCommand, n IntegrationConflictNotification, g ExecutionGraph, s DevelopmentExpansionSnapshot) (NodeID, ConflictRepairMaterial, error) {
	m := ConflictRepairMaterial{Command: c, Source: n}
	if err := validateRepairSource(c, n, g); err != nil {
		return "", m, err
	}
	analysis, err := validateRepairAnalysis(ctx, tx, c, g)
	if err != nil {
		return "", m, err
	}
	if c.Action == ConflictPark || c.Action == ConflictUserDecision {
		if c.Assignment != nil {
			return "", m, ErrConflictRepair
		}
		return analysis, m, nil
	}
	if err := validateRepairPolicy(ctx, tx, c, g); err != nil {
		return "", m, err
	}
	if !repairHeadBinding(c, n) {
		return "", m, ErrConflictRepair
	}
	if err := validateAnalysisSource(n, g, s); err != nil {
		return "", m, err
	}
	if err := validateAnalysisEffects(ctx, tx, n, g); err != nil {
		return "", m, err
	}
	implementation, err := repairImplementation(ctx, tx, n)
	if err != nil {
		return "", m, err
	}
	m.Implementation, m.ImplementationDigest = implementation.Binding, implementation.Digest
	if err := validateConflictAssignment(c, implementation); err != nil {
		return "", m, err
	}
	return analysis, m, nil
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
	scope, err := loadExecutionScope(ctx, tx, c.Project)
	if err != nil {
		return err
	}
	if !slices.Contains(scope.Members, ScopeTaskRef{Goal: c.Goal, Task: c.Task}) {
		return ErrConflictRepair
	}
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM flow_conflict_repairs WHERE project=? AND task_id=?", c.Project, c.Task).Scan(&count); err != nil {
		return err
	}
	if uint64(count) >= uint64(p.MaxRepairs) {
		return ErrConflictRepair
	}
	return nil
}

func validateRepairAnalysis(ctx context.Context, tx *sql.Tx, c ConflictRepairCommand, g ExecutionGraph) (NodeID, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT evidence FROM flow_conflict_analyses WHERE project=? AND identity=? AND task_id=?", c.Project, c.Notification, c.Task).Scan(&raw); err != nil {
		return "", err
	}
	var receipt ConflictAnalysisReceipt
	if json.Unmarshal(raw, &receipt) != nil {
		return "", ErrConflictRepair
	}
	if !repairAnalysisMatches(g, receipt.Node, c) {
		return "", ErrConflictRepair
	}
	var state, accepted string
	if err := tx.QueryRowContext(ctx, "SELECT state,COALESCE(accepted_run_id,'') FROM flow_nodes WHERE project=? AND graph_id=? AND graph_revision=? AND id=?", c.Project, g.Revision.ID, g.Revision.Revision, receipt.Node).Scan(&state, &accepted); err != nil {
		return "", err
	}
	if state != string(NodeSucceeded) || accepted != c.AnalysisRun {
		return "", ErrConflictRepair
	}
	outputs, err := readRunArtifacts(ctx, tx, c.Project, accepted)
	if err != nil {
		return "", err
	}
	artifact, err := readClaimArtifact(ctx, tx, c.Project, outputs["repair_proposal"])
	if err != nil {
		return "", err
	}
	if artifact.Binding.ID != c.ProposalArtifact || artifact.Digest != c.ProposalDigest {
		return "", ErrConflictRepair
	}
	return receipt.Node, nil
}

func repairAnalysisMatches(g ExecutionGraph, id NodeID, c ConflictRepairCommand) bool {
	for _, node := range g.Nodes {
		if node.ID == id && node.ConflictAnalysis != nil && node.ConflictAnalysis.Incident == c.Incident && node.ConflictAnalysis.Source.Identity == c.Notification {
			return true
		}
	}
	return false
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
