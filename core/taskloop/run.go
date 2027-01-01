// Package taskloop runs one Task in a private working copy.
package taskloop

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/provider"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

type Options struct {
	budget          *budget
	Approval        string
	Home, WorkerExe string
	Profile         string // the user profile whose secrets the workers must not read
	Store           *store.Store
	Client          *http.Client
	Progress        io.Writer
	Started         func() // Called once after durable registration and workspace preparation.
	// StartWorker is the only test seam: it keeps srt out of most Task tests; the TestSRT tests run the real one.
	// Remove it when Tasks can run with the sandbox off; tests then use that setting.
	StartWorker func(context.Context, string, string, sandbox.Policy, sandbox.Env) (*sandbox.Worker, error)
	// Filled by configure from theora.json.
	roles   provider.Roles
	stall   time.Duration
	compact int
	// thoughts asks for summaries of the thinking, which the person reads with what a session did.
	thoughts bool
}

type Result struct {
	Meter        meter  `json:"meter"`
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
	candidateReview                approval
	ready                          bool
	stages                         taskStages
	network                        taskNetwork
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
	ident                          []string // author and committer of the result commit
	store                          *snapshot.Repo
	definition                     gate.Definition
	preparation                    string
	localFiles                     []string
	parent, base, current          string
	startBase                      string // the base branch's commit when this process started the run
	heads                          baseHeads
	landing                        store.Landing
	skippedHooks                   []string // folders of hooks skipped while applying changes, as far as it got
	landingErr                     error
	noProgressDetail               string
	agents, claude                 string
	ctx                            context.Context
	cancel                         context.CancelFunc
	workerFailure                  error
	workers                        sync.WaitGroup
	workspaceState
	mu             sync.Mutex // Protects piece state, pending events and handoff facts.
	reviewMu       sync.Mutex // Serializes access to the Task reviewer and its transcript.
	reviewer       *reviewWorker
	pieces         []*piece
	pending        []pieceEvent
	changed        chan struct{}
	decisions      []gate.Decision
	verdicts       []roundVerdict
	interpretation string
	round          int
	repeats        int
	previous       *store.TaskRun
	saved          store.History
	oldCleanup     error
	notice         string
	coordinator    store.Checkpoint
}

func jsonFile(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return fileio.WriteFile(path, append(data, '\n'), 0600)
}

func Run(ctx context.Context, id string, opts Options) (err error) {
	release, err := opts.Store.StartTask(id)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	ctx, closeStop, err := stopContext(ctx, opts.Home, id)
	if err != nil {
		return err
	}
	closeStop = sync.OnceFunc(closeStop)
	defer closeStop()
	previous, err := opts.Store.TaskRun(id)
	if err != nil {
		return err
	}
	if previous == nil {
		return lang.Errorf("없는 Task: %s", id)
	}
	if err := previous.Finished(id); err != nil && !previous.Pending {
		return err
	}
	a, err := checkApproval(previous, opts.Approval)
	if err != nil {
		return err
	}
	opts.Progress = &progressWriter{w: opts.Progress}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	opts.budget = &budget{db: opts.Store, id: id, cancel: cancel}
	err = opts.budget.open(ctx, opts, previous)
	if previous.Landed && !opts.budget.start.IsZero() {
		return finishAccounting(opts, previous, err)
	}
	if err != nil {
		return stopEarly(opts, previous, err)
	}
	r, err := prepareRun(ctx, id, opts, previous)
	if err != nil {
		closeStop()
		return stopEarly(opts, previous, err)
	}
	r.candidateReview = a
	if opts.Started != nil {
		opts.Started()
	}
	task := r.task
	var result Result
	defer func() {
		if result.Landing.Complete {
			result.Reason = "passed"
		}
		if result.Reason == "" {
			result.Reason = stopReason(ctx, err)
		}
		meterErr := opts.budget.close(&result)
		if opts.budget.reason != "" && opts.budget.failure == nil {
			err = nil
		}
		err = errors.Join(err, meterErr)
		detail, raw := result.stopDetails(err)
		closeStop()
		if stopErr := opts.Store.StopTask(task.ID, result.Reason, detail, raw); stopErr != nil {
			result.Reason = "error"
			err = errors.Join(err, stopErr)
			result.Detail = err.Error()
		}
		if result.Dir != "" {
			if clean := os.Remove(r.networkFile()); clean != nil && !errors.Is(clean, os.ErrNotExist) {
				err = errors.Join(err, clean)
				result.CleanupError = errors.Join(errors.New(result.CleanupError), clean).Error()
			}
			item, e := opts.Store.ArchiveItem(id)
			err = errors.Join(err, e)
			if e == nil && !item.LandingPending && finishedRun(result.Reason) {
				if clean := cleanRunFiles(result.Dir); clean != nil {
					if result.CleanupError != "" {
						clean = errors.Join(errors.New(result.CleanupError), clean)
					}
					result.CleanupError = clean.Error()
					err = errors.Join(err, clean)
					fmt.Fprintln(opts.Progress, lang.Say("Task 실행 자료 정리 실패: %v", clean))
				}
			}
			err = errors.Join(err, jsonFile(filepath.Join(result.Dir, "result.json"), result))
		}
		if result.Reason == "canceled" {
			fmt.Fprintln(opts.Progress, lang.Say("멈춤"))
		} else {
			fmt.Fprintf(opts.Progress, "%s (%s)\n", store.EndText(result.Reason, result.Push == store.Unchanged), result.Dir)
		}
	}()
	result, err = r.execute(ctx)
	return err
}

