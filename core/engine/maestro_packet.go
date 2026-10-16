package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type goalTaskDefinition struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Spec    string   `json:"spec"`
	Deps    []string `json:"deps"`
	Touches []string `json:"touches"`
	Allowed []string `json:"allowed"`
}

func (e *Engine) maestroPacket(ctx context.Context, task graph.Task, runs []store.Run, messageSeq ...int64) (string, error) {
	in, err := e.maestroInput(ctx, task, runs, messageSeq...)
	if err != nil {
		return "", err
	}
	return agent.BuildMaestroPacket(in), nil
}

func (e *Engine) maestroInput(ctx context.Context, task graph.Task, runs []store.Run, messageSeq ...int64) (agent.MaestroPacketInput, error) {
	in := agent.MaestroPacketInput{TaskID: task.ID, TaskTitle: task.Title, TaskSpec: task.Spec,
		Status: string(task.Status), Attempt: task.Attempt, BlockedReason: task.BlockedReason}
	goal, err := e.maestroGoal(ctx, task.GoalID)
	if err != nil {
		return in, err
	}
	in.GoalTitle, in.GoalSpec, in.GoalJSON, in.Design = goal.Title, goal.Spec, goal.JSON, goal.Design
	in.History, in.MaestroSoFar = maestroHistory(runs)
	for _, run := range runs {
		if run.Stage != "land" {
			continue
		}
		var value struct {
			FixLimit     bool `json:"fix_limit"`
			EmptyTouches bool `json:"empty_touches"`
		}
		if json.Unmarshal([]byte(run.Result), &value) == nil {
			if value.EmptyTouches {
				in.LastFailure = "Goal landing empty_touches: no paths for generated Task. Human decision required.\n" + run.Result
			} else if value.FixLimit {
				in.LastFailure = "Goal landing fix_limit: three fix Tasks already exist. Human decision required.\n" + run.Result
			}
		}
	}
	if task.Status == graph.Blocked {
		in.LastFailure, in.Salvage = e.maestroFailure(task, runs)
	}
	rows, err := e.deps.Store.Usage(ctx, task.GoalID)
	if err != nil {
		return in, err
	}
	for _, row := range rows {
		if row.ID == task.ID {
			in.Usage = fmt.Sprintf("task runs failed input cached output\n%s/%s %d %d %d %d %d", task.GoalID, row.ID, row.Runs, row.Failed, row.Input, row.Cached, row.Output)
		}
	}
	messages, err := e.deps.Store.OperatorMessages(ctx, ref(task))
	if err != nil {
		return in, err
	}
	var b strings.Builder
	for _, message := range messages {
		if len(messageSeq) > 0 && message.Seq == messageSeq[0] {
			b.WriteString("Reason for this run: ")
		}
		fmt.Fprintf(&b, "%s %s\n", message.At.Format("2006-01-02T15:04:05Z07:00"), message.Payload)
	}
	in.OperatorMessages = b.String()
	err = e.maestroBudgetHistory(ctx, task, &in)
	return in, err
}

type registeredGoal struct{ Title, Spec, JSON, Design string }

