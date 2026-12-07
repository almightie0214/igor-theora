package taskloop

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/session"
)

type toolResult struct {
	text string
	end  session.Reason
	err  error
}

func reject(reason string) toolResult          { return toolResult{text: "error: " + reason} }
func output(text string, err error) toolResult { return toolResult{text: text, err: err} }

type toolArgs struct {
	values     map[string]string
	acceptance bool
}

func harnessTool(name, description string, required, optional []string, fn func(context.Context, toolArgs) toolResult) session.HarnessTool {
	props := map[string]map[string]string{}
	for _, k := range slices.Concat(required, optional) {
		props[k] = map[string]string{"type": "string"}
	}
	if _, ok := props["acceptance"]; ok {
		props["acceptance"]["type"] = "boolean"
	}
	schema := jsonText(map[string]any{"type": "object", "properties": props, "required": append([]string{}, required...), "additionalProperties": false})
	return session.HarnessTool{ToolSpec: codex.ToolSpec{Name: name, Description: description, Parameters: json.RawMessage(schema)}, Run: func(ctx context.Context, raw json.RawMessage) (string, session.Reason, error) {
		args, err := parseArgs(raw, props, required)
		if err != nil {
			return "error: " + err.Error(), "", nil
		}
		res := fn(ctx, args)
		return res.text, res.end, res.err
	}}
}
func parseArgs(raw json.RawMessage, props map[string]map[string]string, required []string) (toolArgs, error) {
	a := toolArgs{values: map[string]string{}}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return a, fmt.Errorf("expected an argument object")
	}
	for k, v := range fields {
		if _, ok := props[k]; !ok {
			return a, fmt.Errorf("unknown argument %q", k)
		}
		if k == "acceptance" {
			if string(v) == "null" || json.Unmarshal(v, &a.acceptance) != nil {
				return a, fmt.Errorf("%s must be a boolean", k)
			}
			continue
		}
		var value string
		if json.Unmarshal(v, &value) != nil || strings.TrimSpace(value) == "" {
			return a, fmt.Errorf("%s must be nonempty text", k)
		}
		a.values[k] = value
	}
	for _, k := range required {
		if fields[k] == nil {
			return a, fmt.Errorf("missing argument %q", k)
		}
	}
	return a, nil
}

func (r *run) tools() []session.HarnessTool {
	return []session.HarnessTool{
		harnessTool("spawn", "Start a piece and return its id.", []string{"description"}, []string{"acceptance"}, func(ctx context.Context, a toolArgs) toolResult {
			return r.spawn(ctx, a.values["description"], a.acceptance)
		}),
		harnessTool("wait", "Receive the oldest pending completion or question.", nil, []string{"piece"}, func(ctx context.Context, a toolArgs) toolResult { return r.wait(ctx, a.values["piece"]) }),
		harnessTool("answer", "Answer a waiting implementer.", []string{"piece", "text"}, nil, func(_ context.Context, a toolArgs) toolResult { return r.answer(a.values["piece"], a.values["text"]) }),
		harnessTool("review", "Review a finished piece in a fresh read-only session.", []string{"piece", "focus"}, nil, func(ctx context.Context, a toolArgs) toolResult {
			return r.review(ctx, a.values["piece"], a.values["focus"])
		}),
		harnessTool("decide", "Record a choice and its reason.", []string{"situation", "choice", "reason"}, nil, func(_ context.Context, a toolArgs) toolResult {
			return output("ok", r.decide("decision", "orchestrator", a.values["situation"], a.values["choice"], a.values["reason"]))
		}),
		harnessTool("rollback", "Restore a workspace snapshot.", []string{"snapshot"}, nil, func(ctx context.Context, a toolArgs) toolResult { return r.rollback(ctx, a.values["snapshot"]) }),
		harnessTool("propose_done", "Submit a candidate to the gate.", []string{"reason"}, nil, func(ctx context.Context, a toolArgs) toolResult { return r.propose(ctx, a.values["reason"]) }),
		harnessTool("handoff", "Update interpretation and return the current handoff.", []string{"interpretation"}, nil, func(_ context.Context, a toolArgs) toolResult {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.interpretation = a.values["interpretation"]
			return output(r.handoffTextLocked(), r.saveLocked())
		}),
	}
}
