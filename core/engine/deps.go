package engine

import (
	"context"
	"io"
	"log/slog"
	"net"
	"time"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/store"
)

// Embedder embeds queries before documents in a search, so cached documents can
// be checked against the current model's query dimension. Snapshot providers
// freeze the settings and credentials for both calls.
type Embedder interface {
	Ready() bool
	Embed(context.Context, []string, bool) ([][]float32, []codex.RequestUsage, error)
}

type Deps struct {
	Slots             Slots
	Switch            Switch
	ProjectKey        string
	SharedLessonsDir  string
	HostState         func(HostState) error
	ForwardChat       func(ctx context.Context, chat, turn int64, target, text string) (ForwardedChat, error)
	MeasureDuplicates func(string) ([]Duplicate, error)
	TheoraRules       bool
	Store             *store.Store
	Git               Git
	Gate              Gate
	Hosting           Hosting
	Judge             Judge
	Embedder          Embedder
	Provider          agent.Provider
	TaskChatDefaults  func(context.Context) (model, mode string, err error)
	ChatKeepMinutes   func() int
	Clock             Clock
	Limits            Limits
	Roles             Roles
	Retro             config.Retro
	RunIdleTimeout    time.Duration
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
	Listen          func(network, address string) (net.Listener, error)
	DialContext     func(ctx context.Context, network, address string) (net.Conn, error)
	// Tests replace process launch; production uses gate.Start.
	startCheckProcess func(context.Context, string, []string, map[string]string, io.Writer) (checkProcess, error)
	startMCPCommand   func(context.Context, []string, []string) (io.WriteCloser, io.ReadCloser, func() error, error)
	startBrowserServe agent.BrowserLaunch
	// AfterTick observes completed ticks; it does not participate in scheduling.
	AfterTick    func()
	StateChanged func()
	// AfterWake observes Wake calls; it does not participate in scheduling.
	AfterWake func()
	// Tests replace the MCP connection; production reads mcp.json. Unexported so production cannot open a fake session.
	openMCP func(context.Context) (*agent.MCPSession, error)
}
