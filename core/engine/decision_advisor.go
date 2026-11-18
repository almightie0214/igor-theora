package engine

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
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
		inputs := spec.TaskInputs
		spec.TaskInputs = func(ctx context.Context) ([]agent.TaskInput, error) {
			if !q.attached {
				if err := q.attachSources(ctx); err != nil {
					return nil, err
				}
			}
			return inputs(ctx)
		}
		spec.AskReviewer = func(ctx context.Context, callID string, question agent.ReviewQuestion) (int64, error) {
			source, err := decisionReference(question.SourceDecision)
			if err != nil {
				return 0, err
			}
			if len(question.Paths) > 0 {
				holders, err := q.engine.deps.Store.ClaimPaths(ctx, q.owner.runID, question.Paths, q.engine.settings().Limits.SharedPaths, q.engine.deps.Clock.Now())
				if err != nil {
					return 0, decisionInputError(err)
				}
				if len(holders) > 0 {
					q.engine.Wake()
					refs := make([]string, 0, len(holders))
					for _, holder := range holders {
						refs = append(refs, holder.GoalID+"/"+holder.ID)
					}
					return 0, &agent.ClaimHeld{Holders: refs}
				}
				question.Context += fmt.Sprintf("\n\n승인 요청 경로(paths): %q", question.Paths)
			}
			event, err := q.engine.deps.Store.RecordDecisionQuestion(ctx, q.owner.runID, callID, question.Question, question.Context, source, q.engine.deps.Clock.Now())
			if err != nil {
				return 0, decisionInputError(err)
			}
			_, err = q.request(ctx, sourceAdvice(event))
			return event.Seq, err
		}
	}
}

func sourceAdvice(event store.Event) agent.AdviceRequest {
	return agent.AdviceRequest{ID: event.Seq, Kind: event.Kind, Body: event.Payload}
}

func (q *advisorQueue) requestSource(ctx context.Context, seq int64) (int64, error) {
	events, err := q.engine.deps.Store.AdvisorSources(ctx, q.owner.runID)
	if err != nil {
		return 0, err
	}
	for _, event := range events {
		if event.Kind == "decision" && event.Seq == seq {
			return q.request(ctx, sourceAdvice(event))
		}
	}
	return 0, fmt.Errorf("advisor source D%d missing from run %d", seq, q.owner.runID)
}

func (q *advisorQueue) attachSources(ctx context.Context) error {
	sources, err := q.engine.deps.Store.AdvisorSources(ctx, q.owner.runID)
	if err != nil {
		return err
	}
	for _, source := range sources {
		if _, err := q.requestFrom(ctx, source.RunID, sourceAdvice(source)); err != nil {
			return err
		}
	}
	q.attached = true
	return nil
}
