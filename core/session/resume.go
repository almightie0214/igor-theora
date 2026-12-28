package session

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

type sessionHeader struct {
	RunID, Role string
	Started     time.Time
}

func (s *conversation) open(mcpWarnings string) error {
	flags := os.O_RDWR
	if !s.Resume {
		var err error
		s.builtins, err = s.Tools.forRole(s.Role)
		if err != nil {
			return err
		}
		flags |= os.O_CREATE | os.O_EXCL
	}
	f, err := os.OpenFile(s.Transcript, flags, 0600)
	if err != nil {
		return err
	}
	s.log = transcript{file: f, compact: s.Compact, ends: []int64{0}}
	s.background = make(map[uint64]WorkFact)
	s.backgroundIDs = make(map[uint64]uint64)
	s.completed = make(map[uint64]ToolResult)
	if s.Resume {
		err = s.restore()
		if err == nil && mcpWarnings != "" {
			s.appendItem("harness", message(mcpWarnings))
			err = s.log.err
		}
	} else {
		if mcpWarnings != "" {
			s.Brief += "\n" + mcpWarnings
			if s.Sections != nil {
				s.Sections = append(s.Sections, Section{Kind: "mcp", Bytes: len(mcpWarnings) + 1})
			}
		}
		s.started = time.Now()
		s.writeHead()
		s.log.add("session", sessionHeader{s.head.RunID, s.Role, s.started}, nil)
		if err = s.log.err; err == nil && s.Rewind != nil { // The process stopped before it wrote anything.
			s.record(Event{Rewound: true})
		}
	}
	if err != nil {
		return errors.Join(err, f.Close())
	}
	return nil
}

type transcriptRow = exchangeRow[json.RawMessage]

type replay struct {
	*conversation
	lastRequest json.RawMessage
	requestTail int
	taskBrief   string           // Latest registered specification recorded in this transcript.
	tools       []codex.ToolSpec // The latest recorded, which the session may have others than now.
	remaining   []codex.Item     // Items in the response envelope still awaiting numbered rows.
	calls       []codex.Item
	cutReason   string // The first interrupted tool in this reply, including a prior recovery.
	nudge       bool
	response    codex.Response
}

func (s *conversation) restore() (err error) {
	if s.log.trail, err = readTrail(context.Background(), s.Transcript, s.Rewind); err != nil {
		return err
	}
	r := replay{conversation: s}
	reader := bufio.NewReader(s.log.file)
	var end int64
	for {
		line, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			if len(line) == 0 {
				break
			}
			if !json.Valid(line) {
				if err := s.log.file.Truncate(end); err != nil {
					return err
				}
				if _, err := s.log.file.Seek(end, io.SeekStart); err != nil {
					return err
				}
				break
			}
			// The record is complete and only its terminating newline was lost.
			_, err = s.log.file.WriteString("\n")
			line = append(line, '\n')
		}
		if err != nil {
			return err
		}
		var row transcriptRow
		if err := json.Unmarshal(line, &row); err != nil {
			return fmt.Errorf("transcript line %d: %w", len(s.log.ends), err)
		}
		if row.ID != len(s.log.ends) {
			return fmt.Errorf("unexpected transcript id %d at line %d", row.ID, len(s.log.ends))
		}
		end += int64(len(line))
		s.log.ends = append(s.log.ends, end)
		if s.log.trail.passed(row.ID) {
			continue
		}
		if err := r.read(row); err != nil {
			return fmt.Errorf("transcript line %d: %w", row.ID, err)
		}
	}
	if s.Rewind != nil {
		if err := r.rewind(); err != nil {
			return err
		}
	}
	return r.completeRestore()
}

func (r *replay) completeRestore() error {
	s := r.conversation
	if s.head.RunID == "" {
		return errors.New("transcript has no complete session header")
	}
	if err := r.restoreReferences(); err != nil {
		return err
	}
	if err := s.log.restoreHistory(); err != nil {
		return err
	}
	if err := s.loadActiveInstructions(); err != nil {
		return err
	}
	r.finish()
	r.restoreTaskBrief()
	if err := r.recordTools(); err != nil {
		return err
	}
	return s.log.err
}

func (r *replay) readTools(row transcriptRow) error {
	if row.Source == "tools" {
		return json.Unmarshal(row.Item, &r.tools)
	}
	var tool codex.ToolSpec
	if err := json.Unmarshal(row.Item, &tool); err != nil {
		return err
	}
	r.head.Tools, r.tools = append(r.head.Tools, tool), append(r.tools, tool)
	return nil
}

