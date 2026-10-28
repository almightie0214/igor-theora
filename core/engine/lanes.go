package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type laneState struct {
	index    int
	runID    int64
	paths    []string
	note     json.RawMessage
	done     chan struct{}
	joined   bool // Parent loop owns admission and path locks until join.
	mu       sync.Mutex
	result   laneResult
	advisors *advisorQueue
}

type laneResult struct {
	summary   string
	failure   graph.Failure
	recordErr error
}

func lanesRef() graph.TaskRef { return graph.TaskRef{GoalID: store.LanesGoal, ID: store.LanesTask} }

func (e *Engine) bindLanes(spec *agent.Spec, a *attemptState, s Settings) {
	spec.Delegate = func(ctx context.Context, lanes []agent.Lane) (string, error) { return e.delegate(ctx, a, lanes, s) }
	for _, name := range spec.Without {
		if name == "delegate" {
			spec.Delegate = nil
		}
	}
	spec.Join = func(ctx context.Context) (string, error) { return joinLanes(ctx, a) }
	spec.Close = func() { closeLanes(a) }
	spec.Locked = func(rel string) bool { return lockedLane(a, rel) }
}

func checkLanes(a *attemptState, lanes []agent.Lane) error {
	if len(lanes) < 1 || len(lanes) > 4 {
		return errors.New("delegate requires 1-4 lanes")
	}
	if lockedLane(a, "") {
		return errors.New("join the open lanes first")
	}
	var paths []string
	for _, lane := range lanes {
		if err := checkLaneInput(lane); err != nil {
			return err
		}
		if len(paths) > 0 && graph.PrefixesOverlap(paths, lane.Paths) {
			return errors.New("lane paths overlap")
		}
		paths = append(paths, lane.Paths...)
	}
	return nil
}

func checkLaneInput(lane agent.Lane) error {
	if len(lane.Paths) < 1 || len(lane.Paths) > 16 {
		return errors.New("lane requires 1-16 paths")
	}
	if n := utf8.RuneCountInString(lane.Brief); strings.TrimSpace(lane.Brief) == "" || n > 4000 {
		return errors.New("lane brief requires 1-4000 characters")
	}
	if err := agent.CheckLanePaths(lane.Paths); err != nil {
		return err
	}
	for _, path := range lane.Paths {
		if len(path) > 200 {
			return errors.New("lane path exceeds 200 bytes")
		}
	}
	return nil
}

func (e *Engine) delegate(ctx context.Context, a *attemptState, lanes []agent.Lane, s Settings) (string, error) {
	if err := checkLanes(a, lanes); err != nil {
		return "tool_error: " + err.Error(), nil
	}
	next, err := e.modelSettings(ctx, "implement")
	if err != nil {
		return "", err
	}
	s = *next
	var opened []*laneState
	var specs []agent.Spec
	for i, lane := range lanes {
		id, err := e.deps.Store.StartRun(ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: a.runID,
			Stage: "implement", Attempt: a.task.Attempt, Round: a.round, Worktree: a.worktree, BaseCommit: a.base, StartedAt: e.deps.Clock.Now()})
		if err != nil {
			for _, state := range opened {
				e.finishLane(ctx, state, agent.Result{}, context.Canceled)
				err = errors.Join(err, state.result.recordErr)
			}
			return "", err
		}
		note, _ := json.Marshal(map[string]any{"lane": map[string]any{"parent": a.runID, "goal": a.task.GoalID, "task": a.task.ID, "index": i + 1, "paths": lane.Paths}})
		state := &laneState{index: i + 1, runID: id, paths: append([]string(nil), lane.Paths...), note: note, done: make(chan struct{})}
		opened = append(opened, state)
		specs = append(specs, e.laneSpec(ctx, a, state, lanes, s))
	}
	// No lane goroutine sees attemptState. All specs and run rows exist first.
	a.lanes = append(a.lanes, opened...)
	var b strings.Builder
	for i, state := range opened {
		go e.runLane(ctx, state, specs[i])
		fmt.Fprintf(&b, "## lane %d (%s) run %d\n", state.index, strings.Join(state.paths, ", "), state.runID)
	}
	b.WriteString("결과는 submit·ask_user 때 합류 안내로 온다. 그때까지 lane paths에는 쓸 수 없다.\n")
	return b.String(), nil
}

