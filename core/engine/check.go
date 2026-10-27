package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Persist before done so initialization can finish the Task without losing its request.
func (e *Engine) requestCheck(ctx context.Context, task graph.Task, run int64, head string) error {
	if task.Status == graph.Done {
		return nil
	}
	tasks, err := e.deps.Store.Tasks(ctx, task.GoalID)
	if err != nil {
		return err
	}
	for _, other := range tasks {
		if other.ID != task.ID && other.Status != graph.Done {
			return nil
		}
	}
	if err := e.deps.Store.RequestWiki(ctx, run, task.GoalID, e.deps.Clock.Now()); err != nil {
		return err
	}
	reason := "checker off"
	if e.settings().Roles.Checker.Provider != "" {
		goal, err := e.deps.Store.Goal(ctx, task.GoalID)
		if err != nil {
			return err
		}
		fix, err := e.deps.Store.IsCheckFix(ctx, task.GoalID)
		if err != nil {
			return err
		}
		reason = "no design"
		if goal.Design != "" || fix {
			_, err := e.deps.Git.FileAt(ctx, head, "theora.check.json")
			if err == nil {
				return e.deps.Store.RequestCheck(ctx, run, task.GoalID, e.deps.Clock.Now())
			}
			if !errors.Is(err, gitops.ErrFileNotFound) {
				return fmt.Errorf("read landing check definition: %w", err)
			}
			reason = "no definition"
		}
	}
	e.deps.Logger.Info("landing check: none " + task.GoalID + " " + reason)
	return nil
}

func checkRef() graph.TaskRef { return graph.TaskRef{GoalID: store.CheckGoal, ID: store.CheckTask} }
func (e *Engine) checkTree() string {
	return filepath.Join(e.deps.ProjectPath, ".theora", "worktrees", "check")
}

type checkProcess interface {
	Done() <-chan struct{}
	Stop() error
}

func (e *Engine) startCheck(ctx context.Context) error {
	s := e.settings()
	if e.check != nil || s.Roles.Checker.Provider == "" || !e.canStart() || !e.ctl.ancillary() {
		return nil
	}
	requests, err := e.deps.Store.PendingChecks(ctx)
	if err != nil || len(requests) == 0 {
		return err
	}
	base, err := e.goalHead(ctx, "")
	if err != nil {
		return err
	}
	a := &attemptState{task: graph.Task{GoalID: store.CheckGoal, ID: store.CheckTask}, stage: "check", round: 1, base: base, worktree: e.checkTree()}
	a.runID, err = e.deps.Store.StartCheckRun(ctx, store.Run{Stage: "check", Round: 1, BaseCommit: base, Worktree: a.worktree, StartedAt: e.deps.Clock.Now()})
	if err != nil {
		return err
	}
	if err := e.writeNote(ctx, a.runID, map[string]any{"landing_check": requests[0].GoalID, "request": requests[0].Seq}); err != nil {
		finalCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		return errors.Join(err, e.closeStage(finalCtx, a, err, ""))
	}
	spec := e.agentSpecWith(ctx, a, "checker", s)
	e.startBackground(ctx, &e.check, &backgroundJob{runID: a.runID}, func(workCtx context.Context) error {
		return e.runCheck(workCtx, a, spec, requests[0].GoalID)
	})
	return nil
}

func (e *Engine) runCheck(ctx context.Context, a *attemptState, spec agent.Spec, goal string) error {
	a.result = checkResult{Goal: goal, Items: []agent.CheckItem{}}
	dir := e.checkEvidence(goal, a.runID)
	err := os.MkdirAll(dir, 0700)
	if err == nil {
		err = e.removeTaskTree(ctx, a.worktree, "")
	}
	if err == nil {
		err = e.deps.Git.AddWorktree(ctx, a.worktree, "", a.base)
	}
	if err == nil {
		a.result, err = e.executeCheck(ctx, a, spec, goal, dir)
	}
	cleanCtx, cancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	err = errors.Join(err, e.removeTaskTree(cleanCtx, a.worktree, ""))
	cancel()
	if ctx.Err() != nil {
		err = &agent.RunError{Failure: string(graph.Interrupted), Cause: errors.Join(ctx.Err(), err)}
	}
	if err != nil && failure(err) == graph.ProviderRejected {
		e.providerMu.Lock()
		e.pauseAuth(store.CheckGoal+"/"+store.CheckTask, a.runID, "check", err)
		e.providerMu.Unlock()
	}
	if err != nil {
		a.result = struct {
			checkResult
			Error string `json:"error"`
		}{a.result.(checkResult), cutRunes(err.Error(), 2000)}
	}
	id := a.runID
	finalCtx, finalCancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer finalCancel()
	if closeErr := e.closeStage(finalCtx, a, err, ""); closeErr != nil {
		return closeErr
	}
	if err == nil {
		result := a.result.(checkResult)
		return errors.Join(e.writeCheckReport(id, result), e.registerFix(finalCtx, id, result))
	}
	return nil
}

func appStartFailure(goal string, err error) checkResult {
	return checkResult{Goal: goal, Items: []agent.CheckItem{{Item: "앱 시작", Result: "fail", Reason: cutRunes(err.Error(), 600), Evidence: []string{}}}}
}