// A requested stop has no diagnostic. For other outcomes the result
// file keeps the full error and the decision can carry a provider summary.
func (result *Result) stopDetails(err error) (string, string) {
	if result.Reason == "canceled" {
		result.Detail = ""
		return "", ""
	}
	detail := result.Detail
	if err != nil {
		result.Detail = err.Error()
		if detail == "" {
			detail = result.Detail
		}
	}
	if failure, ok := errors.AsType[*codex.ResponseFailure](err); ok {
		return failure.Meaning, failure.Raw
	}
	return detail, ""
}

func prepareRun(ctx context.Context, id string, opts Options, previous *store.TaskRun) (*run, error) {
	task := Task{ID: id}
	if err := task.restoreSpec(previous.Spec); err != nil {
		return nil, err
	}
	// The old checkout is authoritative for approval and recovery. New
	// tracked paths are checked on the subsequent catch-up before use.
	baseTask := task
	if opts.Approval != "" || previous.Pending {
		baseTask.Exclude = nil
	}
	start, err := validateBase(ctx, baseTask)
	if err != nil {
		return nil, err
	}
	if previous.Dir == "" {
		previous = nil
	}
	if err := opts.configure(ctx); err != nil {
		return nil, err
	}
	r, err := newRun(task, opts, previous)
	if err != nil {
		return nil, err
	}
	r.startBase = start
	if err := r.register(ctx); err != nil {
		return nil, errors.Join(err, r.oldCleanup)
	}
	// Both directory names are now durable. An interrupted creation can be
	// retried by the next run without leaving an unowned folder behind.
	if err := fileio.EnsurePrivateDirectory(r.dir); err != nil {
		return nil, errors.Join(err, r.oldCleanup)
	}
	return r, nil
}

func (r *run) execute(ctx context.Context) (result Result, err error) {
	result.Dir = r.dir
	workspace := filepath.Dir(r.work)
	if err := fileio.CreateWorkspaceDirectory(workspace); err != nil {
		return result, err
	}
	r.ctx, r.cancel = context.WithCancel(ctx)
	defer func() {
		r.cancel()
		r.workers.Wait()
		err = errors.Join(err, r.closeReviewer())
		if r.workerFailure != nil {
			if !errors.Is(err, r.workerFailure) {
				err = errors.Join(r.workerFailure, err)
			}
			result.Reason = stopReason(context.Background(), r.workerFailure)
		}
		result.Round = r.round
		if e := errors.Join(r.cleanupWorkspace(context.WithoutCancel(ctx), workspace), r.oldCleanup); e != nil {
			result.CleanupError = e.Error()
			fmt.Fprintln(r.opts.Progress, result.CleanupError)
		}
	}()
	if err = r.hearWords(); err != nil {
		return result, err
	}
	if err = r.restoreNetwork(ctx); err != nil {
		return result, err
	}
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
	result.Reason, err = r.driveWorkspace(workspace)
	if result.Reason == "no_progress" {
		result.Detail = r.noProgressDetail
	}
	result.Landing = r.landing
	return result, errors.Join(err, r.landingErr)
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
	private := config.PrivateDirs(home)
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
	return dir, "refs/theora/" + task.ID + "/" + stamp + "/snapshots", nil
}

