package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os/exec"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/gitops"
)

type Provider interface {
	Complete(context.Context, codex.Request) (codex.Response, error)
}

// Elapsed time and cancellation must use the same time source.
type Clock interface {
	Now() time.Time
	WithTimeout(context.Context, time.Duration) (context.Context, context.CancelFunc)
}

type Sink func(kind string, payload json.RawMessage) error

// InputError is a rejected callback argument before any durable effect.
type InputError struct{ Reason string }

func (e *InputError) Error() string { return e.Reason }

const (
	ModelRequest  = "model_request"
	ModelResponse = "model_response"
	ToolCall      = "tool_call"
	ToolResult    = "tool_result"
	Note          = "note"
)

type executor interface {
	ReadGit(context.Context, string, io.Writer, ...string) error
	RunCommand(context.Context, string, []string, gate.Options) (gate.CommandResult, error)
}

type commandExecutor struct {
	run         func(context.Context, string, []string, gate.Options) (gate.CommandResult, error)
	refreshPath func() error
}

func (c commandExecutor) RunCommand(ctx context.Context, dir string, argv []string, opts gate.Options) (gate.CommandResult, error) {
	run, refresh := c.run, c.refreshPath
	if run == nil {
		run = gate.RunCommand
	}
	if refresh == nil {
		refresh = gitops.RefreshPath
	}
	result, err := run(ctx, dir, argv, opts)
	if !errors.Is(err, exec.ErrNotFound) {
		return result, err
	}
	if refreshErr := refresh(); refreshErr != nil {
		return result, errors.Join(err, refreshErr)
	}
	return run(ctx, dir, argv, opts)
}

func (s Spec) commands() executor {
	if s.executor != nil {
		return s.executor
	}
	return commandExecutor{refreshPath: s.refreshPath}
}

type Spec struct {
	contract                                          *requestContract
	executor                                          executor
	refreshPath                                       func() error
	runCheck                                          *RunCheck
	runArgv                                           []string
	assetOps                                          *assetOps
	fixedSkills                                       []skillSnapshot
	Role, Worktree, BaseCommit, CandidateCommit       string
	Stage                                             string
	CLIDir                                            string
	DiffBases                                         []string
	DiffRanges                                        []DiffRange
	AcceptsChoices                                    bool
	Design                                            DesignActions
	CheckTaskAnswers                                  func(context.Context, []TaskAnswer) error
	Assistant                                         *Assistant
	Web                                               *WebAccess
	GoalChat                                          func(context.Context, int64) (string, error)
	Browser                                           *BrowserAccess
	MCP                                               *MCPSession
	MCPScope                                          MCPScope
	MCPServers                                        []MCPServer
	MCPInvalid                                        []MCPServerStatus
	StartMCPCommand                                   func(context.Context, []string, []string) (io.WriteCloser, io.ReadCloser, func() error, error)
	Detect                                            func(context.Context, string) (float64, error)
	DetectThreshold                                   float64
	Instructions, RoleContracts, Packet, RoundMessage string
	ResumeNote                                        string
	RoundInPrior                                      bool
	HarnessContract                                   string
	ProjectContracts                                  string
	ArmContracts                                      string
	Without                                           []string
	TheoraRules                                       bool
	Lessons                                           string
	Skills                                            []Skill
	SelectSkills                                      func(context.Context, []Skill) ([]string, error)
	SkillVersions                                     func(context.Context) (map[string]string, error)
	SkillContext                                      context.Context
	Images                                            []codex.Image
	RoundImages                                       []codex.Image
	Fallback                                          []codex.Target
	PriorTarget                                       codex.TargetAccount
	PriorCache                                        *CacheBasis
	Prior                                             *Conversation
	PriorFindings                                     int
	Cause                                             []int
	ContextTokens                                     int
	ProviderName, Model, Effort, RunID                string
	CacheKey                                          string
	ServiceTier                                       string
	Limits                                            Limits
	RunAllow                                          [][]string
	RunIdleTimeout                                    time.Duration
	ReadDeny                                          []string
	OutsideReadOff                                    bool
	Allowed                                           []string
	AllowedPath                                       func(rel string) bool
	ReviewScope                                       func(file string) (bool, error)
	Clock                                             Clock
	Provider                                          Provider
	Sink                                              Sink
	OutputDir                                         string
	RunOutputDir                                      string
	TempDir                                           string
	AssetRoot, AssetHome                              string
	Logger                                            *slog.Logger
	ReadOutput                                        func(callID string) (string, error)
	Look                                              func(context.Context, LookRequest) (string, codex.Image, error)
	CheckSubmit                                       func() error
	CheckTestsRun                                     func(context.Context, []string) error
	ObserveRun                                        func(context.Context) func(context.Context) RunCheck
	SubmitNotice                                      func(context.Context, Submit) (string, error)
	Delegate                                          func(context.Context, []Lane) (string, error)
	RecordDecision                                    func(context.Context, string, Decision) (string, error)
	AdviceRequest                                     *AdviceRequest
	CheckAdvice                                       func(context.Context, Advice) (string, error)
	RequestAdvice                                     func(context.Context, AdviceRequest) (int64, error)
	AskReviewer                                       func(context.Context, string, ReviewQuestion) (int64, error)
	Join                                              func(context.Context) (string, error)
	WaitAnswer                                        func(context.Context) (expired bool, notice string, err error)
	SubmitAnswer                                      func(context.Context) (expired bool, notice string, err error)
	TaskInputs                                        func(context.Context) ([]TaskInput, error)
	TaskRequest                                       func(context.Context, json.RawMessage, []int64) error
	// Lanes must finish before their temporary files are removed.
	Close       func()
	Locked      func(rel string) bool
	Lane        bool
	CheckDigest func(string) error
	CheckCards  func([]Card) error
	CheckItems  func([]CheckItem) error
	CheckWiki   func() error
	// Accepted steering belongs to the next run, not this run's model input.
	ChatBoundary func(context.Context) (bool, error)
	// Events already stored in this run before the loop starts.
	Recorded []EventRecord
}

