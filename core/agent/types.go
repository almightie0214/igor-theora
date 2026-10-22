// Package agent runs bounded model conversations and worktree tools.
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
)

// Actions is consumed by Maestro tools; the engine supplies Task/Goal scope.
// JSON arguments contain the Goal object, not the tool's enclosing arguments.
type Actions interface {
	Answer(text string) error
	Retry(reason string) error
	GrantBudget(reason string) error
	CloseGoal(reason string) error
	AddGoal(data []byte) error
	UpdateGoal(data []byte) error
	RequestRun(argv []string, reason string) error
}

type Provider interface {
	Complete(context.Context, codex.Request) (codex.Response, error)
}

// Clock supplies both elapsed time and cancellation on the same time source.
type Clock interface {
	Now() time.Time
	WithTimeout(context.Context, time.Duration) (context.Context, context.CancelFunc)
}

type Limits struct {
	MaxTotalTokens, NoProgressWindow int
	MaxRunDuration, RunTimeout       time.Duration
}

// Sink receives JSON event payloads synchronously. A storage error stops the run.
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

type commandExecutor struct{}

func (commandExecutor) RunCommand(ctx context.Context, dir string, argv []string, opts gate.Options) (gate.CommandResult, error) {
	return gate.RunCommand(ctx, dir, argv, opts)
}

func (s Spec) commands() executor {
	if s.executor != nil {
		return s.executor
	}
	return commandExecutor{}
}

type Spec struct {
	executor                                    executor
	Role, Worktree, BaseCommit, CandidateCommit string
	// DiffBases lists additional full commit IDs allowed as diff starting points.
	DiffBases []string
	// DiffRanges authorizes exact from/to pairs for whole-Goal review.
	DiffRanges     []DiffRange
	Actions        Actions
	Brief          BriefActions
	AcceptsChoices bool // Current input's durable decision-card capability.
	Design         DesignActions
	Assistant      *Assistant
	MCP            *MCPSession
	// Detect scores one tool result for injection; DetectThreshold is both the
	// detection and the action-judge threshold. Nil Detect keeps patterns only.
	Detect          func(context.Context, string) (float64, error)
	DetectThreshold float64
	// MaestroOnce enables the parent-only restart terminal tool.
	MaestroOnce bool
	// Instructions is the role contract text. RoleContracts, when set, is the
	// roles directory; the role file is read anew for every Run.
	Instructions, RoleContracts, Packet, RoundMessage string
	// HarnessContract is the explicitly configured Theora instructions file.
	HarnessContract string
	// ProjectContracts is the project's local .theora directory, not its worktree.
	ProjectContracts string
	// TheoraRules enables repository rules for Theora-sourced role contracts.
	TheoraRules bool
	// Lessons contains the local digest body and selected accepted pairs. It is
	// appended after the tool instructions and skills for the implementer role only.
	Lessons string
	// Skills holds the role's guidance snapshot, populated at the start of Run.
	Skills      []Skill
	Images      []codex.Image
	RoundImages []codex.Image
	Fallback    []codex.Target
	PriorTarget codex.TargetAccount
	Prior       *Conversation
	// PriorFindings is the number of findings in the immediately prior review.
	PriorFindings int
	// PriorFix requires cause classification for resolved design-review findings.
	PriorFix bool
	// ContextTokens is the role's model window supplied by the engine.
	ContextTokens int
	// Continued excludes only the first response's input from the token budget.
	// Usage and response events still include all tokens reported by the provider.
	Continued                          bool
	ProviderName, Model, Effort, RunID string
	CacheKey                           string
	ServiceTier                        string
	Limits                             Limits
	RunAllow                           [][]string
	// Allowed is the Task's path list; AllowedPath is its engine-owned predicate.
	Allowed     []string
	AllowedPath func(rel string) bool
	Clock       Clock
	Provider    Provider
	Sink        Sink
	// OutputDir holds full run output only while this attempt is active.
	// Empty disables file output (for runs without an attempt worktree).
	OutputDir string
	// TempDir is the engine-owned run directory for child process temporary files.
	// Empty leaves the inherited temporary environment unchanged.
	TempDir string
	Logger  *slog.Logger
	// ReadOutput returns the stored tool result for a call in this Task.
	ReadOutput func(callID string) (string, error)
	// CheckSubmit validates engine-owned global scope before accepting a submission.
	CheckSubmit func() error
	// CheckAdjacent returns a nonterminal notice for a validated implementer submit.
	// Empty accepts the submission; an error rejects it without a notice.
	CheckAdjacent func(Submit) (string, error)
	// Delegate starts lanes; Join returns a nonterminal notice before submit or ask_user.
	Delegate func(context.Context, []Lane) (string, error)
	Join     func(context.Context) (string, error)
	// Close waits for lanes after the loop ends and before temporary files are removed.
	Close func()
	// Locked denies worktree writes independently of allowed-path direction checks.
	Locked func(rel string) bool
	// Lane disables questions and limits submitted summaries to 2,000 characters.
	Lane bool
	// CheckDigest validates curator content before accepting a submission.
	CheckDigest func(string) error
	CheckCards  func([]Card) error
	// ChatBoundary checks for accepted steering without injecting it into this run.
	// Nil leaves ordinary roles unchanged; the engine owns chat admission.
	ChatBoundary func(context.Context) (bool, error)
}

