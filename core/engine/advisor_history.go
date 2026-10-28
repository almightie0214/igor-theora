package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/store"
)

func (e *Engine) advisorHistory(ctx context.Context, a *attemptState) (string, error) {
	roots, err := e.deps.Store.Runs(ctx, ref(a.task), nil)
	if err != nil {
		return "", err
	}
	var text strings.Builder
	for _, run := range roots {
		if err := e.advisorRunHistory(ctx, run, &text); err != nil {
			return "", err
		}
	}
	inputs, err := e.deps.Store.TaskInputHistory(ctx, ref(a.task))
	if err != nil {
		return "", err
	}
	for _, input := range inputs {
		fmt.Fprintf(&text, "Task input %d (%s): %s\n\n", input.ID, input.Kind, input.Body)
	}
	if text.Len() == 0 {
		return "", nil
	}
	return "\n# Advisor history\n\n원 지시·답·실패와 구현자의 결정 응답을 함께 검토한다. redirect는 finding이나 승인이 아니다.\n\n" + text.String(), nil
}

func (e *Engine) advisorRunHistory(ctx context.Context, run store.Run, text *strings.Builder) error {
	if run.Stage == "advisor" {
		fmt.Fprintf(text, "## 검토자 run %d / parent %d / attempt %d / round %d / %s\n\n%s\n\n", run.ID, run.ParentRun, run.Attempt, run.Round, run.Status, run.Result)
	}
	events, err := e.deps.Store.Events(ctx, run.ID)
	if err != nil {
		return err
	}
	for _, event := range events {
		var note map[string]json.RawMessage
		if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && (note["advisor_question"] != nil || note["advisor_request"] != nil || note["human_question"] != nil) {
			fmt.Fprintf(text, "run %d / event %d: %s\n\n", run.ID, event.Seq, event.Payload)
		}
	}
	children, err := e.deps.Store.LaneRuns(ctx, run.ID)
	if err != nil {
		return err
	}
	for _, child := range children {
		if err := e.advisorRunHistory(ctx, child, text); err != nil {
			return err
		}
	}
	return nil
}
