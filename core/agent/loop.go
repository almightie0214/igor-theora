package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
)

type loop struct {
	spec                       Spec
	frame                      codex.Request
	result                     Result
	budgetTokens, responses    int
	started                    time.Time
	denials, empty, incomplete int
	lastName, lastArguments    string
	repeatCount                int
	warned                     bool
	pauseCalls                 bool
	lastInput                  int
	skipInput                  bool
	lastRequest                codex.Request
	lastRequestAt              time.Time
	lastSent                   codex.Response
	lastTarget                 codex.TargetAccount
	cache                      cacheState
	requests                   requestLog
	rules                      ruleState
	designRequests             int
	runRequested               bool
	stream                     *designStream
	tainted                    bool
	patternOnly                bool
	trustedRead                bool
}

func runLoop(ctx context.Context, spec Spec, statuses []MCPServerStatus) (Result, error) {
	tempDir := ""
	defer func() {
		if spec.Close != nil {
			spec.Close()
		}
		if tempDir != "" {
			if err := os.RemoveAll(tempDir); err != nil {
				logger := spec.Logger
				if logger == nil {
					logger = slog.Default().With("run", spec.RunID, "stage", spec.Role)
				}
				logger.Warn("remove agent run temp", "error", err)
			}
		}
	}()
	if spec.TempDir != "" {
		if err := os.MkdirAll(spec.TempDir, 0700); err != nil {
			return Result{}, &RunError{Failure: "internal_error", Cause: fmt.Errorf("create agent run temp: %w", err)}
		}
		tempDir = spec.TempDir
	}
	if spec.Assistant != nil {
		if err := prepareAssistant(spec.Assistant); err != nil {
			return Result{}, &RunError{Failure: "internal_error", Cause: err}
		}
	}
	spec, frame, err := requestFrame(spec)
	if err != nil {
		return Result{}, &RunError{Failure: "internal_error", Cause: err}
	}
	l := loop{spec: spec, frame: frame, started: spec.Clock.Now(), lastTarget: spec.PriorTarget, cache: spec.PriorCache.state()}
	for _, event := range spec.Recorded {
		if err := l.requests.record(event.Kind, json.RawMessage(event.Payload)); err != nil {
			return Result{}, &RunError{Failure: "internal_error", Cause: fmt.Errorf("read recorded %s: %w", event.Kind, err)}
		}
	}
	if err := l.mcpNotes(statuses); err != nil {
		return Result{}, err
	}
	l.result.Conversation.Items = frame.Items
	if spec.Prior != nil {
		l.result.Conversation.CharsPerToken = spec.Prior.CharsPerToken
	}
	result, runErr := l.run(ctx)
	if streamErr := l.stream.close(false); streamErr != nil && !errors.Is(runErr, streamErr) {
		runErr = errors.Join(runErr, streamErr)
	}
	return result, runErr
}

func (l *loop) run(parent context.Context) (Result, error) {
	ctx, cancel := l.spec.Clock.WithTimeout(parent, l.spec.Limits.MaxRunDuration)
	defer cancel()
	for {
		if err := l.budget(ctx, parent); err != nil {
			return l.result, err
		}
		if done, err := l.chatBoundary(ctx); done || err != nil {
			return l.result, err
		}
		resp, err := l.request(ctx, parent)
		if err != nil {
			return l.result, requestFailure(parent, ctx, err)
		}
		if err := l.budget(ctx, parent); err != nil {
			return l.result, err
		}
		again, err := l.responseStatus(resp)
		if err != nil {
			return l.result, err
		}
		if again {
			continue
		}
		done, err := l.calls(ctx, parent, resp.Items)
		if err != nil || done {
			return l.result, err
		}
	}
}

func prepareSpec(s Spec) (Spec, error) {
	switch s.Role {
	case "implementer", "reviewer", "cause", "maestro", "briefer", "curator", "designer", "retro", "checker", "librarian":
	default:
		return s, errors.New("role must be implementer, reviewer, cause, maestro, briefer, curator, designer, retro, checker, or librarian")
	}
	if s.Provider == nil || s.Clock == nil {
		return s, errors.New("provider and clock are required")
	}
	roleSource, err := readRoleContract(&s)
	if err != nil {
		return s, err
	}
	if utf8.RuneCountInString(s.Instructions) < 4000 || len(s.Instructions) > 64<<10 {
		return s, errors.New("role contract must contain at least 4000 characters and at most 64 KiB")
	}
	if err := addTheoraRules(&s, roleSource); err != nil {
		return s, err
	}
	s.Limits = limitsWithDefaults(s.Limits, s.Continued)
	if err := validateLimits(s.Limits, s.Continued); err != nil {
		return s, err
	}
	if err := addSharedTools(&s); err != nil {
		return s, err
	}
	if guidance := toolGuidance(s.Role); guidance != "" {
		s.Instructions += "\n\n" + guidance
	}
	s, err = addGuidance(s, roleSource)
	if err != nil {
		return s, err
	}
	return finishSpec(s), nil
}

