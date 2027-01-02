// Package session runs a model with tools for its role.
package session

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/linediff"
	"github.com/almightie0214/igor-theora/core/provider"
)

type Provider interface {
	RefreshWindow(context.Context, string, string) (int, int, error)
	Window(context.Context, string, string) (int, error)
	Exchange(context.Context, codex.Request, provider.RunCLI) (codex.Response, error)
}

type Message struct {
	From, Text  string
	Images      []codex.Image
	Files       []codex.File
	Seq         int
	Instruction bool // The sender intends this message to enter the instruction ledger.
	Compact     bool // Between turns, compacts the finished ones. Its text is what the notes are to keep.
}
type Session struct {
	Role                      string
	Worker                    string
	WorkDir                   string // Workspace used for repository-relative change records.
	Profile                   string // the user profile ~ stands for in the assistant's paths
	Provider                  Provider
	Tools                     Tools
	Contract                  string
	AgentsMD, ClaudeMD, Brief string
	Sections                  []Section // What Brief is made of, if the one who wrote it tells.
	LeftOut                   []LeftOut
	TaskBrief                 string // Registered specification, including the captured design documents.
	Compact                   int
	ReviewPatchBytes          int    // Length of the Git patch at the end of ReviewPrompt.
	ReviewTurn, ReviewPrompt  string // Durable review identity and the evidence for this turn.
	Transcript                string
	Resume                    bool
	Rewind                    *Rewind          // One the transcript has no row of yet.
	IndexedThrough            int64            // Last assistant text offset already indexed by the caller.
	Inbox                     <-chan []Message // Messages sent together enter the record together.
	Interrupt                 <-chan struct{}
	Permit                    func(context.Context, []Ask) ([]ToolResult, error)
	BeforeReceive             func() ([]Message, error)
	// Hurry signals that the person may have words to be heard during the turn, and WordsWait tells whether BeforeReceive
	// would give any now.
	Hurry     <-chan struct{}
	WordsWait func() bool
	// Unattended is an assistant whose next request waits on no person, so the end of its record is not kept for one.
	Unattended bool
	Thoughts   bool // The requests ask for a summary of the thinking.
	// Select the assistant provider and external reader at the beginning of a turn.
	BeginAssistantTurn func(*Session) error
	// Rebuild the assistant instructions and local tools when the language changes.
	AssistantPrompt func() (string, []HarnessTool)
	// BeforeTurnEnd may hold an assistant turn open once: a notice it returns goes to the model
	// instead of ending the turn. A turn the human stopped ends without it.
	BeforeTurnEnd func() (string, error)
	// CompactAsked takes the person's wish to compact before the next request, once, and what the notes are to keep.
	CompactAsked func() (asked bool, keep string)

	// Both callbacks run synchronously. Their arguments are read-only.
	Record    func(Event)
	AfterTool func(call, output codex.Item) error
}

// Event contains one request, response, compaction, or tool item. Err accompanies
// a provider response when Exchange returned an error.
type Event struct {
	Human   *Message
	NewTurn bool
	Idle    bool
	// Interrupted marks an Idle that follows a turn the human stopped, and the output of a call that never ended.
	Interrupted bool
	ToolFailed  bool
	Delta       *codex.StreamEvent
	// RunningTools lists active assistant calls, including the agent's own tools.
	// A non-nil empty slice marks its end, even on interruption.
	RunningTools []codex.Item
	// Offset is the transcript position of an assistant message, a function call, its output or a compaction.
	Offset int64
	MCP    *MCPStatus
	Memo   bool
	Window *WindowChange
	// Compacting starts a conversation's wait for the notes that take the place of older messages. The next request ends it.
	Compacting bool
	// Compaction with Err is one the person asked for that left everything as it was.
	Compaction *Compaction
	// Context follows a response of the assistant, once the size of its model is known.
	Context *ContextSize
	// Refused names attachments a provider turned down that left the record.
	Refused *Refused
	// NoReply is a CLI that stayed silent even after a refusal continuation.
	NoReply *DeniedCall
	// Rewound follows the row of the session's Rewind, once the transcript holds it.
	Rewound bool
	// Received follows the messages BeforeReceive handed over, once the transcript holds them.
	Received bool
	Request  *codex.Request
	Response *codex.Response
	Item     *codex.Item
	Work     *WorkFact
	Timing   *toolTiming
	Change   *linediff.Change
	Err      error
}

