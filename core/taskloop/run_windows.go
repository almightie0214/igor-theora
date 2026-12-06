// Package taskloop runs one Task in a private working copy.
package taskloop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

type Options struct {
	Home, WorkerExe                     string
	Store                               *store.Store
	Orchestrator, Implementer, Reviewer session.Provider
	Client                              *http.Client
	Progress                            io.Writer
	Stall                               time.Duration
	Compact                             int
	StartWorker                         func(context.Context, string, string, sandbox.Policy, sandbox.Env) (Worker, error)
}

type Result struct {
	Dir          string `json:"dir"`
	CleanupError string `json:"cleanup_error,omitempty"`
	Round        int    `json:"round"`
	Reason       string `json:"reason"`
	Detail       string `json:"detail,omitempty"`
	store.Landing
}

type progressWriter struct {
	w  io.Writer
	mu sync.Mutex
}

func (p *progressWriter) Write(data []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.w.Write(data)
}

type run struct {
	mcp                            map[string]config.MCPServer // replaced, never mutated: sessions keep the map they started with
	mcpDropped                     map[string]bool
	mcpWarnings                    string
	conflicts                      []string
	gateConflict                   bool
	resolvedGate                   *gate.Definition
	task                           Task
	opts                           Options
	dir, work, cache, project, ref string
	private                        []string
	git                            localGit
	store                          *snapshot.Repo
	definition                     gate.Definition
	localFiles                     []string
	parent, base, current          string
	heads                          baseHeads
	generated                      bool
	landing                        store.Landing
	landingErr                     error
	agents, claude                 string
	ctx                            context.Context
	cancel                         context.CancelFunc
	workerFailure                  error
	workers                        sync.WaitGroup
	commandsMu                     sync.Mutex
	commands                       []string
	mu                             sync.Mutex // Protects piece state, pending events and handoff facts.
	pieces                         []*piece
	pending                        []pieceEvent
	changed                        chan struct{}
	decisions                      []gate.Decision
	acceptance                     *gate.Acceptance
	verdicts                       []roundVerdict
	interpretation                 string
	round                          int
	repeats                        int
	previous                       *store.TaskRun
	saved                          store.History
	oldCleanup                     error
	notice                         string
	coordinator                    store.Checkpoint
}

func jsonFile(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return fileio.WriteFile(path, append(data, '\n'), 0600)
}

func Run(ctx context.Context, id string, opts Options) (result Result, err error) {
	if opts.Store == nil || !filepath.IsAbs(opts.Home) {
		return result, errors.New("store and absolute Theora home are required")
	}
	release, err := opts.Store.LockTask(id)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, release()) }()
	previous, err := opts.Store.TaskRun(id)
	if err != nil {
		return result, err
	}
	if previous == nil {
		return result, fmt.Errorf("없는 Task: %s", id)
	}
	if previous.EndReason == "passed" {
		return result, fmt.Errorf("이미 착륙한 Task: %s", id)
	}
	task := Task{ID: id}
	if err := json.Unmarshal(previous.Spec, &task); err != nil {
		return result, err
	}
	if err := validateBase(ctx, task); err != nil {
		return result, err
	}
	if previous.Status == "waiting" {
		previous = nil
	}
	if opts.Progress == nil {
		opts.Progress = io.Discard
	} else {
		opts.Progress = &progressWriter{w: opts.Progress}
	}
	if err := opts.configure(); err != nil {
		return result, err
	}
	r, err := newRun(task, opts, previous)
	if err != nil {
		return result, err
	}
	if err = r.register(); err != nil {
		return result, errors.Join(err, os.RemoveAll(filepath.Dir(r.work)))
	}
	defer func() {
		if result.Reason == "" {
			result.Reason = stopReason(ctx, err)
		}
		if result.Detail == "" && err != nil {
			result.Detail = err.Error()
		}
		if stopErr := opts.Store.StopTask(task.ID, result.Reason, result.Detail); stopErr != nil {
			result.Reason = "error"
			err = errors.Join(err, stopErr)
		}
		if err != nil {
			result.Detail = err.Error()
		}
		if result.Dir != "" {
			err = errors.Join(err, jsonFile(filepath.Join(result.Dir, "result.json"), result))
		}
		fmt.Fprintf(opts.Progress, "%s (%s)\n", result.Reason, result.Dir)
	}()
	return r.execute(ctx)
}