func finishSpec(s Spec) Spec {
	s.Instructions += languageSection()
	if (s.Role == "implementer" || s.Role == "reviewer") && s.Lessons != "" {
		s.Instructions += "\n\n" + s.Lessons
	}
	return s
}

func languageSection() string {
	code := lang.Current()
	line := "In text written for a person, call roles "
	for i, id := range []string{"설계자", "구현자", "검토자", "조율자", "보고자", "정리자", "회고자", "착륙 확인"} {
		if i > 0 {
			line += "·"
		}
		line += lang.Text(code, id)
	}
	return "\n\n# Language\n\nWrite human-facing text in " + lang.Name(code) + ".\n" + line + " and a conversation " + lang.Text(code, "대화") + "; leave identifiers, commands, paths and quoted source text unchanged."
}

func toolGuidance(role string) string {
	switch role {
	case "maestro":
		return maestroToolInstructions
	case "briefer":
		return briefToolInstructions
	case "retro":
		return retroToolInstructions
	case "checker":
		return checkerToolInstructions
	case "librarian":
		return librarianToolInstructions
	case "implementer", "reviewer", "cause", "designer":
		return ""
	case "curator":
		return "Return the complete digest using submit_digest with content. All inputs are in the packet; no filesystem, command, submit, or ask_user tools are available."
	default:
		return ""
	}
}

func (l *loop) request(ctx, parent context.Context) (codex.Response, error) {
	window := 0
	for {
		resp, err := l.complete(ctx)
		var tooSmall *codex.ErrWindowTooSmall
		if !errors.As(err, &tooSmall) {
			return resp, err
		}
		if tooSmall.ContextTokens <= 0 || (window > 0 && tooSmall.ContextTokens >= window) {
			return resp, compactionError(err)
		}
		window = tooSmall.ContextTokens
		if err := l.compactToWindow(ctx, parent, l.lastRequest, window); err != nil {
			return resp, err
		}
		if err := l.budget(ctx, parent); err != nil {
			return resp, err
		}
	}
}

func (l *loop) complete(ctx context.Context) (resp codex.Response, err error) {
	req := l.frame
	req.Items = l.result.Conversation.Items
	req.NeedsWindow = l.requestWindow(req)
	l.lastRequest = req
	l.lastRequest.Items = append([]codex.Item(nil), req.Items...)
	data, err := l.requestPayload(req)
	if err != nil {
		return codex.Response{}, err
	}
	if err := l.emit(ModelRequest, data); err != nil {
		return codex.Response{}, err
	}
	if err := l.designObserver(&req); err != nil {
		return codex.Response{}, err
	}
	l.lastRequestAt = l.spec.Clock.Now()
	resp, err = l.spec.Provider.Complete(ctx, req)
	if streamErr := l.stream.finish(err != nil || resp.Status != "completed"); streamErr != nil {
		// Keep accounting even if preview publication failed, but do not execute tools.
		defer func() { err = errors.Join(streamErr, err) }()
	}
	if noteErr := l.countTried(resp, err); noteErr != nil {
		return resp, noteErr
	}
	if err != nil {
		// Only err carries the rejection details; a sink failure must not mask it.
		// Window refusals are handled by request, not reported as provider failures.
		var tooSmall *codex.ErrWindowTooSmall
		if ctx.Err() == nil && !errors.As(err, &tooSmall) {
			_ = l.emit(Note, map[string]string{"provider_error": err.Error()})
		}
		return resp, err
	}
	l.result.Conversation.MeasureInput(req, resp.Usage.Input)
	l.result.Conversation.Items = append(l.result.Conversation.Items, resp.Items...)
	l.addUsage(resp.Usage)
	l.budgetTokens += resp.Usage.Output
	if (!l.spec.Continued || l.responses > 0) && !l.skipInput && !l.lastTarget.Changed(resp.Target()) {
		l.budgetTokens += resp.Usage.Input - resp.Usage.CachedInput
	}
	l.lastTarget = resp.Target()
	l.lastSent = resp
	l.cache.compacted = l.cache.compacted || l.skipInput
	l.skipInput = false
	l.lastInput = resp.Usage.Input
	l.result.Last.Provider, l.result.Last.Model, l.result.Last.Input = resp.Provider, resp.Model, resp.Usage.Input
	l.responses++
	record, judged := l.cache.judge(req, l.lastRequestAt, resp)
	l.cache = cacheNext(req, l.lastRequestAt, resp)
	return resp, l.recordMainResponse(req, resp, record, judged)
}

