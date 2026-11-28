package engine

import (
	"context"
	"encoding/hex"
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

type compareMeta struct {
	Source    string   `json:"source"`
	Pair      int      `json:"pair"`
	Base      string   `json:"base"`
	Arm       string   `json:"arm"`
	Role      Role     `json:"role"`
	Reviewer  Role     `json:"reviewer"`
	Grader    Role     `json:"grader"`
	Without   []string `json:"without,omitempty"`
	Contracts string   `json:"contracts,omitempty"`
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
	if err != nil || len(meta.Base) != 40 || meta.Pair <= 0 {
		return nil, fmt.Errorf("invalid task compare metadata")
	}
	for _, role := range []Role{meta.Role, meta.Reviewer, meta.Grader} {
		if role.Provider == "" || role.Model == "" {
			return nil, fmt.Errorf("invalid task compare role metadata")
		}
	}
	if meta.Contracts != "" {
		if _, err := hex.DecodeString(meta.Contracts); err != nil || len(meta.Contracts) != 64 {
			return nil, fmt.Errorf("invalid task compare contracts digest")
		}
	}
	return &meta, nil
}

func ref(task graph.Task) graph.TaskRef {
	r := graph.TaskRef{GoalID: task.GoalID, ID: task.ID, Touches: graph.ExclusionTouches(task), Isolated: task.Compare != "", GoalReview: task.GoalReview}
	if r.Isolated {
		var meta compareMeta
		if json.Unmarshal([]byte(task.Compare), &meta) == nil && meta.Pair > 0 {
			r.Pair = fmt.Sprintf("%s#%d", task.GoalID, meta.Pair)
		}
	}
	return r
}

func (e *Engine) attemptRole(a *attemptState, s Settings, role string) (Role, string, []string) {
	model := agentModel(s, role)
	if a.compare == nil {
		if role == "implementer" {
			if a.runTurn != nil && a.runTurn.hasModel {
				model = turnRole(model, a.runTurn.turn)
			} else if a.modelTurn != nil {
				model = turnRole(model, *a.modelTurn)
			}
		}
		return model, "", nil
	}
	var without []string
	switch role {
	case "implementer":
		model, without = a.compare.Role, append([]string(nil), a.compare.Without...)
	case "reviewer", "cause", "advisor":
		model = a.compare.Reviewer
	default:
		return model, "", nil
	}
	root := ""
	if a.compare.Contracts != "" {
		root = filepath.Join(e.deps.ProjectPath, ".theora", "compare", "contracts", a.compare.Contracts)
	}
	return model, root, without
}

func (e *Engine) attemptProvider(a *attemptState, role string, s Settings) observedProvider {
	model, _, _ := e.attemptRole(a, s, role)
	return observedProvider{engine: e, task: a.task.GoalID + "/" + a.task.ID, run: a.runID, stage: a.stage, model: &model}
}

func (e *Engine) roleSpec(ctx context.Context, a *attemptState, role string, s Settings) agent.Spec {
	model, contracts, without := e.attemptRole(a, s, role)
	writer := role == "implementer" || a.stage == "curate"
	a.packet.Role, a.packet.Round = role, a.round
	l := s.Limits
	spec := agent.Spec{Role: role, Stage: a.stage, Worktree: a.worktree, BaseCommit: a.base, CandidateCommit: a.candidate,
		ProjectContracts: filepath.Join(e.deps.ProjectPath, ".theora"), HarnessContract: e.deps.HarnessContract, RoleContracts: e.deps.RoleContractsDir, Packet: agent.BuildPacket(a.packet), PriorFindings: len(a.packet.PriorFindings), ProviderName: model.Provider, Model: model.Model, Effort: model.Effort, ServiceTier: model.ServiceTier,
		TheoraRules: e.deps.TheoraRules, ArmContracts: contracts, Without: without,
		Fallback: model.Fallback, ContextTokens: model.ContextTokens, OutputDir: e.attemptOutputs(a.task, a.task.Attempt),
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
	spec.ReadDeny, err = config.SecretDirs()
	if err != nil {
		spec.Logger.Warn("secret read deny unavailable", "error", err)
		spec.OutsideReadOff = true
	}
	e.bindWebAccess(&spec, a)
	e.bindGoalChat(&spec, a)
	spec.AssetHome, _ = config.HomeDir()
	if path, _ := e.taskTree(a.task, a.task.Attempt); a.worktree != path {
		spec.OutputDir = ""
	}
	return spec
}

func (e *Engine) attemptHead(ctx context.Context, a *attemptState) (string, error) {
	if a.compare != nil {
		return a.compare.Base, nil
	}
	remote, err := e.mainRemote(ctx)
	if err != nil {
		return "", err
	}
	if err := e.refreshMain(ctx, remote); err != nil {
		e.deps.Logger.Warn("attempt base fetch failed", "task", a.task.GoalID+"/"+a.task.ID, "exit_code", pushExitCode(err))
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
		if group[0].Pair != "" {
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