func (opts *Options) configure(ctx context.Context) error {
	settings, err := config.ReadSettings(opts.Home, sandbox.DefaultStall)
	if err != nil {
		return err
	}
	opts.stall, opts.compact = settings.Stall, settings.Compact
	console, _ := config.ReadConsole(opts.Home) // the settings screen tells of a file that cannot be read
	opts.thoughts = console.Think != "hide"
	opts.roles, err = provider.LoadWork(ctx, opts.Home, opts.Profile, opts.Progress, opts.Client, opts.Store)
	if err = cmp.Or(err, opts.roles.Unread); err != nil {
		return err
	}
	if opts.roles.Orchestrator == nil {
		err = errors.Join(err, lang.Errorf("조율자 모델이 없어 Task를 시작할 수 없습니다"))
	}
	if opts.roles.Implementer == nil {
		err = errors.Join(err, lang.Errorf("구현자 모델이 없어 Task를 시작할 수 없습니다"))
	}
	if opts.roles.Reviewer == nil {
		err = errors.Join(err, lang.Errorf("리뷰어 모델이 없어 Task를 시작할 수 없습니다"))
	}
	return err
}

func stopEarly(opts Options, state *store.TaskRun, cause error) error {
	b := opts.budget
	result := Result{Reason: "error", Dir: state.Dir, Detail: cause.Error()}
	if errors.Is(cause, context.Canceled) {
		result.Reason = "canceled"
	}
	if b.start.IsZero() {
		return cause
	}
	err := b.close(&result)
	err = errors.Join(err, opts.Store.StopTask(b.id, result.Reason, result.Detail, ""))
	if b.reason != "" && state.Dir != "" {
		if !state.Pending && finishedRun(result.Reason) {
			err = errors.Join(err, cleanRunFiles(state.Dir))
		}
		err = errors.Join(err, jsonFile(filepath.Join(state.Dir, "result.json"), result))
	}
	if b.reason == "" {
		return errors.Join(cause, err)
	}
	return errors.Join(cause, err, errors.New(result.Detail))
}

// A published result may still owe usage for a local conflict session.
// No workspace, gate, Git operation or new model request is needed here.
func finishAccounting(opts Options, state *store.TaskRun, cause error) error {
	b := opts.budget
	if opts.Started != nil && cause == nil {
		opts.Started()
	}
	var result Result
	path := filepath.Join(state.Dir, "result.json")
	if _, err := fileio.ReadJSON(path, &result, false); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.Join(err, b.close(&result))
	}
	result.Dir, result.Reason, result.Detail = state.Dir, "passed", ""
	if cause != nil {
		result.Reason = "usage_pending"
		result.Detail = cause.Error()
	}
	var err error
	result.Landing, err = b.db.CompletedLanding(b.id)
	if err != nil {
		return errors.Join(err, b.close(&result))
	}
	if err = b.close(&result); err != nil {
		return err
	}
	if err = b.db.StopTask(b.id, result.Reason, result.Detail, ""); err != nil {
		return err
	}
	fmt.Fprintf(opts.Progress, "%s (%s)\n", store.EndText(result.Reason, result.Push == store.Unchanged), state.Dir)
	err = errors.Join(cause, jsonFile(path, result))
	if finishedRun(result.Reason) {
		err = errors.Join(err, cleanRunFiles(state.Dir))
	}
	return err
}
