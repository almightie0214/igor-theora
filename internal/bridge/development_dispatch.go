package bridge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

// DevelopmentBinding is operator configuration for one executor, never model
// material. Existing owner approvals and resource claims remain mandatory.
// Assignment names an existing confirmed-triage producer, not automatic triage.
type DevelopmentBinding struct {
	Stage                flow.DevelopmentStage
	GitRepository        string
	WorktreeRoot         string
	IntegrationGitTarget studio.IntegrationGitTarget
	Workspace            *studio.WorktreeReceipt
	Gate                 studio.StructuralGateCommand
	GateCurrent          func(context.Context, studio.ProcessApproval) error `json:"-"`
	SourcePaths          []string
	Assignment           flow.NodeID
}

func (a *agentRuntime) developmentMaterial(ctx context.Context, q flow.ExecutionRequest, b AgentBinding) (flow.ClaimMaterial, error) {
	m, err := a.root.flow.ReadClaimMaterial(ctx, q)
	if err != nil {
		return m, err
	}
	if b.Development == nil || b.ExecutorKey != q.ExecutorKey {
		return m, studio.ErrConflict
	}
	bundle, err := a.root.flow.QueryBundle(ctx, q.Project, q.Goal, q.TaskGraph.Revision)
	if err != nil {
		return m, err
	}
	for _, task := range bundle.Tasks {
		if task.ID != q.Task || task.Graph.Development == nil {
			continue
		}
		for _, node := range task.Graph.Development.Nodes {
			if node.ID == q.Node && !node.Retired && node.Stage == b.Development.Stage {
				return m, nil
			}
		}
	}
	return m, flow.ErrDevelopmentContract
}

func developmentOrigin(q flow.ExecutionRequest) studio.WorktreeOrigin {
	return studio.WorktreeOrigin{Project: string(q.Project), Goal: string(q.Goal), Task: string(q.Task), Node: string(q.Node), RunID: q.RunID, Epoch: q.Epoch, ClaimToken: q.ClaimToken}
}

func (a *agentRuntime) developmentLease(q flow.ExecutionRequest, origin studio.WorktreeOrigin) studio.WorktreeLeasePort {
	return studio.WorktreeLeasePort{Validate: func(ctx context.Context, actual studio.WorktreeOrigin, path string) error {
		if actual != origin {
			return studio.ErrConflict
		}
		return a.root.flow.ValidateExecutionResources(ctx, q, flow.ExecutionResources{WritePaths: []string{path}})
	}}
}

func (a *agentRuntime) executeDevelopment(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, settlement *claimSettlement) (flow.SettleReceipt, error) {
	material, err := a.developmentMaterial(ctx, q, b)
	if err != nil {
		return a.settleAdmissionFailure(ctx, q, err, settlement)
	}
	if b.Development.Stage == flow.DevelopmentPublish {
		return a.publishDevelopment(ctx, q, b, material, settlement)
	}
	c, err := a.developmentResult(ctx, q, b, material)
	if errors.Is(err, studio.ErrRunWaiting) && c.RunID == "" {
		return flow.SettleReceipt{}, err
	}
	accountUnavailable := err == nil && c.Reason == "cancelled"
	c = a.developmentFailureCommand(ctx, q, b.Development.Stage, c, err)
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if accountUnavailable {
		return settlement.cancelTask(persist, a.root.flow, c)
	}
	if c.Class != "success" {
		r, settleErr := settlement.settle(persist, a.root.flow, c)
		return r, errors.Join(err, settleErr)
	}
	if b.Development.Stage == flow.DevelopmentReview && c.Outcome == string(flow.DevelopmentReviewPassed) {
		candidate, err := developmentCandidate(persist, b.Development, material)
		if err != nil {
			return flow.SettleReceipt{}, err
		}
		c.ReviewIntegration = &candidate
	}
	receipt, settleErr := settlement.settleDevelopment(persist, a.root.flow, q, c, b.Development.Assignment)
	if settleErr == nil {
		_ = a.reconcileKnowledge(persist, q.Project)
	}
	return receipt, settleErr
}

func (a *agentRuntime) developmentFailureCommand(ctx context.Context, q flow.ExecutionRequest, stage flow.DevelopmentStage, c flow.SettleCommand, err error) flow.SettleCommand {
	if err != nil && (c.Class == "" || c.Class == "success") {
		if c.RunID == "" {
			c = agentResultCommand(q)
		}
		c.Outputs, c.Outcome = nil, ""
		c.Class, c.EffectState = "effect_unknown", "unknown"
		if a.provenDevelopmentPreflightFailure(ctx, q, stage) {
			c.Class, c.EffectState, c.Reason = "parked", "settled", "executor_preflight_failed"
			if stage == flow.DevelopmentImplement || stage == flow.DevelopmentFix || stage == flow.DevelopmentReview {
				c.Reason = "admission_failed"
			}
		}
		c.RemainingWork = "reconcile development executor: " + err.Error()
		if c.EffectState == "settled" {
			c.RemainingWork = "repair development executor: " + err.Error()
		}
		// Native process cancellation can return only an ExitError.
		if ctx.Err() == context.Canceled || errors.Is(err, context.Canceled) {
			c.Reason = "cancelled"
		}
	}
	return c
}

// An absent operation is no-start evidence only for this stage's exact owner
// boundary. A completed operation still needs its original recovery path.
func (a *agentRuntime) provenDevelopmentPreflightFailure(ctx context.Context, q flow.ExecutionRequest, stage flow.DevelopmentStage) bool {
	var operation string
	switch stage {
	case flow.DevelopmentImplement, flow.DevelopmentFix:
		operation = "workspace"
	case flow.DevelopmentPrepare:
		operation = "prepare"
	case flow.DevelopmentFinalize:
		operation = "finalize"
	case flow.DevelopmentGate:
		operation = "gate"
	case flow.DevelopmentReview:
		// Reviewer admission has no Flow Git/process operation.
	default:
		return false
	}
	if operation != "" {
		_, err := a.root.flow.ReadExecutionOperationSource(ctx, q.Project, q.RunID, operation)
		if !errors.Is(err, sql.ErrNoRows) {
			return false
		}
	}
	if stage == flow.DevelopmentPrepare || stage == flow.DevelopmentFinalize || stage == flow.DevelopmentGate {
		return true
	}
	_, err := a.store.NodeRunManifest(ctx, string(q.Project), q.RunID)
	return errors.Is(err, sql.ErrNoRows)
}

func (a *agentRuntime) developmentResult(ctx context.Context, q flow.ExecutionRequest, b AgentBinding, m flow.ClaimMaterial) (flow.SettleCommand, error) {
	switch b.Development.Stage {
	case flow.DevelopmentImplement, flow.DevelopmentFix, flow.DevelopmentReview:
		return a.developmentModel(ctx, q, b, m)
	case flow.DevelopmentPrepare:
		return a.developmentPrepare(ctx, q, b, m)
	case flow.DevelopmentFinalize:
		return a.developmentFinalize(ctx, q, b, m)
	case flow.DevelopmentGate:
		return a.developmentGate(ctx, q, b, m)
	default:
		return flow.SettleCommand{}, flow.ErrDevelopmentContract
	}
}

func developmentInput(m flow.ClaimMaterial, name string, value any) error {
	input, ok := m.Inputs[name]
	if !ok {
		return flow.ErrInvalidResult
	}
	return json.Unmarshal(input.Payload, value)
}