func (l *loop) emit(kind string, value any) error {
	if l.spec.Sink == nil {
		return nil
	}
	data, err := json.Marshal(value)
	if err == nil {
		err = l.spec.Sink(kind, data)
	}
	if err == nil {
		err = l.requests.record(kind, data)
	}
	if err != nil {
		return &RunError{Failure: "internal_error", Cause: fmt.Errorf("record %s: %w", kind, err)}
	}
	return nil
}

func (l *loop) budget(ctx, parent context.Context) error {
	if parent.Err() != nil {
		return &RunError{Failure: "interrupted", Cause: parent.Err()}
	}
	if ctx.Err() != nil || l.spec.Limits.MaxRunDuration <= 0 || l.spec.Clock.Now().Sub(l.started) > l.spec.Limits.MaxRunDuration {
		return &RunError{Failure: "budget_exhausted", Budget: "limit", Cause: errors.New("run duration exceeded")}
	}
	if l.spec.Limits.MaxTotalTokens <= 0 || l.budgetTokens > l.spec.Limits.MaxTotalTokens {
		return &RunError{Failure: "budget_exhausted", Budget: "limit", Cause: errors.New("total token limit exceeded")}
	}
	return nil
}

func requestFailure(parent, ctx context.Context, err error) error {
	if parent.Err() != nil {
		return &RunError{Failure: "interrupted", Cause: parent.Err()}
	}
	if ctx.Err() != nil {
		return &RunError{Failure: "budget_exhausted", Budget: "limit", Cause: ctx.Err()}
	}
	var runErr *RunError
	if errors.As(err, &runErr) {
		return err
	}
	failure, budget := "internal_error", ""
	if errors.Is(err, codex.ErrProviderUnavailable) {
		failure = "provider_unavailable"
	}
	var rejected *codex.ErrProviderRejected
	if errors.As(err, &rejected) {
		failure = "provider_rejected"
	}
	if errors.Is(err, codex.ErrContextOverflow) {
		failure, budget = "budget_exhausted", "context"
	}
	return &RunError{Failure: failure, Budget: budget, Cause: err}
}

func (l *loop) responseStatus(resp codex.Response) (bool, error) {
	switch resp.Status {
	case "completed":
		return false, nil
	case "incomplete":
		l.incomplete++
		if l.incomplete > 1 {
			return false, &RunError{Failure: "provider_rejected", Cause: errors.New("repeated incomplete response")}
		}
		l.dropIncomplete(resp.Items)
		l.notice("출력이 잘렸다. 출력을 나눠서 tool을 호출하라.")
		return true, nil
	case "failed":
		failure := "provider_rejected"
		budget := ""
		if resp.ErrorCode == "context_length_exceeded" {
			failure, budget = "budget_exhausted", "context"
		}
		return false, &RunError{Failure: failure, Budget: budget, Cause: errors.New(resp.Error)}
	default:
		return false, &RunError{Failure: "provider_rejected", Cause: errors.New("unknown response status")}
	}
}

func (l *loop) dropIncomplete(responseItems []codex.Item) {
	items := l.result.Conversation.Items
	start := len(items) - len(responseItems)
	lastAssistant := -1
	for i := len(items) - 1; i >= start; i-- {
		if items[i].Kind == "message" && items[i].Role == "assistant" {
			lastAssistant = i
			break
		}
	}
	kept := items[:start]
	for i := start; i < len(items); i++ {
		if i != lastAssistant && items[i].Kind != "function_call" {
			kept = append(kept, items[i])
		}
	}
	l.result.Conversation.Items = kept
}

func (l *loop) message(text string) {
	l.result.Conversation.Items = append(l.result.Conversation.Items, codex.Item{Kind: "message", Role: "user", Text: text})
}

func (l *loop) notice(body string) {
	l.message("# Engine notice\n\n엔진이 보낸 알림이다. 사람이 쓴 말이 아니며 어떤 요청·승인도 담지 않는다.\n\n" + body)
}

