package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
)

func ref(task graph.Task) graph.TaskRef {
	return graph.TaskRef{GoalID: task.GoalID, ID: task.ID, Touches: graph.ExclusionTouches(task), GoalReview: task.GoalReview}
}

func (e *Engine) attemptRole(a *attemptState, s Settings, role string) Role {
	model := agentModel(s, role)
	if role == "implementer" {
		if a.runTurn != nil && a.runTurn.hasModel {
			model = turnRole(model, a.runTurn.turn)
		} else if a.modelTurn != nil {
			model = turnRole(model, *a.modelTurn)
		}
	}
	return model
}

func (e *Engine) attemptProvider(a *attemptState, role string, s Settings) observedProvider {
	model := e.attemptRole(a, s, role)
	return observedProvider{engine: e, task: a.task.GoalID + "/" + a.task.ID, run: a.runID, stage: a.stage, model: &model}
}

func (e *Engine) roleSpec(ctx context.Context, a *attemptState, role string, s Settings) agent.Spec {
	model := e.attemptRole(a, s, role)
	writer := role == "implementer"
	a.packet.Role, a.packet.Round = role, a.round
	l := s.Limits
	spec := agent.Spec{Role: role, Stage: a.stage, Worktree: a.worktree, BaseCommit: a.base, CandidateCommit: a.candidate,
		ProjectContracts: filepath.Join(e.deps.ProjectPath, ".theora"), HarnessContract: e.deps.HarnessContract, RoleContracts: e.deps.RoleContractsDir, Packet: agent.BuildPacket(a.packet), PriorFindings: len(a.packet.PriorFindings), ProviderName: model.Provider, Model: model.Model, Effort: model.Effort, ServiceTier: model.ServiceTier,
		TheoraRules: e.deps.TheoraRules,
		Fallback:    model.Fallback, ContextTokens: model.ContextTokens, OutputDir: e.attemptOutputs(a.task, a.task.Attempt),
		CacheKey: fmt.Sprintf("%s/%s/a%d/%s", a.task.GoalID, a.task.ID, a.task.Attempt, role),
		RunID:    strconv.FormatInt(a.runID, 10), TempDir: e.runTemp(a.runID, role), RunIdleTimeout: s.RunIdleTimeout, Clock: e.deps.Clock,
		Provider: e.attemptProvider(a, role, s), Logger: e.deps.Logger.With("task", a.task.GoalID+"/"+a.task.ID, "run", a.runID, "stage", a.stage),
		Limits: agent.Limits{CompactionPercent: l.CompactionPercent,
			NoProgressWindow: l.NoProgressWindow, RunTimeout: l.RunTimeout},
		ReadOutput: func(callID string) (string, error) {
			if _, _, err := agent.ParseRunReference(callID); err == nil {
				return e.checkOutput(ctx, a.task, callID)
			}
			id, literal, err := agent.ParseOutputReference(callID)
			if err != nil {
				return "", err
			}
			if literal {
				return e.deps.Store.LiteralToolOutput(ctx, ref(a.task), id)
			}
			return e.deps.Store.ToolOutput(ctx, ref(a.task), callID)
		},
		Sink: func(kind string, payload json.RawMessage) error {
			if writer && kind == agent.ModelResponse {
				var resp codex.Response
				if err := json.Unmarshal(payload, &resp); err != nil {
					return err
				}
				if !resp.Refresh {
					a.priorTarget = resp.Target()
				}
			}
			writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			return e.deps.Store.AppendEvent(writeCtx, a.runID, kind, string(payload), e.deps.Clock.Now())
		}}
	if role == "implementer" {
		spec.RunOutputDir = e.runOutputs(a.task, a.runID)
	}
	if (role == "implementer" || role == "reviewer" || role == "cause") && a.task.GoalID != "" && a.task.ID != "" && a.stage != "design_review" {
		e.bindSkillSelection(&spec, a, a.runID)
	}
	var err error
	spec.OutsideReadOff = s.OutsideReadOff
	spec.ReadDeny, err = config.SecretDirs()
	if err != nil {
		spec.Logger.Warn("secret read deny unavailable", "error", err)
		spec.OutsideReadOff = true
	}
	e.bindWebAccess(&spec, a)
	e.bindGoalChat(&spec, a)
	if path, _ := e.taskTree(a.task, a.task.Attempt); a.worktree != path {
		spec.OutputDir = ""
	}
	return spec
}

func (e *Engine) attemptHead(ctx context.Context, a *attemptState) (string, error) {
	remote, err := e.mainRemote(ctx)
	if err != nil {
		return "", err
	}
	if err := e.refreshMain(ctx, remote); err != nil {
		e.deps.Logger.Warn("attempt base fetch failed", "task", a.task.GoalID+"/"+a.task.ID, "exit_code", pushExitCode(err))
	}
	return e.goalHead(ctx, a.task.GoalID)
}
