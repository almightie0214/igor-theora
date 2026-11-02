package engine

import (
	"context"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
)

func (e *Engine) bindTalk(ctx context.Context, a *attemptState, from int, head string, note *headSyncNote) (*agent.Conversation, int64, error) {
	runs, err := e.deps.Store.Runs(ctx, ref(a.task), &from)
	if err != nil {
		return nil, 0, err
	}
	kind := sourceFailure(runs, from)
	if a.packet.Previous != nil && a.packet.Previous.Failure != "" {
		kind = graph.Failure(a.packet.Previous.Failure)
	}
	if a.modelTurn != nil || !keepsTalk(kind) {
		e.markInheritedPacket(a, head, note)
		return nil, 0, nil
	}
	conv, talkID, err := e.loadTalk(ctx, runs, from)
	if err != nil {
		e.deps.Logger.Warn("inherit conversation unavailable", "task", a.task.GoalID+"/"+a.task.ID, "attempt", a.task.Attempt, "reason", err.Error())
		e.markInheritedPacket(a, head, note)
		return nil, 0, nil
	}
	gate, findings := "", []agent.Finding(nil)
	if a.packet.Previous != nil {
		gate, findings = a.packet.Previous.GateOutput, a.packet.Previous.Findings
	}
	a.feedback = attemptNotice(a.task.Attempt, string(kind), head, a.base, *note, gate, findings)
	return conv, talkID, nil
}

func keepsTalk(kind graph.Failure) bool {
	switch kind {
	case graph.MergedGateFailed, graph.MergeRaced:
		return true
	default:
		return false
	}
}
