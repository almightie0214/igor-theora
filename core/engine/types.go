package engine

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
)

// Uses the same source selection as agent runs.
func ContractSources(projectPath, roles, harness string) (map[string]string, error) {
	s := agent.Spec{ProjectContracts: filepath.Join(projectPath, ".theora"), RoleContracts: roles, HarnessContract: harness}
	sources := make(map[string]string)
	for _, name := range []string{"harness", "project_rules", "implementer", "reviewer", "cause", "advisor", "designer", "librarian"} {
		relative := filepath.Join("roles", name)
		if name == "harness" {
			relative = "AGENTS.md"
		} else if name == "project_rules" {
			relative = name
		}
		_, source, _, err := s.ContractPath(relative)
		if err != nil {
			return nil, fmt.Errorf("role contract unreadable: %w", err)
		}
		if source != "" {
			sources[name] = source
		}
	}
	return sources, nil
}

type Clock interface {
	Now() time.Time
	WithTimeout(context.Context, time.Duration) (context.Context, context.CancelFunc)
	Wait(context.Context, time.Duration) error
}

// Records contain every invocation, not only the issue number.
type Hosting interface {
	CreateIssue(context.Context, string, string) (int, string, []gitops.CommandResult, error)
	EditIssue(context.Context, int, string) ([]gitops.CommandResult, error)
	CommentIssue(context.Context, int, string) ([]gitops.CommandResult, error)
	CloseIssue(context.Context, int, string) ([]gitops.CommandResult, error)
}

var _ Hosting = gitops.GitHub{}

type Gate interface {
	Prepare(context.Context, string, []gate.PrepareOption, gate.Options) ([]gate.CommandResult, func() error, error)
	Run(context.Context, string, [][]string, gate.Options) (gate.Report, error)
}

type CommandGate struct{}

func (CommandGate) Prepare(ctx context.Context, dir string, items []gate.PrepareOption, opts gate.Options) ([]gate.CommandResult, func() error, error) {
	return gate.Prepare(ctx, dir, items, opts)
}

func (CommandGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	return gate.Run(ctx, dir, commands, opts)
}

// Available includes this project's occupied slots; Take reserves task slots.
type Slots interface {
	Available() int
	Take(int) bool
	Give(int)
}

type ForwardedChat struct {
	Chat, Turn int64
}

type taskKey struct{ goal, task string }
type outcome struct {
	event       graph.Event
	err         error
	restartStop bool
}
type job struct {
	state       *attemptState // read by collection only after the done channel
	task        graph.Task
	cancel      context.CancelFunc
	done        chan outcome
	mu          sync.Mutex
	runSettings *Settings // guarded by mu; fixed when the model stage opens
	userStop    bool      // set under stageMu and mu; scheduler reads under Engine.mu
	restartStop bool      // same locking; selects only the final lifecycle writer
}

// gateCache owns gate reuse metadata; builds publish their results through done.
type gateCache struct {
	mu         sync.Mutex
	priorGates map[taskKey]*priorGate // last candidate gate per Task, across jobs of one attempt
	priorSeq   uint64
	baseGraphs []baseGraphEntry           // recent base commit graphs, newest last
	baseBuilds map[string]*baseGraphBuild // shared builds in progress by key
}

// chatRuntime owns chat admission and completed provider waits.
type chatRuntime struct {
	mu                sync.Mutex
	wake              chan struct{} // initialized by New; concurrent sends coalesce
	running, stopping bool
	designers         map[int64]*backgroundJob
	waits             map[int64]*chatWait
}

type runLifecycle struct {
	stopMu     sync.Mutex // serializes Run shutdown and Leave; guards stopped and stopResult
	runMu      sync.Mutex // guards leaving, runCancel and runDone
	leaving    bool
	runCancel  context.CancelFunc
	runDone    chan struct{}
	stopped    bool
	stopResult error
}

type settingsState struct {
	reloadMu sync.Mutex // serializes settings reads from the two loops
	mu       sync.Mutex // guards version, changed and mutable settings in Engine.deps after New
	version  uint64
	changed  chan struct{}
}

type retrySchedule struct {
	mu sync.Mutex
	at map[string]time.Time
}

type judgeGate struct {
	mu         sync.Mutex
	stopped    bool   // a 401 stops judging until the key changes
	stoppedKey string // settings and credentials revision at the 401
}

type answerSignal struct {
	mu      sync.Mutex // input wake broadcasting, independent of scheduler consumption
	changed chan struct{}
}

type stateStore struct {
	mu    sync.Mutex // serializes observation updates and run.state publication
	state runState
}

