package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

const compactionHighWater = 0.5
const CheckpointInstructions = "다음 다섯 필드를 JSON 객체 하나로 적어라. `open_findings`(아직 안 고친 gate 실패·finding)·`blockers`·`remaining_work`는 이전 checkpoint의 항목 중 아직 유효한 것과 제거되는 기록에서 새로 생긴 것을 합친 활성 항목의 전체 목록으로, `decisions`(내린 결정과 거절한 선택)·`notes`(파일·심볼 경로 등 다시 찾기 어려운 사실)는 제거되는 기록의 증분으로 적어라. 바꾼 파일과 실행 결과는 적지 말라 (런타임이 만든다). 갱신 없는 필드는 null, 비우려면 빈 배열"

// checkpointInputHead frames both sections as material to summarize, not a turn to continue.
const checkpointInputHead = "# 요약할 기록\n너는 대화 기록 요약기다. 아래 '이전 checkpoint'와 '제거되는 기록'은 이어 갈 대화가 아니라 요약할 자료다. 작업을 이어 가지 말고 tool을 부르지 말고 instructions의 JSON 객체 하나만 출력하라.\n\n"

const checkpointOutputSchema = `{"type":"object","additionalProperties":false,"required":["decisions","open_findings","blockers","remaining_work","notes"],"properties":{"decisions":{"type":["array","null"],"items":{"type":"string"}},"open_findings":{"type":["array","null"],"items":{"type":"string"}},"blockers":{"type":["array","null"],"items":{"type":"string"}},"remaining_work":{"type":["array","null"],"items":{"type":"string"}},"notes":{"type":["array","null"],"items":{"type":"string"}}}}`

func compactionError(err error) error {
	return &RunError{Failure: "compaction_failed", Cause: err}
}

func compactionCause(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return compactionError(err)
}

// requestWindow is the smallest window that sends this request at the start
// line: its items, at 50% of the window left after the fixed prompt (§7.5).
// A conversation without a measure gets no decision yet.
func (l *loop) requestWindow(req codex.Request) int {
	ratio := l.result.Conversation.CharsPerToken
	if ratio <= 0 {
		return 0
	}
	fixed := float64(requestChars(req)-inputChars(req.Items)) / ratio
	return int(math.Floor(float64(inputChars(req.Items))/(ratio*compactionHighWater)+fixed)) + 1
}

// itemWindow is the window a request leaves for items once its fixed prompt is
// paid for. A nonpositive result means the prompt alone fills the window.
func itemWindow(req codex.Request, window int, ratio float64) int {
	return window - int(math.Ceil(float64(requestChars(req)-inputChars(req.Items))/ratio))
}

// compactToWindow summarizes the conversation for a model whose window is
// window. The start line and the low-water marks use the window left after the
// fixed prompt, which is what the model can actually spend on items (§7.5).
func (l *loop) compactToWindow(ctx, parent context.Context, req codex.Request, window int) error {
	ratio := l.result.Conversation.CharsPerToken
	items := l.result.Conversation.Items
	base := itemWindow(req, window, ratio)
	if base <= 0 {
		return compactionError(errors.New("fixed prompt leaves no window for items"))
	}
	plan, err := planCompaction(items, base, ratio)
	if err != nil {
		return compactionError(err)
	}
	mechanical, err := checkpointMechanical(ctx, l.spec, items, plan.Removed)
	if err != nil {
		return compactionCause(ctx, err)
	}
	groups, err := removedGroups(items, plan.Removed)
	if err != nil {
		return compactionError(err)
	}
	merged, chunks, staged, err := l.summarize(ctx, parent, items, groups, plan.Previous, window)
	if err != nil {
		return errors.Join(err, l.emitStaged(staged))
	}
	// The mechanical fields belong to the whole removal and stay once (§7.5).
	last := checkpoint{checkpointDelta: merged.checkpointDelta, ChangedFiles: mechanical.ChangedFiles,
		Commands: mechanical.Commands, Rounds: mechanical.Rounds, RetiredOutputs: mechanical.RetiredOutputs}
	merged = mergeCheckpoint(checkpointOf(plan.Previous), last)
	next, trimmed, err := compactedItems(items, plan, merged, base, ratio)
	if err != nil {
		return errors.Join(err, l.emitStaged(staged))
	}
	// Stage the events so the completed checkpoint note precedes its delta pairs.
	// The note quotes the trimmed bytes that the conversation itself carries.
	if err := l.emit(Note, map[string]any{"compaction": map[string]any{
		"generation": merged.Generation, "removed_items": len(plan.Removed),
		"chars_per_token": json.RawMessage(fmt.Sprintf("%.2f", ratio)),
		"input_before":    l.lastInput, "chars_after": inputChars(next), "context_tokens": window,
		"start_tokens": int(float64(base) * compactionHighWater), "chunks": chunks, "checkpoint": json.RawMessage(trimmed),
	}}); err != nil {
		return err
	}
	if err := l.emitStaged(staged); err != nil {
		return err
	}
	l.result.Conversation.Items = next
	l.lastInput = 0
	l.skipInput = true
	return nil
}

