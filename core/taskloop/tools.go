package taskloop

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
)

type toolResult struct {
	text        string
	rejected    bool
	instruction string
	end         session.Reason
	err         error
}

func reject(reason string) toolResult          { return toolResult{text: "error: " + reason, rejected: true} }
func output(text string, err error) toolResult { return toolResult{text: text, err: err} }

type toolArgs struct {
	values   map[string]string
	wait     bool
	findings []int
}

func harnessTool(name, description string, required, optional []string, fn func(context.Context, toolArgs) toolResult) session.HarnessTool {
	props := map[string]any{}
	for _, k := range slices.Concat(required, optional) {
		switch k {
		case "findings":
			props[k] = map[string]any{"type": "array", "items": map[string]any{"type": "integer", "minimum": 1}, "minItems": 1, "uniqueItems": true}
		case "wait":
			props[k] = map[string]string{"type": "boolean"}
		default:
			props[k] = map[string]string{"type": "string"}
		}
	}
	schema := jsonText(map[string]any{"type": "object", "properties": props, "required": append([]string{}, required...), "additionalProperties": false})
	return session.HarnessTool{ToolSpec: codex.ToolSpec{Name: name, Description: description, Parameters: json.RawMessage(schema)}, Run: func(ctx context.Context, raw json.RawMessage) (session.ToolResult, error) {
		args, err := parseArgs(raw, props, required)
		if err != nil {
			return session.ToolResult{Failed: true, Text: "error: " + err.Error()}, nil
		}
		res := fn(ctx, args)
		return session.ToolResult{Text: res.text, Failed: res.rejected, End: res.end, InstructionFrom: res.instruction}, res.err
	}}
}
func parseArgs(raw json.RawMessage, props map[string]any, required []string) (toolArgs, error) {
	a := toolArgs{values: map[string]string{}}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return a, lang.Errorf("expected an argument object")
	}
	for k, v := range fields {
		if _, ok := props[k]; !ok {
			return a, lang.Errorf("unknown argument %q", k)
		}
		switch k {
		case "findings":
			if err := json.Unmarshal(v, &a.findings); err != nil || len(a.findings) == 0 {
				return a, lang.Errorf("findings must be a nonempty list of gate finding numbers")
			}
			continue
		case "wait":
			if string(v) == "null" || json.Unmarshal(v, &a.wait) != nil {
				return a, lang.Errorf("%s must be a boolean", k)
			}
			continue
		}
		var value string
		if json.Unmarshal(v, &value) != nil || strings.TrimSpace(value) == "" {
			return a, lang.Errorf("%s must be nonempty text", k)
		}
		a.values[k] = value
	}
	for _, k := range required {
		if fields[k] == nil {
			return a, lang.Errorf("missing argument %q", k)
		}
	}
	return a, nil
}

func (r *run) waitAfterStart(ctx context.Context, wait bool, res toolResult) toolResult {
	if wait && res.err == nil && !res.rejected {
		return r.wait(ctx, "")
	}
	return res
}

func (r *run) tools() []session.HarnessTool {
	return []session.HarnessTool{
		harnessTool("spawn", lang.Say("구현과 auto 기준별 회귀 테스트를 한 조각에 맡긴다. reason을 주면 배정 범위와 근거를 결정으로 함께 기록한다. wait=true면 시작 후 모든 조각 중 가장 오래된 질문이나 완료 보고를 받는다."), []string{"description"}, []string{"reason", "wait"}, func(ctx context.Context, a toolArgs) toolResult {
			return r.waitAfterStart(ctx, a.wait, r.spawn(ctx, a.values["description"], a.values["reason"]))
		}),
		harnessTool("wait", lang.Say("Receive the oldest pending completion or question. It returns early when the person has said something to the Task."), nil, []string{"piece"}, func(ctx context.Context, a toolArgs) toolResult { return r.wait(ctx, a.values["piece"]) }),
		harnessTool("answer", lang.Say("Answer a waiting implementer. Supply reason to record the question and answer as a decision. With wait=true return the next pending question or completion from any piece."), []string{"piece", "text"}, []string{"reason", "wait"}, r.answer),
		harnessTool("stop", lang.Say("Stop a running piece and receive what it left. The files it changed stay as they are."), []string{"piece", "reason"}, nil, func(ctx context.Context, a toolArgs) toolResult {
			return r.stopPiece(ctx, a.values["piece"], a.values["reason"])
		}),
		harnessTool("review", lang.Say("Continue the read-only review of a finished piece with the requested focus."), []string{"piece", "focus"}, nil, func(ctx context.Context, a toolArgs) toolResult {
			return r.review(ctx, a.values["piece"], a.values["focus"])
		}),
		harnessTool("fix", lang.Say("최신 판정의 지적 번호를 담당 조각에 돌려보낸다. wait=true면 수정 시작 후 모든 조각 중 가장 오래된 질문이나 완료 보고를 받는다."), []string{"piece", "findings"}, []string{"wait"}, func(ctx context.Context, a toolArgs) toolResult {
			return r.waitAfterStart(ctx, a.wait, r.fix(a.values["piece"], a.findings))
		}),
		harnessTool("decide", lang.Say("Record a choice and its reason."), []string{"situation", "choice", "reason"}, nil, func(_ context.Context, a toolArgs) toolResult {
			return output("ok", r.decide("decision", "orchestrator", a.values["situation"], a.values["choice"], a.values["reason"]))
		}),
		harnessTool("rollback", lang.Say("Restore a workspace snapshot."), []string{"snapshot"}, nil, func(ctx context.Context, a toolArgs) toolResult { return r.rollback(ctx, a.values["snapshot"]) }),
		harnessTool("propose_done", lang.Say("Submit a candidate. Use check_conflict only to identify the explicit Task prohibition directly conflicting with each otherwise unavoidable checks failure. For a repeat review give new evidence in retry_reason."), []string{"reason"}, []string{"retry_reason", "check_conflict"}, func(ctx context.Context, a toolArgs) toolResult {
			return r.propose(ctx, proposal{reason: a.values["reason"], retry: a.values["retry_reason"], conflict: a.values["check_conflict"]})
		}),
		harnessTool("handoff", lang.Say("Update interpretation and return the current handoff."), []string{"interpretation"}, nil, func(_ context.Context, a toolArgs) toolResult {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.interpretation = a.values["interpretation"]
			return output(r.handoffTextLocked(), r.saveLocked())
		}),
	}
}