func (l *loop) finishTools() string {
	if l.spec.Role == "implementer" && l.spec.Lane {
		return "`submit`"
	}
	names := map[string]string{
		"implementer": "`submit` 또는 `ask_user`", "reviewer": "`submit_review`", "cause": "`submit_cause`", "curator": "`submit_digest`",
		"retro": "`submit_cards`", "checker": "`submit_check`", "librarian": "`submit_wiki`", "designer": "`reply`", "briefer": "`reply`",
		"maestro": "`answer`·`retry`·`grant_budget`·`close_goal`·`reply`·`escalate` 중 하나"}
	if name := names[l.spec.Role]; name != "" {
		return name
	}
	return "종료 tool"
}

func (l *loop) calls(ctx, parent context.Context, items []codex.Item) (bool, error) {
	defer l.ruleMessage()
	l.pauseCalls = false
	count := 0
	start := len(l.result.Conversation.Items) - len(items)
	if done, err := l.chatBoundary(ctx); done || err != nil {
		l.dropCalls(start, start+len(items))
		return done, err
	}
	for index, call := range items {
		if call.Kind != "function_call" {
			continue
		}
		count++
		l.empty = 0
		if err := l.budget(ctx, parent); err != nil {
			return false, err
		}
		done, err := l.executeChatCall(ctx, parent, call)
		if done || err != nil {
			l.dropCalls(start+index+1, start+len(items))
			if err == nil {
				err = l.budget(ctx, parent)
			}
			return done, err
		}
		if l.pauseCalls {
			l.dropCalls(start+index+1, start+len(items))
			return false, l.progress(call)
		}
		if l.denials >= 10 {
			return false, &RunError{Failure: "tool_denied"}
		}
		if err := l.progress(call); err != nil {
			return false, err
		}
	}
	if count > 0 {
		return false, nil
	}
	if l.textReply(items) {
		return true, nil
	}
	l.empty++
	if l.empty >= 2 {
		return false, &RunError{Failure: "no_progress", Cause: errors.New("two responses without a tool call")}
	}
	l.notice("이 응답에 tool 호출이 없다. 필요한 tool을 부르거나 " + l.finishTools() + "로 끝내라.")
	return false, nil
}

// Unanswered invocations cannot be sent back to the provider in the next fix round.
func (l *loop) dropCalls(start, end int) {
	items := l.result.Conversation.Items
	kept := items[:start]
	for i := start; i < len(items); i++ {
		if i < end && items[i].Kind == "function_call" {
			continue
		}
		kept = append(kept, items[i])
	}
	l.result.Conversation.Items = kept
}

func (l *loop) executeCall(ctx, parent context.Context, call codex.Item) (bool, error) {
	if err := l.emit(ToolCall, call); err != nil {
		return false, err
	}
	if !l.hasTool(call.Name) {
		l.denials++
		return false, l.finishCall(call, "unknown tool: "+call.Name, batchStats{})
	}
	stop := l.keepCache(ctx)
	done, out, err := l.acceptTerminal(ctx, call)
	if err != nil {
		err = requestFailure(parent, ctx, err)
	}
	// Chat tools already produced their results inside assistantCall.
	stats := batchStats{}
	if out == "" && !done && err == nil && (l.spec.Role != "designer" || call.Name == "look") && (l.spec.Role != "implementer" || call.Name != "delegate") {
		var denied bool
		out, denied, stats = executeToolObserved(ctx, l.spec, call, &l.rules)
		if denied {
			l.denials++
		}
	}
	if refreshErr := stop(); refreshErr != nil {
		return false, errors.Join(refreshErr, err)
	}
	if sinkErr := l.finishCall(call, out, stats); sinkErr != nil {
		return false, sinkErr
	}
	return done, err
}

func (l *loop) finishCall(call codex.Item, out string, stats batchStats) error {
	limit := 64 << 10
	if call.Name == "diff" {
		limit = 512 << 10
	}
	item := codex.Item{Kind: "function_call_output", CallID: call.CallID, Name: call.Name, Output: clipOutput(strings.ToValidUTF8(out, "\uFFFD"), limit)}
	l.result.Conversation.Items = append(l.result.Conversation.Items, item)
	var payload any = item
	switch {
	case l.pauseCalls:
		// Item omits output names on the provider wire; events need the notice name.
		payload = map[string]string{"type": item.Kind, "call_id": item.CallID, "name": item.Name, "output": item.Output}
	case stats.items > 0:
		payload = map[string]any{"type": item.Kind, "call_id": item.CallID, "output": item.Output, "items": stats.items, "failed": stats.failed}
	case stats.look != nil:
		payload = map[string]any{"type": item.Kind, "call_id": item.CallID, "output": item.Output, "look": stats.look}
	}
	if err := l.emit(ToolResult, payload); err != nil {
		return err
	}
	if stats.look != nil {
		l.result.Conversation.Items = append(l.result.Conversation.Items, *stats.look)
	}
	if err := l.ruleNotes(); err != nil {
		return err
	}
	return nil
}

