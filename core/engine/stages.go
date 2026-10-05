package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) prepare(ctx context.Context, a *attemptState) error {
	if err := e.history(ctx, a); err != nil {
		return err
	}
	if err := e.removePriorTrees(ctx, a.task); err != nil {
		return err
	}
	base, err := e.deps.Git.Head(ctx)
	if err != nil {
		return err
	}
	a.base = base
	a.result = map[string]string{"base_commit": base}
	if err := e.deps.Git.AddWorktree(ctx, a.worktree, a.branch, base); err != nil {
		return err
	}
	return e.taskPacket(ctx, a)
}

func (e *Engine) taskPacket(ctx context.Context, a *attemptState) error {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return err
	}
	for _, goal := range goals {
		if goal.ID == a.task.GoalID {
			a.packet.GoalTitle, a.packet.GoalSpec = goal.Title, goal.Spec
		}
	}
	a.packet.TaskID, a.packet.TaskTitle, a.packet.TaskSpec = a.task.ID, a.task.Title, a.task.Spec
	a.packet.BaseCommit, a.packet.Branch = a.base, e.deps.Branch
	a.packet.GateCommands, a.packet.RunAllow = e.deps.GateCommands, e.deps.RunAllow
	edges, err := e.deps.Store.Edges(ctx, a.task.GoalID)
	if err != nil {
		return err
	}
	for _, edge := range edges {
		if edge.To != a.task.ID {
			continue
		}
		task, err := e.deps.Store.Task(ctx, graph.TaskRef{GoalID: edge.GoalID, ID: edge.From})
		if err != nil {
			return err
		}
		a.packet.Dependencies = append(a.packet.Dependencies, agent.PacketDependency{Title: task.Title, MergedCommit: task.MergedCommit})
	}
	return nil
}

func (e *Engine) agent(ctx context.Context, a *attemptState, role string) (agent.Result, error) {
	model := e.deps.Roles.Implementer
	if role == "reviewer" {
		model = e.deps.Roles.Reviewer
	}
	a.packet.Role, a.packet.Round = role, a.round
	l := e.deps.Limits
	spec := agent.Spec{Role: role, Worktree: a.worktree, BaseCommit: a.base, CandidateCommit: a.candidate,
		RoleContracts: e.deps.RoleContractsDir, Packet: agent.BuildPacket(a.packet), Model: model.Model, Effort: model.Effort,
		RunID: strconv.FormatInt(a.runID, 10), RunAllow: e.deps.RunAllow, Clock: e.deps.Clock,
		Provider: observedProvider{e, a.task.GoalID + "/" + a.task.ID, a.runID, a.stage},
		Limits: agent.Limits{MaxTotalTokens: l.MaxTotalTokens, MaxInputChars: l.MaxInputChars,
			NoProgressWindow: l.NoProgressWindow, MaxRunDuration: l.MaxRunDuration, RunTimeout: l.RunTimeout},
		Sink: func(kind string, payload json.RawMessage) error {
			return e.deps.Store.AppendEvent(ctx, a.runID, kind, string(payload), e.deps.Clock.Now())
		}}
	if role == "implementer" {
		spec.Prior, spec.RoundMessage = a.conversation, a.feedback
	}
	result, err := agent.Run(ctx, spec)
	a.usage = store.Usage{Input: result.Usage.Input, Output: result.Usage.Output}
	return result, err
}

func (e *Engine) implement(ctx context.Context, a *attemptState) error {
	result, err := e.agent(ctx, a, "implementer")
	a.conversation = &result.Conversation
	if result.Question != nil {
		a.question = result.Question.Question
		a.result = result.Question
	} else if result.Submit != nil {
		a.submit, a.result = result.Submit, result.Submit
	}
	if err != nil {
		return err
	}
	if result.Submit == nil {
		return &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	return nil
}

func (e *Engine) capture(ctx context.Context, a *attemptState) error {
	commit, err := e.deps.Git.Capture(ctx, a.worktree, gitops.Message{Summary: a.submit.Summary,
		Task: a.task.GoalID + "/" + a.task.ID, Attempt: a.task.Attempt, Round: a.round})
	a.candidate = commit
	a.result = map[string]string{"candidate_commit": commit}
	return err
}

func (e *Engine) gate(ctx context.Context, a *attemptState, path string, merged bool) error {
	report, runErr := e.deps.Gate.Run(ctx, path, e.deps.GateCommands, gate.Options{Timeout: e.deps.Limits.GateTimeout})
	var output strings.Builder
	for _, command := range report.Commands {
		fmt.Fprintf(&output, "%q: exit %d\n%s\n%s\n", command.Argv, command.ExitCode, command.Stdout, command.Stderr)
		if command.StdoutTruncated || command.StderrTruncated {
			output.WriteString("[truncated]\n")
		}
		payload, err := json.Marshal(command)
		if err != nil {
			return err
		}
		if err := e.deps.Store.AppendEvent(context.WithoutCancel(ctx), a.runID, "tool_result", string(payload), e.deps.Clock.Now()); err != nil {
			return err
		}
	}
	a.gateOutput = output.String()
	a.result = struct {
		Commands []gate.CommandResult `json:"commands"`
		Passed   bool                 `json:"passed"`
		Output   string               `json:"output"`
	}{report.Commands, report.Passed, a.gateOutput}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if runErr != nil || !report.Passed {
		kind := graph.GateFailed
		if merged {
			kind = graph.MergedGateFailed
		}
		return &agent.RunError{Failure: string(kind), Cause: runErr}
	}
	return nil
}

func (e *Engine) review(ctx context.Context, a *attemptState) error {
	stat, err := e.deps.Git.DiffStat(ctx, a.base, a.candidate)
	if err != nil {
		return err
	}
	files, err := e.deps.Git.ChangedFiles(ctx, a.base, a.candidate)
	if err != nil {
		return err
	}
	a.packet.CandidateCommit, a.packet.DiffStat = a.candidate, string(stat)
	a.packet.GateSummary, a.packet.ImplementerSummary = a.gateOutput, a.submit.Summary
	a.packet.PriorFindings, a.packet.Dispositions = a.findings, a.submit.Dispositions
	a.packet.OutsideTouches = nil
	for _, file := range files {
		if len(a.task.Touches) > 0 && !graph.TouchesOverlap([]string{file}, a.task.Touches) {
			a.packet.OutsideTouches = append(a.packet.OutsideTouches, file)
		}
	}
	result, err := e.agent(ctx, a, "reviewer")
	a.result = result.Review
	if err != nil {
		return err
	}
	if result.Review == nil {
		return &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	a.findings = result.Review.Findings
	if result.Review.Verdict == "changes_requested" {
		return &agent.RunError{Failure: string(graph.ReviewRejected)}
	}
	return nil
}
