package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) checkCause(ctx context.Context, a *attemptState, submit agent.Submit, tree string) (string, error) {
	if !strings.Contains("\n"+a.feedback, "\n# Findings\n") {
		return "", nil
	}
	var fixed []int
	for _, disposition := range submit.Dispositions {
		if disposition.Action == "fixed" {
			fixed = append(fixed, disposition.Finding)
		}
	}
	if len(fixed) == 0 {
		return "", nil
	}
	header := fmt.Sprintf("cause check notice: round %d", a.round)
	if seen, err := e.storedSubmitNotice(ctx, a, header); err != nil || seen {
		return "", err
	}
	prior, err := e.storedCause(ctx, a)
	if err != nil {
		return "", err
	}
	if prior != nil {
		return causeNotice(header, prior), ctx.Err()
	}
	base := a.candidate
	if base == "" {
		base = a.base
	}
	s, err := e.modelSettings(ctx, "review")
	if err != nil {
		return "", err
	}
	id, err := e.deps.Store.StartRun(ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: a.runID,
		Stage: "review", Attempt: a.task.Attempt, Round: a.round, Worktree: a.worktree,
		BaseCommit: base, CandidateCommit: tree, StartedAt: e.deps.Clock.Now()})
	if err != nil {
		return "", err
	}
	spec, err := e.causeSpec(ctx, a, submit, fixed, id, base, tree, *s)
	var result agent.Result
	if err == nil {
		result, err = agent.Run(ctx, spec)
	}
	return e.finishCause(ctx, id, header, result, err)
}

func (e *Engine) storedCause(ctx context.Context, a *attemptState) (*agent.Cause, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &a.task.Attempt)
	if err != nil {
		return nil, err
	}
	for _, parent := range runs {
		if parent.Stage != "implement" || parent.Round != a.round {
			continue
		}
		children, err := e.deps.Store.LaneRuns(ctx, parent.ID)
		if err != nil {
			return nil, err
		}
		for _, child := range children {
			if child.Stage != "review" || child.Status != "succeeded" || child.Round != a.round {
				continue
			}
			var result agent.Cause
			if err := json.Unmarshal([]byte(child.Result), &result); err != nil {
				return nil, fmt.Errorf("read cause result run %d: %w", child.ID, err)
			}
			return &result, nil
		}
	}
	return nil, nil
}

func (e *Engine) causeSpec(ctx context.Context, a *attemptState, submit agent.Submit, fixed []int, id int64, base, tree string, s Settings) (agent.Spec, error) {
	stat, err := e.deps.Git.DiffStat(ctx, base, tree)
	if err != nil {
		return agent.Spec{}, err
	}
	files, err := e.deps.Git.ChangedFiles(ctx, a.base, tree)
	if err != nil {
		return agent.Spec{}, err
	}
	packet := a.packet
	packet.Role, packet.Round, packet.Cause = "cause", a.round, fixed
	packet.BaseCommit, packet.CandidateCommit, packet.DiffStat = base, tree, string(stat)
	packet.PriorFindings, packet.Dispositions = a.findings, submit.Dispositions
	packet.Allowed, packet.Adjacent, packet.OutsideAllowed = a.task.Allowed, submit.Adjacent, nil
	for _, file := range files {
		if len(a.task.Allowed) > 0 && !graph.CoversPath(a.task.Allowed, file) {
			packet.OutsideAllowed = append(packet.OutsideAllowed, file)
		}
	}
	model, l := agentModel(s, "cause"), s.Limits
	spec := agent.Spec{Role: "cause", Worktree: a.worktree, BaseCommit: base, CandidateCommit: tree,
		ProjectContracts: filepath.Join(e.deps.ProjectPath, ".theora"), HarnessContract: e.deps.HarnessContract, RoleContracts: e.deps.RoleContractsDir,
		TheoraRules: e.deps.TheoraRules, Packet: agent.BuildPacket(packet), Cause: fixed,
		ProviderName: model.Provider, Model: model.Model, Effort: model.Effort, ServiceTier: model.ServiceTier,
		Fallback: model.Fallback, ContextTokens: model.ContextTokens, Clock: e.deps.Clock,
		RunID: strconv.FormatInt(id, 10), TempDir: e.runTemp(id, "cause"),
		CacheKey: fmt.Sprintf("%s/%s/a%d/cause", a.task.GoalID, a.task.ID, a.task.Attempt),
		Logger:   e.deps.Logger.With("task", a.task.GoalID+"/"+a.task.ID, "run", id, "stage", "review"),
		Provider: observedProvider{engine: e, task: a.task.GoalID + "/" + a.task.ID, run: id, stage: "review", model: &model},
		Limits: agent.Limits{MaxTotalTokens: l.MaxTotalTokens, CompactionPercent: l.CompactionPercent,
			NoProgressWindow: l.NoProgressWindow, MaxRunDuration: l.MaxRunDuration, RunTimeout: l.RunTimeout}}
	spec.Sink = func(kind string, payload json.RawMessage) error {
		writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		return e.deps.Store.AppendEvent(writeCtx, id, kind, string(payload), e.deps.Clock.Now())
	}
	spec.ReadOutput = func(callID string) (string, error) { return e.deps.Store.RunToolOutput(ctx, id, callID) }
	return spec, nil
}

func (e *Engine) finishCause(parent context.Context, id int64, header string, result agent.Result, cause error) (string, error) {
	if parent.Err() != nil {
		cause = &agent.RunError{Failure: string(graph.Interrupted), Cause: parent.Err()}
	}
	if cause == nil && result.Cause == nil {
		cause = &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	status, kind := "succeeded", graph.Failure("")
	if cause != nil {
		status, kind = "failed", failure(cause)
		if kind == graph.Interrupted {
			status = "interrupted"
		}
	}
	data, err := json.Marshal(result.Cause)
	if err == nil && kind == graph.InternalError {
		data, err = withErrorField(data, cause)
	}
	ctx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	if err == nil {
		err = e.deps.Store.FinishRun(ctx, id, status, kind, string(data), store.Usage{Input: result.Usage.Input,
			Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}, e.deps.Clock.Now())
	}
	if err != nil {
		return "", err
	}
	if parent.Err() != nil {
		return "", parent.Err()
	}
	if cause != nil {
		e.deps.Logger.Warn("cause check failed; accepting submit", "run", id, "stage", "review", "error", cause)
		return "", nil
	}
	return causeNotice(header, result.Cause), nil
}

func causeNotice(header string, result *agent.Cause) string {
	var b strings.Builder
	for _, prior := range result.Prior {
		if !prior.Resolved {
			fmt.Fprintf(&b, "%d. %s\n", prior.Finding, prior.Reason)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return header + "\nNot submitted yet: 원인 판정에서 닫히지 않은 지적이 있다.\n" + b.String() +
		"원인을 고친 뒤 같은 번호로 dispositions를 다시 써서 submit한다. 판정에 동의하지 않으면 근거와 함께 rejected로 바꿔도 된다.\n"
}
