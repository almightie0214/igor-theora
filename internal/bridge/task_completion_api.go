package bridge

import (
	"context"
	"errors"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func (s *LocalAPIServer) taskCompletionRoutes(peer *LocalAPI) {
	peer.routes["/internal/maestro/completion/query"] = localRoute{execute: localCommand(func(ctx context.Context, q localQuery) (any, error) {
		return s.queryCompletionRecovery(ctx, q.Project, nil)
	})}
	peer.routes["/internal/maestro/completion/apply"] = localRoute{mutation: true, execute: localCommand(s.applyCompletionRecovery)}
}

func (s *LocalAPIServer) queryCompletionRecovery(ctx context.Context, project flow.ProjectKey, target *flow.ScopeTaskRef) ([]flow.TaskCompletionRecoveryItem, error) {
	if s.development == nil {
		return nil, studio.ErrUnavailable
	}
	items, err := s.development.queryTaskCompletionRecovery(ctx, project, target)
	if err != nil {
		return nil, err
	}
	investigations, err := s.runtime.root.flow.QueryInvestigations(ctx, project)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].Command == nil {
			continue
		}
		for _, investigation := range investigations {
			if investigation.Source.Run == items[i].Command.SourceRun {
				completionInvestigationWait(&items[i], investigation)
			}
		}
	}
	return items, nil
}

func completionInvestigationWait(item *flow.TaskCompletionRecoveryItem, investigation flow.InvestigationQuery) {
	if completionInvestigationCapped(investigation) {
		return
	}
	// Give an ordinary stop its existing Conductor path. Only a settled failed
	// or exhausted analysis allows deterministic replacement of that path.
	exhausted := investigation.State == flow.NodeParked && investigation.Wait != nil && !investigation.Wait.ResumeSupported
	if investigation.Analysis != nil && (investigation.State == flow.NodeFailed || exhausted) {
		if investigation.Wait == nil || investigation.Wait.EffectState == "settled" {
			return
		}
		item.Owner, item.Reason = investigation.Wait.Owner, investigation.Wait.Reason
		item.WakeCondition = investigation.Wait.NextAction
	} else {
		item.Owner, item.Reason = "maestro-conductor", "ordinary_investigation_pending"
		item.WakeCondition = "Conductor outcome or investigation authority changes"
	}
	item.Command = nil
}

func completionInvestigationCapped(investigation flow.InvestigationQuery) bool {
	if !investigation.AnalysisLimitReached {
		return false
	}
	if investigation.Decision != nil {
		return investigation.Decision.Action == "revise_plan"
	}
	return investigation.Analysis == nil
}

func (s *LocalAPIServer) applyCompletionRecovery(ctx context.Context, c flow.TaskCompletionRecoveryCommand) (any, error) {
	owner := s.runtime.root.flow
	receipt, found, err := owner.LookupTaskCompletionRecovery(ctx, c)
	if err != nil || found {
		if err != nil {
			return nil, err
		}
		return flow.TaskCompletionRecoveryDelivery{Receipt: &receipt}, nil
	}
	items, err := s.queryCompletionRecovery(ctx, c.Project, new(flow.ScopeTaskRef{Goal: c.Goal, Task: c.Task}))
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.Observation.Path.Ref != (flow.ScopeTaskRef{Goal: c.Goal, Task: c.Task}) {
			continue
		}
		if item.Command == nil {
			return flow.TaskCompletionRecoveryDelivery{Owner: item.Owner, Reason: item.Reason, WakeCondition: item.WakeCondition}, nil
		}
		if *item.Command != c {
			return obsoleteCompletionCommand(), nil
		}
		receipt, err = s.development.recoverTaskCompletion(ctx, c)
		if err == nil {
			return flow.TaskCompletionRecoveryDelivery{Receipt: &receipt}, nil
		}
		return completionRecoveryRejection(err)
	}
	return obsoleteCompletionCommand(), nil
}

func obsoleteCompletionCommand() flow.TaskCompletionRecoveryDelivery {
	return flow.TaskCompletionRecoveryDelivery{Owner: "flow", Reason: "completion_command_superseded", WakeCondition: "current completion observation", Obsolete: true}
}

func completionRecoveryRejection(err error) (flow.TaskCompletionRecoveryDelivery, error) {
	for _, stale := range []error{flow.ErrRevisionConflict, flow.ErrExecutionStartStale, flow.ErrStaleRun} {
		if errors.Is(err, stale) {
			return obsoleteCompletionCommand(), nil
		}
	}
	for _, blocked := range []error{flow.ErrExecutionHeld, flow.ErrExecutionResumeBlocked, flow.ErrResumeDenied, flow.ErrTaskCompletionStageUnsupported, flow.ErrIntegrationReconciliationRequired, flow.ErrDevelopmentExpansion} {
		if errors.Is(err, blocked) {
			return flow.TaskCompletionRecoveryDelivery{Owner: "flow", Reason: err.Error(), WakeCondition: "Flow recovery admission or owner evidence changes"}, nil
		}
	}
	return flow.TaskCompletionRecoveryDelivery{}, err
}