// recordTools keeps the transcript telling what the model is given, after the session opened with other tools.
func (r *replay) recordTools() error {
	then, err := json.Marshal(r.tools)
	if err != nil {
		return err
	}
	now, err := json.Marshal(r.head.Tools)
	if err == nil && !bytes.Equal(then, now) {
		r.log.add("tools", r.head.Tools, nil)
	}
	return err
}

func (r *replay) restoreTaskBrief() {
	// A human may replace the specification between runs of the same Task.
	if r.TaskBrief != "" && r.TaskBrief != r.taskBrief {
		r.external = ""
		r.taskBrief = r.TaskBrief
		r.log.add("task_brief", message(r.taskBrief), nil)
	}
	if r.taskBrief != "" {
		r.head.Items = slices.Insert(r.head.Items, 0, message(r.taskBrief))
	}
}

func (r *replay) rememberBackground(row transcriptRow) {
	if row.Work != nil && row.Work.Background != 0 {
		bg := row.Work.Background
		r.backgroundIDs[bg] = 0
		if row.Work.ended() || row.Cut {
			delete(r.background, bg)
		} else {
			r.background[bg] = *row.Work
		}
	}
}

func (r *replay) read(row transcriptRow) error {
	r.rememberBackground(row)
	return r.readRecord(row)
}

func (r *replay) readRecord(row transcriptRow) error {
	switch row.Source {
	case "instructions":
		return json.Unmarshal(row.Item, &r.head.Instructions)
	case "head", "task_brief", "project_instructions":
		return r.readHead(row)
	case "tool", "tools":
		return r.readTools(row)
	case "session":
		return r.bind(row.Item)
	case "model_request":
		if !row.Memo {
			r.lastRequest = row.Exchange
			r.requestTail = len(r.ids)
			r.waiting = false
			r.prepared = true
			r.nudge = false
			r.calls = nil
		}
	case "model_response":
		return r.beginResponse(row)
	case "window":
		return json.Unmarshal(row.Item, &r.window)
	case "overflow_window":
		return r.readOverflow(row)
	case "refused":
		return r.readRefusal(row)
	case "turn_end":
		r.waiting = true
	case "rewind", "fork":
		return r.readTurn(row)
	case "status", "memo_request", "memo_response":
		// These are available to recall but do not enter the live tail.
	default:
		return r.readItem(row)
	}
	return nil
}

// readOverflow has the conversation compacted for the model whose window the last request did not fit.
func (r *replay) readOverflow(row transcriptRow) error {
	if err := json.Unmarshal(row.Item, &r.window); err != nil {
		return err
	}
	r.pin = destination(r.response)
	r.input = max(r.input, r.response.Usage.Input, r.window)
	r.prepared = false
	return nil
}

// readTurn has the conversation go on from another place than its last row, or another one go on from here.
func (r *replay) readTurn(row transcriptRow) error {
	var item codex.Item
	if err := json.Unmarshal(row.Item, &item); err != nil {
		return err
	}
	if row.Rewind == nil && row.Source == "rewind" {
		return fmt.Errorf("transcript row %d does not say where the conversation went back to", row.ID)
	}
	r.turnBack(row.ID, item, row.Rewind != nil && row.Rewind.Again)
	return nil
}

// readRefusal takes the refused attachments out of everything read so far.
func (r *replay) readRefusal(row transcriptRow) error {
	if row.Refusal == nil {
		return fmt.Errorf("transcript row %d names no refused attachments", row.ID)
	}
	var req struct{ Items []codex.Item }
	if err := json.Unmarshal(r.lastRequest, &req); err != nil {
		return err
	}
	if len(req.Items) < len(r.tail) {
		return fmt.Errorf("refused attachments: request shorter than tail at %d", row.ID)
	}
	r.keepStripped(*row.Refusal, req.Items)
	return nil
}

func (r *replay) keepMissing() {
	if r.Tools.Missing == nil {
		return
	}
	now := r.toolSpecs()
	r.Tools.Harness = slices.Clip(r.Tools.Harness)
	for _, spec := range r.head.Tools {
		if !slices.ContainsFunc(now, func(t codex.ToolSpec) bool { return t.Name == spec.Name }) {
			r.Tools.Harness = append(r.Tools.Harness, HarnessTool{ToolSpec: spec, Run: r.Tools.Missing})
		}
	}
}

