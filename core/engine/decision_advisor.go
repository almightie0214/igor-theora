package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func (q *advisorQueue) bindProducers(spec *agent.Spec) {
	record := spec.RecordDecision
	if record != nil {
		spec.RecordDecision = func(ctx context.Context, callID string, input agent.Decision) (string, error) {
			id, err := record(ctx, callID, input)
			if err != nil {
				return "", err
			}
			seq, err := strconv.ParseInt(strings.TrimPrefix(id, "D"), 10, 64)
			if err != nil {
				return "", err
			}
			if _, err := q.requestSource(ctx, seq); err != nil {
				return "", err
			}
			return id, nil
		}
	}
	if !spec.Lane {
		spec.AskReviewer = func(ctx context.Context, callID string, question agent.Question) (int64, error) {
			event, err := q.engine.deps.Store.RecordAdvisorQuestion(ctx, q.owner.runID, callID, question.Question, question.Context, q.engine.deps.Clock.Now())
			if err != nil {
				return 0, err
			}
			_, err = q.request(ctx, sourceAdvice(event))
			return event.Seq, err
		}
	}
}

func sourceAdvice(event store.Event) agent.AdviceRequest {
	var note struct {
		Question *string `json:"advisor_question"`
	}
	_ = json.Unmarshal([]byte(event.Payload), &note)
	kind := "decision"
	if note.Question != nil {
		kind = "question"
	}
	return agent.AdviceRequest{ID: event.Seq, Kind: kind, Body: event.Payload}
}

func (q *advisorQueue) requestSource(ctx context.Context, seq int64) (int64, error) {
	events, err := q.engine.deps.Store.Events(ctx, q.owner.runID)
	if err != nil {
		return 0, err
	}
	for _, event := range events {
		if event.Seq == seq {
			var note struct {
				Enabled bool `json:"advisor_enabled"`
			}
			if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
				return 0, err
			}
			if !note.Enabled {
				return 0, nil
			}
			return q.request(ctx, sourceAdvice(event))
		}
	}
	return 0, fmt.Errorf("advisor source D%d missing from run %d", seq, q.owner.runID)
}

func (e *Engine) resetAdvisorSources(ctx context.Context) error {
	sources, err := e.deps.Store.AdvisorSources(ctx)
	if err != nil {
		return err
	}
	for _, source := range sources {
		owner, err := e.deps.Store.AdvisorOwner(ctx, source.RunID)
		if err != nil {
			return err
		}
		task, err := e.deps.Store.Task(ctx, graph.TaskRef{GoalID: owner.GoalID, ID: owner.TaskID})
		if err != nil {
			return err
		}
		task.Attempt = owner.Attempt
		a := &attemptState{task: task, runID: source.RunID, round: owner.Round, stage: "implement", base: owner.BaseCommit, worktree: owner.Worktree}
		if err := e.taskPacket(ctx, a); err != nil {
			return err
		}
		q := &advisorQueue{engine: e, owner: *a}
		_, err = q.request(ctx, sourceAdvice(source))
		if err == nil {
			_, err = q.join(ctx)
		}
		q.close()
		if err != nil {
			return err
		}
	}
	return nil
}
