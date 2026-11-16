package engine

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

type rankCandidate struct {
	Question codex.JudgeQuestion
	Document string
}

type rankRequest struct {
	purpose, goal, task string
	runID               int64
	state               string
	candidates          []rankCandidate
	attempt             *attemptState
}

// The trace belongs to the selection note; ranking never chooses candidates.
type rankResult struct {
	Scores                map[string]float64
	Method                string
	Input                 *judgeInputNote
	Requests, InputTokens int
}

func (e *Engine) rankCandidates(ctx context.Context, req rankRequest) (rankResult, error) {
	start := e.deps.Clock.Now()
	bounded, cancel := e.deps.Clock.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	embedder, settings := e.retrievalSnapshot()
	result := rankResult{Method: settings.Method}
	if req.attempt != nil && req.attempt.judgeInput.inputError() != nil {
		return result, req.attempt.judgeInput.inputError()
	}
	var err error
	if result.Method == "embedding" {
		err = e.rankEmbedding(bounded, req, embedder, settings, &result)
	} else {
		err = e.rankDecision(bounded, req, &result)
	}
	if bounded.Err() != nil || e.deps.Clock.Now().Sub(start) >= 60*time.Second {
		err = fmt.Errorf("selection exceeded 60 seconds")
	}
	if err != nil {
		result.Scores = nil
	}
	return result, err
}

func (e *Engine) retrievalSnapshot() (Embedder, *config.Retrieval) {
	embedder := e.deps.Embedder
	if live, ok := embedder.(interface {
		Snapshot() (Embedder, *config.Retrieval)
	}); ok {
		frozen, settings := live.Snapshot()
		if settings != nil {
			copy := *settings
			return frozen, &copy
		}
	}
	return embedder, &config.Retrieval{Method: "decision"}
}

// Selections that did not need ranking still record the configured method.
func (e *Engine) selectionMethod(method string) string {
	if method != "" {
		return method
	}
	_, settings := e.retrievalSnapshot()
	return settings.Method
}

func (e *Engine) rankDecision(ctx context.Context, req rankRequest, result *rankResult) error {
	questions := make([]codex.JudgeQuestion, 0, len(req.candidates))
	for _, candidate := range req.candidates {
		questions = append(questions, candidate.Question)
	}
	return e.judgeCall(ctx, req.purpose, req.goal, req.task, req.runID, func(ctx context.Context, judge Judge, settings *config.Judge) ([]codex.RequestUsage, error) {
		if req.attempt != nil {
			result.Input = e.judgeCallInput(req.attempt, questions, settings)
		}
		answers, usage, err := judge.Nouls(ctx, req.state, questions)
		result.Requests, result.InputTokens = 1, codex.ReportedInput(usage)
		if ctx.Err() != nil {
			return usage, fmt.Errorf("selection exceeded 60 seconds")
		}
		if err != nil {
			return usage, err
		}
		result.Scores = make(map[string]float64, len(questions))
		for _, q := range questions {
			value, ok := answers[q.ID]
			if !ok || !(value >= 0 && value <= 1) {
				return usage, fmt.Errorf("judge omitted or returned invalid answer")
			}
			result.Scores[q.ID] = value
		}
		return usage, nil
	})
}

func (e *Engine) rankEmbedding(ctx context.Context, req rankRequest, embedder Embedder, settings *config.Retrieval, result *rankResult) error {
	if embedder == nil || !embedder.Ready() {
		return errors.New("embedding is off or unavailable")
	}
	scores, usage, err := embeddingScores(ctx, embedder, req)
	result.Requests, result.InputTokens = 1, codex.ReportedInput(usage)
	result.Scores = scores
	call := store.JudgeCall{At: e.deps.Clock.Now(), Purpose: req.purpose, GoalID: req.goal, TaskID: req.task, RunID: req.runID,
		Provider: settings.Provider}
	for _, row := range JudgeRows(call, usage, nil) {
		e.recordJudgeUsage(ctx, row)
	}
	return err
}

func embeddingScores(ctx context.Context, embedder Embedder, req rankRequest) (map[string]float64, []codex.RequestUsage, error) {
	query, usage, err := embedder.Embed(ctx, []string{req.state}, true)
	if err != nil {
		return nil, usage, err
	}
	if len(query) != 1 {
		return nil, usage, errors.New("embedding query count mismatch")
	}
	documents := make([]string, 0, len(req.candidates))
	for _, candidate := range req.candidates {
		documents = append(documents, candidate.Document)
	}
	vectors, used, err := embedder.Embed(ctx, documents, false)
	usage = append(usage, used...)
	if err != nil {
		return nil, usage, err
	}
	if len(vectors) != len(documents) {
		return nil, usage, errors.New("embedding document count mismatch")
	}
	scores := make(map[string]float64, len(vectors))
	for i, vector := range vectors {
		score, err := cosine(query[0], vector)
		if err != nil {
			return nil, usage, err
		}
		scores[req.candidates[i].Question.ID] = score
	}
	return scores, usage, nil
}

func cosine(query, document []float32) (float64, error) {
	if len(query) == 0 || len(query) > 8192 || len(query) != len(document) {
		return 0, errors.New("embedding vector dimensions differ or are invalid")
	}
	var dot, qnorm, dnorm float64
	for i, q := range query {
		left, right := float64(q), float64(document[i])
		dot += left * right
		qnorm += left * left
		dnorm += right * right
	}
	value := dot / math.Sqrt(qnorm*dnorm)
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, errors.New("embedding vector is nonfinite or has zero norm")
	}
	return max(-1, min(1, value)), nil
}