type Reason string

const (
	Reported    Reason = "report"
	Canceled    Reason = "canceled"
	NoProgress  Reason = "no_progress"
	ContextFull Reason = "context_full"
	Failed      Reason = "error"
)

type Result struct {
	Destination codex.Destination
	Reason      Reason
	Report      *Report
	Usage       codex.Usage
}

var ErrSandboxStart = lang.Errorf("샌드박스 시작 실패")

const noProgressLimit = 3

func continuePrompt() string {
	return lang.Say("사용할 수 있는 도구로 작업을 이어가세요.")
}

func (s Session) validateInput() error {
	if s.Provider == nil || (!s.Resume && strings.TrimSpace(s.Contract) == "") {
		return errors.New("session requires a provider and a contract")
	}
	if s.Role == "reader" && (s.Resume || s.AgentsMD != "" || s.ClaudeMD != "" || s.BeforeReceive != nil || s.Inbox != nil) {
		return lang.Errorf("웹 읽기 모델은 격리된 새 세션에서만 실행 가능")
	}
	return s.Tools.validateRole(s.Role)
}

// Run starts a session or continues its transcript.
func Run(ctx context.Context, spec Session) (Result, error) {
	s := conversation{Session: spec}
	if s.AssistantPrompt != nil {
		s.configureAssistant()
	}
	if err := s.validateInput(); err != nil {
		return Result{Reason: Failed}, err
	}
	s.Compact = cmp.Or(s.Compact, config.DefaultCompact)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if s.Tools.OpenExecutor != nil {
		s.Tools.OpenExecutor = sync.OnceValues(s.Tools.OpenExecutor)
	}
	var warnings string
	if len(s.Tools.MCP) > 0 {
		if _, err := s.Tools.forRole(s.Role); err != nil {
			return Result{Reason: Failed}, err
		}
		executor, err := s.Tools.OpenExecutor()
		if err != nil {
			return failed(ctx, err)
		}
		var stop func()
		warnings, stop = s.startMCP(ctx, executor)
		defer stop()
	}
	if err := s.open(warnings); err != nil {
		return Result{Reason: Failed}, err
	}
	run := s.run
	if s.Role == "assistant" {
		run = s.runAssistant
	}
	result, err := run(ctx)
	if ctx.Err() == nil {
		s.checkMCP(false)
	}
	cancel()
	s.collectPending()
	result.Destination = s.lastReply
	result.Usage = s.usage.Usage
	if err = errors.Join(err, s.codexSession.Close(), s.finishBackground(), s.log.err, s.log.file.Close()); err != nil && result.Reason != Canceled {
		result.Reason = Failed
	}
	return result, err
}

func (s *conversation) run(ctx context.Context) (Result, error) {
	if s.replayedReview != nil {
		return Result{Reason: Reported, Report: s.replayedReview}, nil
	}
	for {
		if err := ctx.Err(); err != nil {
			return Result{Reason: Canceled}, err
		}
		s.checkMCP(true)
		req, err := s.nextRequest(ctx)
		if err != nil {
			return failed(ctx, err)
		}
		resp, ids, left, err := s.answer(ctx, req)
		if left {
			continue
		}
		if err == nil {
			s.acceptResponse(resp)
			s.tail = append(s.tail, resp.Items...)
			s.ids = append(s.ids, ids...)
		}
		if ctx.Err() != nil {
			return Result{Reason: Canceled}, ctx.Err()
		}
		if errors.Is(err, codex.ErrContextOverflow) {
			reason, overflowErr := s.overflow(ctx, resp, err)
			if reason != "" {
				return Result{Reason: reason}, overflowErr
			}
			continue
		}
		if err != nil {
			return failed(ctx, err)
		}
		window, err := s.Provider.Window(ctx, resp.Provider, resp.Model)
		if err != nil {
			return failed(ctx, err)
		}
		s.setWindow(window)
		s.contextSize()
		if s.log.err != nil {
			return failed(ctx, s.log.err)
		}
		report, reason, err := s.applyResponse(ctx, resp, ids)
		if reason != "" {
			return Result{Reason: reason, Report: report}, err
		}
	}
}