func (e *Engine) laneSpec(ctx context.Context, a *attemptState, lane *laneState, lanes []agent.Lane, s Settings) agent.Spec {
	spec := e.agentSpecWith(ctx, a, "implementer", s)
	packet := a.packet
	others := []string{"부모: 모든 lane paths 제외"}
	for i, other := range lanes {
		if i+1 != lane.index {
			others = append(others, fmt.Sprintf("lane %d: %s", i+1, strings.Join(other.Paths, ", ")))
		}
	}
	packet.Lane = &agent.LanePacket{Index: lane.index, Count: len(lanes), Brief: lanes[lane.index-1].Brief, Paths: lane.paths, Others: others}
	spec.Packet = agent.BuildPacket(packet)
	fillAllowed(&spec, lane.paths)
	spec.Locked = func(rel string) bool { return !graph.CoversPath(lane.paths, rel) }
	spec.Prior, spec.RoundMessage, spec.PriorTarget, spec.PriorFindings = nil, "", codex.TargetAccount{}, 0
	e.addRuntimePacket(ctx, a, "implementer", &spec)
	spec.Images, spec.RoundImages, spec.Continued = nil, nil, false
	spec.CheckSubmit, spec.SubmitNotice, spec.Delegate, spec.Join, spec.Close = nil, nil, nil, nil, nil
	spec.Lane = true
	spec.Limits = agent.Limits{MaxTotalTokens: s.Limits.MaxTotalTokens, CompactionPercent: s.Limits.CompactionPercent, MaxRunDuration: s.Limits.MaxRunDuration, NoProgressWindow: s.Limits.NoProgressWindow, RunTimeout: s.Limits.RunTimeout}
	provider := e.attemptProvider(a, "implementer", s)
	provider.run = lane.runID
	spec.Provider = provider
	spec.Logger = e.deps.Logger.With("task", a.task.GoalID+"/"+a.task.ID, "run", lane.runID, "stage", a.stage)
	spec.RunID = strconv.FormatInt(lane.runID, 10)
	e.bindSkillSelection(&spec, a, lane.runID)
	e.bindAssets(ctx, &spec, a, lane.runID)
	e.bindDecision(&spec, a, lane.runID, true)
	spec.CacheKey = fmt.Sprintf("%s/%s/a%d/lane%d", a.task.GoalID, a.task.ID, a.task.Attempt, lane.index)
	spec.TempDir = filepath.Join(e.runTemp(a.runID, "implementer"), fmt.Sprintf("lane%d", lane.index))
	spec.OutputDir = filepath.Join(e.attemptOutputs(a.task, a.task.Attempt), fmt.Sprintf("lane%d", lane.runID))
	spec.Sink = func(kind string, payload json.RawMessage) error {
		writeCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		return e.deps.Store.AppendEvent(writeCtx, lane.runID, kind, string(payload), e.deps.Clock.Now())
	}
	spec.ReadOutput = func(callID string) (string, error) { return e.deps.Store.RunToolOutput(ctx, lane.runID, callID) }
	owner := *a
	owner.runID, owner.lanes = lane.runID, nil
	lane.advisors = e.bindAdvisors(&spec, &owner)
	return spec
}

func (e *Engine) runLane(ctx context.Context, lane *laneState, spec agent.Spec) {
	var result agent.Result
	err := e.deps.Store.AppendEvent(ctx, lane.runID, "note", string(lane.note), e.deps.Clock.Now())
	if err == nil {
		var active bool
		active, err = e.deps.Store.TaskInputsActive(ctx)
		if active && err == nil {
			lane.advisors.bindProducers(&spec)
		}
	}
	if err == nil {
		result, err = agent.Run(ctx, spec)
	} else {
		spec.Close()
	}
	if recordErr := lane.advisors.recordError(); recordErr != nil {
		err = &agent.RunError{Failure: string(graph.InternalError), Cause: errors.Join(recordErr, err)}
	}
	e.finishLane(ctx, lane, result, err)
}