func (r *replay) bind(data json.RawMessage) error {
	var h sessionHeader
	if err := json.Unmarshal(data, &h); err != nil {
		return err
	}
	if h.Role != r.Role {
		return fmt.Errorf("transcript role %q differs from session role %q", h.Role, r.Role)
	}
	r.head.RunID = h.RunID
	r.started = h.Started
	if r.Role == "assistant" || r.Role == "reviewer" {
		var err error
		r.builtins, err = r.Tools.forRole(r.Role)
		if err != nil {
			return err
		}
		r.keepMissing()
		r.head.Tools = r.toolSpecs()
		if r.Contract != "" {
			r.head.Instructions = r.instructions()
		}
		return nil
	}
	callbacks := r.Tools.Harness
	r.Tools.Harness = nil
	var err error
	r.builtins, err = r.Tools.forRole(r.Role)
	if err != nil {
		return err
	}
	for _, spec := range r.head.Tools {
		if slices.ContainsFunc(r.builtins, func(t tool) bool { return t.name == spec.Name }) {
			continue
		}
		i := slices.IndexFunc(callbacks, func(h HarnessTool) bool { return h.Name == spec.Name && h.Run != nil })
		if i >= 0 {
			r.Tools.Harness = append(r.Tools.Harness, HarnessTool{ToolSpec: spec, Run: callbacks[i].Run})
		}
	}
	return nil
}

func destination(resp codex.Response) codex.Destination {
	return codex.Destination{Provider: resp.Provider, Model: resp.Model, Account: resp.Account}
}

func (r *replay) beginResponse(row transcriptRow) error {
	var resp codex.Response
	if err := json.Unmarshal(row.Exchange, &resp); err != nil {
		return err
	}
	r.priorUsage.observe(resp, row.Error != "")
	if row.Memo {
		return nil
	}
	r.external = ""
	r.response = resp
	r.cutReason = ""
	if row.Error != "" {
		return nil
	}
	r.remaining = r.response.Items
	r.acceptResponse(r.response)
	r.prepared = false
	r.idle++
	for i, item := range r.remaining {
		switch item.Kind {
		case "reasoning":
			r.remaining[i].ReasoningAccount = row.ReasoningAccounts[i]
		case "function_call":
			r.calls = append(r.calls, item)
			r.idle = 0
		}
	}
	if r.Role == "assistant" {
		r.waiting = len(r.calls) == 0
		r.idle = 0
	} else {
		r.nudge = r.idle > 0 && r.idle < noProgressLimit
	}
	return nil
}

func (r *replay) readItem(row transcriptRow) error {
	var item codex.Item
	if err := json.Unmarshal(row.Item, &item); err != nil {
		return err
	}
	switch row.Source {
	case "memory":
		r.requestTail = 0
		return r.installMemory(item, row.Segment)
	case "agent_call":
		r.external = ""
		r.calls = append(r.calls, item)
		r.idle = 0
	case "model":
		if len(r.remaining) == 0 {
			return nil // Items from a failed provider exchange are archived only.
		}
		item, r.remaining = r.remaining[0], r.remaining[1:]
		r.publishText(row.ID, item)
	case "agent_words":
		r.publishText(row.ID, item)
	case "tool_output":
		if err := r.readOutput(row, &item); err != nil {
			return err
		}
	case "harness":
		item = r.readHarness(row, item)
	case "human":
		if r.Role == "assistant" {
			r.record(Event{Human: &Message{Seq: row.Seq, Text: item.Text}, NewTurn: r.waiting})
		}
		r.waiting = false
	default:
		return fmt.Errorf("unknown transcript source %q", row.Source)
	}
	r.appendTail(row.ID, item, row.Instruction)
	return nil
}

func (r *replay) readHarness(row transcriptRow, item codex.Item) codex.Item {
	if isCompletion(row.Work) {
		item = backgroundExcerpt(row.ID, item)
	}
	if row.ReviewTurn != "" {
		r.trackReviewPatch(row.ID, row.ReviewTurn, row.ReviewPatchBytes)
		r.restoreReviewTurn(row.ReviewTurn, row.ID, item.Text)
	}
	r.log.lastNotice = max(r.log.lastNotice, row.Seq)
	r.nudge = false
	if row.Seq != 0 || row.Holds {
		r.waiting = false // A word that came with it did not begin the turn.
	}
	if len(item.Images) > 0 && len(r.images) > 0 {
		r.images = r.images[1:]
	}
	return item
}

func (r *replay) restoreReviewTurn(turn string, id int, evidence string) {
	// A different piece may have been reviewed before this report was saved.
	r.lastReviewTurn, r.reviewStart = turn, id
	r.idle = 0
	if turn == r.ReviewTurn {
		r.replayedReview = nil
		// Rerunning gate checks during recovery can change durations and tails.
		// Preserve exactly the evidence delivered to the pending reviewer.
		r.ReviewPrompt = evidence
	}
}