// exchange makes one model call and archives what came back.
func (s *conversation) exchange(ctx context.Context, req codex.Request) (codex.Response, []int, error) {
	resp, err := s.call(ctx, req, s.runCLI)
	if err != nil {
		s.external = ""
	}
	s.observe(resp, err, false)
	return resp, s.recordModel(resp, err), err
}

func (s *conversation) overflow(ctx context.Context, resp codex.Response, cause error) (Reason, error) {
	if s.refresh(ctx, resp) {
		// The overflow proves this request is at least the new window.
		s.input = max(s.input, resp.Usage.Input, s.window)
		return "", nil
	}
	if ctx.Err() != nil {
		return Canceled, ctx.Err()
	}
	if s.ReviewTurn != "" {
		if err := s.compactReview(ctx, cause); err != nil {
			return Failed, err
		}
		return "", nil
	}
	if s.briefOnly() {
		return Failed, lang.Errorf("새 세션의 첫 입력부터 모델 창을 넘음: %w", cause)
	}
	if s.Role == "assistant" {
		return Failed, cause // No other session goes on for it, so the person reads why.
	}
	return ContextFull, nil
}

func (s *conversation) recordModel(resp codex.Response, err error) []int {
	ids := make([]int, 0, len(resp.Items))
	for _, item := range resp.Items {
		id := s.log.add("model", item, nil)
		ids = append(ids, id)
		if err == nil {
			s.publishText(id, item)
		}
	}
	return ids
}

func (s *conversation) publishText(id int, item codex.Item) {
	if s.Role != "assistant" || item.Kind != "message" || item.Role != "assistant" || s.log.err != nil {
		return
	}
	offset := s.log.ends[id-1]
	if offset > s.IndexedThrough {
		s.record(Event{Item: &item, Offset: offset})
	}
}

func (s *conversation) nextRequest(ctx context.Context) (codex.Request, error) {
	// A completion joins the next ordinary request; never start a turn for it.
	s.deliverBackground(ctx)
	if err := s.prepare(ctx); err != nil {
		return codex.Request{}, err
	}
	if err := s.receive(); err != nil {
		return codex.Request{}, err
	}
	req := s.modelRequest()
	return req, s.log.err
}

// modelRequest is the record as the model reads it now, archived as the next request.
func (s *conversation) modelRequest() codex.Request {
	req := s.request()
	if s.Role == "assistant" || s.Role == "reader" {
		s.written = nil
		req.Stream = func(delta codex.StreamEvent) {
			s.written.add(delta)
			s.record(Event{Delta: &delta})
		}
	}
	req.Thoughts = s.Thoughts
	s.record(Event{Request: &req})
	return req
}

func (s *conversation) acceptResponse(resp codex.Response) {
	if s.pin.Provider != resp.Provider || s.pin.Model != resp.Model {
		s.window = 0
	}
	s.pin = destination(resp)
	// A turn keeps the first routing token its destination issued and ends at a response that calls no tool.
	switch {
	case !slices.ContainsFunc(resp.Items, func(i codex.Item) bool { return i.Kind == "function_call" }):
		s.route = codex.Route{}
	case s.route.Token == "" || s.route.Destination != s.pin:
		s.route = codex.Route{Destination: s.pin, Token: resp.Route}
	}
	s.external, s.externalRevision = resp.ExternalSession, resp.ExternalRevision
	s.externalTail = len(s.tail) + len(resp.Items)
	s.input = resp.Usage.Input
	s.recent = len(s.tail)
}

