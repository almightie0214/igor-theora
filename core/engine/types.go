// Package engine schedules task attempts and serializes local integration.
package engine

import (
	"context"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type Clock interface {
	Now() time.Time
	WithTimeout(context.Context, time.Duration) (context.Context, context.CancelFunc)
	Wait(context.Context, time.Duration) error
}

type Git interface {
	Head(context.Context) (string, error)
	AddWorktree(context.Context, string, string, string) error
	RemoveWorktree(context.Context, string, string) error
	PrepareIntegration(context.Context) (string, error)
	Capture(context.Context, string, gitops.Message) (string, error)
	Salvage(context.Context, string, string, string) (int, error)
	Merge(context.Context, string, string, string) (string, error)
	PrimaryCheckout(context.Context) (string, bool, bool, error)
	UpdateBranch(context.Context, string, string) error
	FastForwardCheckout(context.Context, string, string, string) error
	ChangedFiles(context.Context, string, string) ([]string, error)
	DiffStat(context.Context, string, string) ([]byte, error)
}

type Gate interface {
	Run(context.Context, string, [][]string, gate.Options) (gate.Report, error)
}

// CommandGate connects the gate package's function API to the engine consumer.
type CommandGate struct{}

func (CommandGate) Run(ctx context.Context, dir string, commands [][]string, opts gate.Options) (gate.Report, error) {
	return gate.Run(ctx, dir, commands, opts)
}

type Role struct{ Model, Effort string }
type Roles struct{ Implementer, Reviewer Role }

type Limits struct {
	MaxParallelTasks, MaxAttempts, MaxFixRounds     int
	MaxTotalTokens, MaxInputChars, NoProgressWindow int
	MaxRunDuration, RunTimeout, GateTimeout         time.Duration
	TickInterval, DirtyPollInterval, DirtyWaitLimit time.Duration
	ProviderBackoffInitial, ProviderBackoffMax      time.Duration
}

type Deps struct {
	Store                                 *store.Store
	Git                                   Git
	Gate                                  Gate
	Provider                              agent.Provider
	Clock                                 Clock
	Limits                                Limits
	Roles                                 Roles
	GateCommands, RunAllow                [][]string
	ProjectPath, Branch, RoleContractsDir string
	Logger                                *slog.Logger
}

type taskKey struct{ goal, task string }
type outcome struct {
	event graph.Event
	err   error
}
type job struct {
	task   graph.Task
	cancel context.CancelFunc
	done   chan outcome
}

type Engine struct {
	deps                    Deps
	mu, mergeMu, providerMu sync.Mutex
	active                  map[taskKey]*job
	reset, stopping         bool
	backoff                 time.Duration
	startAfter              time.Time
	authPaused              bool
	authStamp               time.Time
}

func New(deps Deps) *Engine {
	deps.Limits = defaultLimits(deps.Limits)
	if deps.Gate == nil {
		deps.Gate = CommandGate{}
	}
	if deps.Logger == nil {
		deps.Logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	if deps.Branch == "" {
		deps.Branch = "main"
	}
	return &Engine{deps: deps, active: make(map[taskKey]*job)}
}

func defaultLimits(l Limits) Limits {
	ints := []struct {
		value    *int
		fallback int
	}{
		{&l.MaxParallelTasks, 2}, {&l.MaxAttempts, 3}, {&l.MaxFixRounds, 2},
		{&l.MaxTotalTokens, 4000000}, {&l.MaxInputChars, 400000}, {&l.NoProgressWindow, 4},
	}
	for _, setting := range ints {
		if *setting.value == 0 {
			*setting.value = setting.fallback
		}
	}
	durations := []struct {
		value    *time.Duration
		fallback time.Duration
	}{
		{&l.MaxRunDuration, 2 * time.Hour}, {&l.RunTimeout, 15 * time.Minute}, {&l.GateTimeout, 30 * time.Minute},
		{&l.TickInterval, 5 * time.Second}, {&l.DirtyPollInterval, 30 * time.Second}, {&l.DirtyWaitLimit, 24 * time.Hour},
		{&l.ProviderBackoffInitial, time.Minute}, {&l.ProviderBackoffMax, 30 * time.Minute},
	}
	for _, setting := range durations {
		if *setting.value == 0 {
			*setting.value = setting.fallback
		}
	}
	return l
}

func ref(task graph.Task) graph.TaskRef {
	return graph.TaskRef{GoalID: task.GoalID, ID: task.ID, Touches: task.Touches}
}