func (e *Engine) maestroGoal(ctx context.Context, id string) (registeredGoal, error) {
	goals, err := e.deps.Store.Goals(ctx)
	if err != nil {
		return registeredGoal{}, err
	}
	var goal graph.Goal
	for _, g := range goals {
		if g.ID == id {
			goal = g
		}
	}
	tasks, err := e.deps.Store.Tasks(ctx, id)
	if err != nil {
		return registeredGoal{}, err
	}
	edges, err := e.deps.Store.Edges(ctx, id)
	if err != nil {
		return registeredGoal{}, err
	}
	definitions := make([]goalTaskDefinition, 0, len(tasks))
	for _, task := range tasks {
		def := goalTaskDefinition{ID: task.ID, Title: task.Title, Spec: task.Spec, Touches: task.Touches, Allowed: task.Allowed, Deps: []string{}}
		if def.Touches == nil {
			def.Touches = []string{}
		}
		if def.Allowed == nil {
			def.Allowed = []string{}
		}
		for _, edge := range edges {
			if edge.GoalID == task.GoalID && edge.To == task.ID {
				dep := edge.From
				if edge.SourceGoal() != task.GoalID {
					dep = edge.SourceGoal() + "/" + dep
				}
				def.Deps = append(def.Deps, dep)
			}
		}
		definitions = append(definitions, def)
	}
	data, err := json.MarshalIndent(map[string]any{"id": goal.ID, "title": goal.Title, "spec": goal.Spec, "tasks": definitions}, "", "  ")
	return registeredGoal{goal.Title, goal.Spec, string(data), goal.Design}, err
}

func maestroHistory(runs []store.Run) (string, string) {
	start, groups, lastAttempt := 0, 0, -1
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage == "maestro" || run.Attempt == lastAttempt {
			continue
		}
		groups++
		if groups > 3 {
			start = i + 1
			break
		}
		lastAttempt = run.Attempt
	}
	var history, maestro strings.Builder
	for i, run := range runs {
		if run.Stage == "maestro" {
			fmt.Fprintf(&maestro, "run %d round %d status=%s failure=%s result=%s\n", run.ID, run.Round, run.Status, run.Failure, run.Result)
			continue
		}
		if i < start {
			continue
		}
		fmt.Fprintf(&history, "run %d attempt=%d round=%d stage=%s status=%s failure=%s\n", run.ID, run.Attempt, run.Round, run.Stage, run.Status, run.Failure)
		if run.Stage == "implement" {
			var submit agent.Submit
			if json.Unmarshal([]byte(run.Result), &submit) == nil && submit.Summary != "" {
				fmt.Fprintf(&history, "submit.summary: %s\n", submit.Summary)
			}
		}
	}
	return history.String(), maestro.String()
}

func (e *Engine) maestroFailure(task graph.Task, runs []store.Run) (string, string) {
	var text, patch string
	var dispositions []agent.Disposition
	for _, run := range runs {
		if run.Stage == "maestro" {
			continue
		}
		var value struct {
			Question     string              `json:"question"`
			Context      string              `json:"context"`
			Output       string              `json:"output"`
			Findings     []agent.Finding     `json:"findings"`
			Dispositions []agent.Disposition `json:"dispositions"`
			SalvagePatch string              `json:"salvage_patch"`
		}
		if json.Unmarshal([]byte(run.Result), &value) != nil {
			continue
		}
		if len(value.Dispositions) > 0 {
			dispositions = value.Dispositions
		}
		if value.SalvagePatch != "" {
			var err error
			patch, err = readPatch(value.SalvagePatch)
			if err != nil {
				e.deps.Logger.Warn("maestro salvage unavailable", "task", task.GoalID+"/"+task.ID, "run", run.ID, "stage", "maestro", "error", err)
			}
		}
		if run.Failure == "" {
			continue
		}
		text = fmt.Sprintf("reason: %s\nfailure: %s\nresult: %s", task.BlockedReason, run.Failure, run.Result)
		switch run.Failure {
		case graph.NeedsInput:
			text = fmt.Sprintf("Question: %s\nContext: %s", value.Question, value.Context)
		case graph.GateFailed, graph.MergedGateFailed:
			text = value.Output
		case graph.ReviewRejected:
			data, _ := json.Marshal(map[string]any{"findings": value.Findings, "dispositions": dispositions})
			text = string(data)
		case graph.BudgetExhausted:
			text = fmt.Sprintf("budget_exhausted: input=%d cached=%d output=%d duration=%s", run.Usage.Input, run.Usage.CachedInput, run.Usage.Output, run.FinishedAt.Sub(run.StartedAt))
		}
	}
	return text, patch
}
