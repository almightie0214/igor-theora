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
)

type loop struct {
	spec                       Spec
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
	lastTarget                 codex.TargetAccount
	requests                   requestLog
	rules                      ruleState
	designRequests             int
	runRequested               bool
	stream                     *designStream
}

// Run retains the full conversation in Result, including on failure.
func Run(ctx context.Context, spec Spec) (Result, error) {
	if spec.TempDir != "" {
		if err := os.MkdirAll(spec.TempDir, 0700); err != nil {
			return Result{}, &RunError{Failure: "internal_error", Cause: fmt.Errorf("create agent run temp: %w", err)}
		}
		defer func() {
			if err := os.RemoveAll(spec.TempDir); err != nil {
				logger := spec.Logger
				if logger == nil {
					logger = slog.Default().With("run", spec.RunID, "stage", spec.Role)
				}
				logger.Warn("remove agent run temp", "error", err)
			}
		}()
	}
	spec, err := prepareSpec(spec)
	if err != nil {
		return Result{}, &RunError{Failure: "internal_error", Cause: err}
	}
	l := loop{spec: spec, started: spec.Clock.Now(), lastTarget: spec.PriorTarget}
	l.result.Conversation.Items = []codex.Item{{Kind: "message", Role: "user", Text: spec.Packet, Images: spec.Images}}
	if spec.Prior != nil {
		l.result.Conversation.Items = append([]codex.Item(nil), spec.Prior.Items...)
	}
	if spec.RoundMessage != "" {
		l.result.Conversation.Items = append(l.result.Conversation.Items, codex.Item{Kind: "message", Role: "user", Text: spec.RoundMessage, Images: spec.RoundImages})
	}
	result, runErr := l.run(ctx)
	if streamErr := l.stream.close(); streamErr != nil && !errors.Is(runErr, streamErr) {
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
		if err := l.compactIfNeeded(ctx); err != nil {
			return l.result, requestFailure(parent, ctx, err)
		}
		if err := l.budget(ctx, parent); err != nil {
			return l.result, err
		}
		items, err := elideInput(l.result.Conversation.Items, l.spec.Limits.MaxInputChars)
		if err != nil {
			return l.result, err
		}
		l.result.Conversation.Items = items
		if done, err := l.chatBoundary(ctx); done || err != nil {
			return l.result, err
		}
		resp, err := l.complete(ctx)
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
	case "implementer", "reviewer", "maestro", "briefer", "curator", "designer", "retro":
	default:
		return s, errors.New("role must be implementer, reviewer, maestro, briefer, curator, designer, or retro")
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
	guidance := toolGuidance(s.Role)
	if s.Consult {
		guidance = consultToolInstructions
	}
	s.Instructions += "\n\n" + guidance
	s, err = addGuidance(s, roleSource)
	if err != nil {
		return s, err
	}
	if s.Role == "implementer" && s.Lessons != "" {
		s.Instructions += "\n\n" + s.Lessons
	}
	return s, nil
}

func toolGuidance(role string) string {
	switch role {
	case "maestro":
		return maestroToolInstructions
	case "briefer":
		return briefToolInstructions
	case "retro":
		return retroToolInstructions
	case "designer":
		return designerToolInstructions
	case "curator":
		return "Return the complete digest using submit_digest with content. All inputs are in the packet; no filesystem, command, submit, or ask_user tools are available."
	default:
		return toolInstructions
	}
}

// Continued runs receive remaining token and duration limits from the engine;
// a zero remaining limit must not be replaced with a fresh budget.
func limitsWithDefaults(l Limits, continued bool) Limits {
	if l.MaxTotalTokens == 0 && !continued {
		l.MaxTotalTokens = 1000000
	}
	if l.MaxRunDuration == 0 && !continued {
		l.MaxRunDuration = 2 * time.Hour
	}
	if l.MaxInputChars == 0 {
		l.MaxInputChars = 400000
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
	if (l.MaxTotalTokens < 1 && !continued) || l.MaxInputChars < 1 || l.NoProgressWindow < 1 {
		return errors.New("token, input, and progress limits must be positive")
	}
	if (l.MaxRunDuration < 0 && !continued) || l.RunTimeout < 0 {
		return errors.New("run durations must be positive")
	}
	return nil
}

func (l *loop) complete(ctx context.Context) (resp codex.Response, err error) {
	req := codex.Request{Provider: l.spec.ProviderName, Model: l.spec.Model, Effort: l.spec.Effort, ServiceTier: l.spec.ServiceTier, Fallback: l.spec.Fallback,
		Instructions: l.spec.Instructions, RunID: l.spec.RunID, CacheKey: l.spec.CacheKey, Items: l.result.Conversation.Items, Tools: specTools(l.spec)}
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
	resp, err = l.spec.Provider.Complete(ctx, req)
	if streamErr := l.stream.finish(err != nil || resp.Status != "completed"); streamErr != nil {
		// Preserve accounting and response records, but fail before any tools run.
		defer func() { err = errors.Join(streamErr, err) }()
	}
	if noteErr := l.countTried(resp, err); noteErr != nil {
		return resp, noteErr
	}
	if err != nil {
		// The rejection status and scrubbed body live only in err; keep them
		// in the run's events. A sink failure must not mask the provider error.
		if ctx.Err() == nil {
			_ = l.emit(Note, map[string]string{"provider_error": err.Error()})
		}
		return resp, err
	}
	l.result.Conversation.Items = append(l.result.Conversation.Items, resp.Items...)
	l.addUsage(resp.Usage)
	l.budgetTokens += resp.Usage.Output
	if (!l.spec.Continued || l.responses > 0) && !l.skipInput && !l.lastTarget.Changed(resp.Target()) {
		l.budgetTokens += resp.Usage.Input - resp.Usage.CachedInput
	}
	l.lastTarget = resp.Target()
	l.skipInput = false
	l.lastInput = resp.Usage.Input
	l.result.Last.Provider, l.result.Last.Model, l.result.Last.Input = resp.Provider, resp.Model, resp.Usage.Input
	l.responses++
	return resp, l.emit(ModelResponse, resp)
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
		l.message("출력을 나눠서 tool을 호출하라")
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
		// A tool call breaks the empty-response streak.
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
	l.empty++
	if l.empty >= 2 {
		return false, &RunError{Failure: "no_progress", Cause: errors.New("two responses without a tool call")}
	}
	l.message("submit 또는 tool을 호출하라")
	return false, nil
}

// Unexecuted calls remain in the raw response event, but cannot be sent back
// to the provider as unanswered invocations in the next fix round.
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
	done, out, err := l.acceptTerminal(call)
	// An empty draft-save result is still an executed action, not a file tool.
	if out == "" && !done && err == nil && !(l.spec.Role == "designer" && call.Name == "save_draft") {
		var denied bool
		out, denied = executeToolObserved(ctx, l.spec, call, &l.rules)
		if denied {
			l.denials++
		}
	}
	if sinkErr := l.finishCall(call, out); sinkErr != nil {
		return false, sinkErr
	}
	return done, err
}

// finishCall records the tool result before its rule notes and advice.
func (l *loop) finishCall(call codex.Item, out string) error {
	limit := 64 << 10
	if call.Name == "diff" {
		limit = 512 << 10
	}
	item := codex.Item{Kind: "function_call_output", CallID: call.CallID, Name: call.Name, Output: clipOutput(out, limit)}
	l.result.Conversation.Items = append(l.result.Conversation.Items, item)
	var payload any = item
	if l.pauseCalls {
		// Item omits output names on the provider wire; retain the notice name in events.
		payload = map[string]string{"type": item.Kind, "call_id": item.CallID, "name": item.Name, "output": item.Output}
	}
	if err := l.emit(ToolResult, payload); err != nil {
		return err
	}
	if err := l.ruleNotes(); err != nil {
		return err
	}
	return nil
}

// acceptTerminal loads skills or dispatches the role's terminal action.
func (l *loop) acceptTerminal(call codex.Item) (bool, string, error) {
	if call.Name == "skill" && len(l.spec.Skills) > 0 {
		return false, loadSkill(l.spec.Skills, call.Arguments), nil
	}
	return l.dispatchTerminal(call)
}

func (l *loop) dispatchTerminal(call codex.Item) (bool, string, error) {
	if l.spec.Consult {
		return l.maestroCall(call)
	}
	switch l.spec.Role {
	case "maestro":
		return l.maestroCall(call)
	case "briefer":
		return l.briefCall(call)
	case "retro":
		return l.retroCall(call)
	case "designer":
		return l.designerCall(call)
	case "curator":
		return l.digestCall(call)
	default:
		return l.terminal(call)
	}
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

// Only implementers edit a worktree and end with submit.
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
	l.message("같은 호출을 반복하고 있다. 다른 접근을 하거나 submit하라")
	return l.emit(Note, map[string]string{"message": "repeated identical tool calls"})
}

const toolInstructions = "Use the provided JSON tools. Put independent calls (several reads, searches or edits) in one response; they run in order. Paths are relative to your worktree; never access .git or .theora. Tool denials are returned as results. End with submit (implementer) or submit_review (reviewer); ask_user ends an implementer run when an operator decision is needed. Report every numbered finding in dispositions with action fixed or rejected and evidence in reason."

// elideInput copies the slice so the caller's prior conversation is not mutated.
func elideInput(items []codex.Item, limit int) ([]codex.Item, error) {
	items = append([]codex.Item(nil), items...)
	count := inputChars(items)
	for i, item := range items {
		if count <= limit {
			break
		}
		if item.Kind != "function_call_output" || strings.HasPrefix(item.Output, "[elided: ") {
			continue
		}
		name, head := toolLocator(items, item.CallID)
		if item.Name != "" {
			name = item.Name
		}
		replacement := fmt.Sprintf("[elided: %d bytes of %s output; %s; read_output %q]", len(item.Output), name, head, item.CallID)
		if len(replacement) >= len(item.Output) {
			continue
		}
		items[i].Output = replacement
		count += utf8.RuneCountInString(replacement) - utf8.RuneCountInString(item.Output)
	}
	if count > limit {
		return items, &RunError{Failure: "budget_exhausted", Budget: "context", Cause: errors.New("input characters exceed limit after tool output elision")}
	}
	return items, nil
}

func toolLocator(items []codex.Item, id string) (string, string) {
	for _, item := range items {
		if item.Kind == "function_call" && item.CallID == id {
			args := []rune(item.Arguments)
			return item.Name, string(args[:min(80, len(args))])
		}
	}
	return "unknown", ""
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