type Lane struct {
	Paths []string `json:"paths"`
	Brief string   `json:"brief"`
}

type DiffRange struct{ From, To string }

type Conversation struct {
	Items []codex.Item
	// Checkpoint deltas must not change the measure used for main requests.
	CharsPerToken float64
}

// AgentDefaultCharsPerToken is the conservative fallback ratio for cumulative CLI responses
// without per-request token counts, set below the lowest observed median
// (claude-opus-5-5 1.36 across 552 runs since 2026-11-19).
const AgentDefaultCharsPerToken = 1.3

func (c *Conversation) MeasureInput(req codex.Request, resp codex.Response) {
	if resp.Agent {
		if c.CharsPerToken <= 0 {
			c.CharsPerToken = AgentDefaultCharsPerToken
		}
		return
	}
	if chars := requestChars(req); chars > 0 && resp.Usage.Input > 0 {
		c.CharsPerToken = float64(chars) / float64(resp.Usage.Input)
	}
}

type Result struct {
	BrowserServed  bool
	Kind           string
	Submit         *Submit
	Review         *Review
	Advice         *Advice
	Cause          *Cause
	Reply          *ReplyResult
	Digest         *Digest
	Cards          *Cards
	Check          *Check
	Wiki           *Wiki
	RejectedDigest *Digest
	Conversation   Conversation
	Usage          codex.Usage
	Last           struct {
		Provider, Model string
		Input           int
	}
}

type Digest struct {
	Content string `json:"content"`
}

type Submit struct {
	Summary      string        `json:"summary"`
	TestsRun     []string      `json:"tests_run"`
	Dispositions []Disposition `json:"dispositions,omitempty"`
	Notes        string        `json:"notes,omitempty"`
	Adjacent     []Adjacent    `json:"adjacent,omitempty"`
}

type Adjacent struct {
	File   string   `json:"file"`
	Rule   string   `json:"rule"`
	Reason string   `json:"reason"`
	Check  []string `json:"check,omitempty"`
}

type RunError struct {
	Failure string
	Cause   error
}

func (e *RunError) Error() string {
	if e.Cause == nil {
		return e.Failure
	}
	return e.Failure + ": " + e.Cause.Error()
}
func (e *RunError) Unwrap() error { return e.Cause }
