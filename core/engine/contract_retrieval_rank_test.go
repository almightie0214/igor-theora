package engine

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
)

type testRetrievalEmbedder struct {
	settings config.Retrieval
	target   Embedder
}

func (e *testRetrievalEmbedder) Snapshot() (Embedder, *config.Retrieval) {
	settings := e.settings
	return e.target, &settings
}
func (e *testRetrievalEmbedder) Ready() bool { return false }
func (e *testRetrievalEmbedder) Embed(context.Context, []string, bool) ([][]float32, []codex.RequestUsage, error) {
	return nil, nil, errors.New("live embedder used without snapshot")
}

type testRankVectors struct {
	ready bool
	calls int
	run   func(context.Context, []string, bool) ([][]float32, []codex.RequestUsage, error)
}

func (e *testRankVectors) Ready() bool { return e.ready }
func (e *testRankVectors) Embed(ctx context.Context, texts []string, query bool) ([][]float32, []codex.RequestUsage, error) {
	e.calls++
	return e.run(ctx, texts, query)
}

func rankTestRequest() rankRequest {
	return rankRequest{purpose: "lessons", goal: "G-1", task: "T-1", state: "current task state", candidates: []rankCandidate{
		{Question: codex.JudgeQuestion{ID: "a", Instructions: "question A", True: "yes", False: "no"}, Document: "document A"},
		{Question: codex.JudgeQuestion{ID: "b", Instructions: "question B", True: "yes", False: "no"}, Document: "document B"},
	}}
}

func caseRetrievalDecision(t *testing.T) {
	for _, mode := range []string{"valid", "extra", "missing", "range", "nan"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			answers := map[string]float64{"a": .23, "b": .8}
			switch mode {
			case "extra":
				answers["unrequested"] = .9
			case "missing":
				delete(answers, "b")
			case "range":
				answers["b"] = 1.1
			case "nan":
				answers["b"] = math.NaN()
			}
			j := &testJudge{run: func(context.Context, []codex.JudgeQuestion) (map[string]float64, error) { return answers, nil }}
			f.e.deps.Judge = j
			f.e.deps.Embedder = &testRetrievalEmbedder{settings: config.Retrieval{Method: "decision"}}
			req := rankTestRequest()
			a := f.e.newAttempt(f.task("T-1"), nil)
			if err := f.e.prepareJudgeInput(f.ctx, a); err != nil {
				t.Fatal(err)
			}
			req.attempt, req.state = a, a.judgeInput.state
			result, err := f.e.rankCandidates(f.ctx, req)
			checkRankDecisionTrace(t, j, req, result)
			if mode == "valid" || mode == "extra" {
				if err != nil || !reflect.DeepEqual(result.Scores, map[string]float64{"a": .23, "b": .8}) {
					t.Fatal("decision scores changed", result, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "invalid answer") || result.Scores != nil {
				t.Fatal("invalid decision accepted", result, err)
			}
		}))
	}
}

func checkRankDecisionTrace(t *testing.T, j *testJudge, req rankRequest, result rankResult) {
	t.Helper()
	if j.calls != 1 || j.state != req.state || result.Method != "decision" || result.Input == nil || result.Input.State != j.state || result.Requests != 1 || result.InputTokens != 99 {
		t.Fatalf("decision request/trace: %+v judge=%+v", result, j)
	}
	if !reflect.DeepEqual(j.questions, []codex.JudgeQuestion{req.candidates[0].Question, req.candidates[1].Question}) {
		t.Fatal("decision questions changed", j.questions)
	}
}

func caseRetrievalEmbedding(t *testing.T) {
	for _, provider := range []string{"gemini", "local"} {
		for _, purpose := range []string{"lessons", "memory", "relevant_files"} {
			t.Run(provider+"/"+purpose, parallelFixtureBubble(func(t *testing.T) {
				f := newFixture(t, oneTask(), nil)
				j := &testJudge{}
				if provider == "gemini" {
					f.e.deps.Judge = j
				}
				req := rankTestRequest()
				req.purpose = purpose
				live := &testRetrievalEmbedder{settings: config.Retrieval{Method: "embedding", Provider: provider, Model: "original"}}
				vectors := &testRankVectors{ready: true}
				vectors.run = func(_ context.Context, texts []string, query bool) ([][]float32, []codex.RequestUsage, error) {
					live.settings = config.Retrieval{Method: "decision", Provider: "changed", Model: "changed"}
					if query {
						if !reflect.DeepEqual(texts, []string{req.state}) {
							return nil, nil, errors.New("wrong query text")
						}
						return [][]float32{{3, 4}}, []codex.RequestUsage{{Model: "original"}}, nil
					}
					if !reflect.DeepEqual(texts, []string{"document A", "document B"}) {
						return nil, nil, errors.New("wrong documents")
					}
					return [][]float32{{4, 3}, {-3, -4}}, []codex.RequestUsage{{Model: "original", Usage: codex.Usage{Input: 17, Known: codex.UsageKnown{Input: true}}}}, nil
				}
				live.target = vectors
				f.e.deps.Embedder = live
				result, err := f.e.rankCandidates(f.ctx, req)
				if err != nil || result.Method != "embedding" || result.Input != nil || math.Abs(result.Scores["a"]-.96) > 1e-9 || result.Scores["b"] != -1 || len(result.Scores) != 2 || j.calls != 0 || vectors.calls != 2 {
					t.Fatalf("embedding scores/requests: %+v %v judge=%d embed=%d", result, err, j.calls, vectors.calls)
				}
				checkEmbeddingUsage(t, f, provider, "original", purpose, 17, 2, 1, 0)
			}))
		}
	}
}