func failed(ctx context.Context, err error) (Result, error) {
	if ctx.Err() != nil {
		return Result{Reason: Canceled}, ctx.Err()
	}
	return Result{Reason: Failed}, err
}

func (s *conversation) call(ctx context.Context, req codex.Request, run provider.RunCLI) (codex.Response, error) {
	if err := ctx.Err(); err != nil {
		return codex.Response{}, err
	}
	start := time.Now().UTC()
	resp, err := s.Provider.Exchange(ctx, req, run)
	resp.Timing.Start, resp.Timing.End = start, time.Now().UTC()
	if err == nil && resp.Status == "failed" {
		err = codex.FailedResponseError(resp)
	}
	return resp, err
}

func (s *conversation) request() codex.Request {
	if s.needsPrompt() {
		s.updatePrompt()
	}
	req := s.head
	req.Preferred, req.Route = s.pin, s.route
	req.DeveloperContract = s.Role == "implementer" || s.Role == "reviewer" || s.Role == "orchestrator"
	req.Items = slices.Concat(s.head.Items, s.memory, s.tail)
	if len(s.reviewPatches) > 0 {
		s.referencePatches(req.Items[len(req.Items)-len(s.tail):])
	}
	if len(s.head.Items) > 0 {
		req.LongCache = []int{len(s.head.Items) - 1}
	}
	if len(s.memory) > 0 {
		req.LongCache = append(req.LongCache, len(s.head.Items)+len(s.memory)-1)
	}
	// A conversation's next request waits on a person, often past the short
	// retention, so its end is kept as long as the head and memory are.
	if last := len(req.Items) - 1; s.Role == "assistant" && !s.Unattended && last >= 0 && !slices.Contains(req.LongCache, last) {
		req.LongCache = append(req.LongCache, last)
	}
	return req
}

// briefOnly reports that no model output has been sent back yet, neither in
// the tail nor folded into memory: the request is the session's own start.
func (s *conversation) briefOnly() bool {
	return len(s.memory) == 0 && !slices.ContainsFunc(s.tail, func(i codex.Item) bool { return i.Kind != "message" || i.Role != "user" })
}

func (s *conversation) appendItem(source string, item codex.Item) {
	id := s.log.add(source, item, nil)
	s.appendTail(id, item, "")
}

func (s *conversation) receive() error {
	var pending []Message
	if s.BeforeReceive != nil {
		var err error
		pending, err = s.hurry.take(s.BeforeReceive)
		if err != nil {
			return err
		}
	}
	for {
		select {
		case messages, ok := <-s.Inbox:
			if ok {
				for _, m := range messages {
					s.appendMessage(m)
				}
				continue
			}
			s.Inbox = nil
		default:
		}
		break
	}
	for _, m := range pending {
		s.appendMessage(m)
	}
	if len(pending) > 0 {
		s.record(Event{Received: true})
	}
	return s.log.err
}

func (s *conversation) appendMessage(m Message) {
	if m.From != "human" && m.From != "harness" {
		s.log.err = errors.New("unknown inbox sender")
		return
	}
	if m.From == "harness" && m.Seq > 0 {
		if m.Seq <= s.log.lastNotice {
			return
		}
		s.log.lastNotice = m.Seq
	}
	if s.ReviewTurn != "" && s.lastReviewTurn == s.ReviewTurn {
		return
	}
	item := message(m.Text)
	item.Images, item.Files = m.Images, m.Files
	row := entry[any]{Source: m.From, Seq: m.Seq, Item: item, ReviewTurn: s.ReviewTurn}
	if row.ReviewTurn != "" {
		row.ReviewPatchBytes = s.ReviewPatchBytes
		s.trackReviewPatch(len(s.log.ends), row.ReviewTurn, row.ReviewPatchBytes)
		s.lastReviewTurn = row.ReviewTurn
		s.reviewStart = len(s.log.ends)
		s.idle = 0
	}
	if m.Instruction {
		row.Instruction = m.From
	}
	id := s.log.writeEntry(row)
	s.appendTail(id, item, row.Instruction)
	if m.From == "human" && s.Role == "assistant" {
		s.refusals = cliRefusals{}
		s.record(Event{Human: &m, NewTurn: s.waiting})
	}
}