type Lane struct {
	Paths []string `json:"paths"`
	Brief string   `json:"brief"`
}

type DiffRange struct{ From, To string }

type Conversation struct {
	Items []codex.Item
	// CharsPerToken is the last positive whole-request character / response-input token measure.
	// Zero means no measure is available. Checkpoint delta requests do not update it.
	CharsPerToken float64
}

func (c *Conversation) MeasureInput(req codex.Request, tokens int) {
	if chars := requestChars(req); chars > 0 && tokens > 0 {
		c.CharsPerToken = float64(chars) / float64(tokens)
	}
}

type Result struct {
	Kind     string
	Submit   *Submit
	Review   *Review
	Question *Question
	Maestro  *MaestroResult
	Digest   *Digest
	Cards    *Cards
	// RejectedDigest is the last rejected content, not a successful submission.
	RejectedDigest *Digest
	Conversation   Conversation
	Usage          codex.Usage
	Last           struct {
		Provider, Model string
		Input           int
	}
}

// Digest is the complete local lessons edition returned by submit_digest.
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
	File   string `json:"file"`
	Rule   string `json:"rule"`
	Reason string `json:"reason"`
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
	Fix      string `json:"fix,omitempty"`
}

type Finding struct {
	Reraises int    `json:"reraises,omitempty"`
	Rule     string `json:"rule,omitempty"`
	Severity string `json:"severity"`
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Summary  string `json:"summary"`
	Reason   string `json:"reason"`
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
	// Budget is "limit" for a time or token ceiling and "context" for an
	// input-size ceiling. Empty means the run did not record a cause.
	Budget string
	Cause  error
}

func (e *RunError) Error() string {
	if e.Cause == nil {
		return e.Failure
	}
	return e.Failure + ": " + e.Cause.Error()
}
func (e *RunError) Unwrap() error { return e.Cause }

// cacheMinInput is the previous response input below which the provider had no
// prefix worth caching, so the next response's cache use says nothing (§7.2).
const cacheMinInput = 4096

const cacheHitGap, cacheLongGap = 5 * time.Minute, 60 * time.Minute

// Cache record results: a first matching break reason, a hit interval, or empty
// for a continued cache inside the shortest interval.
const (
	cachePrefix  = "prefix"
	cacheTarget  = "target"
	cacheGap60   = "gap_60"
	cacheGap560  = "gap_5_60"
	cacheUnknown = "unknown"
	cacheHit560  = "hit_5_60"
	cacheHit60   = "hit_60"
)