// stagedEvent is one compaction event held until its note is known.
type stagedEvent struct {
	kind  string
	value any
}

func (l *loop) emitStaged(staged []stagedEvent) error {
	for _, event := range staged {
		if err := l.emit(event.kind, event.value); err != nil {
			return err
		}
	}
	return nil
}

func checkpointOf(previous *checkpoint) checkpoint {
	if previous != nil {
		return *previous
	}
	return checkpoint{}
}

// summarize sends one delta request for the whole removal. Only a target
// refusing that request splits the removed groups at their boundaries; a
// second refusal must name a smaller window, or the run fails, because a group
// is never split (§7.5).
func (l *loop) summarize(ctx, parent context.Context, items []codex.Item, groups [][]int, prior *checkpoint, window int) (checkpoint, int, []stagedEvent, error) {
	previous := checkpointOf(prior).checkpointDelta
	var sent *checkpointDelta
	if prior != nil {
		sent = &previous
	}
	var staged []stagedEvent
	pending, chunks, split := groups, 0, false
	for len(pending) > 0 {
		chunk := pending
		if split {
			var err error
			if chunk, err = l.fittingChunk(items, pending, sent, window); err != nil {
				return checkpoint{}, chunks, staged, err
			}
		}
		delta, narrow, err := l.summarizeChunk(ctx, parent, items, chunk, sent, &staged)
		if err != nil {
			return checkpoint{}, chunks, staged, err
		}
		if narrow > 0 {
			if split && narrow >= window {
				return checkpoint{}, chunks, staged, compactionError(errors.New("the delta window did not shrink"))
			}
			window, split = narrow, true
			continue
		}
		previous = mergeCheckpoint(checkpoint{checkpointDelta: previous}, checkpoint{checkpointDelta: delta}).checkpointDelta
		sent = &previous
		pending = pending[len(chunk):]
		chunks++
	}
	return checkpoint{checkpointDelta: previous}, chunks, staged, nil
}

// summarizeChunk sends one delta request. A target refusing its window returns
// that window as narrow instead of a delta.
func (l *loop) summarizeChunk(ctx, parent context.Context, items []codex.Item, chunk [][]int, previous *checkpointDelta, staged *[]stagedEvent) (checkpointDelta, int, error) {
	if err := l.budget(ctx, parent); err != nil {
		return checkpointDelta{}, 0, err
	}
	req := l.checkpointRequest(items, chunk, previous)
	data, err := l.requestPayload(req)
	if err != nil {
		return checkpointDelta{}, 0, err
	}
	*staged = append(*staged, stagedEvent{ModelRequest, data})
	resp, requestErr := l.spec.Provider.Complete(ctx, req)
	if requestErr == nil {
		l.addUsage(resp.Usage)
		l.budgetTokens += resp.Usage.Output
		l.lastTarget = resp.Target()
	}
	if noteErr := l.countTried(resp, requestErr); noteErr != nil {
		return checkpointDelta{}, 0, noteErr
	}
	if requestErr != nil {
		var tooSmall *codex.ErrWindowTooSmall
		if errors.As(requestErr, &tooSmall) {
			if tooSmall.ContextTokens <= 0 {
				return checkpointDelta{}, 0, compactionError(requestErr)
			}
			return checkpointDelta{}, tooSmall.ContextTokens, nil
		}
		if ctx.Err() == nil {
			*staged = append(*staged, stagedEvent{Note, map[string]string{"provider_error": requestErr.Error()}})
		}
		return checkpointDelta{}, 0, requestErr
	}
	*staged = append(*staged, stagedEvent{ModelResponse, resp})
	delta, err := checkpointResponseDelta(resp)
	return delta.checkpointDelta, 0, err
}

// fittingChunk takes the longest leading run of groups whose delta request fits
// window. An unknown window or an unmeasured conversation takes every group.
func (l *loop) fittingChunk(items []codex.Item, groups [][]int, previous *checkpointDelta, window int) ([][]int, error) {
	if window <= 0 || l.result.Conversation.CharsPerToken <= 0 {
		return groups, nil
	}
	take := 0
	for take < len(groups) && l.requestWindow(l.checkpointRequest(items, groups[:take+1], previous)) <= window {
		take++
	}
	if take == 0 {
		return nil, compactionError(errors.New("a removed group exceeds the target window"))
	}
	return groups[:take], nil
}

