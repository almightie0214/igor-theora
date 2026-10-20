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
	req := l.checkpointRequest(items, plan)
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

func (l *loop) checkpointRequest(items []codex.Item, plan compactionPlan) codex.Request {
	input := make([]map[string]string, 0, len(plan.Removed))
	for _, index := range plan.Removed {
		item := items[index]
		input = append(input, map[string]string{"kind": item.Kind, "role": item.Role,
			"text": item.Text, "call_id": item.CallID, "name": item.Name,
			"arguments": item.Arguments, "output": item.Output})
	}
	previous := []byte("null")
	if plan.Previous != nil {
		previous, _ = json.Marshal(plan.Previous.checkpointDelta)
	}
	text, _ := json.Marshal(input)
	return ChatCheckpointRequest(l.spec, previous, string(text))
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

func buildCompactedItems(items []codex.Item, plan compactionPlan, mechanical checkpoint, resp codex.Response, window int, ratio float64) ([]codex.Item, checkpoint, error) {
	delta, err := checkpointResponseDelta(resp)
	if err != nil {
		return nil, checkpoint{}, err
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