// cacheRecord is the stored cache continuity judgment of one response.
// PrevInput is the previous response's Input, which lets a reader measure how
// much of that input this response reused.
type cacheRecord struct {
	Result     string `json:"Result"`
	GapSeconds int    `json:"GapSeconds"`
	TTL        string `json:"TTL"`
	PrevInput  int    `json:"PrevInput"`
}

// responseRecord is the model_response payload with its cache judgment. A
// response outside the judgment scope is stored as the plain response.
type responseRecord struct {
	codex.Response
	Cache *cacheRecord `json:"Cache,omitempty"`
}

// cacheState is the same run's previous complete request and response. Nothing
// is judged until a response is recorded, so a run's first response has no key.
// Compaction requests are not part of this chain (§7.5).
type cacheState struct {
	instructions string
	tools        []byte
	items        []codex.Item
	sent         time.Time
	target       codex.TargetAccount
	ttl          string
	input        int
	used         bool
}

// judge returns this response's cache record, or false when the previous
// response cannot establish cache continuity: an input below the caching
// threshold or another applied cache time would mix different expiries.
func (prev cacheState) judge(req codex.Request, sent time.Time, resp codex.Response) (cacheRecord, bool) {
	if !prev.used || prev.input < cacheMinInput || prev.ttl != resp.CacheTTL {
		return cacheRecord{}, false
	}
	gap := sent.Sub(prev.sent)
	record := cacheRecord{GapSeconds: int(gap / time.Second), TTL: resp.CacheTTL, PrevInput: prev.input}
	if resp.Usage.CachedInput*2 < prev.input {
		record.Result = prev.breakReason(req, gap, resp.Target())
	} else {
		record.Result = hitResult(gap)
	}
	return record, true
}

// breakReason is the first matching reason in the design's order: the request's
// beginning, then the response target, then the interval between requests.
func (prev cacheState) breakReason(req codex.Request, gap time.Duration, target codex.TargetAccount) string {
	switch {
	case req.Instructions != prev.instructions || !bytes.Equal(toolsKey(req.Tools), prev.tools) || prev.kept(req) < len(prev.items):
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

// kept counts the leading items of this request that repeat the previous
// complete request, capped at that request's item count. It is the count the
// request record stores as Keep, measured against this chain rather than a
// checkpoint request in between (§5.4).
func (prev cacheState) kept(req codex.Request) int {
	keep := 0
	for keep < len(req.Items) && keep < len(prev.items) && sameItem(req.Items[keep], prev.items[keep]) {
		keep++
	}
	return keep
}

// sameItem compares serialized items, matching request-record equality.
func sameItem(item codex.Item, kept codex.Item) bool {
	first, err := json.Marshal(item)
	if err != nil {
		return false
	}
	second, err := json.Marshal(kept)
	return err == nil && bytes.Equal(first, second)
}

// hitResult names the interval of a continued cache, or nothing inside the
// shortest cache time.
func hitResult(gap time.Duration) string {
	switch {
	case gap >= cacheLongGap:
		return cacheHit60
	case gap >= cacheHitGap:
		return cacheHit560
	}
	return ""
}

// cacheNext records this request and response for the next judgment. The items
// are copied so a later conversation append cannot change this prefix.
func cacheNext(req codex.Request, sent time.Time, resp codex.Response) cacheState {
	return cacheState{used: true, instructions: req.Instructions, tools: toolsKey(req.Tools),
		items: append([]codex.Item(nil), req.Items...), sent: sent, target: resp.Target(),
		ttl: resp.CacheTTL, input: resp.Usage.Input}
}

// toolsKey compares tool definitions without the JSON encoder's error path.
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

// storedResponse is the model_response payload with its cache judgment, if any.
func storedResponse(resp codex.Response, record cacheRecord, judged bool) any {
	if !judged {
		return resp
	}
	return responseRecord{Response: resp, Cache: &record}
}
