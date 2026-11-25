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
	if err := e.deps.Store.RequestWiki(ctx, task.GoalID); err != nil {
		return err
	}
	reason := "checker off"
	if e.settings().Roles.Checker.Provider != "" {
		goal, err := e.deps.Store.Goal(ctx, task.GoalID)
		if err != nil {
			return err
		}
		reason = "no design"
		if goal.Design != "" {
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

type checkServeStopped struct {
	Argv    []string `json:"argv"`
	Elapsed string   `json:"elapsed"`
	LogTail string   `json:"log_tail,omitempty"`
}

func (e *Engine) stopCheck(ctx context.Context) error {
	if e.check == nil {
		return nil
	}
	e.check.mu.Lock()
	seq, stopped := e.check.checkRequest, e.check.userStop
	e.check.mu.Unlock()
	if seq == 0 || stopped {
		return nil
	}
	cancelled, err := e.deps.Store.CheckCancelled(ctx, seq)
	if err != nil || !cancelled {
		return err
	}
	e.check.mu.Lock()
	e.check.userStop = true
	e.check.mu.Unlock()
	e.check.cancel()
	return nil
}

func (e *Engine) startCheck(ctx context.Context) error {
	s := e.settings()
	if e.check != nil || s.Roles.Checker.Provider == "" || !e.canStart() {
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
	e.startBackground(ctx, &e.check, &backgroundJob{runID: a.runID, checkRequest: requests[0].Seq}, func(workCtx context.Context) error {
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
	var stopped *checkServeStopped
	if err == nil {
		a.result, stopped, err = e.executeCheck(ctx, a, spec, goal, dir)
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
			Stopped *checkServeStopped `json:"stopped,omitempty"`
			Error   string             `json:"error"`
		}{a.result.(checkResult), stopped, cutRunes(err.Error(), 2000)}
	}
	id := a.runID
	finalCtx, finalCancel := e.deps.Clock.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer finalCancel()
	if closeErr := e.closeStage(finalCtx, a, err, ""); closeErr != nil {
		return closeErr
	}
	if err == nil {
		return e.writeCheckReport(id, a.result.(checkResult))
	}
	return nil
}

func appStartFailure(goal string, err error) checkResult {
	return checkResult{Goal: goal, Items: []agent.CheckItem{{Item: "앱 시작", Result: "fail", Reason: cutRunes(err.Error(), 600), Evidence: []string{}}}}
}

func (e *Engine) executeCheck(ctx context.Context, a *attemptState, spec agent.Spec, goal, dir string) (result checkResult, stopped *checkServeStopped, err error) {
	result = checkResult{Goal: goal, Items: []agent.CheckItem{}}
	log, err := os.OpenFile(filepath.Join(dir, "serve.log"), os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0600)
	if err != nil {
		return result, nil, err
	}
	defer func() { err = errors.Join(err, log.Close()) }()
	def, appErr := readCheckDefinition(a.worktree)
	if appErr != nil {
		return appStartFailure(goal, appErr), nil, nil
	}
	if def.Serve != nil {
		process, failed, serveStopped, serveErr := e.prepareCheckServe(ctx, a.worktree, goal, &def, log)
		if process != nil {
			defer func() { err = errors.Join(err, process.Stop()) }()
		}
		if failed != nil {
			return *failed, nil, serveErr
		}
		if serveErr != nil {
			return result, serveStopped, serveErr
		}
	}
	spec.Packet, err = e.checkPacket(ctx, goal, def)
	if err != nil {
		return result, nil, err
	}
	origin, err := e.checkMCP(&spec, def)
	if err != nil {
		return result, nil, err
	}
	spec.Packet = "# Landing check\nID: check\n\n" + spec.Packet
	spec.RunAllow = def.RunAllow
	spec.Look, spec.CheckItems = e.checkLook(a.worktree, dir, origin, spec.TempDir)
	answer, err := agent.Run(ctx, spec)
	if err == nil && answer.Check == nil {
		err = &agent.RunError{Failure: string(graph.NoSubmit)}
	}
	if err == nil {
		result.Items = answer.Check.Items
	}
	return result, nil, err
}

func (e *Engine) prepareCheckServe(ctx context.Context, tree, goal string, def *checkDefinition, log *os.File) (checkProcess, *checkResult, *checkServeStopped, error) {
	started := e.deps.Clock.Now()
	process, startErr := e.startCheckServe(ctx, tree, def, log)
	if startErr == nil {
		startErr = e.waitCheckServe(ctx, process, def.Serve.URL)
	}
	if startErr == nil {
		return process, nil, nil, nil
	}
	var stopErr error
	if process != nil {
		stopErr = process.Stop()
	}
	if ctx.Err() != nil {
		tail, tailErr := checkLogTail(log)
		stopped := &checkServeStopped{
			Argv:    append([]string(nil), def.Serve.Argv...),
			Elapsed: e.deps.Clock.Now().Sub(started).String(),
			LogTail: tail,
		}
		return nil, nil, stopped, errors.Join(ctx.Err(), stopErr, tailErr)
	}
	if stopErr != nil {
		return nil, nil, nil, errors.Join(startErr, stopErr)
	}
	failed, logErr := checkStartLog(goal, startErr, log)
	return nil, &failed, nil, logErr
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
	spec.MCPServers, spec.MCPInvalid = e.runMCPServers()
	spec.MCPScope = agent.MCPScope{Serve: origin, Required: "{serve}"}
	return origin, nil
}

func checkLogTail(log *os.File) (string, error) {
	info, err := log.Stat()
	if err != nil {
		return "", err
	}
	if info.Size() == 0 {
		return "", nil
	}
	data := make([]byte, min(info.Size(), 1600))
	if _, err := log.ReadAt(data, info.Size()-int64(len(data))); err != nil {
		return "", err
	}
	tail := []rune(strings.ToValidUTF8(string(data), ""))
	return string(tail[max(0, len(tail)-490):]), nil
}

func checkStartLog(goal string, cause error, log *os.File) (checkResult, error) {
	tail, err := checkLogTail(log)
	if err != nil {
		return checkResult{}, err
	}
	return appStartFailure(goal, fmt.Errorf("%s: %s", cutRunes(cause.Error(), 100), tail)), nil
}

func (e *Engine) startCheckServe(ctx context.Context, tree string, def *checkDefinition, out io.Writer) (checkProcess, error) {
	listen := e.deps.Listen
	if listen == nil {
		listen = net.Listen
	}
	listener, err := listen("tcp", "127.0.0.1:0")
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

func (e *Engine) waitCheckServe(ctx context.Context, process checkProcess, serveURL string) error {
	// A serve that never answers is not a detectable lack of progress, so this wait has no limit; it ends by stop.
	waitCtx, cancel := context.WithCancel(ctx)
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
	client := &http.Client{Transport: e.httpTransport(), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for {
		select {
		case <-process.Done():
			return errors.New("serve exited before responding")
		default:
		}
		req, err := http.NewRequestWithContext(waitCtx, http.MethodGet, serveURL, nil)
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
			if err := e.deps.Store.FinishRun(ctx, run.ID, "interrupted", graph.Interrupted, run.Result, e.deps.Clock.Now()); err != nil && !errors.Is(err, store.ErrRunAlreadyFinished) {
				return err
			}
		}
		if run.Status == "succeeded" {
			var result checkResult
			if err := json.Unmarshal([]byte(run.Result), &result); err != nil {
				return fmt.Errorf("read check run %d: %w", run.ID, err)
			}
			if err := e.writeCheckReport(run.ID, result); err != nil {
				return err
			}
		}
	}
	return e.removeTaskTree(ctx, e.checkTree(), "")
}
