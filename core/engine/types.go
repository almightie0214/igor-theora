// Package engine schedules task attempts and serializes local integration.
package engine

import (
	"context"
	"encoding/json"
	"fmt"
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

// ContractSources reports startup sources using the same selection as agent runs.
func ContractSources(projectPath, roles, harness string) (map[string]string, error) {
	s := agent.Spec{ProjectContracts: filepath.Join(projectPath, ".theora"), RoleContracts: roles, HarnessContract: harness}
	sources := make(map[string]string)
	for _, name := range []string{"harness", "implementer", "reviewer", "maestro", "briefer", "designer", "curator", "retro"} {
		relative := filepath.Join("roles", name)
		if name == "harness" {
			relative = "AGENTS.md"
		}
		_, source, err := s.ContractPath(relative)
		if err != nil {
			return nil, fmt.Errorf("role contract unreadable: %w", err)
		}
		sources[name] = source
	}
	return sources, nil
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
	FirstParents(context.Context, string) ([]string, error)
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
	BranchHead(context.Context, string) (string, bool, error)
	CommitExists(context.Context, string) (bool, error)
	BuildChanged(context.Context, string, string) (bool, error)
	IsAncestor(context.Context, string, string) (bool, error)
	Upstream(context.Context, string) (string, bool, error)
	PushCommit(context.Context, string, string, string) error
	Fetch(context.Context, string, string) (gitops.CommandResult, error)
	RemoteHead(context.Context, string, string) (string, error)
	RefHead(context.Context, string) (string, error)
	CasRef(context.Context, string, string, string) (gitops.CommandResult, error)
	PrepareGoalDesign(context.Context, string) (string, error)
	CommitGoalDesign(context.Context, string, string, string) (string, error)
	CommitBudget(context.Context, string, []byte, string) (string, error)
	LatestDesignHash(context.Context, string, string) (string, error)
	AddWorktree(context.Context, string, string, string) error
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

// Hosting is the issue consumer's contract. Records contain every invocation.
type Hosting interface {
	CreateIssue(context.Context, string, string) (int, string, []gitops.CommandResult, error)
	EditIssue(context.Context, int, string) ([]gitops.CommandResult, error)
	CommentIssue(context.Context, int, string) ([]gitops.CommandResult, error)
	CloseIssue(context.Context, int, string) ([]gitops.CommandResult, error)
}

var _ Hosting = gitops.GitHub{}

type Gate interface {
	Run(context.Context, string, [][]string, gate.Options) (gate.Report, error)
}

// CommandGate connects the gate package's function API to the engine consumer.
type CommandGate struct{}

func (CommandGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	return gate.Run(ctx, dir, commands, opts)
}

// Duplicate is one set of same-body functions; Lines is the smallest member.
type Duplicate struct {
	Lines     int
	Functions []string
}

// DuplicateValues returns dup_groups and dup_lines for the measured groups;
// both keys are present even when nothing was measured.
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
type Roles struct{ Implementer, Reviewer, Maestro, Briefer, Curator, Retro Role }

type Limits struct {
	SharedPaths                                 []string
	MaxParallelTasks, MaxAttempts, MaxFixRounds int
	MaxTotalTokens, NoProgressWindow            int
	MaxRunDuration, RunTimeout                  time.Duration
	ProviderBackoffInitial, ProviderBackoffMax  time.Duration
}

type Deps struct {
	// RegisterGoal syncs only the issue copy after the draft's Goal transaction.
	RegisterGoal      func(context.Context, []byte) (warning string, err error)
	MeasureLines      func(string) (LineBudget, error)
	ReadLineBudget    func([]byte) (LineBudget, error)
	MeasureDuplicates func(string) ([]Duplicate, error)
	TheoraRules       bool
	Store             *store.Store
	Git               Git
	Gate              Gate
	Hosting           Hosting
	Judge             Judge
	// JudgeSettings prices, caps and names judge rows; nil uses the default price without a cap.
	JudgeSettings                                          *config.Judge
	Provider                                               agent.Provider
	Clock                                                  Clock
	Limits                                                 Limits
	Roles                                                  Roles
	Retro                                                  config.Retro
	RunAllow                                               [][]string
	Reload                                                 func(context.Context) (*Settings, error)
	ProjectPath, Branch, RoleContractsDir, HarnessContract string
	Logger                                                 *slog.Logger
	// ParentState is an observation snapshot supplied by the CLI, never read for decisions.
	ParentState json.RawMessage
	// ObservedState is the child's snapshot, used only by parent MaestroOnce writes.
	ObservedState json.RawMessage
	// Revision and the command functions default to build info and the §6 executor.
	Revision        func() string
	BuildCommand    func(context.Context, string, []string, gate.Options) (gate.CommandResult, error)
	ApprovedCommand func(context.Context, string, []string, gate.Options) (gate.CommandResult, error)
	// AfterTick observes completed ticks; it does not participate in scheduling.
	AfterTick func()
	// StateChanged observes successful run.state writes.
	StateChanged func()
	// AfterWake observes Wake calls; it does not participate in scheduling.
	AfterWake func()
	// openMCP replaces the configured MCP connection in tests; production reads
	// mcp.json. It is unexported so no production caller can open a fake session.
	openMCP func(context.Context) (*agent.MCPSession, error)
}

type taskKey struct{ goal, task string }
type outcome struct {
	event graph.Event
	err   error
}
type job struct {
	task      graph.Task
	cancel    context.CancelFunc
	done      chan outcome
	mu        sync.Mutex
	last      attemptRun
	switching bool // guarded by mu and the engine's stageMu
	userStop  bool // set under stageMu and mu; scheduler reads under Engine.mu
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
	curateDue               chan struct{}   // merge notices, coalesced until the next tick
	runCtx                  context.Context // guarded by providerMu
	mu, mergeMu, providerMu sync.Mutex
	settingsMu              sync.Mutex // guards roles, limits and run_allow after New
	stageMu                 sync.Mutex // serializes attempt run transitions and switch commitment
	maestro                 *backgroundJob
	approved                *backgroundJob
	brief                   *backgroundJob
	designers               map[int64]*backgroundJob
	retro                   *backgroundJob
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
	reload                  bool    // guarded by mu; consumed at the start of Tick
	ctl                     control // fixed for the current tick under mu
	backoff                 time.Duration
	startAfter              time.Time
	authPaused              bool
	authStamp               time.Time
	authProvider            string
	authStage               string
	authModel               *Role // guarded by providerMu; nil uses settings
	authNotified            map[int64]bool
	judgeMu                 sync.Mutex
	judgeStopped            bool   // a 401 stops judging until the key changes
	judgeStoppedKey         string // judgeRevision at the 401
	judgeCapMonth           string // UTC month whose cap WARN was logged
	stateMu                 sync.Mutex
	state                   runState
	uncheckedHead           string // guarded by stateMu
	buildChecked, buildOn   bool
	buildHead, buildTried   string
	skippedHead             string
	building                *buildJob
	switching               *buildReady
	// afterSelectedHead runs after an inherit merge selects the incorporated
	// integration head and before that head is recorded as the prepare base.
	afterSelectedHead func(ctx context.Context, head string)
	// afterControlRead is a test hook before the automatic compare-and-set.
	afterControlRead func()
	// afterGroupArm is a test hook between arms of an admitted group.
	afterGroupArm func(graph.TaskRef)
	// beforeAttempt is a test hook before the worker opens its first stage.
	beforeAttempt func()
}

func New(deps Deps) *Engine {
	deps.Roles = fillBriefer(deps.Roles)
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
	return &Engine{deps: deps, wake: make(chan struct{}, 1), curateDue: make(chan struct{}, 1), active: make(map[taskKey]*job), continued: make(map[taskKey]*attemptState),
		ctl: control{mode: store.ControlRunning}, state: runState{BinaryRevision: deps.Revision(), Parent: deps.ParentState}}
}

func validateDeps(deps Deps) error {
	if deps.Store == nil || deps.Git == nil || deps.Provider == nil || deps.Clock == nil || deps.ProjectPath == "" || deps.Branch == "" {
		return fmt.Errorf("store, git, provider, clock, project path and branch are required")
	}
	return validateSettings(Settings{Roles: deps.Roles, Limits: deps.Limits, RunAllow: deps.RunAllow, Retro: deps.Retro})
}

func validateLimits(l Limits) error {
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
