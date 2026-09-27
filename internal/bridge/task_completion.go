package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/almightie0214/igor-theora/internal/flow"
)

// Each observation remains independent: unavailable owner facts leave that
// Task with a named wait while other selected Tasks can still be recovered.
func (s *developmentSession) queryTaskCompletionRecovery(ctx context.Context, project flow.ProjectKey, target *flow.ScopeTaskRef) ([]flow.TaskCompletionRecoveryItem, error) {
	paths, err := s.rt.root.flow.QueryTaskCompletionPaths(ctx, project)
	if err != nil {
		return nil, err
	}
	scope, err := s.rt.root.flow.QueryExecutionScope(ctx, project)
	if err != nil {
		return nil, err
	}
	out := make([]flow.TaskCompletionRecoveryItem, 0, len(paths))
	for _, observation := range paths {
		if target != nil && observation.Path.Ref != *target {
			continue
		}
		item := flow.TaskCompletionRecoveryItem{Observation: observation, Owner: "flow", Reason: observation.Reason, WakeCondition: "Flow execution observation changes"}
		if observation.Kind == flow.CompletionRecovery {
			item = s.taskCompletionRecoveryItem(ctx, project, scope.Revision, item)
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *developmentSession) taskCompletionRecoveryItem(ctx context.Context, project flow.ProjectKey, scope uint64, item flow.TaskCompletionRecoveryItem) flow.TaskCompletionRecoveryItem {
	command, err := s.taskCompletionCommand(ctx, project, scope, item.Observation)
	if err != nil {
		item.Reason = err.Error()
		return item
	}
	_, owner, err := s.taskCompletionOwnerEvidence(ctx, command)
	if err != nil {
		item.Owner, item.Reason = owner, err.Error()
		item.WakeCondition = owner + " recovery evidence or approved authority changes"
		return item
	}
	item.Command, item.Owner, item.Reason = &command, "maestro", "completion_recovery_ready"
	item.WakeCondition = "Maestro delivers the sealed recovery command"
	return item
}

func (s *developmentSession) taskCompletionCommand(ctx context.Context, project flow.ProjectKey, scope uint64, observation flow.TaskCompletionObservation) (flow.TaskCompletionRecoveryCommand, error) {
	path := observation.Path
	c := flow.TaskCompletionRecoveryCommand{Project: project, Goal: path.Ref.Goal, Task: path.Ref.Task, PathReference: path.Reference, ExpectedRevision: observation.Graph, IntentDigest: path.IntentDigest, ScopeRevision: scope, HoldGeneration: path.HoldGeneration}
	lineage, err := s.rt.root.flow.QueryTaskCompletionLineage(ctx, project, c.Goal, c.Task)
	if err != nil {
		return c, err
	}
	bundle, err := s.rt.root.flow.QueryBundle(ctx, project, c.Goal, 0)
	if err != nil {
		return c, err
	}
	source, err := taskCompletionSource(bundle, c.Task, lineage)
	if err != nil {
		return c, err
	}
	c.SourceNode, c.SourceRun, c.ResultDigest = source.Node, source.Run, source.ResultDigest
	raw, err := json.Marshal(c)
	if err != nil {
		return c, err
	}
	c.CommandID = fmt.Sprintf("completion-recovery-%x", sha256.Sum256(raw))
	return c, nil
}

// Earlier graph revisions remain source evidence, but retired bindings cannot
// trigger another recovery of a path already replaced by our own command.
func taskCompletionSource(bundle flow.GoalBundle, task flow.TaskID, lineage flow.TaskCompletionLineage) (flow.TaskCompletionRun, error) {
	current := map[flow.NodeID]bool{}
	for _, candidate := range bundle.Tasks {
		if candidate.ID != task || candidate.Graph.Development == nil {
			continue
		}
		for _, binding := range candidate.Graph.Development.Nodes {
			current[binding.ID] = !binding.Retired
		}
	}
	for _, run := range slices.Backward(lineage.Runs) {
		if !current[run.Node] {
			continue
		}
		delete(current, run.Node) // Only the latest result of this Node is eligible.
		if run.Class == "success" || run.ResultDigest == ([32]byte{}) {
			continue
		}
		if run.Stage != flow.DevelopmentImplement {
			return run, flow.ErrTaskCompletionStageUnsupported
		}
		return run, nil
	}
	return flow.TaskCompletionRun{}, flow.ErrNotFound
}

func (s *developmentSession) recoverTaskCompletion(ctx context.Context, c flow.TaskCompletionRecoveryCommand) (flow.TaskCompletionRecoveryReceipt, error) {
	owner := s.rt.root.flow
	if receipt, found, err := owner.LookupTaskCompletionRecovery(ctx, c); err != nil || found {
		return receipt, err
	}
	evidence, _, err := s.taskCompletionOwnerEvidence(ctx, c)
	if err != nil {
		return flow.TaskCompletionRecoveryReceipt{}, err
	}
	c.OwnerEvidence = &evidence
	receipt, err := owner.RecoverTaskCompletion(ctx, c)
	if err == nil {
		s.signal.wake()
	}
	return receipt, err
}
