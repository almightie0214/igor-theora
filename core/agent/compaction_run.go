package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
)

const compactionHighWater = 0.5
const CheckpointInstructions = "제거되는 기록에서 다음 필드의 증분만 JSON으로 적어라: `decisions`(내린 결정과 거절한 선택), `open_findings`(아직 안 고친 gate 실패·finding), `blockers`, `remaining_work`, `notes`(파일·심볼 경로 등 다시 찾기 어려운 사실). 바꾼 파일과 실행 결과는 적지 말라 (런타임이 만든다). 갱신 없는 필드는 null, 비우려면 빈 배열"

// checkpointInputHead frames removed items as material to summarize, not a turn to continue.
const checkpointInputHead = "# 요약할 기록\n너는 대화 기록 요약기다. 아래는 제거되는 대화 기록이며 이어 갈 대화가 아니라 요약할 자료다. 작업을 이어 가지 말고 tool을 부르지 말고 instructions의 JSON 객체 하나만 출력하라.\n\n"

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

func (l *loop) needsCompaction() bool {
	window := l.spec.ContextTokens
	water := float64(window) * compactionHighWater
	ratio := l.result.Conversation.CharsPerToken
	return window > 0 && ratio > 0 && float64(inputChars(l.result.Conversation.Items))/ratio >= water
}

func (l *loop) compactIfNeeded(ctx context.Context) error {
	if !l.needsCompaction() {
		return nil
	}
	window := l.spec.ContextTokens
	items := l.result.Conversation.Items
	plan, err := planCompaction(items, window, l.result.Conversation.CharsPerToken)
	if err != nil {
		return compactionError(err)
	}
	mechanical, err := checkpointMechanical(ctx, l.spec, items, plan.Removed)
	if err != nil {
		return compactionCause(ctx, err)
	}
	req := l.checkpointRequest(items, plan.Removed)
	data, err := l.requestPayload(req)
	if err != nil {
		return err
	}
	resp, requestErr := l.spec.Provider.Complete(ctx, req)
	if requestErr == nil {
		l.addUsage(resp.Usage)
		l.budgetTokens += resp.Usage.Output
		l.lastTarget = resp.Target()
	}
	next, merged, buildErr := buildCompactedItems(items, plan, mechanical, resp, window, l.result.Conversation.CharsPerToken)
	// Stage the events so the completed checkpoint note precedes its delta pair.
	// Failed deltas still retain their request and response for diagnosis.
	if requestErr == nil && buildErr == nil {
		err = l.emit(Note, map[string]any{"compaction": map[string]any{
			"generation": merged.Generation, "removed_items": len(plan.Removed),
			"chars_per_token": json.RawMessage(fmt.Sprintf("%.2f", l.result.Conversation.CharsPerToken)),
			"input_before":    l.lastInput, "chars_after": inputChars(next), "checkpoint": merged,
		}})
	}
	if err != nil {
		return err
	}
	if err := l.emit(ModelRequest, data); err != nil {
		return err
	}
	if err := l.countTried(resp, requestErr); err != nil {
		return err
	}
	if requestErr != nil {
		if ctx.Err() == nil {
			_ = l.emit(Note, map[string]string{"provider_error": requestErr.Error()})
		}
		return requestErr
	}
	if err := l.emit(ModelResponse, resp); err != nil {
		return err
	}
	if buildErr != nil {
		return buildErr
	}
	l.result.Conversation.Items = next
	l.lastInput = 0
	l.skipInput = true
	return nil
}

func (l *loop) checkpointRequest(items []codex.Item, removed []int) codex.Request {
	input := make([]map[string]string, 0, len(removed))
	for _, index := range removed {
		item := items[index]
		input = append(input, map[string]string{"kind": item.Kind, "role": item.Role,
			"text": item.Text, "call_id": item.CallID, "name": item.Name,
			"arguments": item.Arguments, "output": item.Output})
	}
	text, _ := json.Marshal(input)
	return codex.Request{Provider: l.spec.ProviderName, Model: l.spec.Model, Effort: l.spec.Effort,
		ServiceTier: l.spec.ServiceTier, Fallback: l.spec.Fallback, RunID: l.spec.RunID, CacheKey: l.spec.CacheKey,
		Instructions: CheckpointInstructions, OutputSchema: json.RawMessage(checkpointOutputSchema),
		Items: []codex.Item{{Kind: "message", Role: "user", Text: checkpointInputHead + string(text)}}}
}

func buildCompactedItems(items []codex.Item, plan compactionPlan, mechanical checkpoint, resp codex.Response, window int, ratio float64) ([]codex.Item, checkpoint, error) {
	if resp.Status != "completed" {
		failure := "provider_rejected"
		if resp.Status == "incomplete" {
			failure = "compaction_failed"
		}
		budget := ""
		if resp.ErrorCode == "context_length_exceeded" {
			failure, budget = "budget_exhausted", "context"
		}
		return nil, checkpoint{}, &RunError{Failure: failure, Budget: budget, Cause: errors.New("checkpoint response: " + resp.Status + " " + resp.Error)}
	}
	var text strings.Builder
	for _, item := range resp.Items {
		if item.Kind == "message" && item.Role == "assistant" {
			text.WriteString(item.Text)
		}
		if item.Kind == "function_call" {
			return nil, checkpoint{}, compactionError(errors.New("checkpoint response called a tool"))
		}
	}
	delta, err := parseCheckpointDelta([]byte(text.String()))
	if err != nil {
		return nil, checkpoint{}, compactionError(err)
	}
	delta.ChangedFiles, delta.Commands = mechanical.ChangedFiles, mechanical.Commands
	delta.Rounds, delta.RetiredOutputs = mechanical.Rounds, mechanical.RetiredOutputs
	var prev checkpoint
	if plan.Previous != nil {
		prev = *plan.Previous
	}
	merged := mergeCheckpoint(prev, delta)
	data, err := trimCheckpoint(&merged, window, ratio)
	if err != nil {
		return nil, checkpoint{}, compactionError(err)
	}
	next := append([]codex.Item{items[0], {Kind: "message", Role: "user", Text: "# Checkpoint\n" + string(data)}}, plan.Suffix...)
	if inputChars(next) >= inputChars(items) {
		return nil, checkpoint{}, compactionError(errors.New("compaction did not reduce input"))
	}
	return next, merged, nil
}
