package flow

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"slices"
)

type commonConflictAuthority struct {
	Source   InvestigationSource
	Analysis InvestigationReceipt
	Decision InvestigationDecision
	Plan     InvestigationPlan
	Proposal ClaimArtifact
	Run      string
	Action   ConflictRepairAction
}

// Only a successfully applied common conflict Investigation may carry its
// reprepare dependency through a later budget reentry. The original accepted
// proposal remains immutable evidence; every reentry round must retain the same
// analysis -> Prepare prerequisite that ApplyInvestigation installed.
func integrationReentryPrerequisites(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph) ([]Edge, error) {
	source, _ := developmentBinding(g, q.Node)
	var out []Edge
	for _, edge := range g.Edges {
		to, managed := developmentBinding(g, edge.To)
		if !managed || to.Retired || to.BranchID != source.BranchID || to.Round != source.Round || edge.Kind == Consumes {
			continue
		}
		if _, local := developmentBinding(g, edge.From); local {
			continue
		}
		if edge.Kind != RequiresSuccess || to.Stage != DevelopmentPrepare {
			return nil, ErrDevelopmentExpansion
		}
		if err := authenticateReentryAnalysis(ctx, tx, q, g, edge, to); err != nil {
			return nil, err
		}
		out = append(out, edge)
	}
	return out, nil
}

func authenticateReentryAnalysis(ctx context.Context, tx *sql.Tx, q ExecutionRequest, g ExecutionGraph, edge Edge, to DevelopmentNodeBinding) error {
	authority, current, err := acceptedCommonConflictAuthority(ctx, tx, g, edge.From)
	if err != nil {
		return err
	}
	if !current || authority.Action != ConflictReprepare || authority.Source.Project != q.Project || authority.Source.Goal != q.Goal || authority.Source.Task != q.Task {
		return ErrDevelopmentExpansion
	}
	return validateReentryInvestigationLineage(g, authority, to)
}

func acceptedCommonConflictAuthority(ctx context.Context, tx *sql.Tx, g ExecutionGraph, analysis NodeID) (commonConflictAuthority, bool, error) {
	var out commonConflictAuthority
	material := conflictInvestigationMaterial(g, analysis)
	if material == nil || material.Source.Conflict == nil {
		return out, false, nil
	}
	item, err := readInvestigation(ctx, tx, material.Source.Project, material.Source.Run)
	if err != nil {
		return out, false, err
	}
	// Old corrected analysis Nodes remain immutable history. Only the receipt that
	// is still bound to this Investigation source can authorize later lineage.
	if item.Analysis == nil || item.Analysis.Node != analysis {
		return out, false, nil
	}
	if item.Decision == nil || !item.Decision.Resumed {
		return out, false, nil
	}
	if err = authenticateCurrentConflictAuthority(item, *material); err != nil {
		return out, false, ErrDevelopmentExpansion
	}
	p, action, err := acceptedCommonConflictPlan(item)
	if err != nil {
		return out, false, ErrDevelopmentExpansion
	}
	if err := validateStoredConflictSource(ctx, tx, item.Source, *item.Source.Conflict); err != nil {
		return out, false, err
	}
	out = commonConflictAuthority{Source: item.Source, Analysis: *item.Analysis, Decision: *item.Decision, Plan: p, Proposal: *item.Proposal, Run: item.Run, Action: action}
	return out, true, nil
}

func authenticateCurrentConflictAuthority(item InvestigationQuery, material InvestigationMaterial) error {
	if item.State != NodeSucceeded || item.Run == "" || item.Proposal == nil || item.Analysis.Generation != material.Generation || !reflect.DeepEqual(item.Source, material.Source) {
		return ErrDevelopmentExpansion
	}
	if item.Decision.Action != "continue_work" || item.Decision.Artifact != item.Proposal.Binding.ID || item.Proposal.Binding.ProducerRun != item.Run {
		return ErrDevelopmentExpansion
	}
	return nil
}

func acceptedCommonConflictPlan(item InvestigationQuery) (InvestigationPlan, ConflictRepairAction, error) {
	var envelope struct {
		Action        string
		Investigation InvestigationPlan
	}
	if json.Unmarshal(item.Proposal.Payload, &envelope) != nil || envelope.Action != "continue_work" || envelope.Investigation.Conflict == nil {
		return InvestigationPlan{}, "", ErrDevelopmentExpansion
	}
	p := envelope.Investigation
	if p.Source != item.Source.Run || p.ResultDigest != item.Source.ResultDigest || p.ExpectedRevision != item.Analysis.Revision || item.Decision.Reason != p.Guidance {
		return InvestigationPlan{}, "", ErrDevelopmentExpansion
	}
	action := p.Conflict.Action
	if action != ConflictReprepare && action != ConflictOriginalImplementer && action != ConflictIsolatedFixer {
		return InvestigationPlan{}, "", ErrDevelopmentExpansion
	}
	return p, action, nil
}

func validateReentryInvestigationLineage(g ExecutionGraph, authority commonConflictAuthority, to DevelopmentNodeBinding) error {
	n := authority.Source.Conflict
	if n == nil || n.EffectState != "settled" || authority.Source.EffectState != "settled" || g.Development == nil || n.IntegrationGitTargetKey != g.Development.IntegrationGitTargetKey {
		return ErrDevelopmentExpansion
	}
	original, ok := developmentBinding(g, n.Node)
	if !ok || original.Stage != DevelopmentPrepare || original.BranchID != to.BranchID || original.Round >= to.Round {
		return ErrDevelopmentExpansion
	}
	// ApplyInvestigation creates round N+1 and each approved reentry copies this
	// prerequisite to the next round. Require the complete retained chain so an
	// arbitrary external edge cannot be mistaken for conflict-reprepare authority.
	for round := original.Round + 1; round <= to.Round; round++ {
		prepare, found := uniqueDevelopmentRoundBinding(g, original.BranchID, round, DevelopmentPrepare)
		if !found || !slices.Contains(g.Edges, Edge{From: authority.Analysis.Node, To: prepare.ID, Kind: RequiresSuccess}) {
			return ErrDevelopmentExpansion
		}
	}
	return nil
}

func uniqueDevelopmentRoundBinding(g ExecutionGraph, branch string, round uint32, stage DevelopmentStage) (DevelopmentNodeBinding, bool) {
	var out DevelopmentNodeBinding
	found := false
	for _, binding := range g.Development.Nodes {
		if binding.BranchID != branch || binding.Round != round || binding.Stage != stage {
			continue
		}
		if found {
			return DevelopmentNodeBinding{}, false
		}
		out, found = binding, true
	}
	return out, found
}
