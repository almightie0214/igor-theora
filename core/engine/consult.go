package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

// Consultation and its human-facing decisions are enabled together.
const consultOn = true

// Only open blocked Tasks can use the scheduled consultation path.
// Budget exhaustion stays with Maestro's budget decision and human handover.
func consultAllowed(task graph.Task) bool {
	return task.Status == graph.Blocked && !strings.HasPrefix(task.BlockedReason, "closed: ") &&
		!strings.HasPrefix(task.BlockedReason, "budget_exhausted: ")
}

func consultCandidate(task graph.Task, runs []store.Run) *maestroCandidate {
	if !consultAllowed(task) {
		return nil
	}
	b := MaestroBlockingRun(runs)
	if b.ID == 0 {
		return nil
	}
	c := &maestroCandidate{task: task, runs: runs, blockedRun: b, round: 1}
	for _, run := range runs {
		if run.Stage == "maestro" {
			c.round++
			if run.ID > b.ID && run.Status == "succeeded" {
				c.consult = run
			}
		}
	}
	return c
}

func (e *Engine) consultTarget(ctx context.Context, task graph.Task, runs []store.Run) (*maestroCandidate, error) {
	c := consultCandidate(task, runs)
	if c == nil {
		return nil, nil
	}
	ok, err := e.consultEscalation(ctx, c.consult)
	if err != nil || !ok {
		return nil, err
	}
	used, err := e.deps.Store.ConsultOf(ctx, c.consult.ID)
	if err != nil || used {
		return nil, err
	}
	count, err := e.deps.Store.CountConsultRuns(ctx, ref(task), c.blockedRun.ID)
	if err != nil || count >= 2 {
		return nil, err
	}
	open, err := e.deps.Store.RunRequestOpen(ctx, ref(task))
	if err != nil || open {
		return nil, err
	}
	c.waitingAt = c.consult.FinishedAt
	return c, nil
}

func (e *Engine) consultEscalation(ctx context.Context, run store.Run) (bool, error) {
	var result agent.MaestroResult
	if json.Unmarshal([]byte(run.Result), &result) != nil || result.Action != "escalate" || result.To != "designer" {
		return false, nil
	}
	events, err := e.deps.Store.Events(ctx, run.ID)
	if err != nil {
		return false, err
	}
	for _, event := range events {
		var note struct {
			MaestroTrigger struct{ Kind string } `json:"maestro_trigger"`
		}
		if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.MaestroTrigger.Kind == "consult" {
			return false, nil
		}
	}
	return true, nil
}

func (e *Engine) candidatePacket(ctx context.Context, c *maestroCandidate) (string, error) {
	in, err := e.maestroInput(ctx, c.task, c.runs, c.message.Seq)
	if err != nil {
		return "", err
	}
	if c.consult.ID != 0 {
		var result agent.MaestroResult
		if err := json.Unmarshal([]byte(c.consult.Result), &result); err != nil {
			return "", err
		}
		in.Escalation = fmt.Sprintf("Maestro run %d\n\n%s", c.consult.ID, result.Reason)
	}
	return agent.BuildMaestroPacket(in), nil
}

func (e *Engine) maestroSpec(ctx context.Context, a *attemptState, once bool) agent.Spec {
	role := "maestro"
	if a.role != "" {
		role = a.role
	}
	spec := e.agentSpec(ctx, a, role)
	// The parent runs only this query and cannot schedule a consultation.
	spec.MaestroOnce = once
	spec.ConsultEnabled = !once && e.consultOn && consultAllowed(a.task)
	if a.role == "designer" {
		spec.Consult = true
		spec.Limits.MaxTotalTokens = min(spec.Limits.MaxTotalTokens, designTurnTokens)
		spec.Limits.MaxRunDuration = min(spec.Limits.MaxRunDuration, designTurnDuration)
	}
	return spec
}

func (e *Engine) finishMaestro(ctx context.Context, a *attemptState, cause error) error {
	if a.role != "designer" {
		return e.closeStage(ctx, a, cause, "")
	}
	var err error
	if cause != nil {
		switch failure(cause) {
		case graph.ProviderUnavailable, graph.ProviderRejected, graph.Interrupted:
			return e.closeStage(ctx, a, cause, "")
		default:
			err = e.deps.Store.FinishConsultFailure(ctx, a.runID, failure(cause), a.usage)
		}
	} else if result, ok := a.result.(*agent.MaestroResult); ok && result != nil && result.Action == "reply" {
		data, encodeErr := json.Marshal(result)
		if encodeErr != nil {
			return encodeErr
		}
		err = e.deps.Store.FinishConsultReply(ctx, a.runID, string(data), a.usage, result.Text)
	} else {
		return e.closeStage(ctx, a, nil, "")
	}
	if err == nil {
		a.runID = 0
	}
	return err
}