// Engine coordinates scheduler ticks and concurrent workers.
//
// Lock Ordering & Ownership:
//   - Each private state group's mu guards its fields unless noted otherwise.
//     Settings values remain in deps, guarded by settingsState.mu.
//   - lifecycle.stopMu may take lifecycle.runMu and then mu separately.
//     lifecycle.runMu only publishes lifetime state: release it before taking mu,
//     doing tick work or waiting for Run. Release mu before joining workers.
//   - mu may take chat.mu and stageMu; chat.mu never takes mu. Attempt transitions
//     and stop requests take stageMu -> job.mu, never the reverse.
//   - settingsState.reloadMu -> settingsState.mu; reload outside mu and chat.mu.
//     retry.mu -> providerMu -> settingsState.mu; providerMu never takes mu or chat.mu.
//   - judge.mu -> snapshot.mu, and mergeMu -> snapshot.mu for publication.
//     snapshot.mu never takes another Engine lock; publication callbacks must not reenter.
//   - gates.mu only protects cache bookkeeping; release it before gate work, I/O
//     or waiting for a shared build. Cache helpers never take another Engine lock.
//   - mergeMu is a cancellable channel lock. Scheduler stop checks under mu use
//     tryLockMerge; workers release mergeMu before scheduler collection joins them.
type Engine struct {
	remote struct {
		mu    sync.Mutex
		name  string
		known bool
	}
	gates         gateCache
	chat          chatRuntime
	lifecycle     runLifecycle
	settingsState settingsState
	retry         retrySchedule
	judge         judgeGate
	answers       answerSignal
	snapshot      stateStore

	deps                Deps
	wake                chan struct{}
	runCtx              context.Context // guarded by providerMu
	mu                  sync.Mutex      // guards scheduler state, active jobs and non-chat background slots
	providerMu          sync.Mutex      // guards runCtx, provider backoff and auth state
	splitMu             sync.Mutex      // serializes the Goal-wide split limit check and application
	mergeMu             chan struct{}   // serializes integration and publication; acquire through lockMerge/tryLockMerge
	stageMu             sync.Mutex      // serializes attempt run transitions and stop requests before job.mu
	wiki                *backgroundJob
	wikiIdle            wikiVerdict // idle publication/admission judgment, guarded by mu
	issue               *backgroundJob
	web                 agent.WebFlight
	goalReview          *backgroundJob
	prerequisiteCommits map[prerequisitePair]bool // immutable ancestry, guarded by mu
	active              map[taskKey]*job
	stopDeferred        map[taskKey]bool    // this tick's deferred stop checks while mergeMu is held, guarded by mu
	touchWaits          map[string][]string // this tick's write-only observation, guarded by mu
	reset, stopping     bool
	ctl                 control // fixed for the current tick under mu
	backoff             time.Duration
	startAfter          time.Time
	authPaused          bool
	authStamp           time.Time
	authProvider        string
	authStage           string
	authModel           *Role // guarded by providerMu; nil uses settings
	authNotified        map[int64]bool
	// After an inherit merge selects the incorporated head, and before that head is recorded as the prepare base.
	afterSelectedHead func(ctx context.Context, head string)
	// Test hook before the worker opens its first stage.
	beforeAttempt func()
	// Test hook after the input read, before waiting for a child or input signal.
	afterAnswerJoin func()
	// Test hook after human result storage/publication, before returning its error.
	afterAdviceResult func(error)
	// Test hook after a model stage observes missing setup, before waiting for settings.
	afterSetupWait func()
	// Test hook at the end of a chat pass, under chat.mu.
	afterChat func()
}

type backgroundSlot struct {
	stage string
	job   **backgroundJob
}

// The slot inventory is shared by collection and shutdown.
func (e *Engine) backgroundSlots() []backgroundSlot {
	return []backgroundSlot{{"issue", &e.issue}, {"wiki", &e.wiki}, {"goal_review", &e.goalReview}}
}

func (e *Engine) backgroundWorkers() []*backgroundJob {
	var workers []*backgroundJob
	for _, slot := range e.backgroundSlots() {
		if *slot.job != nil {
			workers = append(workers, *slot.job)
		}
	}
	e.chat.mu.Lock()
	defer e.chat.mu.Unlock()
	for _, worker := range e.chat.designers {
		workers = append(workers, worker)
	}
	return workers
}

func New(deps Deps) *Engine {
	if deps.ProjectKey != "" && deps.Provider != nil {
		deps.Provider = projectProvider{deps.Provider, deps.ProjectKey}
	}
	if deps.Gate == nil {
		deps.Gate = CommandGate{}
	}
	if deps.Logger == nil {
		deps.Logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	if deps.Revision == nil {
		deps.Revision = BinaryRevision
	}

	return &Engine{
		deps: deps, mergeMu: make(chan struct{}, 1), wake: make(chan struct{}, 1),
		settingsState: settingsState{changed: make(chan struct{})},
		chat:          chatRuntime{wake: make(chan struct{}, 1)},
		answers:       answerSignal{changed: make(chan struct{})},
		active:        make(map[taskKey]*job),
		snapshot:      stateStore{state: runState{HostState: HostState{BinaryRevision: deps.Revision(), ColdDone: deps.ColdDone}}},
	}
}

// Prefix only at the provider boundary so child runs use the same namespace.
type projectProvider struct {
	provider agent.Provider
	key      string
}

func (p projectProvider) Complete(ctx context.Context, req codex.Request) (codex.Response, error) {
	req.CacheKey = p.key + "/" + req.CacheKey
	req.RunID = p.key + "/" + req.RunID
	return p.provider.Complete(ctx, req)
}

func validateDeps(deps Deps) error {
	if deps.Store == nil || deps.Git == nil || deps.Provider == nil || deps.Clock == nil || deps.ProjectPath == "" || deps.Branch == "" {
		return fmt.Errorf("store, git, provider, clock, project path and branch are required")
	}
	return validateSettings(Settings{Roles: deps.Roles, Limits: deps.Limits, RunIdleTimeout: deps.RunIdleTimeout})
}