func (l *loop) checkpointRequest(items []codex.Item, groups [][]int, previous *checkpointDelta) codex.Request {
	var input []map[string]string
	for _, group := range groups {
		for _, index := range group {
			item := items[index]
			input = append(input, map[string]string{"kind": item.Kind, "role": item.Role,
				"text": item.Text, "call_id": item.CallID, "name": item.Name,
				"arguments": item.Arguments, "output": item.Output})
		}
	}
	prior := []byte("null")
	if previous != nil {
		prior, _ = json.Marshal(previous)
	}
	text, _ := json.Marshal(input)
	req := ChatCheckpointRequest(l.spec, prior, string(text))
	req.ContextTokens, req.NeedsWindow = l.spec.ContextTokens, l.requestWindow(req)
	return req
}

// removedGroups lists the removed items as causal groups in their original order.
func removedGroups(items []codex.Item, removed []int) ([][]int, error) {
	gone := make(map[int]bool, len(removed))
	for _, index := range removed {
		gone[index] = true
	}
	groups, _, err := compactionGroups(items)
	if err != nil {
		return nil, err
	}
	var result [][]int
	for _, group := range groups {
		if !gone[group.indices[0]] {
			continue
		}
		for _, index := range group.indices {
			if !gone[index] {
				return nil, errors.New("compaction removed part of a group")
			}
		}
		result = append(result, group.indices)
	}
	if len(result) == 0 {
		return nil, errors.New("compaction removed no complete group")
	}
	return result, nil
}

// ChatCheckpointRequest summarizes completed chat turns using the run checkpoint contract.
func ChatCheckpointRequest(spec Spec, prior []byte, removed string) codex.Request {
	if len(prior) == 0 {
		prior = []byte("null")
	}
	user := checkpointInputHead + "# 이전 checkpoint\n" + string(prior) + "\n\n# 제거되는 기록\n" + removed
	return codex.Request{Provider: spec.ProviderName, Model: spec.Model, Effort: spec.Effort,
		ServiceTier: spec.ServiceTier, Fallback: spec.Fallback, RunID: spec.RunID, CacheKey: spec.CacheKey,
		Instructions: CheckpointInstructions, OutputSchema: json.RawMessage(checkpointOutputSchema),
		Items: []codex.Item{{Kind: "message", Role: "user", Text: user}}}
}

// CheckpointRequest identifies a compaction delta: only checkpoint requests fill OutputSchema.
func CheckpointRequest(req codex.Request) bool { return len(req.OutputSchema) > 0 }

func checkpointResponseDelta(resp codex.Response) (checkpoint, error) {
	if resp.Status != "completed" {
		failure := "provider_rejected"
		if resp.Status == "incomplete" {
			failure = "compaction_failed"
		}
		budget := ""
		if resp.ErrorCode == "context_length_exceeded" {
			failure, budget = "budget_exhausted", "context"
		}
		return checkpoint{}, &RunError{Failure: failure, Budget: budget, Cause: errors.New("checkpoint response: " + resp.Status + " " + resp.Error)}
	}
	var text strings.Builder
	for _, item := range resp.Items {
		if item.Kind == "message" && item.Role == "assistant" {
			text.WriteString(item.Text)
		}
		if item.Kind == "function_call" {
			return checkpoint{}, compactionError(errors.New("checkpoint response called a tool"))
		}
	}
	delta, err := parseCheckpointDelta([]byte(text.String()))
	if err != nil {
		return checkpoint{}, compactionError(err)
	}
	return delta, nil
}

// MergeChatCheckpoint retains only the five semantic fields, with the same merge
// rules as run checkpoints. Malformed prior state and model output are rejected.
func MergeChatCheckpoint(prior []byte, resp codex.Response) ([]byte, error) {
	var prev checkpoint
	var err error
	if len(prior) > 0 {
		prev, err = parseCheckpointDelta(prior)
		if err != nil {
			return nil, err
		}
	}
	delta, err := checkpointResponseDelta(resp)
	if err != nil {
		return nil, err
	}
	return json.Marshal(mergeCheckpoint(prev, delta).checkpointDelta)
}

// compactedItems puts the merged checkpoint after the packet and appends the
// kept groups, failing when the input did not shrink. The returned bytes are the
// trimmed checkpoint the conversation carries, so callers report the real one.
func compactedItems(items []codex.Item, plan compactionPlan, merged checkpoint, window int, ratio float64) ([]codex.Item, []byte, error) {
	data, err := trimCheckpoint(&merged, window, ratio)
	if err != nil {
		return nil, nil, compactionError(err)
	}
	next := append([]codex.Item{items[0], {Kind: "message", Role: "user", Text: "# Checkpoint\n" + string(data)}}, plan.Suffix...)
	if inputChars(next) >= inputChars(items) {
		return nil, nil, compactionError(errors.New("compaction did not reduce input"))
	}
	return next, data, nil
}
