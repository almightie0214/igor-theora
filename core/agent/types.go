package agent

import (
	"bytes"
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

type Actions interface {
	Answer(text string) error
	Retry(reason string) error
	GrantBudget(reason string) error
	CloseGoal(reason string) error
	AddGoal(data []byte) error
	UpdateGoal(data []byte) error
}

type Provider interface {
	Complete(context.Context, codex.Request) (codex.Response, error)
}

// Elapsed time and cancellation must use the same time source.
type Clock interface {
	Now() time.Time
	WithTimeout(context.Context, time.Duration) (context.Context, context.CancelFunc)
}

type Limits struct {
	MaxTotalTokens, NoProgressWindow int
	MaxRunDuration, RunTimeout       time.Duration
	CompactionPercent                int
}

// The engine passes remaining budgets on continuation; zero must not grant a fresh budget.
func limitsWithDefaults(l Limits, continued bool) Limits {
	if l.MaxTotalTokens == 0 && !continued {
		l.MaxTotalTokens = 1000000
	}
	if l.MaxRunDuration == 0 && !continued {
		l.MaxRunDuration = 2 * time.Hour
	}
	if l.CompactionPercent == 0 {
		l.CompactionPercent = 50
	}
	if l.NoProgressWindow == 0 {
		l.NoProgressWindow = 4
	}
	if l.RunTimeout == 0 {
		l.RunTimeout = 15 * time.Minute
	}
	return l
}

func validateLimits(l Limits, continued bool) error {
	if l.CompactionPercent < 50 || l.CompactionPercent > 95 {
		return errors.New("compaction percent must be between 50 and 95")
	}
	if (l.MaxTotalTokens < 1 && !continued) || l.NoProgressWindow < 1 {
		return errors.New("token and progress limits must be positive")
	}
	if (l.MaxRunDuration < 0 && !continued) || l.RunTimeout < 0 {
		return errors.New("run durations must be positive")
	}
	return nil
}

type Sink func(kind string, payload json.RawMessage) error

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
	assetOps                                          *assetOps
	fixedSkills                                       []skillSnapshot
	Role, Worktree, BaseCommit, CandidateCommit       string
	DiffBases                                         []string
	DiffRanges                                        []DiffRange
	Actions                                           Actions
	AcceptsChoices                                    bool
	Design                                            DesignActions
	Assistant                                         *Assistant
	MCP                                               *MCPSession
	MCPScope                                          MCPScope
	MCPServers                                        []MCPServer
	MCPInvalid                                        []MCPServerStatus
	StartMCPCommand                                   func(context.Context, []string, []string) (io.WriteCloser, io.ReadCloser, func() error, error)
	Detect                                            func(context.Context, string) (float64, error)
	DetectThreshold                                   float64
	Instructions, RoleContracts, Packet, RoundMessage string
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
	Continued                                         bool
	ProviderName, Model, Effort, RunID                string
	CacheKey                                          string
	ServiceTier                                       string
	Limits                                            Limits
	RunAllow                                          [][]string
	RunIdleTimeout                                    time.Duration
	Allowed                                           []string
	AllowedPath                                       func(rel string) bool
	Clock                                             Clock
	Provider                                          Provider
	Sink                                              Sink
	OutputDir                                         string
	TempDir                                           string
	AssetRoot, AssetHome                              string
	Logger                                            *slog.Logger
	ReadOutput                                        func(callID string) (string, error)
	Look                                              func(context.Context, LookRequest) (string, codex.Image, error)
	CheckSubmit                                       func() error
	SubmitNotice                                      func(context.Context, Submit) (string, error)
	Delegate                                          func(context.Context, []Lane) (string, error)
	RecordDecision                                    func(context.Context, string, Decision) (string, error)
	AdviceRequest                                     *AdviceRequest
	RequestAdvice                                     func(context.Context, AdviceRequest) (int64, error)
	AskReviewer                                       func(context.Context, string, Question) (int64, error)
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

type TaskInput struct {
	ID         int64
	Kind, Body string
}

type Decision struct {
	Situation string   `json:"situation"`
	Choice    string   `json:"choice"`
	Reason    string   `json:"reason"`
	Paths     []string `json:"paths,omitempty"`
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

func (c *Conversation) MeasureInput(req codex.Request, tokens int) {
	if chars := requestChars(req); chars > 0 && tokens > 0 {
		c.CharsPerToken = float64(chars) / float64(tokens)
	}
}

type Result struct {
	Kind           string
	Submit         *Submit
	Review         *Review
	Advice         *Advice
	Cause          *Cause
	Question       *Question
	Maestro        *MaestroResult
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

type Disposition struct {
	Finding int    `json:"finding"`
	Action  string `json:"action"`
	Reason  string `json:"reason"`
	Cause   string `json:"cause,omitempty"`
}

type PriorFinding struct {
	Finding  int    `json:"finding"`
	Resolved bool   `json:"resolved"`
	Reason   string `json:"reason"`
}

type Finding struct {
	Reraises int    `json:"reraises,omitempty"`
	Rule     string `json:"rule,omitempty"`
	Severity string `json:"severity"`
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Summary  string `json:"summary"`
	Reason   string `json:"reason"`
	Trigger  string `json:"trigger,omitempty"`
	Fix      string `json:"fix,omitempty"`
}

type Cause struct {
	Prior []PriorFinding `json:"prior"`
}

type Review struct {
	Prior    []PriorFinding `json:"prior"`
	Verdict  string         `json:"verdict"`
	Findings []Finding      `json:"findings"`
	Summary  string         `json:"summary"`
}

type Question struct {
	Question string `json:"question"`
	Context  string `json:"context,omitempty"`
}

type RunError struct {
	Failure string
	Budget  string
	Cause   error
}

func (e *RunError) Error() string {
	if e.Cause == nil {
		return e.Failure
	}
	return e.Failure + ": " + e.Cause.Error()
}
func (e *RunError) Unwrap() error { return e.Cause }

// Below this input size the provider has no prefix worth caching.
const cacheMinInput = 4096

const cacheHitGap, cacheLongGap = 5 * time.Minute, 60 * time.Minute

const (
	cachePrefix  = "prefix"
	cacheTarget  = "target"
	cacheGap60   = "gap_60"
	cacheGap560  = "gap_5_60"
	cacheUnknown = "unknown"
	cacheHit560  = "hit_5_60"
	cacheHit60   = "hit_60"
)

type CacheBasis struct {
	Request        codex.Request
	At             time.Time
	Response       codex.Response
	RefreshRequest *codex.Request
	RefreshTarget  codex.TargetAccount
	RefreshAt      time.Time
	Compacted      bool
}

type cacheRecord struct {
	Add            map[string]int `json:"Add"`
	Result         string         `json:"Result"`
	GapSeconds     int            `json:"GapSeconds"`
	TTL            string         `json:"TTL"`
	PrevInput      int            `json:"PrevInput"`
	PrevInputKnown bool           `json:"PrevInputKnown"`
}

type responseRecord struct {
	codex.Response
	Cache         any  `json:"Cache"`
	LookDelivered bool `json:"look_delivered,omitempty"`
}

// Cache comparisons exclude compaction requests, which use a different prompt.
type cacheState struct {
	instructions string
	tools        []byte
	items        []codex.Item
	sent         time.Time
	target       codex.TargetAccount
	ttl          string
	input        int
	inputKnown   bool
	used         bool
	compacted    bool
	refresh      *cacheState
}

func (prev cacheState) judge(req codex.Request, sent time.Time, resp codex.Response) (cacheRecord, bool) {
	record := cacheRecord{}
	if kept := prev.keptTokens(req, sent, resp); kept > 0 {
		record.Add = map[string]int{"ka_kept_tokens": kept}
	}
	if !prev.used || prev.input < cacheMinInput || prev.ttl != resp.CacheTTL {
		return record, false
	}
	gap := sent.Sub(prev.sent)
	record.GapSeconds, record.TTL, record.PrevInput = int(gap/time.Second), resp.CacheTTL, prev.input
	record.PrevInputKnown = prev.inputKnown
	if resp.Usage.CachedInput*2 < prev.input {
		record.Result = prev.breakReason(req, gap, resp.Target())
	} else {
		record.Result = hitResult(gap)
	}
	return record, true
}

func (prev cacheState) breakReason(req codex.Request, gap time.Duration, target codex.TargetAccount) string {
	switch {
	case req.Instructions != prev.instructions || !bytes.Equal(toolsKey(req.Tools), prev.tools) || prev.kept(req) < len(prev.items):
		if prev.compacted {
			return "compaction"
		}
		return cachePrefix
	case target != prev.target:
		return cacheTarget
	case gap >= cacheLongGap:
		return cacheGap60
	case gap >= cacheHitGap:
		return cacheGap560
	}
	return cacheUnknown
}

// Compare against the previous complete request, not an intervening checkpoint.
func (prev cacheState) kept(req codex.Request) int {
	keep := 0
	for keep < len(req.Items) && keep < len(prev.items) && sameItem(req.Items[keep], prev.items[keep]) {
		keep++
	}
	return keep
}

// Match request-record equality even when Go-only fields differ.
func sameItem(item codex.Item, kept codex.Item) bool {
	first, err := json.Marshal(item)
	if err != nil {
		return false
	}
	second, err := json.Marshal(kept)
	return err == nil && bytes.Equal(first, second)
}

func hitResult(gap time.Duration) string {
	switch {
	case gap >= cacheLongGap:
		return cacheHit60
	case gap >= cacheHitGap:
		return cacheHit560
	}
	return ""
}

// Copy items so later conversation appends cannot change this prefix.
func cacheNext(req codex.Request, sent time.Time, resp codex.Response) cacheState {
	return cacheState{used: true, instructions: req.Instructions, tools: toolsKey(req.Tools),
		items: append([]codex.Item(nil), req.Items...), sent: sent, target: resp.Target(),
		ttl: resp.CacheTTL, input: resp.Usage.Input,
		inputKnown: resp.Usage.Known != nil && resp.Usage.Known.Input}
}

func toolsKey(tools []codex.ToolSpec) []byte {
	var key []byte
	for _, tool := range tools {
		key = append(key, tool.Name...)
		key = append(key, tool.Description...)
		key = append(key, tool.Parameters...)
		key = append(key, 0)
	}
	return key
}

func storedResponse(resp codex.Response, record cacheRecord, judged bool) responseRecord {
	add := cacheCosts(resp.Usage, "")
	for key, value := range record.Add {
		add[key] = value
	}
	record.Add = add
	if !judged {
		return responseRecord{Response: resp, Cache: struct{ Add map[string]int }{add}}
	}
	if record.Result != "" && record.Result != cacheHit560 && record.Result != cacheHit60 {
		record.Add["reinput"] = resp.Usage.Input - resp.Usage.CachedInput
	}
	return responseRecord{Response: resp, Cache: record}
}

func cacheCosts(usage codex.Usage, prefix string) map[string]int {
	return map[string]int{prefix + "input": usage.Input, prefix + "cached": usage.CachedInput,
		prefix + "write": usage.CacheWrite5m + usage.CacheWrite1h}
}

func RefreshResponse(resp codex.Response) any {
	add := cacheCosts(resp.Usage, "ka_")
	add["ka_reads"] = 1
	return responseRecord{Response: resp, Cache: struct{ Add map[string]int }{add}}
}

func (b *CacheBasis) state() cacheState {
	if b == nil {
		return cacheState{}
	}
	state := cacheNext(b.Request, b.At, b.Response)
	state.compacted = b.Compacted
	if b.RefreshRequest != nil {
		refresh := cacheNext(*b.RefreshRequest, b.RefreshAt, codex.Response{})
		refresh.target = b.RefreshTarget
		state.refresh = &refresh
	}
	return state
}

func (prev cacheState) keptTokens(req codex.Request, sent time.Time, resp codex.Response) int {
	ref := prev.refresh
	if ref == nil || resp.CacheTTL != "5m" || sent.Sub(ref.sent) < 0 || sent.Sub(ref.sent) >= cacheHitGap ||
		sent.Sub(prev.sent) < cacheHitGap || resp.Target() != ref.target ||
		req.Instructions != ref.instructions || !bytes.Equal(toolsKey(req.Tools), ref.tools) || ref.kept(req) < len(ref.items) {
		return 0
	}
	return resp.Usage.CachedInput
}