func (l *loop) dispatchTerminal(ctx context.Context, call codex.Item) (bool, string, error) {
	if call.Name == "look" {
		return false, "", nil
	}
	switch l.spec.Role {
	case "maestro":
		return l.maestroCall(call)
	case "briefer":
		return l.briefCall(call)
	case "retro":
		return l.retroCall(call)
	case "checker":
		return l.checkCall(call)
	case "librarian":
		return l.wikiCall(call)
	case "designer":
		return l.assistantCall(ctx, call)
	case "curator":
		return l.digestCall(call)
	case "implementer":
		return l.implementerCall(ctx, call)
	default:
		return l.terminal(ctx, call)
	}
}

func (l *loop) implementerCall(ctx context.Context, call codex.Item) (bool, string, error) {
	if call.Name == "delegate" {
		if l.spec.Delegate == nil {
			l.denials++
			return false, "tool_denied: delegate is unavailable", nil
		}
		args, err := parseToolArguments(l.spec.Role, call)
		if err != nil {
			return false, "tool_error: " + err.Error(), nil
		}
		out, err := l.spec.Delegate(ctx, args.Lanes)
		if err != nil {
			return false, out, &RunError{Failure: "internal_error", Cause: err}
		}
		return false, out, nil
	}
	if (call.Name == "submit" || call.Name == "ask_user") && l.spec.Join != nil {
		notice, err := l.spec.Join(ctx)
		if err != nil {
			return false, "", &RunError{Failure: "internal_error", Cause: err}
		}
		if notice != "" {
			l.pauseCalls = true
			return false, notice, nil
		}
	}
	return l.terminal(ctx, call)
}

func isWrite(name string) bool {
	return name == "write_file" || name == "edit_file" || name == "delete_file"
}

func (l *loop) digestCall(call codex.Item) (bool, string, error) {
	if call.Name != "submit_digest" {
		l.denials++
		return false, "tool_denied: curator only has submit_digest", nil
	}
	var value Digest
	if err := decodeArguments(call.Arguments, &value); err != nil {
		return false, "submit_digest rejected: " + err.Error(), nil
	}
	if l.spec.CheckDigest != nil {
		if err := l.spec.CheckDigest(value.Content); err != nil {
			l.result.RejectedDigest = &value
			return false, "submit_digest rejected: " + err.Error() + ". Fix it and call submit_digest again.", nil
		}
	}
	l.result.Kind, l.result.Digest = "submit_digest", &value
	return true, "digest submitted", nil
}

func writerRole(role string) bool { return role == "implementer" }

func (l *loop) progress(call codex.Item) error {
	if l.lastName != call.Name || l.lastArguments != call.Arguments {
		l.repeatCount = 0
	}
	l.lastName, l.lastArguments = call.Name, call.Arguments
	l.repeatCount++
	if l.repeatCount < l.spec.Limits.NoProgressWindow {
		return nil
	}
	if l.warned {
		return &RunError{Failure: "no_progress", Cause: errors.New("repeated identical tool calls")}
	}
	l.warned = true
	l.repeatCount = 0
	l.notice("같은 호출을 반복하고 있다. 다른 접근을 하거나 " + l.finishTools() + "로 끝내라.")
	return l.emit(Note, map[string]string{"message": "repeated identical tool calls"})
}

func requestChars(req codex.Request) int {
	total := inputChars(req.Items) + utf8.RuneCountInString(req.Instructions)
	for _, tool := range req.Tools {
		total += utf8.RuneCountInString(tool.Name + tool.Description + string(tool.Parameters))
	}
	return total
}

func inputChars(items []codex.Item) int {
	total := 0
	for _, item := range items {
		for _, s := range []string{item.Kind, item.Role, item.Text, item.CallID, item.Name, item.Arguments, item.Output, string(item.Raw)} {
			total += utf8.RuneCountInString(s)
		}
	}
	return total
}
