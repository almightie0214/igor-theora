package engine

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Uses the same source selection as agent runs.
func ContractSources(projectPath, roles, harness string) (map[string]string, error) {
	s := agent.Spec{ProjectContracts: filepath.Join(projectPath, ".theora"), RoleContracts: roles, HarnessContract: harness}
	sources := make(map[string]string)
	for _, name := range []string{"harness", "implementer", "reviewer", "cause", "maestro", "briefer", "designer", "curator", "retro", "checker", "librarian"} {
		relative := filepath.Join("roles", name)
		if name == "harness" {
			relative = "AGENTS.md"
		}
		_, source, _, err := s.ContractPath(relative)
		if err != nil {
			return nil, fmt.Errorf("role contract unreadable: %w", err)
		}
		sources[name] = source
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

type Git interface {
	Bind(context.Context, string) (Git, error)
	AbortMerge(context.Context, string) error
	BranchExists(context.Context, string) (bool, error)
	Carry(context.Context, string, string, string, int) (string, error)
	CommitParents(context.Context, string) ([]string, error)
	ConflictFiles(context.Context, string) ([]string, error)
	Confirmed(context.Context, string, string) bool
	DeleteTaskBranch(context.Context, string) error
	Dirty(context.Context, string) (bool, error)
	DropStagedFile(context.Context, string, string) error
	FastForwardTask(context.Context, string, string, string) error
	Local(context.Context, string, ...string) (string, error)
	MergeHead(context.Context, string, string) ([]string, error)
	MoveWorktree(context.Context, string, string) error
	PendingMerge(context.Context, string) bool
	Registration(context.Context, string) (string, string, error)
	RegisteredBranch(context.Context, string) (string, bool, error)
	RemoveOwner(string) error
	RemoveRegistered(context.Context, string) error
	RenameBranch(context.Context, string, string) error
	StageFiles(context.Context, string) ([]string, error)
	StagedData(context.Context, string, string) ([]byte, error)
	UpstreamLog(context.Context, string, string) ([]string, error)
	WorktreeHead(context.Context, string) (string, error)
	WriteOwner(string, string) error
	Head(context.Context) (string, error)
	IntegrationHead(context.Context) (string, error)
	BranchHead(context.Context, string) (string, bool, error)
	CommitExists(context.Context, string) (bool, error)
	CompareRef(context.Context, string, string, string) (string, error)
	BuildChanged(context.Context, string, string) (bool, error)
	IsAncestor(context.Context, string, string) (bool, error)
	Upstream(context.Context, string) (string, bool, error)
	PushCommit(context.Context, string, string, string) error
	RemoteBranchHead(context.Context, string, string) (string, error)
	JoinCommit(context.Context, string, string) (string, error)
	FetchPullHead(context.Context, string, int) error
	Fetch(context.Context, string, string) (gitops.CommandResult, error)
	RemoteHead(context.Context, string, string) (string, error)
	RefHead(context.Context, string) (string, error)
	CasRef(context.Context, string, string, string) (gitops.CommandResult, error)
	PrepareGoalDesign(context.Context, string) (string, error)
	CommitGoalDesign(context.Context, string, string, string) (string, error)
	CommitBudget(context.Context, string, []byte, string) (string, error)
	RevertCommit(context.Context, string, string, string) (string, error)
	BaseCheckCommit(context.Context, string, string, []string) (string, error)
	LatestDesignHash(context.Context, string, string) (string, error)
	WikiAt(context.Context, string) (map[string]gitops.WikiFile, error)
	WikiWorktree(context.Context, string) (map[string]gitops.WikiFile, error)
	WikiHistory(context.Context, string) (map[string]bool, string, error)
	CommitWiki(context.Context, string, string, int64, []string) (string, error)
	ReleaseWiki(context.Context, int64) error
	CherryPickWiki(context.Context, string, string) (string, error)
	AddWorktree(context.Context, string, string, string) error
	CheckoutDetached(context.Context, string, string) error
	RemoveWorktree(context.Context, string, string) error
	PrepareIntegration(context.Context) (string, error)
	Capture(context.Context, string, gitops.Message) (string, error)
	SubmitTree(context.Context, string, string) (string, []string, error)
	Salvage(context.Context, string, string, string) (int, error)
	Merge(context.Context, string, string, string) (string, error)
	AdvanceBranch(context.Context, string, string, string) (gitops.CommandResult, error)
	BaseTreeFiles(context.Context, string) ([]string, error)
	FileAt(context.Context, string, string) ([]byte, error)
	ChangedFiles(context.Context, string, string) ([]string, error)
	DiffStat(context.Context, string, string) ([]byte, error)
}

// Records contain every invocation, not only the issue number.
type Hosting interface {
	CreateIssue(context.Context, string, string) (int, string, []gitops.CommandResult, error)
	EditIssue(context.Context, int, string) ([]gitops.CommandResult, error)
	CommentIssue(context.Context, int, string) ([]gitops.CommandResult, error)
	CloseIssue(context.Context, int, string) ([]gitops.CommandResult, error)
}

var _ Hosting = gitops.GitHub{}

type Pulls interface {
	Repository() string
	PullsForBranch(context.Context, string, string) ([]gitops.Pull, bool, []gitops.CommandResult, error)
	CreatePull(context.Context, string, string, string, string) (int, string, []gitops.CommandResult, error)
	AutoMerge(context.Context, int, string) ([]gitops.CommandResult, error)
	DisableAutoMerge(context.Context, int) ([]gitops.CommandResult, error)
	MergePull(context.Context, int, string) ([]gitops.CommandResult, error)
	RequiredChecks(context.Context, int) ([]gitops.PullCheck, []gitops.CommandResult, error)
	FailedLog(context.Context, int) (string, bool, []gitops.CommandResult, error)
}

var _ Pulls = gitops.GitHub{}

type Gate interface {
	Run(context.Context, string, [][]string, gate.Options) (gate.Report, error)
}

type CommandGate struct{}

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

type Role struct {
	Fallback                             []codex.Target
	Provider, Model, Effort, ServiceTier string
	ContextTokens                        int
}
type Roles struct{ Implementer, Reviewer, Maestro, Briefer, Curator, Retro, Checker, Librarian Role }

type Limits struct {
	SharedPaths                                 []string
	MaxParallelTasks, MaxAttempts, MaxFixRounds int
	MaxTotalTokens, NoProgressWindow            int
	CompactionPercent                           int
	MaxRunDuration, RunTimeout                  time.Duration
	ProviderBackoffInitial, ProviderBackoffMax  time.Duration
}

// Available includes this project's occupied slots; Take reserves a whole group.
type Slots interface {
	Available() int
	Take(int) bool
	Give(int)
}

// The host owns the wait deadline and the all-project switch decision.
type Switch interface {
	BuildEnabled() bool
	Ready(string)
	Pending() bool
}

type ForwardedChat struct {
	Chat, Turn int64
}

type Deps struct {
	Slots            Slots
	Switch           Switch
	ProjectKey       string
	SharedLessonsDir string
	HostState        func(HostState) error
	// RegisterGoal syncs only the issue copy after the draft's Goal transaction.
	RegisterGoal      func(context.Context, []byte) (warning string, err error)
	ForwardChat       func(ctx context.Context, chat, turn int64, target, text string) (ForwardedChat, error)
	MeasureLines      func(string) (LineBudget, error)
	ReadLineBudget    func([]byte) (LineBudget, error)
	MeasureDuplicates func(string) ([]Duplicate, error)
	TheoraRules       bool
	Store             *store.Store
	Git               Git
	Gate              Gate
	Hosting           Hosting
	Pulls             Pulls
	Judge             Judge
	Provider          agent.Provider
	ChatKeepMinutes   func() int
	Clock             Clock
	Limits            Limits
	Roles             Roles
	Retro             config.Retro
	RunAllow          [][]string
	// Version zero means no successfully loaded settings yet.
	Reload                                                 func(context.Context) (Settings, uint64, error)
	ProjectPath, Branch, RoleContractsDir, HarnessContract string
	Logger                                                 *slog.Logger
	// ColdDone identifies the parent whose cold start this child completed.
	ColdDone int
	// BinaryPath is the entry path fixed by the parent at process startup.
	BinaryPath string
	// Nil means BinaryRevision and gate.RunCommand.
	Revision        func() string
	BuildCommand    func(context.Context, string, []string, gate.Options) (gate.CommandResult, error)
	ApprovedCommand func(context.Context, string, []string, gate.Options) (gate.CommandResult, error)
	Screenshot      func(context.Context, string, string, int, int) error
	// Tests replace process launch; production uses gate.Start.
	startCheckProcess func(context.Context, string, []string, map[string]string, io.Writer) (checkProcess, error)
	startMCPCommand   func(context.Context, []string, []string) (io.WriteCloser, io.ReadCloser, func() error, error)
	// AfterTick observes completed ticks; it does not participate in scheduling.
	AfterTick    func()
	StateChanged func()
	// AfterWake observes Wake calls; it does not participate in scheduling.
	AfterWake func()
	// Tests replace the MCP connection; production reads mcp.json. Unexported so production cannot open a fake session.
	openMCP func(context.Context) (*agent.MCPSession, error)
}

type taskKey struct{ goal, task string }
type outcome struct {
	event graph.Event
	err   error
}
type job struct {
	started     time.Time
	task        graph.Task
	cancel      context.CancelFunc
	done        chan outcome
	mu          sync.Mutex
	last        attemptRun
	runSettings *Settings // guarded by mu; fixed when the model stage opens
	switching   bool      // guarded by mu and the engine's stageMu
	held        bool      // guarded by mu and the engine's stageMu
	userStop    bool      // set under stageMu and mu; scheduler reads under Engine.mu
}

// Kept after close, until the worker opens its next run.
type attemptRun struct {
	id            int64
	stage         string
	open          bool
	round         int
	continuedFrom int64
}

type Engine struct {
	remote struct {
		mu    sync.Mutex
		name  string
		known bool
	}
	deps                    Deps
	issueMu                 sync.Mutex // guards the Goal lock map
	issueLocks              map[string]*sync.Mutex
	wake                    chan struct{}
	curateDue               chan struct{} // merge notices, coalesced until the next tick
	lockLessons             func(context.Context, string) (func() error, error)
	runCtx                  context.Context // guarded by providerMu
	mu, mergeMu, providerMu sync.Mutex
	settingsMu              sync.Mutex // guards roles, limits and run_allow after New
	settingsVersion         uint64
	settingsChanged         chan struct{}
	stopMu                  sync.Mutex         // serializes Run shutdown and Leave
	runMu                   sync.Mutex         // lifetime publication only; never held during tick work
	leaving                 bool               // guarded by runMu
	runCancel               context.CancelFunc // guarded by runMu
	runDone                 chan struct{}      // guarded by runMu
	stopped                 bool               // guarded by stopMu
	stopResult              error              // guarded by stopMu
	stageMu                 sync.Mutex         // serializes attempt run transitions and switch commitment
	maestro                 *backgroundJob
	approved                *backgroundJob
	brief                   *backgroundJob
	designers               map[int64]*backgroundJob
	chatCacheMu             sync.Mutex // joins from chat jobs must not take the tick mutex
	chatCaches              map[int64]*chatCacheWorker
	taskCacheMu             sync.Mutex // worker map and post-open implement joins
	taskCaches              map[taskKey]*taskCacheWorker
	retro                   *backgroundJob
	check                   *backgroundJob
	grade                   *backgroundJob
	wiki                    *backgroundJob
	cardSync                *backgroundJob
	cardMu                  sync.Mutex
	cardLocks               map[string]*sync.Mutex
	cardRetry               map[string]time.Time
	retryMu                 sync.Mutex
	retryAt                 map[string]time.Time
	retroWake               time.Time // guarded by mu
	retroCancel             context.CancelFunc
	goalReview              *backgroundJob
	curator                 *backgroundJob // one digest run outside the attempt slots
	active                  map[taskKey]*job
	continued               map[taskKey]*attemptState
	touchWaits              map[string][]string // this tick's write-only observation, guarded by mu
	reset, stopping         bool
	ctl                     control // fixed for the current tick under mu
	backoff                 time.Duration
	startAfter              time.Time
	authPaused              bool
	authStamps              map[string]time.Time
	authSources             []string
	authVersion             uint64
	authProvider            string
	authStage               string
	authModel               *Role // guarded by providerMu; nil uses settings
	authNotified            map[int64]bool
	authPending             map[int64]authView
	judgeMu                 sync.Mutex
	judgeStopped            bool   // a 401 stops judging until the key changes
	judgeStoppedKey         string // settings and credentials revision at the 401
	judgeCapMonth           string // UTC month whose cap WARN was logged
	stateMu                 sync.Mutex
	state                   runState
	uncheckedHead           string // guarded by stateMu
	buildChecked, buildOn   bool
	buildHead, buildTried   string
	skippedHead             string
	building                *buildJob
	switching               *buildReady
	switchPending           chan struct{} // closed once when a standalone candidate is ready
	// After an inherit merge selects the incorporated head, and before that head is recorded as the prepare base.
	afterSelectedHead func(ctx context.Context, head string)
	// Test hook before the automatic compare-and-set.
	afterControlRead func()
	// Test hook between arms of an admitted group.
	afterGroupArm func(graph.TaskRef)
	// Test hook before the worker opens its first stage.
	beforeAttempt func()
	// Test hook after a model stage observes missing setup, before waiting for settings.
	afterSetupWait func()
	// Test hook after priority planning and before durable revalidation.
	beforePriorityPause func()
}

// The slot inventory is shared by collection, shutdown and safe binary switching.
func (e *Engine) backgroundSlots() []**backgroundJob {
	return []**backgroundJob{&e.brief, &e.cardSync, &e.retro, &e.check, &e.grade, &e.wiki, &e.maestro, &e.approved, &e.goalReview, &e.curator}
}

func (e *Engine) backgroundWorkers() []*backgroundJob {
	var workers []*backgroundJob
	for _, slot := range e.backgroundSlots() {
		if *slot != nil {
			workers = append(workers, *slot)
		}
	}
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
	return &Engine{deps: deps, lockLessons: codex.LockFile, settingsChanged: make(chan struct{}), wake: make(chan struct{}, 1), curateDue: make(chan struct{}, 1), switchPending: make(chan struct{}), active: make(map[taskKey]*job), continued: make(map[taskKey]*attemptState),
		ctl: control{mode: store.ControlRunning}, state: runState{HostState: HostState{BinaryRevision: deps.Revision(), ColdDone: deps.ColdDone}}}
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
	return validateSettings(Settings{Roles: deps.Roles, Limits: deps.Limits, RunAllow: deps.RunAllow, Retro: deps.Retro})
}

func validateLimits(l Limits) error {
	if l.CompactionPercent < 50 || l.CompactionPercent > 95 {
		return fmt.Errorf("engine CompactionPercent must be from 50 to 95")
	}
	settings := []struct {
		name  string
		value int64
	}{
		{"MaxParallelTasks", int64(l.MaxParallelTasks)}, {"MaxAttempts", int64(l.MaxAttempts)},
		{"MaxFixRounds", int64(l.MaxFixRounds)}, {"MaxTotalTokens", int64(l.MaxTotalTokens)},
		{"NoProgressWindow", int64(l.NoProgressWindow)},
		{"MaxRunDuration", int64(l.MaxRunDuration)}, {"RunTimeout", int64(l.RunTimeout)},
		{"ProviderBackoffInitial", int64(l.ProviderBackoffInitial)}, {"ProviderBackoffMax", int64(l.ProviderBackoffMax)},
	}
	for _, setting := range settings {
		if setting.value <= 0 {
			return fmt.Errorf("engine limit %s must be positive", setting.name)
		}
	}
	if l.ProviderBackoffMax < l.ProviderBackoffInitial {
		return fmt.Errorf("engine ProviderBackoffMax must be at least ProviderBackoffInitial")
	}
	return nil
}