func (r *run) execute(ctx context.Context) (result Result, err error) {
	result.Dir = r.dir
	workspace := filepath.Dir(r.work)
	fmt.Fprintf(r.opts.Progress, "workspace %s\n", workspace)
	r.ctx, r.cancel = context.WithCancel(ctx)
	stopDefender := func() {}
	defer func() {
		r.cancel()
		r.workers.Wait()
		stopDefender()
		if r.workerFailure != nil {
			err = errors.Join(err, r.workerFailure)
			result.Reason = stopReason(context.Background(), r.workerFailure)
		}
		result.Round = r.round
		grantsErr := r.forgetWorkspaceGrants(context.WithoutCancel(ctx), workspace)
		if e := errors.Join(grantsErr, r.oldCleanup, os.RemoveAll(workspace)); e != nil {
			result.CleanupError = e.Error()
			fmt.Fprintln(r.opts.Progress, result.CleanupError)
		}
	}()
	if err = r.loadMCP(); err != nil {
		return result, err
	}
	if err = os.Mkdir(r.cache, 0700); err != nil {
		return result, err
	}
	if err = r.prepare(r.ctx); err != nil {
		return result, err
	}
	if err = r.startRounds(); err != nil {
		return result, err
	}
	stopDefender = r.watchDefender(workspace)
	result.Reason, err = r.drive()
	if result.Reason == "no_progress" {
		r.mu.Lock()
		for _, d := range slices.Backward(r.decisions) {
			if d.Kind == "intervention" {
				result.Detail = d.Reason
				break
			}
		}
		r.mu.Unlock()
	}
	result.Landing = r.landing
	return result, errors.Join(err, r.landingErr)
}

func (r *run) forgetWorkspaceGrants(ctx context.Context, workspace string) error {
	dirs := []string{workspace}
	if r.previous != nil {
		dirs = append(dirs, filepath.Join(r.opts.Home, "theora-work", r.previous.Workspace))
	}
	if err := sandbox.ForgetUnder(ctx, dirs...); err != nil {
		d := r.newDecision("decision", "harness", "srt 기록 정리", "srt 기록 정리 실패", err.Error())
		r.notifyDecision(d)
		if recordErr := r.opts.Store.Decision(r.task.ID, store.Decision(d)); recordErr != nil {
			return errors.Join(err, recordErr)
		}
	}
	return nil
}

// Keep worker failures through shutdown, even if the parent canceled first.
func (r *run) abort(err error) {
	r.mu.Lock()
	if r.workerFailure == nil || errors.Is(r.workerFailure, provider.ErrAllBlocked) {
		r.workerFailure = err
	}
	r.mu.Unlock()
	r.cancel()
}

func stopReason(ctx context.Context, err error) string {
	switch {
	case errors.Is(err, provider.ErrAllBlocked):
		return "all_blocked"
	case ctx.Err() != nil:
		return "canceled"
	case err != nil:
		return "error"
	default:
		return "passed"
	}
}

func newRun(task Task, opts Options, previous *store.TaskRun) (*run, error) {
	if opts.StartWorker == nil {
		opts.StartWorker = func(ctx context.Context, exe, dir string, p sandbox.Policy, env sandbox.Env) (Worker, error) {
			return sandbox.Start(ctx, exe, dir, p, env)
		}
	}
	private, err := PrepareHome(opts.Home)
	if err != nil {
		return nil, err
	}
	var dir, ref string
	if previous != nil {
		dir, ref = previous.Dir, previous.Ref
	} else {
		dir, ref, err = newRunDir(task, opts.Home)
		if err != nil {
			return nil, err
		}
	}
	workspace, err := workspaceDir(opts.Home)
	if err != nil {
		if previous == nil {
			err = errors.Join(err, os.Remove(dir))
		}
		return nil, err
	}
	return &run{
		task: task, opts: opts, changed: make(chan struct{}), private: private, project: filepath.Dir(filepath.Dir(dir)), previous: previous,
		ref: ref,
		dir: dir, work: filepath.Join(workspace, "work"), cache: filepath.Join(workspace, "cache"),
	}, nil
}

// PrepareHome creates the home folders the sandbox must not read, so that
// the user can write config\theora.json into a protected folder before the first run.
func PrepareHome(home string) ([]string, error) {
	private := []string{filepath.Join(home, "config"), filepath.Join(home, "data"), filepath.Join(home, "projects")}
	for _, dir := range private {
		if err := fileio.EnsurePrivateDirectory(dir); err != nil {
			return nil, err
		}
	}
	return private, nil
}

func newRunDir(task Task, home string) (string, string, error) {
	key, err := ProjectKey(task.Repo)
	if err != nil {
		return "", "", err
	}
	project, err := projectDir(home, key)
	if err != nil {
		return "", "", err
	}
	runs := filepath.Join(project, "runs")
	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	dir := filepath.Join(runs, task.ID+"-"+stamp)
	if err := os.Mkdir(dir, 0700); err != nil {
		return "", "", err
	}
	return dir, "refs/theora/" + task.ID + "/" + stamp + "/snapshots", nil
}

func (opts *Options) configure() error {
	if opts.Orchestrator != nil || opts.Implementer != nil || opts.Reviewer != nil {
		if opts.Orchestrator == nil || opts.Implementer == nil || opts.Reviewer == nil {
			return errors.New("all role providers are required")
		}
		return nil
	}
	var err error
	opts.Stall, err = config.NoProgressLimit(opts.Home, sandbox.DefaultStall)
	if err != nil {
		return err
	}
	opts.Compact, err = config.CompactionPercent(opts.Home)
	if err != nil {
		return err
	}
	roles, err := provider.Load(opts.Home, opts.Progress, opts.Client, opts.Store)
	if err != nil {
		return err
	}
	opts.Orchestrator, opts.Implementer, opts.Reviewer = roles.Orchestrator, roles.Implementer, roles.Reviewer
	return nil
}