func (r *replay) readOutput(row transcriptRow, item *codex.Item) error {
	i := slices.IndexFunc(r.calls, func(c codex.Item) bool { return c.CallID == item.CallID })
	if i < 0 {
		return fmt.Errorf("output without call %q", item.CallID)
	}
	call := r.calls[i]
	item.Name = call.Name
	if row.Error != "" {
		r.cutReason = row.Error
	} else if row.Cut && r.cutReason == "" {
		r.cutReason = strings.TrimPrefix(item.Output, "error: ")
	}
	if item.Output == "ok" {
		if _, err := r.recoverReview(call); err != nil {
			return err
		}
	}
	*item = withUsage(*item, row.Usage)
	r.calls = slices.Delete(r.calls, i, i+1)
	if row.Image != nil {
		r.images = append(r.images, *row.Image)
	}
	return nil
}

// Revalidate only the report belonging to the requested turn. Other report
// calls in this transcript were made against different assigned findings.
func (r *replay) recoverReview(call codex.Item) (bool, error) {
	if r.replayedReview != nil || r.ReviewTurn == "" || r.lastReviewTurn != r.ReviewTurn || call.Name != "report" {
		return false, nil
	}
	// Calls run in order. A report is safe to replay only if all earlier
	// calls returned, even if recovery itself stopped between output rows.
	if r.cutReason != "" || call.CallID != r.calls[0].CallID {
		return false, nil
	}
	args, err := r.builtinArgs(call)
	if err != nil {
		return false, err
	}
	report, err := args.report(r.Tools)
	if err != nil {
		return false, err
	}
	r.replayedReview = report
	return true, nil
}

// Record later calls before the session closes so the console need not
// wait for a restart to distinguish skipped commands from lost results.
func (s *conversation) skipCalls(items []codex.Item, cause error) error {
	for _, call := range items {
		if call.Kind == "function_call" {
			s.log.add("tool_output", skippedCall(call, cause.Error()), nil)
		}
	}
	return cause
}

func skippedCall(call codex.Item, cause string) codex.Item {
	return codex.Item{Kind: "function_call_output", Name: call.Name, CallID: call.CallID,
		Output: "error: " + lang.Say("앞선 호출이 중단되어 실행하지 못함 · %s", cause)}
}

func (r *replay) finish() {
	// The replacement worker cannot recover jobs still pending in the previous worker.
	for bg, fact := range r.background {
		fact.Item = len(r.log.ends)
		item := message(lang.Say("백그라운드 명령 %d의 결과를 기록하기 전에 세션이 끊겼습니다.", bg))
		r.log.writeEntry(entry[any]{Source: "status", Item: item, Work: &fact, Cut: true})
		delete(r.background, bg)
	}
	for _, item := range r.remaining {
		r.appendItem("model", item)
		r.publishText(r.ids[len(r.ids)-1], item)
	}
	for _, call := range r.calls {
		out, cut, failed := r.missingOutput(call)
		if cut && r.Role == "assistant" {
			// What the conversation knew of this call ended with the last process.
			i := slices.IndexFunc(r.tail, func(item codex.Item) bool { return item.Kind == "function_call" && item.CallID == call.CallID })
			r.record(Event{Item: &call, Offset: r.log.start(r.ids[i])})
		}
		id := r.log.writeEntry(entry[any]{Source: "tool_output", Item: out, Cut: cut})
		r.appendTail(id, out, "")
		r.record(Event{Item: &out, Offset: r.log.start(id), Interrupted: true, ToolFailed: failed})
	}
	r.appendImages()
	if r.nudge {
		r.appendItem("harness", message(continuePrompt()))
	}
}

// Only the first pending call could have run before interruption.
func (r *replay) missingOutput(call codex.Item) (codex.Item, bool, bool) {
	if r.cutReason != "" {
		return skippedCall(call, r.cutReason), false, true
	}
	out := codex.Item{Kind: "function_call_output", Name: call.Name, CallID: call.CallID}
	if r.response.Status == "completed" && !codex.IsCLI(r.response.Provider) {
		if ok, err := r.recoverReview(call); ok {
			out.Output = "ok"
			return out, false, false
		} else if err != nil {
			out.Output = "error: " + err.Error()
			return out, false, true
		}
	}
	r.cutReason = lang.Say("하네스가 다시 시작되어 이 호출의 결과를 알 수 없다. 필요하면 다시 부른다.")
	out.Output = "error: " + r.cutReason
	return out, true, true
}

func (s *conversation) setWindow(size int) {
	if s.window != size {
		s.log.add("window", size, nil)
		s.window = size
	}
}

func (r *replay) readHead(row transcriptRow) error {
	var item codex.Item
	if err := json.Unmarshal(row.Item, &item); err != nil {
		return err
	}
	if row.Source == "task_brief" {
		r.taskBrief = item.Text
		return nil
	}
	r.head.Items = append(r.head.Items, item)
	return nil
}