func (e *Engine) executeCheck(ctx context.Context, a *attemptState, spec agent.Spec, goal, dir string) (result checkResult, err error) {
	result = checkResult{Goal: goal, Items: []agent.CheckItem{}}
	log, err := os.OpenFile(filepath.Join(dir, "serve.log"), os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0600)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, log.Close()) }()
	def, appErr := readCheckDefinition(a.worktree)
	if appErr != nil {
		return appStartFailure(goal, appErr), nil
	}
	if def.Serve != nil {
		process, startErr := e.startCheckServe(ctx, a.worktree, &def, log)
		if process != nil {
			defer func() { err = errors.Join(err, process.Stop()) }()
		}
		if startErr == nil {
			startErr = e.waitCheckServe(ctx, process, def)
		}
		if startErr != nil {
			if process != nil {
				if stopErr := process.Stop(); stopErr != nil {
					return result, errors.Join(startErr, stopErr)
				}
			}
			return checkStartLog(goal, startErr, log)
		}
	}
	spec.Packet, err = e.checkPacket(ctx, goal, def)
	if err != nil {
		return result, err
	}
	origin, err := e.checkMCP(&spec, def)
	if err != nil {
		return result, err
	}
	spec.Packet = "# Landing check\nID: check\n\n" + spec.Packet
	spec.RunAllow = def.RunAllow
	spec.Look, spec.CheckItems = e.checkLook(a.worktree, dir, origin, spec.TempDir)
	answer, err := agent.Run(ctx, spec)
	a.usage = store.Usage{Input: answer.Usage.Input, Output: answer.Usage.Output, CachedInput: answer.Usage.CachedInput}
	if err == nil && answer.Check == nil {
		err = &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	if err == nil {
		result.Items = answer.Check.Items
	}
	return result, err
}

func (e *Engine) checkMCP(spec *agent.Spec, def checkDefinition) (string, error) {
	spec.StartMCPCommand = agent.StartMCPCommand
	if e.deps.startMCPCommand != nil {
		spec.StartMCPCommand = e.deps.startMCPCommand
	}
	if def.Serve == nil {
		spec.MCP, spec.MCPServers, spec.MCPInvalid = nil, nil, nil
		return "", nil
	}
	u, err := url.Parse(def.Serve.URL)
	if err != nil {
		return "", err
	}
	origin := u.Scheme + "://" + u.Host
	spec.MCPServers, spec.MCPInvalid = runMCPServers()
	spec.MCPScope = agent.MCPScope{Serve: origin, Required: "{serve}"}
	return origin, nil
}

func checkStartLog(goal string, cause error, log *os.File) (checkResult, error) {
	info, err := log.Stat()
	if err != nil {
		return checkResult{}, err
	}
	data := make([]byte, min(info.Size(), 1600))
	if _, err := log.ReadAt(data, info.Size()-int64(len(data))); err != nil {
		return checkResult{}, err
	}
	tail := []rune(strings.ToValidUTF8(string(data), ""))
	return appStartFailure(goal, fmt.Errorf("%s: %s", cutRunes(cause.Error(), 100), string(tail[max(0, len(tail)-490):]))), nil
}

func (e *Engine) startCheckServe(ctx context.Context, tree string, def *checkDefinition, out io.Writer) (checkProcess, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	if err := listener.Close(); err != nil {
		return nil, err
	}
	for i, arg := range def.Serve.Argv {
		def.Serve.Argv[i] = strings.ReplaceAll(arg, "{port}", port)
	}
	def.Serve.URL = strings.ReplaceAll(def.Serve.URL, "{port}", port)
	if e.deps.startCheckProcess != nil {
		return e.deps.startCheckProcess(ctx, tree, def.Serve.Argv, nil, out)
	}
	return gate.Start(ctx, tree, def.Serve.Argv, nil, out)
}

func (e *Engine) waitCheckServe(ctx context.Context, process checkProcess, def checkDefinition) error {
	duration, _ := time.ParseDuration(def.Timeout)
	waitCtx, cancel := e.deps.Clock.WithTimeout(ctx, duration)
	defer cancel()
	joined := make(chan struct{})
	go func() {
		defer close(joined)
		select {
		case <-process.Done():
			cancel()
		case <-waitCtx.Done():
		}
	}()
	defer func() { cancel(); <-joined }()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for {
		select {
		case <-process.Done():
			return errors.New("serve exited before responding")
		default:
		}
		req, err := http.NewRequestWithContext(waitCtx, http.MethodGet, def.Serve.URL, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err == nil {
			return resp.Body.Close()
		}
		if err := e.deps.Clock.Wait(waitCtx, 200*time.Millisecond); err != nil {
			return fmt.Errorf("serve did not respond: %w", err)
		}
	}
}

func (e *Engine) resetCheck(ctx context.Context) error {
	runs, err := e.deps.Store.Runs(ctx, checkRef(), nil)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.Status == "running" {
			if err := e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, run.Usage, e.deps.Clock.Now()); err != nil && !errors.Is(err, store.ErrRunAlreadyFinished) {
				return err
			}
		}
		if run.Status == "succeeded" {
			var result checkResult
			if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
				return fmt.Errorf("read check run %d: %w", run.ID, err)
			}
			if err := errors.Join(e.writeCheckReport(run.ID, result), e.registerFix(ctx, run.ID, result)); err != nil {
				return err
			}
		}
	}
	return e.removeTaskTree(ctx, e.checkTree(), "")
}