func (s *conversation) appendTail(id int, item codex.Item, sender string) {
	s.tail = append(s.tail, item)
	s.ids = append(s.ids, id)
	if sender != "" {
		s.incoming = append(s.incoming, instruction{ID: id, Sender: sender, Status: "유효"})
	}
}

type WindowChange struct {
	Provider, Model string
	Old, New        int
}

func (w *WindowChange) changed(err error) bool { return err == nil && w.New > 0 && w.Old != w.New }
func (s *conversation) windowEvent(ctx context.Context, resp codex.Response, memo bool) Event {
	old, size, err := s.Provider.RefreshWindow(ctx, resp.Provider, resp.Model)
	return Event{Window: &WindowChange{resp.Provider, resp.Model, old, size}, Err: err, Memo: memo}
}

func (s *conversation) refresh(ctx context.Context, resp codex.Response) bool {
	event := s.windowEvent(ctx, resp, false)
	s.record(event)
	if !event.Window.changed(event.Err) {
		return false
	}
	s.log.add("overflow_window", event.Window.New, nil)
	s.window = event.Window.New
	s.pin = destination(resp)
	return true
}

// ids are the transcript lines recordModel gave resp.Items, so a call event carries its offset.
func (s *conversation) applyResponse(ctx context.Context, resp codex.Response, ids []int) (*Report, Reason, error) {
	lastCall := -1
	for i, item := range slices.Backward(resp.Items) {
		if item.Kind == "function_call" {
			lastCall = i
			break
		}
	}
	if s.cliEnd.Reason != "" {
		return s.toolEnds(s.cliEnd.Report, s.cliEnd.Reason)
	}
	if lastCall < 0 && s.Role == "assistant" {
		if s.refusals.last != nil && slices.ContainsFunc(resp.Items, func(item codex.Item) bool { return strings.TrimSpace(item.Text) != "" }) {
			s.refusals.last = nil
		}
		reason, err := s.endTurn()
		return nil, reason, err
	}
	s.idle++
	if report, reason, err := s.runTools(ctx, resp, ids, lastCall); err != nil {
		return report, reason, err
	} else if reason != "" {
		return s.toolEnds(report, reason)
	}
	s.appendMedia()
	if s.idle >= noProgressLimit {
		return nil, NoProgress, nil
	}
	if s.idle > 0 {
		s.appendItem("harness", message(continuePrompt()))
	}
	return nil, "", nil
}

// toolEnds has the session or the turn end as a tool said.
func (s *conversation) toolEnds(report *Report, reason Reason) (*Report, Reason, error) {
	if reason == TurnEnd {
		s.closeTurn(toolEnded)
	}
	return report, reason, s.log.err
}

func (s *conversation) appendMedia() {
	for _, item := range s.media {
		s.appendItem("harness", item)
	}
	s.media = nil
}

func (s *conversation) instructions() string {
	contract := s.Contract
	switch s.Role {
	case "assistant", "implementer":
		contract += "\n\n" + queryGuidance.Text() + strings.TrimSuffix(workGuidance.Text(), "\n")
	case "reviewer":
		contract += "\n\n" + strings.TrimSuffix(queryGuidance.Text(), "\n")
	}
	return contract + "\n\n" + lang.Say("하네스는 턴마다 마지막 도구 출력 끝에 토큰 통계 줄(`usage:` 입력 토큰/창 크기, 압축 한도 대비 %%, 세션 누적 토큰과 캐시 비중, 경과 시간)을 붙인다. 원문 그대로 반환하는 도구 출력에는 이 줄이 없다.")
}