func (e *Engine) finishLane(parent context.Context, lane *laneState, result agent.Result, cause error) {
	ctx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
	defer cancel()
	status, kind := "succeeded", graph.Failure("")
	if cause == nil && result.Submit == nil {
		cause = &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	if cause != nil {
		status, kind = "failed", failure(cause)
		if kind == graph.Interrupted {
			status = "interrupted"
		}
	}
	data, err := json.Marshal(result.Submit)
	if err == nil && kind == graph.InternalError {
		data, err = withErrorField(data, cause)
	}
	if err == nil {
		err = e.deps.Store.FinishRun(ctx, lane.runID, status, kind, string(data), store.Usage{Input: result.Usage.Input, Output: result.Usage.Output, CachedInput: result.Usage.CachedInput}, e.deps.Clock.Now())
	}
	if lane.advisors != nil {
		err = errors.Join(err, lane.advisors.recordError())
	}
	lane.mu.Lock()
	lane.result = laneResult{failure: kind, recordErr: err}
	if result.Submit != nil {
		lane.result.summary = result.Submit.Summary
	}
	lane.mu.Unlock()
	close(lane.done)
}

func joinLanes(ctx context.Context, a *attemptState) (string, error) {
	var b strings.Builder
	for _, lane := range a.lanes {
		if lane.joined {
			continue
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-lane.done:
		}
		lane.mu.Lock()
		result := lane.result
		lane.mu.Unlock()
		outcome := "submitted"
		if result.failure != "" {
			outcome = "failed: " + string(result.failure)
		}
		fmt.Fprintf(&b, "## lane %d run %d\n%s\n%s\n", lane.index, lane.runID, outcome, result.summary)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	for _, lane := range a.lanes {
		lane.joined = true
	}
	return b.String(), nil
}

func lockedLane(a *attemptState, rel string) bool {
	for _, lane := range a.lanes {
		if !lane.joined && (rel == "" || graph.CoversPath(lane.paths, rel)) {
			return true
		}
	}
	return false
}

func closeLanes(a *attemptState) {
	for _, lane := range a.lanes {
		<-lane.done
	}
}

func laneRecordError(a *attemptState) error {
	var err error
	for _, lane := range a.lanes {
		lane.mu.Lock()
		err = errors.Join(err, lane.result.recordErr)
		lane.mu.Unlock()
	}
	return err
}

func (e *Engine) resetLanes(ctx context.Context) error {
	runs, err := e.deps.Store.OpenRuns(ctx, lanesRef())
	if err != nil {
		return err
	}
	for _, run := range runs {
		err = e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, e.deps.Clock.Now())
		if err != nil && !errors.Is(err, store.ErrRunAlreadyFinished) {
			return err
		}
	}
	return e.deps.Store.LinkAdvisorInputs(ctx)
}

func (e *Engine) laneRestart(ctx context.Context, a *attemptState) error {
	if a.continuedFrom == 0 {
		return nil
	}
	runs, err := e.deps.Store.LaneRuns(ctx, a.continuedFrom)
	if err != nil {
		return err
	}
	lanes := 0
	for _, run := range runs {
		if run.Stage != "implement" {
			continue
		}
		lanes++
		events, err := e.deps.Store.Events(ctx, run.ID)
		if err != nil {
			return err
		}
		var paths []string
		for _, event := range events {
			if event.Kind != "note" {
				continue
			}
			var note struct {
				Lane struct {
					Paths []string `json:"paths"`
				} `json:"lane"`
			}
			if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
				return err
			}
			if note.Lane.Paths != nil {
				paths = note.Lane.Paths
				break
			}
		}
		state := run.Status
		if run.Failure != "" {
			state += "/" + string(run.Failure)
		}
		a.feedback += fmt.Sprintf("\nlane %d (%s): %s", run.ID, strings.Join(paths, ", "), state)
	}
	if lanes > 0 {
		a.feedback += "\n편집은 worktree에 남아 있다. `git status`로 보고 다시 맡기거나 직접 한다.\n"
	}
	return nil
}