func checkEmbeddingUsage(t *testing.T, f *fixture, provider, model, purpose string, tokens, requests, unknown, failures int) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var rows, correct, input, nulls, failed, output, cost int
	err = db.QueryRowContext(f.ctx, `SELECT COUNT(*),SUM(provider=? AND model=? AND stage=? AND goal_id='G-1' AND task_id='T-1'),COALESCE(SUM(input),0),SUM(input IS NULL),COALESCE(SUM(status='failed'),0),COUNT(output),COUNT(estimated_usd) FROM usage WHERE kind='judge'`, provider, model, purpose).Scan(&rows, &correct, &input, &nulls, &failed, &output, &cost)
	if err != nil || rows != requests || correct != requests || input != tokens || nulls != unknown || failed != failures || output != 0 || cost != 0 {
		t.Fatalf("embedding usage: rows=%d correct=%d input=%d nulls=%d failed=%d output=%d cost=%d err=%v", rows, correct, input, nulls, failed, output, cost, err)
	}
}

func caseRetrievalEmbeddingFailure(t *testing.T) {
	for _, mode := range []string{"missing", "off", "query_error", "document_error", "query_count", "document_count", "dimension", "empty", "zero", "nonfinite", "timeout"} {
		t.Run(mode, parallelFixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			j := &testJudge{}
			f.e.deps.Judge = j
			vectors := &testRankVectors{ready: mode != "off"}
			vectors.run = func(ctx context.Context, _ []string, query bool) ([][]float32, []codex.RequestUsage, error) {
				usage := []codex.RequestUsage{{Model: "test", Usage: codex.Usage{Input: 7, Known: codex.UsageKnown{Input: true}}}}
				if mode == "timeout" {
					f.clock.advance(60 * time.Second)
					<-ctx.Done()
					usage[0].Failed = true
					return nil, usage, ctx.Err()
				}
				if mode == "query_error" || mode == "document_error" && !query {
					usage[0].Failed = true
					return nil, usage, errors.New("embedding request failed")
				}
				if query {
					if mode == "query_count" {
						return nil, usage, nil
					}
					return [][]float32{{1, 0}}, usage, nil
				}
				return failureRankDocuments(mode), usage, nil
			}
			live := &testRetrievalEmbedder{settings: config.Retrieval{Method: "embedding", Provider: "local", Model: "test"}, target: vectors}
			if mode == "missing" {
				live.target = nil
			}
			f.e.deps.Embedder = live
			result, err := f.e.rankCandidates(f.ctx, rankTestRequest())
			if err == nil || result.Method != "embedding" || result.Scores != nil || result.Input != nil || j.calls != 0 {
				t.Fatalf("embedding failed open into decision: %+v %v judge=%d", result, err, j.calls)
			}
			if mode == "off" || mode == "missing" {
				if vectors.calls != 0 {
					t.Fatal("unavailable embedder called")
				}
				return
			}
			tokens := 14
			if mode == "query_error" || mode == "query_count" || mode == "timeout" {
				tokens = 7
			}
			failures := map[string]int{"query_error": 1, "document_error": 1, "timeout": 1}[mode]
			checkEmbeddingUsage(t, f, "local", "test", "lessons", tokens, tokens/7, 0, failures)
		}))
	}
}

func caseRetrievalInputError(t *testing.T) {
	for _, method := range []string{"decision", "embedding"} {
		t.Run(method, parallelFixtureBubble(func(t *testing.T) {
			f := newFixture(t, oneTask(), nil)
			j := &testJudge{}
			f.e.deps.Judge = j
			vectors := &testRankVectors{ready: true}
			f.e.deps.Embedder = &testRetrievalEmbedder{settings: config.Retrieval{Method: method, Provider: "local", Model: "test"}, target: vectors}
			req := rankTestRequest()
			broken := errors.New("invalid current findings")
			req.attempt = &attemptState{judgeInput: &judgeInput{err: broken}}
			result, err := f.e.rankCandidates(f.ctx, req)
			if !errors.Is(err, broken) || result.Method != method || result.Scores != nil || result.Input != nil || j.calls != 0 || vectors.calls != 0 {
				t.Fatalf("input error sent a request: %+v %v judge=%d embed=%d", result, err, j.calls, vectors.calls)
			}
			totals, err := f.db.JudgeTotals(f.ctx, f.clock.Now())
			if err != nil || totals.All.Requests != 0 {
				t.Fatal("input error recorded usage", totals, err)
			}
		}))
	}
}

func failureRankDocuments(mode string) [][]float32 {
	switch mode {
	case "document_count":
		return [][]float32{{1, 0}}
	case "dimension":
		return [][]float32{{1}, {1, 0}}
	case "empty":
		return [][]float32{nil, {1, 0}}
	case "zero":
		return [][]float32{{0, 0}, {1, 0}}
	case "nonfinite":
		return [][]float32{{float32(math.Inf(1)), 0}, {1, 0}}
	default:
		return [][]float32{{1, 0}, {0, 1}}
	}
}