func (s *conversation) writeHead() {
	s.head.RunID = rand.Text()
	s.head.Instructions, s.head.Tools = s.prompt()
	s.log.add("instructions", s.head.Instructions, nil)
	for _, tool := range s.head.Tools {
		s.log.add("tool", tool, nil)
	}
	add := func(source, text string) {
		item := message(text)
		s.head.Items = append(s.head.Items, item)
		s.log.add(source, item, nil)
	}
	if s.TaskBrief != "" {
		add("task_brief", s.TaskBrief)
	}
	for _, doc := range []struct{ name, text string }{
		{"AGENTS.md", s.AgentsMD}, {"CLAUDE.md", s.ClaudeMD},
	} {
		if s.Role != "orchestrator" && doc.text != "" {
			add("project_instructions", "# "+doc.name+"\n"+doc.text)
		}
	}
	if s.Brief != "" {
		item := message(s.Brief)
		s.head.Items = append(s.head.Items, item)
		s.log.writeEntry(entry[any]{Source: "head", Item: item, Sections: s.Sections, LeftOut: s.LeftOut})
	}
}

func (s *conversation) observe(resp codex.Response, err error, memo bool) {
	if !memo && resp.Model != "" {
		s.lastReply = destination(resp)
	}
	s.record(Event{Response: &resp, Err: err, Memo: memo})
	s.usage.observe(resp, err != nil)
}

func (s *conversation) finishCall(ctx context.Context, call codex.Item, completed *toolRun, last bool) (*Report, Reason, error) {
	result, report, err := &completed.result, completed.report, completed.err
	s.work, s.toolMedia = completed.work, completed.media
	var line string
	if last && !slices.ContainsFunc(s.Tools.Harness, func(h HarnessTool) bool { return h.Name == call.Name && h.Verbatim }) {
		line = s.usageLine()
	}
	if s.work != nil {
		s.work.Item = len(s.log.ends)
		if s.Role != "reviewer" {
			result.Text += s.work.readReference()
		}
		if s.work.Background != 0 && !s.work.ended() {
			s.background[s.work.Background] = *s.work
		}
	}
	// A failed launch cancels the owning Task. Keep the cause for the
	// transcript even when that cancellation has already reached us.
	if ctx.Err() != nil && !errors.Is(err, ErrSandboxStart) {
		return nil, Canceled, nil
	}
	out := codex.Item{Kind: "function_call_output", Name: call.Name, CallID: call.CallID, Output: result.Text}
	row := exchangeRow[any]{entry: entry[any]{Source: "tool_output", Item: out, Work: s.work, Usage: line, Instruction: result.InstructionFrom, Timing: completed.timing, Change: completed.change}}
	if err != nil {
		row.Error = err.Error()
	}
	if s.toolMedia != nil {
		row.Media = s.toolMedia
		s.media = append(s.media, *s.toolMedia)
		s.toolMedia = nil
	}
	id := s.log.write(row)
	if s.log.err != nil {
		return nil, Failed, s.log.err
	}
	s.appendTail(id, withUsage(out, line), row.Instruction)
	s.record(Event{Item: &out, Offset: s.log.start(id), Work: s.work, Timing: completed.timing, Change: completed.change, Interrupted: completed.cut, ToolFailed: result.Failed})
	s.work = nil
	if s.AfterTool != nil {
		err = errors.Join(err, s.AfterTool(call, out))
	}
	return report, result.End, err
}

func message(text string) codex.Item {
	return codex.Item{Kind: "message", Role: "user", Text: text}
}

func (s *conversation) record(event Event) {
	if event.Request != nil {
		s.log.exchange("model_request", event.Request, event.Memo, nil)
	}
	if event.Response != nil {
		s.log.exchange("model_response", event.Response, event.Memo, event.Err)
	}
	if s.Record != nil && s.log.err == nil {
		s.Record(event)
	}
}
