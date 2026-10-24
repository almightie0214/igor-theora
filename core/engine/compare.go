package engine

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/graph"
)

type compareMeta struct {
	Source string `json:"source"`
	Pair   int    `json:"pair"`
	Base   string `json:"base"`
	Arm    string `json:"arm"`
	Role   Role   `json:"role"`
}

func readCompare(text string) (*compareMeta, error) {
	if text == "" {
		return nil, nil
	}
	var meta compareMeta
	if err := json.Unmarshal([]byte(text), &meta); err != nil {
		return nil, fmt.Errorf("parse task compare: %w", err)
	}
	_, err := hex.DecodeString(meta.Base)
	if err != nil || len(meta.Base) != 40 || meta.Pair <= 0 || meta.Role.Provider == "" || meta.Role.Model == "" {
		return nil, fmt.Errorf("invalid task compare metadata")
	}
	return &meta, nil
}

func ref(task graph.Task) graph.TaskRef {
	r := graph.TaskRef{GoalID: task.GoalID, ID: task.ID, Touches: task.Touches, Isolated: task.Compare != ""}
	if r.Isolated {
		var meta compareMeta
		if json.Unmarshal([]byte(task.Compare), &meta) == nil && meta.Pair > 0 {
			r.Pair = fmt.Sprintf("%s#%d", task.GoalID, meta.Pair)
		}
	}
	return r
}

func attemptModel(a *attemptState, s Settings, role string) Role {
	if role == "implementer" && a.compare != nil {
		return a.compare.Role
	}
	return agentModel(s, role)
}

func (e *Engine) attemptProvider(a *attemptState, role string) observedProvider {
	p := observedProvider{engine: e, task: a.task.GoalID + "/" + a.task.ID, run: a.runID, stage: a.stage}
	if role == "implementer" && a.compare != nil {
		p.model = &a.compare.Role
	}
	return p
}

func (e *Engine) attemptHead(ctx context.Context, a *attemptState) (string, error) {
	if a.compare != nil {
		return a.compare.Base, nil
	}
	remote, err := e.mainRemote(ctx)
	if err != nil {
		return "", err
	}
	if remote != "" {
		if err := e.refreshMain(ctx, remote); err != nil {
			e.deps.Logger.Warn("attempt base fetch failed", "task", a.task.GoalID+"/"+a.task.ID, "exit_code", pushExitCode(err))
		}
	}
	return e.goalHead(ctx, a.task.GoalID)
}

// Unlaunched reservations are returned even if preparation or selection fails.
func (e *Engine) startGroup(ctx context.Context, group []graph.TaskRef, start func(context.Context, graph.TaskRef) error) (started int, err error) {
	if e.deps.Slots != nil {
		if !e.deps.Slots.Take(len(group)) {
			return 0, nil
		}
		defer func() {
			if unused := len(group) - started; unused > 0 {
				e.deps.Slots.Give(unused)
			}
		}()
	}
	for _, r := range group {
		if err := start(ctx, r); err != nil {
			return started, err
		}
		if e.active[taskKey{r.GoalID, r.ID}] != nil {
			started++
		}
		if e.afterGroupArm != nil {
			e.afterGroupArm(r)
		}
	}
	return started, nil
}

// A scope-filtered ready arm holds its whole pair; members absent from ready are not counted.
func compareGroups(ready, candidates []graph.TaskRef) [][]graph.TaskRef {
	included := make(map[taskKey]bool)
	for _, r := range candidates {
		included[taskKey{r.GoalID, r.ID}] = true
	}
	held := make(map[string]bool)
	pending := make(map[taskKey]bool)
	for _, r := range ready {
		pending[taskKey{r.GoalID, r.ID}] = true
		if r.Pair != "" && !included[taskKey{r.GoalID, r.ID}] {
			held[r.Pair] = true
		}
	}
	seen := make(map[string]bool)
	var groups [][]graph.TaskRef
	for _, r := range candidates {
		if r.Pair == "" || !pending[taskKey{r.GoalID, r.ID}] {
			groups = append(groups, []graph.TaskRef{r})
			continue
		}
		if held[r.Pair] || seen[r.Pair] {
			continue
		}
		seen[r.Pair] = true
		var group []graph.TaskRef
		for _, arm := range candidates {
			if arm.Pair == r.Pair && pending[taskKey{arm.GoalID, arm.ID}] {
				group = append(group, arm)
			}
		}
		groups = append(groups, group)
	}
	return groups
}

func (e *Engine) startCandidates(ctx context.Context, ready, candidates []graph.TaskRef, slots int) error {
	for _, group := range compareGroups(ready, candidates) {
		if slots <= 0 || !e.canStart() {
			break
		}
		if len(group) > slots {
			continue
		}
		start := e.start
		if e.ctl.execution && group[0].Pair != "" {
			selected, err := e.executionGroup(ctx, group)
			if err != nil {
				return err
			}
			if !selected {
				continue
			}
			// Admission is for the whole pair: a later stop pauses these arms and holds later groups instead of splitting this one.
			start = e.startAdmitted
		}
		n, err := e.startGroup(ctx, group, start)
		slots -= n
		if err != nil {
			return err
		}
	}
	return nil
}
