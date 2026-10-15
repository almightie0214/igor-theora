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
	return e.goalHead(ctx, a.task.GoalID)
}

// Groups retain candidate order. A scope-filtered ready arm holds its entire
// pair; running, done and blocked members are absent from ready and not counted.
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
			// Admission belongs to the entire pair. A later comparison stop drains
			// these arms and holds later groups, rather than splitting this group.
			start = e.startAdmitted
		}
		for _, r := range group {
			if err := start(ctx, r); err != nil {
				return err
			}
			if e.afterGroupArm != nil {
				e.afterGroupArm(r)
			}
			slots--
		}
	}
	return nil
}
