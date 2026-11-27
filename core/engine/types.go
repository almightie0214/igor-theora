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
	for _, name := range []string{"harness", "project_rules", "implementer", "reviewer", "cause", "advisor", "designer", "retro", "checker", "librarian"} {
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

// CompareTools exposes the agent-owned tool domain at the CLI boundary.
func CompareTools() []string { return agent.OmittableTools() }

func CompareContract(root, role string) (string, error) {
	path, _, _, err := (agent.Spec{ArmContracts: root}).ContractPath(filepath.Join("roles", role))
	return path, err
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

// Lines is the smallest member of the set.
type Duplicate struct {
	Lines     int
	Functions []string
}

// Both dup_groups and dup_lines are present even when nothing was measured.
func DuplicateValues(groups []Duplicate) map[string]float64 {
	values := map[string]float64{"dup_groups": float64(len(groups)), "dup_lines": 0}
	for _, group := range groups {
		values["dup_lines"] += float64(group.Lines * (len(group.Functions) - 1))
	}
	return values
}

// Available includes this project's occupied slots; Take reserves a whole group.
type Slots interface {
	Available() int
	Take(int) bool
	Give(int)
}

// The host owns the pending candidate and the all-project switch decision.
type Switch interface {
	BuildEnabled() bool
	Ready(string)
	Pending() bool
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
	state         *attemptState // read by collection only after the done channel
	task          graph.Task
	cancel        context.CancelFunc
	done          chan outcome
	mu            sync.Mutex
	last          attemptRun
	runSettings   *Settings // guarded by mu; fixed when the model stage opens
	switching     bool      // guarded by mu and the engine's stageMu
	held          bool      // guarded by mu and the engine's stageMu
	answerWaiting bool      // durable wait, guarded by mu and stageMu
	userStop      bool      // set under stageMu and mu; scheduler reads under Engine.mu
	restartStop   bool      // same locking; selects only the final lifecycle writer
}

// Kept after close, until the worker opens its next run.
type attemptRun struct {
	id    int64
	stage string
	open  bool
	round int
}

type Engine struct {
	remote struct {
		mu    sync.Mutex
		name  string
		known bool
	}
	deps                  Deps
	wake                  chan struct{}
	curateDue             chan struct{} // merge notices, coalesced until the next tick
	lockLessons           func(context.Context, string) (func() error, error)
	runCtx                context.Context // guarded by providerMu
	mu, providerMu        sync.Mutex
	mergeMu               chan struct{}
	reloadMu              sync.Mutex // serializes settings reads from the two loops
	settingsMu            sync.Mutex // guards settings after New
	settingsVersion       uint64
	settingsChanged       chan struct{}
	stopMu                sync.Mutex         // serializes Run shutdown and Leave
	runMu                 sync.Mutex         // lifetime publication only; never held during tick work
	leaving               bool               // guarded by runMu
	runCancel             context.CancelFunc // guarded by runMu
	runDone               chan struct{}      // guarded by runMu
	stopped               bool               // guarded by stopMu
	stopResult            error              // guarded by stopMu
	stageMu               sync.Mutex         // serializes attempt run transitions and switch commitment
	chatMu                sync.Mutex         // designers and chat admission; never takes mu
	chatWake              chan struct{}
	chatRunning           bool // guarded by chatMu
	chatStopping          bool // guarded by chatMu
	designers             map[int64]*backgroundJob
	chatWaits             map[int64]*chatWait // completed provider waits, guarded by chatMu
	chatCacheMu           sync.Mutex          // joins from chat jobs must not take the tick mutex
	chatCaches            map[int64]*chatCacheWorker
	answerMu              sync.Mutex // input wake broadcasting, independent of scheduler consumption
	answerChanged         chan struct{}
	retro                 *backgroundJob
	check                 *backgroundJob
	grade                 *backgroundJob
	wiki                  *backgroundJob
	wikiIdle              wikiVerdict // idle publication/admission judgment, guarded by mu
	issue                 *backgroundJob
	cardSync              *backgroundJob
	cardMu                sync.Mutex
	cardLocks             map[string]*sync.Mutex
	web                   agent.WebFlight
	cardRetry             map[string]time.Time
	retryMu               sync.Mutex
	retryAt               map[string]time.Time
	retroWake             time.Time // guarded by mu
	retroCancel           context.CancelFunc
	goalReview            *backgroundJob
	curator               *backgroundJob            // one digest run outside the attempt slots
	prerequisiteCommits   map[prerequisitePair]bool // immutable ancestry, guarded by mu
	active                map[taskKey]*job
	gateMu                sync.Mutex             // guards the gate reuse caches below; never held during gate work
	priorGates            map[taskKey]*priorGate // last candidate gate per Task, across jobs of one attempt
	priorSeq              uint64
	baseGraphs            []baseGraphEntry           // recent base commit graphs, newest last
	baseBuilds            map[string]*baseGraphBuild // base graphs being built, shared by every caller of the same key
	stopDeferred          map[taskKey]bool           // this tick's deferred stop checks while mergeMu is held, guarded by mu
	defectRecorded        map[int]bool               // defect goal seqs already recorded, guarded by mu
	touchWaits            map[string][]string        // this tick's write-only observation, guarded by mu
	switchHeld            []string                   // this tick's deferred Tasks, guarded by mu
	reset, stopping       bool
	ctl                   control // fixed for the current tick under mu
	backoff               time.Duration
	startAfter            time.Time
	authPaused            bool
	authStamp             time.Time
	authProvider          string
	authStage             string
	authModel             *Role // guarded by providerMu; nil uses settings
	authNotified          map[int64]bool
	judgeMu               sync.Mutex
	judgeStopped          bool   // a 401 stops judging until the key changes
	judgeStoppedKey       string // settings and credentials revision at the 401
	stateMu               sync.Mutex
	state                 runState
	uncheckedHead         string // guarded by stateMu
	buildChecked, buildOn bool
	buildHead, buildTried string
	buildCommits          map[string]bool // reachable from buildCommitsHead but not from buildTried
	buildCommitsHead      string
	buildUnchanged        map[string]bool // commits whose build diff from buildTried was asked and false
	skippedHead           string
	building              *buildJob
	switching             *buildReady
	switchPending         chan struct{} // closed once when a standalone candidate is ready
	// After an inherit merge selects the incorporated head, and before that head is recorded as the prepare base.
	afterSelectedHead func(ctx context.Context, head string)
	// Test hook between arms of an admitted group.
	afterGroupArm func(graph.TaskRef)
	// Test hook before the worker opens its first stage.
	beforeAttempt func()
	// Test hook after the input read, before waiting for a child or input signal.
	afterAnswerJoin func()
	// Test hook after human result storage/publication, before returning its error.
	afterAdviceResult func(error)
	// Test hook after a model stage observes missing setup, before waiting for settings.
	afterSetupWait func()
	// Test hook at the end of a chat pass, under chatMu.
	afterChat func()
}

type backgroundSlot struct {
	stage string
	job   **backgroundJob
}

// The slot inventory is shared by collection, shutdown and safe binary switching.
func (e *Engine) backgroundSlots() []backgroundSlot {
	return []backgroundSlot{{"card_sync", &e.cardSync}, {"issue", &e.issue}, {"retro", &e.retro}, {"check", &e.check}, {"grade", &e.grade}, {"wiki", &e.wiki}, {"goal_review", &e.goalReview}, {"curate", &e.curator}}
}

func (e *Engine) backgroundWorkers() []*backgroundJob {
	var workers []*backgroundJob
	for _, slot := range e.backgroundSlots() {
		if *slot.job != nil {
			workers = append(workers, *slot.job)
		}
	}
	e.chatMu.Lock()
	defer e.chatMu.Unlock()
	for _, worker := range e.designers {
		workers = append(workers, worker)
	}
	return workers
}

func New(deps Deps) *Engine {
	if deps.ProjectKey != "" && deps.Provider != nil {
		deps.Provider = projectProvider{deps.Provider, deps.ProjectKey}
	}
	if deps.ChatKeepMinutes == nil {
		deps.ChatKeepMinutes = func() int { return 10 }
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
	if deps.BuildCommand == nil {
		deps.BuildCommand = gate.RunCommand
	}
	if deps.ApprovedCommand == nil {
		deps.ApprovedCommand = gate.RunCommand
	}
	return &Engine{deps: deps, lockLessons: codex.LockFile, mergeMu: make(chan struct{}, 1), settingsChanged: make(chan struct{}), wake: make(chan struct{}, 1), chatWake: make(chan struct{}, 1), answerChanged: make(chan struct{}), curateDue: make(chan struct{}, 1), switchPending: make(chan struct{}), active: make(map[taskKey]*job),
		state: runState{HostState: HostState{BinaryRevision: deps.Revision(), ColdDone: deps.ColdDone}}}
}

// Prefix only at the provider boundary so child runs and cache refreshes use the same namespace.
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
	return validateSettings(Settings{Roles: deps.Roles, Limits: deps.Limits, RunIdleTimeout: deps.RunIdleTimeout, Retro: deps.Retro})
}
